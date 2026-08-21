package config

import (
	"os"
	"path/filepath"
	"testing"
)

// The user's global status line lands in the workspace's project-scoped
// settings.local.json (Claude ignores statusLine from the CLAUDE_CONFIG_DIR
// profile), copied verbatim and without dragging other global keys along.
func TestSyncWorkspaceStatusLineWritesProjectLocal(t *testing.T) {
	globalPath := filepath.Join(t.TempDir(), "settings.json")
	mustWriteFile(t, globalPath, []byte(`{
	  "statusLine": {"type": "command", "command": "npx -y ccstatusline@latest", "padding": 0},
	  "model": "opus"
	}`))
	stubUserStatusLine(t, globalPath)

	wsRoot := t.TempDir()
	if err := SyncWorkspaceStatusLine(wsRoot); err != nil {
		t.Fatalf("SyncWorkspaceStatusLine: %v", err)
	}

	settings := mustUnmarshalSettings(t, mustReadFile(t, filepath.Join(wsRoot, ".claude", "settings.local.json")))
	sl, ok := settings["statusLine"].(map[string]any)
	if !ok {
		t.Fatalf("statusLine not written into workspace: %v", settings["statusLine"])
	}
	if sl["command"] != "npx -y ccstatusline@latest" {
		t.Errorf("statusLine command = %v, want the ccstatusline pointer", sl["command"])
	}
	if _, leaked := settings["model"]; leaked {
		t.Errorf("only statusLine should be copied, not other global keys (model leaked)")
	}
}

// It preserves other project-local keys and no-ops when the user has no global
// status line (never clearing an existing one).
func TestSyncWorkspaceStatusLinePreservesAndSkips(t *testing.T) {
	wsRoot := t.TempDir()
	localPath := filepath.Join(wsRoot, ".claude", "settings.local.json")
	mustMkdirAll(t, filepath.Join(wsRoot, ".claude"))
	mustWriteFile(t, localPath, []byte(`{"permissions": {"allow": ["Bash"]}}`))

	stubUserStatusLine(t, "") // no global status line
	if err := SyncWorkspaceStatusLine(wsRoot); err != nil {
		t.Fatalf("SyncWorkspaceStatusLine: %v", err)
	}
	settings := mustUnmarshalSettings(t, mustReadFile(t, localPath))
	if _, has := settings["statusLine"]; has {
		t.Errorf("statusLine written despite no global source")
	}
	if _, has := settings["permissions"]; !has {
		t.Errorf("existing permissions key was dropped")
	}
}

func mustReadFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile %s: %v", path, err)
	}
	return data
}
