package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteStatusLineScript(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "statusline.sh")
	if err := WriteStatusLineScript(path); err != nil {
		t.Fatalf("WriteStatusLineScript: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if info.Mode()&0o111 == 0 {
		t.Errorf("script is not executable: %v", info.Mode())
	}
	body := string(mustReadFile(t, path))
	if !strings.Contains(body, "python3") || !strings.Contains(body, "context_window") {
		t.Errorf("script body missing expected content")
	}
}

// The status line lands in the workspace's project-scoped settings.local.json
// (Claude ignores statusLine from the CLAUDE_CONFIG_DIR profile), pointing at
// the managed script, and preserves other local keys.
func TestSyncWorkspaceStatusLineWritesProjectLocal(t *testing.T) {
	wsRoot := t.TempDir()
	localPath := filepath.Join(wsRoot, ".claude", "settings.local.json")
	mustMkdirAll(t, filepath.Join(wsRoot, ".claude"))
	mustWriteFile(t, localPath, []byte(`{"permissions": {"allow": ["Bash"]}}`))

	if err := SyncWorkspaceStatusLine(wsRoot, "/home/me/.medusa/statusline.sh"); err != nil {
		t.Fatalf("SyncWorkspaceStatusLine: %v", err)
	}

	settings := mustUnmarshalSettings(t, mustReadFile(t, localPath))
	sl, ok := settings["statusLine"].(map[string]any)
	if !ok {
		t.Fatalf("statusLine not written: %v", settings["statusLine"])
	}
	if sl["command"] != "sh /home/me/.medusa/statusline.sh" {
		t.Errorf("statusLine command = %v, want the managed script", sl["command"])
	}
	if _, has := settings["permissions"]; !has {
		t.Errorf("existing permissions key was dropped")
	}
}

// An empty script path (medusa home not resolved) is a no-op, never creating an
// empty or broken statusLine.
func TestSyncWorkspaceStatusLineSkipsWithoutScript(t *testing.T) {
	wsRoot := t.TempDir()
	if err := SyncWorkspaceStatusLine(wsRoot, ""); err != nil {
		t.Fatalf("SyncWorkspaceStatusLine: %v", err)
	}
	if _, err := os.Stat(filepath.Join(wsRoot, ".claude", "settings.local.json")); !os.IsNotExist(err) {
		t.Errorf("settings.local.json created despite empty script path")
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

func mustUnmarshalSettings(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var settings map[string]any
	if err := json.Unmarshal(data, &settings); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	return settings
}
