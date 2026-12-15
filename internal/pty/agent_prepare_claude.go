package pty

import (
	"os"

	"github.com/Skowt/medusa/internal/config"
	"github.com/Skowt/medusa/internal/data"
)

// prepareClaudeProfile does a Claude launch's per-launch profile setup and
// returns opts with the MCP config filled in. It runs on every launch, TUI or
// headless, because each step guards something a startup-only pass loses:
//
//   - The activity hooks are re-asserted: the profile settings.json has other
//     writers (Claude Code itself), so a hook set injected at startup can be
//     clobbered mid-session, and the dashboard then stops seeing busy/ready
//     until the next medusa restart.
//   - The status line goes into the worktree's project settings, since Claude
//     ignores statusLine in the CLAUDE_CONFIG_DIR profile.
//   - --mcp-config is passed only when the medusa MCP config exists; it is
//     absent whenever medusa-mcp could not be resolved.
func prepareClaudeProfile(cfg *config.Config, ws *data.Workspace, profileDir string, opts AgentOptions) AgentOptions {
	_ = config.InjectHooks(profileDir, cfg.Paths.HooksDir, config.ResolveHookEmitBinary())
	_ = config.SyncWorkspaceStatusLine(ws.Root(), cfg.Paths.StatusLineScript)
	opts.mcpConfig = existingFile(cfg.Paths.MCPConfigPath)
	return opts
}

// existingFile returns path when it names an existing file, else "".
func existingFile(path string) string {
	if path == "" {
		return ""
	}
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	return path
}
