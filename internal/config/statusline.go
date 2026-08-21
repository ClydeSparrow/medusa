package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// SyncWorkspaceStatusLine copies the user's global status line into the
// workspace's project-scoped settings so it renders in medusa sessions.
//
// Medusa launches Claude with CLAUDE_CONFIG_DIR pointed at the profile, and
// Claude does NOT apply `statusLine` from that relocated user-settings dir —
// only from a project `.claude/settings.json`/`settings.local.json` read from
// the working directory, or the real ~/.claude. So the status line the user
// configured globally (e.g. ccstatusline) never appears unless we write it into
// the worktree the session runs in. settings.local.json is Claude-gitignored,
// so this does not touch the user's tracked files.
//
// It only asserts a line when the user has one globally; it never clears an
// existing project line just because ~/.claude lacks one.
func SyncWorkspaceStatusLine(workspaceRoot string) error {
	statusLine := userStatusLine()
	if statusLine == nil {
		return nil
	}
	return readModifyWriteJSON(filepath.Join(workspaceRoot, ".claude", "settings.local.json"), func(settings map[string]any) {
		settings["statusLine"] = statusLine
	})
}

// userStatusLine returns the statusLine value from the user's global
// ~/.claude/settings.json, or nil when absent or unreadable. It is copied
// verbatim (a command/type object), so a ccstatusline-style pointer keeps
// working inside the workspace.
func userStatusLine() any {
	path := userClaudeSettingsPath()
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var settings map[string]any
	if json.Unmarshal(data, &settings) != nil {
		return nil
	}
	return settings["statusLine"]
}

// userClaudeSettingsPath locates the user's global Claude settings. A variable
// so tests can point it at a temp file instead of the real ~/.claude.
var userClaudeSettingsPath = func() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude", "settings.json")
}
