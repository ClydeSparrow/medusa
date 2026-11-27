package pty

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// claudeSessionArgs behavior (including the resume-without-conversation
// fallback) is covered directly in agent_resume_test.go. These tests cover
// how buildAgentCommand assembles the full command around it. The
// writeConversation helper lives in agent_resume_test.go.

func TestBuildAgentCommandClaudeNewSession(t *testing.T) {
	got := buildAgentCommand(AgentClaude, "claude", "medusa-ws-1", "/cfg/profile", "", AgentOptions{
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
	got := buildAgentCommand(AgentClaude, "claude", "s", cfg, "", AgentOptions{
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
	got := buildAgentCommand(AgentType("viewer"), "run.sh", "s", "", "", AgentOptions{
		ClaudeSessionID: "x",
		PermissionMode:  "auto",
		Fullscreen:      true,
		Chrome:          true,
	})
	for _, unwanted := range []string{"--session-id", "--resume", "--permission-mode", "--enable-auto-mode", "CLAUDE_CONFIG_DIR", "CLAUDE_CODE_NO_FLICKER", "chrome"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("non-claude must not contain %q: %s", unwanted, got)
		}
	}
}

func TestBuildAgentCommandFullscreenEnvVar(t *testing.T) {
	on := buildAgentCommand(AgentClaude, "claude", "s", "/cfg", "", AgentOptions{ClaudeSessionID: "id", Fullscreen: true})
	if !strings.Contains(on, "CLAUDE_CODE_NO_FLICKER=1") {
		t.Errorf("fullscreen launch must set CLAUDE_CODE_NO_FLICKER=1: %s", on)
	}
	cfg := t.TempDir()
	writeConversation(t, cfg, "proj", "id")
	resume := buildAgentCommand(AgentClaude, "claude", "s", cfg, "", AgentOptions{ClaudeSessionID: "id", Resume: true, Fullscreen: true})
	if !strings.Contains(resume, "CLAUDE_CODE_NO_FLICKER=1") || !strings.Contains(resume, "--resume 'id'") {
		t.Errorf("fullscreen must apply on resume too: %s", resume)
	}
	// A default-mode tab must say 0 rather than leave the var out: Claude's /tui
	// command persists "tui" in the profile's settings.json, and that setting
	// wins when the env var is absent — so an omitted var launches fullscreen
	// for anyone whose profile has ever run /tui fullscreen.
	off := buildAgentCommand(AgentClaude, "claude", "s", "/cfg", "", AgentOptions{ClaudeSessionID: "id", Fullscreen: false})
	if !strings.Contains(off, "CLAUDE_CODE_NO_FLICKER=0") {
		t.Errorf("default-mode launch must set CLAUDE_CODE_NO_FLICKER=0 to override a persisted tui setting: %s", off)
	}
}

// TestBuildAgentCommandMCPConfigPresentWhenFileExists verifies the journal
// bridge is wired in additively: --mcp-config is appended, and
// --strict-mcp-config never is, because it would drop every MCP server the
// user configured for themselves.
func TestBuildAgentCommandMCPConfigPresentWhenFileExists(t *testing.T) {
	mcpConfig := filepath.Join(t.TempDir(), "medusa.json")
	if err := os.WriteFile(mcpConfig, []byte(`{"mcpServers":{}}`), 0644); err != nil {
		t.Fatal(err)
	}

	got := buildAgentCommand(AgentClaude, "claude", "s", "/cfg", mcpConfig, AgentOptions{ClaudeSessionID: "id"})

	if !strings.Contains(got, "--mcp-config '"+mcpConfig+"'") {
		t.Errorf("expected --mcp-config %s: %s", mcpConfig, got)
	}
	if strings.Contains(got, "--strict-mcp-config") {
		t.Errorf("--strict-mcp-config would drop the user's own MCP servers: %s", got)
	}
}

// TestBuildAgentCommandMCPConfigAbsentWithoutFile verifies the flag is gated on
// the file existing: medusa-mcp missing means config.WriteMCPConfig wrote
// nothing, and pointing Claude at a nonexistent config fails its startup.
func TestBuildAgentCommandMCPConfigAbsentWithoutFile(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "medusa.json")
	for _, mcpConfig := range []string{"", missing} {
		got := buildAgentCommand(AgentClaude, "claude", "s", "/cfg", mcpConfig, AgentOptions{ClaudeSessionID: "id"})
		if strings.Contains(got, "--mcp-config") {
			t.Errorf("mcpConfig %q: must not pass --mcp-config: %s", mcpConfig, got)
		}
	}
}

// TestBuildAgentCommandMCPConfigSkippedForNonClaude verifies the flag is
// Claude-only, matching every other agent flag in the command.
func TestBuildAgentCommandMCPConfigSkippedForNonClaude(t *testing.T) {
	mcpConfig := filepath.Join(t.TempDir(), "medusa.json")
	if err := os.WriteFile(mcpConfig, []byte(`{"mcpServers":{}}`), 0644); err != nil {
		t.Fatal(err)
	}
	got := buildAgentCommand(AgentType("viewer"), "run.sh", "s", "", mcpConfig, AgentOptions{})
	if strings.Contains(got, "--mcp-config") {
		t.Errorf("non-claude must not contain --mcp-config: %s", got)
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
			got := buildAgentCommand(AgentClaude, "claude", "s", "/cfg", "", AgentOptions{ClaudeSessionID: "id", Chrome: tc.chrome})
			if !strings.Contains(got, tc.expected) || strings.Contains(got, tc.rejected) {
				t.Errorf("want %q and not %q: %s", tc.expected, tc.rejected, got)
			}
		})
	}
}

func TestBuildAgentCommandChromeFlagOnResume(t *testing.T) {
	cfg := t.TempDir()
	writeConversation(t, cfg, "proj", "id")
	got := buildAgentCommand(AgentClaude, "claude", "s", cfg, "", AgentOptions{ClaudeSessionID: "id", Resume: true, Chrome: true})
	if !strings.Contains(got, " --chrome") || !strings.Contains(got, "--resume 'id'") {
		t.Errorf("chrome must apply on resume too: %s", got)
	}
}

func TestBuildAgentCommandChromeFlagAbsentForOtherAssistants(t *testing.T) {
	for _, assistant := range []AgentType{"codex", "gemini"} {
		got := buildAgentCommand(assistant, string(assistant), "s", "", "", AgentOptions{Chrome: true})
		if strings.Contains(got, "chrome") {
			t.Errorf("%s must not get a chrome flag: %s", assistant, got)
		}
	}
}

// Breaks if a first launch stops submitting its prompt (or puts it where a
// variadic flag can swallow it), or a resumed session runs it a second time.
func TestShouldPassFirstPromptOnlyToFreshSession(t *testing.T) {
	prompt := "/cargo-ai-utils:implement https://jira.example/browse/PE-1"
	tests := []struct {
		name           string
		resume         bool
		expectedOutput bool
	}{
		{name: "first launch", resume: false, expectedOutput: true},
		{name: "resume after restart or restore", resume: true, expectedOutput: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := buildAgentCommand(AgentClaude, "claude", "s", "/cfg", "", AgentOptions{
				ClaudeSessionID: "sess-1", Resume: tc.resume, FirstPrompt: prompt,
			})
			hasPrompt := strings.HasSuffix(got, " -- '"+prompt+"'")
			if hasPrompt != tc.expectedOutput || strings.Contains(got, "PE-1") != tc.expectedOutput {
				t.Fatalf("prompt present=%v, want %v\ngot: %s", hasPrompt, tc.expectedOutput, got)
			}
		})
	}
}
