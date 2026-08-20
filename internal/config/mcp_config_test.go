package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestWriteMCPConfigWritesCommandAndArgs verifies the generated file is the
// shape Claude Code's --mcp-config expects, with the bridge binary as the
// command and the hooks socket as its argument.
func TestWriteMCPConfigWritesCommandAndArgs(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "mcp", "medusa.json")
	binary := filepath.Join(dir, "bin", MCPBinaryName)
	socket := filepath.Join(dir, "hooks", "medusa.sock")

	if err := WriteMCPConfig(configPath, binary, socket); err != nil {
		t.Fatalf("WriteMCPConfig: %v", err)
	}

	buf, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	var got mcpConfigFile
	if err := json.Unmarshal(buf, &got); err != nil {
		t.Fatalf("config is not valid JSON: %v (%q)", err, buf)
	}
	entry, ok := got.MCPServers["medusa"]
	if !ok {
		t.Fatalf("no medusa server in %q", buf)
	}
	if entry.Command != binary {
		t.Errorf("command = %q, want %q", entry.Command, binary)
	}
	if len(entry.Args) != 2 || entry.Args[0] != "-socket" || entry.Args[1] != socket {
		t.Errorf("args = %v, want [-socket %s]", entry.Args, socket)
	}
}

// TestWriteMCPConfigRewritesStalePaths verifies a second call replaces the
// file rather than merging into it: the paths it records move between installs
// and a merged config would keep pointing at the old binary.
func TestWriteMCPConfigRewritesStalePaths(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "mcp", "medusa.json")
	if err := WriteMCPConfig(configPath, "/old/medusa-mcp", "/old/medusa.sock"); err != nil {
		t.Fatalf("first write: %v", err)
	}
	if err := WriteMCPConfig(configPath, "/new/medusa-mcp", "/new/medusa.sock"); err != nil {
		t.Fatalf("second write: %v", err)
	}

	buf, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	var got mcpConfigFile
	if err := json.Unmarshal(buf, &got); err != nil {
		t.Fatal(err)
	}
	if entry := got.MCPServers["medusa"]; entry.Command != "/new/medusa-mcp" || entry.Args[1] != "/new/medusa.sock" {
		t.Errorf("stale paths survived the rewrite: %+v", entry)
	}
}

// TestWriteMCPConfigSkippedWithoutBinary verifies an unresolved medusa-mcp
// leaves no file behind: buildAgentCommand gates --mcp-config on the file
// existing, so absence is how "no journal tool" is expressed — and a file a
// previous install left behind must be removed, or every session launches with
// a --mcp-config naming a binary that is gone.
func TestWriteMCPConfigSkippedWithoutBinary(t *testing.T) {
	tests := []struct {
		name     string
		existing bool
	}{
		{name: "never written"},
		{name: "stale file from a previous install", existing: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			configPath := filepath.Join(t.TempDir(), "mcp", "medusa.json")
			if tc.existing {
				if err := WriteMCPConfig(configPath, "/old/medusa-mcp", "/old/medusa.sock"); err != nil {
					t.Fatalf("seed config: %v", err)
				}
			}

			if err := WriteMCPConfig(configPath, "", "/hooks/medusa.sock"); err != nil {
				t.Fatalf("WriteMCPConfig: %v", err)
			}

			if _, err := os.Stat(configPath); !os.IsNotExist(err) {
				t.Errorf("config survived without a binary (stat err = %v)", err)
			}
		})
	}
}
