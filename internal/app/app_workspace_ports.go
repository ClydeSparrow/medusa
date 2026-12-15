package app

import (
	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/logging"
	"github.com/Skowt/medusa/internal/process"
)

// syncWorkspacePorts seeds the shared port allocator with every loaded
// workspace's persisted port, then allocates and persists a port for each
// workspace that has none (records from before ports were persisted, or a
// persisted port that collided with an earlier one). It runs inside
// loadWorkspaces on structs freshly read from disk that no other goroutine
// holds yet, so saving them cannot clobber newer state.
func (a *App) syncWorkspacePorts(workspaces []*data.Workspace) {
	if a.scripts == nil {
		return
	}
	ports := a.scripts.Ports()
	var seeds []process.PortSeed
	for _, ws := range workspaces {
		if ws.Orphan != data.OrphanDirectory && ws.Port > 0 {
			seeds = append(seeds, process.PortSeed{Key: process.PortKey(ws), Port: ws.Port})
		}
	}
	rejected := make(map[string]bool)
	for _, key := range ports.Seed(seeds) {
		rejected[key] = true
	}
	for _, ws := range workspaces {
		if ws.IsOrphaned() || (ws.Port > 0 && !rejected[process.PortKey(ws)]) {
			continue
		}
		a.persistWorkspacePort(ws, ports.AllocatePort(process.PortKey(ws)))
	}
}

func (a *App) persistWorkspacePort(ws *data.Workspace, port int) {
	previous := ws.Port
	ws.Port = port
	if err := a.workspaces.Save(ws); err != nil {
		logging.Warn("Failed to persist port %d for workspace %s (was %d): %v", port, ws.Name, previous, err)
		return
	}
	logging.Info("Assigned port %d to workspace %s (was %d)", port, ws.Name, previous)
}

// assignNewWorkspacePort gives a freshly created workspace its port and saves
// it, so the record carries the port before any script or agent reads it.
func (a *App) assignNewWorkspacePort(ws *data.Workspace) {
	if a.scripts == nil {
		return
	}
	a.persistWorkspacePort(ws, a.scripts.Ports().AllocatePort(process.PortKey(ws)))
}

// releaseWorkspacePort frees the workspace's port range once it is gone.
func (a *App) releaseWorkspacePort(ws *data.Workspace) {
	if a.scripts == nil || ws == nil {
		return
	}
	a.scripts.Ports().ReleasePort(process.PortKey(ws))
}

// runWorkspaceTeardown runs the repos' archive scripts and the profile's
// teardown commands for a workspace about to be deleted. Failures are logged
// and never block the delete: a container that outlives its workspace is a
// leak, but a workspace that cannot be deleted is worse. ws must be a snapshot
// the UI thread no longer writes to.
func (a *App) runWorkspaceTeardown(ws *data.Workspace) {
	if a.scripts == nil {
		return
	}
	for _, err := range a.scripts.RunTeardown(ws) {
		logging.Error("Teardown failed for workspace %s (profile %q): %v", ws.Name, ws.Profile, err)
	}
}
