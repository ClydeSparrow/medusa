package pty

import (
	"reflect"
	"testing"

	"github.com/Skowt/medusa/internal/config"
	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/process"
)

func TestWorkspacePortEnv_NilAllocatorYieldsNothing(t *testing.T) {
	if env := workspacePortEnv(nil, "/wt/alpha"); env != nil {
		t.Errorf("nil allocator should yield no env, got %v", env)
	}
}

func TestWorkspacePortEnv_EmptyRootYieldsNothing(t *testing.T) {
	ports := process.NewPortAllocator(6200, 10)
	if env := workspacePortEnv(ports, ""); env != nil {
		t.Errorf("empty root should yield no env, got %v", env)
	}
}

func TestWorkspacePortEnv_AssignsPortAndRange(t *testing.T) {
	ports := process.NewPortAllocator(6200, 10)
	env := workspacePortEnv(ports, "/wt/alpha")
	want := []string{"WORKSPACE_PORT=6200", "WORKSPACE_PORT_RANGE=6200-6209"}
	if len(env) != len(want) {
		t.Fatalf("env = %v, want %v", env, want)
	}
	for i := range want {
		if env[i] != want[i] {
			t.Errorf("env = %v, want %v", env, want)
		}
	}
}

// The agent must see the same port the scripts do: reading through the shared
// allocator returns the value already assigned to that root, not a fresh one.
func TestWorkspacePortEnv_MatchesAllocatorAcrossReaders(t *testing.T) {
	ports := process.NewPortAllocator(6200, 10)
	ports.AllocatePort("/wt/first")              // scripts touch first → 6200
	scriptPort, _ := ports.PortRange("/wt/beta") // beta → 6210
	env := workspacePortEnv(ports, "/wt/beta")
	want := "WORKSPACE_PORT=6210"
	if env[0] != want {
		t.Errorf("agent env = %v, want %s (matching script port %d)", env, want, scriptPort)
	}
}

// Break caught: a headless (CLI or lobby) launch, which has no shared
// allocator, handing the agent a port other than the one persisted on the
// workspace — the one its run scripts were started on.
func TestShouldReusePersistedPortForHeadlessLaunch(t *testing.T) {
	cfg := &config.Config{PortStart: 6200, PortRangeSize: 10}
	cases := []struct {
		name           string
		persisted      int
		expectedOutput []string
	}{
		{"persisted port", 6230, []string{"WORKSPACE_PORT=6230", "WORKSPACE_PORT_RANGE=6230-6239"}},
		{"no persisted port", 0, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ws := data.NewWorkspace("alpha", "alpha", "main", "/repo", "/wt/alpha")
			ws.Port = tc.persisted
			got := workspacePortEnv(launchPorts(cfg, ws, nil), process.PortKey(ws))
			if !reflect.DeepEqual(got, tc.expectedOutput) {
				t.Errorf("port env = %v, want %v", got, tc.expectedOutput)
			}
		})
	}
}
