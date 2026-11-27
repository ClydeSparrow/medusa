package tmux

import (
	"strings"
	"testing"
)

func TestClientCommandWithEnv_SetsSessionEnvOnCreate(t *testing.T) {
	tests := []struct {
		name            string
		env             []string
		expectedFlags   string
		unexpectedFlags []string
	}{
		{name: "no env", env: nil, expectedFlags: "-c '/tmp/work' sh -lc"},
		{
			name:          "quotes each pair",
			env:           []string{"WORKSPACE_PORT=6200", "DSN=a b'c"},
			expectedFlags: `-c '/tmp/work' -e 'WORKSPACE_PORT=6200' -e 'DSN=a b'\''c' sh -lc`,
		},
		{
			name:            "drops unnamed entries",
			env:             []string{"=x", "no-equals", "OK=1"},
			expectedFlags:   `-c '/tmp/work' -e 'OK=1' sh -lc`,
			unexpectedFlags: []string{"'=x'", "no-equals"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := ClientCommandWithEnv("s", "/tmp/work", "echo hi", DefaultOptions(), SessionTags{}, tt.env)
			create, _, _ := strings.Cut(cmd, " && ")
			if !strings.Contains(create, tt.expectedFlags) {
				t.Errorf("new-session = %q, want it to contain %q", create, tt.expectedFlags)
			}
			for _, bad := range tt.unexpectedFlags {
				if strings.Contains(cmd, bad) {
					t.Errorf("command must not carry %q: %s", bad, cmd)
				}
			}
		})
	}
}

// Session env must never be written to the server's global env, which every
// other session on the server inherits.
func TestClientCommandWithEnv_NeverTouchesGlobalEnv(t *testing.T) {
	cmd := ClientCommandWithEnv("s", "/tmp/work", "echo hi", DefaultOptions(), SessionTags{}, []string{"WORKSPACE_PORT=6200"})
	if strings.Contains(cmd, "set-environment") {
		t.Errorf("client command must not set-environment: %s", cmd)
	}
}
