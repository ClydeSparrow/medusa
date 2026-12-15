package pty

import (
	"strings"
	"testing"
)

// claudeSessionArgs behavior (including the resume-without-conversation
// fallback) is covered directly in agent_resume_test.go. These tests cover
// how buildAgentCommand assembles the full command around it. The
// writeConversation helper lives in agent_resume_test.go.

func TestBuildAgentCommandClaudeNewSession(t *testing.T) {
	got := buildAgentCommand(AgentClaude, "claude", "medusa-ws-1", "/cfg/profile", AgentOptions{
		ClaudeSessionID: "sess-123",
		PermissionMode:  "auto",
	})
	for _, want := range []string{
		"CLAUDE_CONFIG_DIR='/cfg/profile'",
		"MEDUSA_SESSION_NAME='medusa-ws-1'",
		"claude",
		"--session-id 'sess-123'",
		"--permission-mode 'auto'",
		"--enable-auto-mode",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("command missing %q\ngot: %s", want, got)
		}
	}
	if strings.Contains(got, "--resume") {
		t.Errorf("new session must not use --resume: %s", got)
	}
	if strings.Contains(got, "--settings") {
		t.Errorf("non-isolated must not pass --settings: %s", got)
	}
}

func TestBuildAgentCommandClaudeResumeAndIsolated(t *testing.T) {
	cfg := t.TempDir()
	// claudeSessionArgs only emits --resume when a conversation file exists.
	writeConversation(t, cfg, "proj", "sess-9")
	got := buildAgentCommand(AgentClaude, "claude", "s", cfg, AgentOptions{
		ClaudeSessionID:          "sess-9",
		Resume:                   true,
		Isolated:                 true,
		AllowUnsandboxedCommands: true,
	})
	if !strings.Contains(got, "--resume 'sess-9'") {
		t.Errorf("expected --resume: %s", got)
	}
	if strings.Contains(got, "--session-id") {
		t.Errorf("resume must not use --session-id: %s", got)
	}
	if !strings.Contains(got, "--settings ") {
		t.Errorf("isolated must pass --settings: %s", got)
	}
}

func TestBuildAgentCommandNonClaudeHasNoClaudeFlags(t *testing.T) {
	got := buildAgentCommand(AgentType("viewer"), "run.sh", "s", "", AgentOptions{
		ClaudeSessionID: "x",
		PermissionMode:  "auto",
		Chrome:          true,
	})
	for _, unwanted := range []string{"--session-id", "--resume", "--permission-mode", "--enable-auto-mode", "CLAUDE_CONFIG_DIR", "CLAUDE_CODE_NO_FLICKER", "chrome"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("non-claude must not contain %q: %s", unwanted, got)
		}
	}
}

func TestBuildAgentCommandClaudeAlwaysFullscreen(t *testing.T) {
	fresh := buildAgentCommand(AgentClaude, "claude", "s", "/cfg", AgentOptions{ClaudeSessionID: "id"})
	if !strings.Contains(fresh, "CLAUDE_CODE_NO_FLICKER=1") {
		t.Errorf("fresh Claude launch must set CLAUDE_CODE_NO_FLICKER=1: %s", fresh)
	}
	cfg := t.TempDir()
	writeConversation(t, cfg, "proj", "id")
	resume := buildAgentCommand(AgentClaude, "claude", "s", cfg, AgentOptions{ClaudeSessionID: "id", Resume: true})
	if !strings.Contains(resume, "CLAUDE_CODE_NO_FLICKER=1") || !strings.Contains(resume, "--resume 'id'") {
		t.Errorf("fullscreen must apply on resume too: %s", resume)
	}
}

// TestBuildAgentCommandTerminalEnv guards the env that undoes Claude Code's
// tmux pessimism: without it Claude clamps every color to the 256-color cube
// under $TMUX, and prints ~~literal tildes~~ unless the tmux server happened to
// inherit LC_TERMINAL=iTerm2. It must be on every Claude launch, fresh or
// resumed, and on nothing else.
func TestBuildAgentCommandTerminalEnv(t *testing.T) {
	cfg := t.TempDir()
	writeConversation(t, cfg, "proj", "id")
	for name, cmd := range map[string]string{
		"fresh":   buildAgentCommand(AgentClaude, "claude", "s", "/cfg", AgentOptions{ClaudeSessionID: "id"}),
		"resume":  buildAgentCommand(AgentClaude, "claude", "s", cfg, AgentOptions{ClaudeSessionID: "id", Resume: true}),
		"default": buildAgentCommand(AgentClaude, "claude", "s", "", AgentOptions{}),
	} {
		for _, want := range []string{"CLAUDE_CODE_TMUX_TRUECOLOR=1", "CLAUDE_CODE_FORCE_STRIKETHROUGH=1"} {
			if !strings.Contains(cmd, want) {
				t.Errorf("%s claude launch must set %s: %s", name, want, cmd)
			}
		}
	}
	if other := buildAgentCommand(AgentType("viewer"), "run.sh", "s", "", AgentOptions{}); strings.Contains(other, "CLAUDE_CODE_TMUX_TRUECOLOR") {
		t.Errorf("non-claude launch must not carry Claude's terminal env: %s", other)
	}
}

// TestBuildAgentCommandMCPConfigIsAdditive verifies the journal bridge is
// wired in additively: --mcp-config is appended, and --strict-mcp-config
// never is, because it would drop every MCP server the user configured for
// themselves. The file-exists gate is PrepareAgent's (agent_prepare_test.go).
func TestBuildAgentCommandMCPConfigIsAdditive(t *testing.T) {
	got := buildAgentCommand(AgentClaude, "claude", "s", "/cfg", AgentOptions{ClaudeSessionID: "id", mcpConfig: "/m/medusa.json"})

	if !strings.Contains(got, "--mcp-config '/m/medusa.json'") {
		t.Errorf("expected --mcp-config: %s", got)
	}
	if strings.Contains(got, "--strict-mcp-config") {
		t.Errorf("--strict-mcp-config would drop the user's own MCP servers: %s", got)
	}
}

// TestBuildAgentCommandMCPConfigSkippedForNonClaude verifies the flag is
// Claude-only, matching every other agent flag in the command.
func TestBuildAgentCommandMCPConfigSkippedForNonClaude(t *testing.T) {
	for _, assistant := range []AgentType{"viewer", AgentCodex, AgentGemini} {
		got := buildAgentCommand(assistant, "run.sh", "s", "", AgentOptions{mcpConfig: "/m/medusa.json"})
		if strings.Contains(got, "--mcp-config") {
			t.Errorf("%s must not contain --mcp-config: %s", assistant, got)
		}
	}
}

// TestBuildAgentCommandChromeFlagAlwaysExplicit verifies exactly one of
// --chrome / --no-chrome is passed for Claude. An omitted flag lets the
// profile's claudeInChromeDefaultEnabled decide, so an unchecked box could not
// turn Chrome off.
func TestBuildAgentCommandChromeFlagAlwaysExplicit(t *testing.T) {
	cases := []struct {
		name     string
		chrome   bool
		expected string
		rejected string
	}{
		{name: "on", chrome: true, expected: " --chrome", rejected: "--no-chrome"},
		{name: "off", chrome: false, expected: " --no-chrome", rejected: " --chrome"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := buildAgentCommand(AgentClaude, "claude", "s", "/cfg", AgentOptions{ClaudeSessionID: "id", Chrome: tc.chrome})
			if !strings.Contains(got, tc.expected) || strings.Contains(got, tc.rejected) {
				t.Errorf("want %q and not %q: %s", tc.expected, tc.rejected, got)
			}
		})
	}
}

func TestBuildAgentCommandChromeFlagOnResume(t *testing.T) {
	cfg := t.TempDir()
	writeConversation(t, cfg, "proj", "id")
	got := buildAgentCommand(AgentClaude, "claude", "s", cfg, AgentOptions{ClaudeSessionID: "id", Resume: true, Chrome: true})
	if !strings.Contains(got, " --chrome") || !strings.Contains(got, "--resume 'id'") {
		t.Errorf("chrome must apply on resume too: %s", got)
	}
}

func TestBuildAgentCommandChromeFlagAbsentForOtherAssistants(t *testing.T) {
	for _, assistant := range []AgentType{"codex", "gemini"} {
		got := buildAgentCommand(assistant, string(assistant), "s", "", AgentOptions{Chrome: true})
		if strings.Contains(got, "chrome") {
			t.Errorf("%s must not get a chrome flag: %s", assistant, got)
		}
	}
}

// Breaks if the first prompt stops being the last argument once
// --mcp-config is present: the flag is variadic, so a prompt before "--" or
// before the flag would be swallowed as one more config path.
func TestShouldKeepFirstPromptAfterMCPConfig(t *testing.T) {
	got := buildAgentCommand(AgentClaude, "claude", "s", "/cfg", AgentOptions{
		ClaudeSessionID: "sess-1", mcpConfig: "/m/medusa.json", InitialPromptFile: "/tmp/p",
	})
	mcpAt := strings.Index(got, "--mcp-config")
	promptAt := strings.Index(got, ` -- "$(cat '/tmp/p'`)
	if mcpAt < 0 || promptAt < mcpAt || !strings.HasSuffix(got, `rm -f '/tmp/p')"`) {
		t.Fatalf("prompt must follow --mcp-config and end the command: %s", got)
	}
}
