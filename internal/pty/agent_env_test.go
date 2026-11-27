package pty

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/process"
	"github.com/Skowt/medusa/internal/tmux"
)

func TestEnvAssignments(t *testing.T) {
	tests := []struct {
		name string
		env  []string
		want string
	}{
		{name: "empty", env: nil, want: ""},
		{name: "quotes values", env: []string{"WORKSPACE_PORT=6200", "DSN=a b'c"}, want: `WORKSPACE_PORT='6200' DSN='a b'\''c' `},
		{name: "drops invalid names", env: []string{"1BAD=x", "no-equals", "OK=1"}, want: `OK='1' `},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := envAssignments(tt.env); got != tt.want {
				t.Errorf("envAssignments() = %q, want %q", got, tt.want)
			}
		})
	}
}

// The agent must see the profile env expanded against the same port the
// scripts get, so a DB container started by setup and the agent agree.
func TestAgentSessionEnv_IncludesPortAndExpandedProfileEnv(t *testing.T) {
	profilesRoot := t.TempDir()
	dir := filepath.Join(profilesRoot, "work")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	cfg := `{"env":{"POSTGRES_PORT":"$WORKSPACE_PORT"}}`
	if err := os.WriteFile(filepath.Join(dir, process.ProfileConfigFilename), []byte(cfg), 0644); err != nil {
		t.Fatal(err)
	}
	ports := process.NewPortAllocator(6200, 10)
	ports.AllocatePort("/wt/other")
	ws := data.NewWorkspace("alpha", "alpha", "main", "/repo", "/wt/alpha")
	ws.Profile = "work"

	got := agentSessionEnv(ports, profilesRoot, ws)
	want := []string{"WORKSPACE_PORT=6210", "WORKSPACE_PORT_RANGE=6210-6219", "POSTGRES_PORT=6210"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("agentSessionEnv() = %v, want %v", got, want)
	}
}

// The tmux client that starts the server has its env copied into the server's
// global env, so no workspace var may ride on the client process.
func TestAgentTerminalLaunch_KeepsWorkspaceEnvOffTheClient(t *testing.T) {
	t.Setenv("MEDUSA_TMUX_SERVER", "unit-test-no-server")
	ws := data.NewWorkspace("alpha", "alpha", "main", "/repo", "/wt/alpha")
	sessionEnv := []string{"WORKSPACE_PORT=6210", "WORKSPACE_PORT_RANGE=6210-6219", "POSTGRES_PORT=6210"}

	command, clientEnv := agentTerminalLaunch("sess", ws, "claude", tmux.SessionTags{}, sessionEnv)

	for _, kv := range clientEnv {
		name, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(name, "WORKSPACE_") || name == "POSTGRES_PORT" {
			t.Errorf("client env carries workspace var %q", kv)
		}
	}
	for _, flag := range []string{
		"-e 'WORKSPACE_ROOT=/wt/alpha'",
		"-e 'WORKSPACE_NAME=alpha'",
		"-e 'WORKSPACE_PORT=6210'",
		"-e 'WORKSPACE_PORT_RANGE=6210-6219'",
		"-e 'POSTGRES_PORT=6210'",
	} {
		if !strings.Contains(command, flag) {
			t.Errorf("new-session must carry %s: %s", flag, command)
		}
	}
}
