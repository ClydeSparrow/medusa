package messages

import "github.com/Skowt/medusa/internal/data"

// LaunchScript requests running a shell command in a new visible tab
type LaunchScript struct {
	Workspace   *data.Workspace
	Command     string
	DisplayName string
	Env         map[string]string
	UserCommand bool   // from the "commands" config: tab opens focused, survives prefix r
	CloseOnExit bool   // close the tab once the command's tmux session ends
	Dir         string // run in this directory instead of the workspace root
}
