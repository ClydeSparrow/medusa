package pty

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/Skowt/medusa/internal/config"
	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/logging"
	"github.com/Skowt/medusa/internal/process"
	"github.com/Skowt/medusa/internal/shellutil"
	"github.com/Skowt/medusa/internal/tmux"
)

// agentClientEnv is what the agent's tmux client process gets on top of
// medusa's own env: terminal settings only, never anything per workspace. The
// client that starts the tmux server has its env copied into the server's
// global env, so a workspace var here would leak into every later session.
var agentClientEnv = []string{
	"LINES=",   // Unset to force ioctl usage
	"COLUMNS=", // Unset to force ioctl usage
	"COLORTERM=truecolor",
}

// agentTerminalLaunch returns the tmux client command for an agent tab and
// the env for the client process. Workspace vars ride on the session
// (new-session -e) so the shell the pane drops to after the agent exits keeps
// them, and the client env stays workspace-free.
func agentTerminalLaunch(sessionName string, ws *data.Workspace, fullCommand string, tags tmux.SessionTags, sessionEnv []string) (string, []string) {
	command := tmux.ClientCommandWithEnv(sessionName, ws.Root(), fullCommand, tmux.DefaultOptions(), tags, agentPaneEnv(ws, sessionEnv))
	return command, append([]string(nil), agentClientEnv...)
}

// agentPaneEnv is everything an agent's tmux session carries: the workspace
// identity, then the port and profile env.
func agentPaneEnv(ws *data.Workspace, sessionEnv []string) []string {
	return append(workspaceIdentityEnv(ws), sessionEnv...)
}

// workspaceIdentityEnv names the workspace a session belongs to.
func workspaceIdentityEnv(ws *data.Workspace) []string {
	return []string{
		"WORKSPACE_ROOT=" + ws.Root(),
		"WORKSPACE_NAME=" + ws.Name,
	}
}

var envNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// agentSessionEnv returns the vars the agent itself must see: the workspace
// port and the workspace profile's medusa-profile.json env, expanded against
// the same workspace env the setup scripts get.
func agentSessionEnv(ports *process.PortAllocator, profilesRoot string, ws *data.Workspace) []string {
	env := workspacePortEnv(ports, process.PortKey(ws))
	builder := process.NewEnvBuilder(ports)
	builder.SetProfilesRoot(profilesRoot)
	return append(env, builder.ProfileEnv(ws)...)
}

// envAssignments renders env as a `K='v' ` prefix for the agent command.
//
// The same vars also reach the pane via new-session -e; the prefix is kept so
// the agent wins over a login-shell rc (`sh -lc`) that reassigns them, and so
// the agent command string alone shows what it runs with. Names that are not
// valid shell identifiers are dropped, since the shell would run them as the
// command.
func envAssignments(env []string) string {
	var b strings.Builder
	for _, kv := range env {
		name, value, ok := strings.Cut(kv, "=")
		if !ok || !envNamePattern.MatchString(name) {
			logging.Warn("Skipping invalid agent env entry %q", kv)
			continue
		}
		b.WriteString(name + "=" + shellutil.Quote(value) + " ")
	}
	return b.String()
}

// SetPortAllocator wires the shared port allocator so launched agents receive
// WORKSPACE_PORT. Pass the ScriptRunner's own allocator (Ports()); a separate
// one would hand out ports that don't match the scripts'.
func (m *AgentManager) SetPortAllocator(p *process.PortAllocator) {
	m.ports = p
}

// workspacePortEnv returns the WORKSPACE_PORT / WORKSPACE_PORT_RANGE assignments
// for ws, or nil when no allocator is wired. Kept separate so the launch env is
// unit-testable without a tmux session.
func workspacePortEnv(ports *process.PortAllocator, key string) []string {
	if ports == nil || key == "" {
		return nil
	}
	port, rangeEnd := ports.PortRange(key)
	return []string{
		fmt.Sprintf("WORKSPACE_PORT=%d", port),
		fmt.Sprintf("WORKSPACE_PORT_RANGE=%d-%d", port, rangeEnd),
	}
}

// launchPorts is the allocator an agent's WORKSPACE_PORT comes from. The TUI
// passes the ScriptRunner's shared one. A headless launch has none, so it
// reuses the port persisted on the workspace record, which is the one the
// TUI's scripts were started on; a workspace with no persisted port gets no
// port env rather than a guessed one that could collide.
func launchPorts(cfg *config.Config, ws *data.Workspace, shared *process.PortAllocator) *process.PortAllocator {
	if shared != nil || ws.Port <= 0 {
		return shared
	}
	ports := process.NewPortAllocator(cfg.PortStart, cfg.PortRangeSize)
	ports.Seed([]process.PortSeed{{Key: process.PortKey(ws), Port: ws.Port}})
	return ports
}
