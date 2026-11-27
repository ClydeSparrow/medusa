package messages

import (
	"github.com/Skowt/medusa/internal/data"
)

// WorkspaceMergedDetected reports that a workspace's branch was found merged.
//
// It carries an ID rather than a *data.Workspace on purpose: the detection pass
// runs for minutes, and a workspace-list reload in the meantime replaces every
// pointer in App.allWorkspaces. Saving the snapshotted struct would clobber
// whatever was written to the live one since. Name is for logging when the ID
// no longer resolves.
type WorkspaceMergedDetected struct {
	ID     data.WorkspaceID
	Name   string
	Reason string
}

// ToggleMRMonitor opens or closes the full-screen MR & CI monitor.
type ToggleMRMonitor struct{}
