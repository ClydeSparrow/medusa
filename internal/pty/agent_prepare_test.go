package pty

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Skowt/medusa/internal/config"
	"github.com/Skowt/medusa/internal/data"
)

func prepareTestConfig(t *testing.T) *config.Config {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	home := t.TempDir()
	return &config.Config{
		Paths: &config.Paths{
			ProfilesRoot: filepath.Join(home, "profiles"),
			HooksDir:     filepath.Join(home, "hooks"),
		},
		Assistants: map[string]config.AssistantConfig{
			"claude": {Command: "claude"},
			"codex":  {Command: "codex"},
		},
	}
}

func TestPrepareAgentRequiresAProfile(t *testing.T) {
	cfg := prepareTestConfig(t)
	ws := &data.Workspace{Name: "ws"}
	if _, err := PrepareAgent(cfg, ws, AgentClaude, "s", AgentOptions{}); err == nil {
		t.Fatal("PrepareAgent started a Claude agent with no profile")
	}
}

func TestPrepareAgentBuildsTheFullClaudeLaunch(t *testing.T) {
	cfg := prepareTestConfig(t)
	root := t.TempDir()
	ws := data.NewCheckoutWorkspace("ws", "main", root)
	ws.Profile = "Work"

	p, err := PrepareAgent(cfg, ws, AgentClaude, "medusa-ws-1", AgentOptions{
		ClaudeSessionID:   "sess-1",
		InitialPromptFile: "/tmp/p",
	})
	if err != nil {
		t.Fatalf("PrepareAgent: %v", err)
	}
	profileDir := filepath.Join(cfg.Paths.ProfilesRoot, "Work")
	for _, want := range []string{
		"CLAUDE_CONFIG_DIR='" + profileDir + "'",
		"CLAUDE_CODE_NO_FLICKER=1",
		"--session-id 'sess-1'",
		`-- "$(cat '/tmp/p'`,
		"exec ", // drops to a shell when the agent exits
	} {
		if !strings.Contains(p.Command, want) {
			t.Errorf("command missing %q\n%s", want, p.Command)
		}
	}
	if !p.Fullscreen || p.SessionName != "medusa-ws-1" {
		t.Errorf("prepared = %+v, want fullscreen session medusa-ws-1", p)
	}
	if !containsEnv(p.SessionEnv, "WORKSPACE_ROOT="+root) {
		t.Errorf("session env %v lacks WORKSPACE_ROOT", p.SessionEnv)
	}
}

// Breaks caught: the shared launch path (TUI and CLI alike) dropping the
// journal MCP bridge, or leaving Chrome to the profile default by passing
// neither --chrome nor --no-chrome, or launching outside fullscreen. All
// three fail silently in a running session.
func TestShouldBuildClaudeLaunchWithMCPConfigAndExplicitChrome(t *testing.T) {
	cases := []struct {
		name           string
		chrome         bool
		mcpExists      bool
		expectedOutput []string
		rejected       []string
	}{
		{"chrome on with mcp", true, true, []string{" --chrome", "--mcp-config "}, []string{"--no-chrome", "--strict-mcp-config"}},
		{"chrome off with mcp", false, true, []string{" --no-chrome", "--mcp-config "}, []string{" --chrome", "--strict-mcp-config"}},
		{"no mcp file", false, false, []string{" --no-chrome"}, []string{"--mcp-config"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := prepareTestConfig(t)
			cfg.Paths.MCPConfigPath = filepath.Join(t.TempDir(), "mcp", "medusa.json")
			if tc.mcpExists {
				writeFile(t, cfg.Paths.MCPConfigPath, `{"mcpServers":{}}`)
			}
			ws := data.NewCheckoutWorkspace("ws", "main", t.TempDir())
			ws.Profile = "Work"
			p, err := PrepareAgent(cfg, ws, AgentClaude, "s", AgentOptions{ClaudeSessionID: "id", Chrome: tc.chrome})
			if err != nil {
				t.Fatalf("PrepareAgent: %v", err)
			}
			for _, want := range append(tc.expectedOutput, "CLAUDE_CODE_NO_FLICKER=1") {
				if !strings.Contains(p.Command, want) {
					t.Errorf("command missing %q\n%s", want, p.Command)
				}
			}
			for _, bad := range tc.rejected {
				if strings.Contains(p.Command, bad) {
					t.Errorf("command must not contain %q\n%s", bad, p.Command)
				}
			}
		})
	}
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPrepareAgentMarksCodexFullscreen(t *testing.T) {
	cfg := prepareTestConfig(t)
	ws := data.NewCheckoutWorkspace("ws", "main", t.TempDir())
	ws.Profile = "Work"
	p, err := PrepareAgent(cfg, ws, AgentCodex, "s", AgentOptions{})
	if err != nil {
		t.Fatalf("PrepareAgent: %v", err)
	}
	if !p.Fullscreen {
		t.Fatal("a Codex tab must be marked fullscreen for alternate-screen mode")
	}
}

func containsEnv(env []string, want string) bool {
	for _, e := range env {
		if e == want {
			return true
		}
	}
	return false
}
