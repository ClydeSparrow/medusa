package config

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
)

// MCPBinaryName is the stdio MCP bridge Claude Code launches once per session
// to give the agent the journal `post` tool. It is installed alongside the
// medusa binary.
const MCPBinaryName = "medusa-mcp"

// ResolveMCPBinary locates the medusa-mcp helper: next to the running medusa
// binary first, then on PATH. Empty means unavailable, in which case no config
// file is written and agents simply launch without the tool — the same silent
// degradation ResolveHookEmitBinary allows for `go run` dev builds.
func ResolveMCPBinary() string {
	if exe, err := os.Executable(); err == nil {
		candidate := filepath.Join(filepath.Dir(exe), MCPBinaryName)
		if info, err := os.Stat(candidate); err == nil && info.Mode()&0111 != 0 {
			return candidate
		}
	}
	if path, err := exec.LookPath(MCPBinaryName); err == nil {
		return path
	}
	return ""
}

// mcpServerEntry and mcpConfigFile mirror the shape Claude Code reads from a
// --mcp-config file. Only the stdio fields are written: the bridge takes no
// environment beyond its socket argument.
type mcpServerEntry struct {
	Command string   `json:"command"`
	Args    []string `json:"args"`
}

type mcpConfigFile struct {
	MCPServers map[string]mcpServerEntry `json:"mcpServers"`
}

// WriteMCPConfig regenerates the --mcp-config file Claude agents are launched
// with. It rewrites rather than merges: both paths it records — the bridge
// binary and the hooks socket — move between installs and between MEDUSA_HOME
// settings, and a stale file launches a bridge that talks to nothing while
// looking healthy. An unresolved binary writes nothing at all rather than a
// config naming a command that does not exist, which Claude Code would surface
// as a failed MCP server on every session start.
//
// An unresolved binary also removes any file a previous install left behind:
// buildAgentCommand gates --mcp-config on the file existing, so a stale one
// launches every session with a --mcp-config naming a binary that is gone.
func WriteMCPConfig(configPath, binary, socket string) error {
	if configPath == "" {
		return nil
	}
	if binary == "" {
		if err := os.Remove(configPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	// Claude Code resolves the command relative to the session's cwd, which is
	// the workspace, not wherever medusa was launched from.
	binary = absOrSelf(binary)
	socket = absOrSelf(socket)
	if err := os.MkdirAll(filepath.Dir(configPath), 0755); err != nil {
		return err
	}
	buf, err := json.Marshal(mcpConfigFile{MCPServers: map[string]mcpServerEntry{
		"medusa": {Command: binary, Args: []string{"-socket", socket}},
	}})
	if err != nil {
		return err
	}
	return os.WriteFile(configPath, buf, 0644)
}

func absOrSelf(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return path
}
