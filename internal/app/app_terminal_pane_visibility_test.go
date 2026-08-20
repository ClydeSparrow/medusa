package app

import (
	"strings"
	"testing"

	"github.com/Skowt/medusa/internal/config"
	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/messages"
	"github.com/Skowt/medusa/internal/ui/center"
	"github.com/Skowt/medusa/internal/ui/common"
	"github.com/Skowt/medusa/internal/ui/dashboard"
	"github.com/Skowt/medusa/internal/ui/layout"
	"github.com/Skowt/medusa/internal/ui/sidebar"
)

// newActivationTestApp builds an App wired with just the components
// handleWorkspaceActivated touches, with the sidebar hidden and the terminal
// pane visible.
func newActivationTestApp(t *testing.T) (*App, *data.Workspace) {
	t.Helper()
	cfg := &config.Config{Paths: &config.Paths{}}
	ws := data.NewWorkspace("primary", "primary", "main", "/repo/primary", "/repo/primary/ws")

	layoutMgr := layout.NewManager()
	layoutMgr.SetSidebarHidden(true)
	layoutMgr.SetTerminalHidden(false)
	layoutMgr.Resize(200, 50)

	dash := dashboard.New()
	dash.SetWorkspaces([]*data.Workspace{ws})

	app := &App{
		config:          cfg,
		layout:          layoutMgr,
		dashboard:       dash,
		center:          center.New(cfg),
		sidebar:         sidebar.NewTabbedSidebar(),
		sidebarTerminal: sidebar.NewTerminalModel(),
		allWorkspaces:   []*data.Workspace{ws},
		styles:          common.DefaultStyles(),
		toast:           common.NewToastModel(),
	}
	return app, ws
}

// A hidden sidebar must not stop the terminal pane — which hides separately —
// from learning the activated workspace. Without a workspace the tab bar reads
// "No terminal" and focusing the pane cannot create a tab.
func TestWorkspaceActivated_SetsTerminalWorkspaceWhenSidebarHidden(t *testing.T) {
	app, ws := newActivationTestApp(t)

	app.handleWorkspaceActivated(messages.WorkspaceActivated{Workspace: ws})

	if got := app.sidebarTerminal.TabBarView(); strings.Contains(got, "No terminal") {
		t.Errorf("tab bar = %q, want a workspace-bound tab bar", got)
	}
}

func TestWorkspaceActivated_SkipsTerminalWhenTerminalHidden(t *testing.T) {
	app, ws := newActivationTestApp(t)
	app.layout.SetTerminalHidden(true)

	app.handleWorkspaceActivated(messages.WorkspaceActivated{Workspace: ws})

	if got := app.sidebarTerminal.TabBarView(); !strings.Contains(got, "No terminal") {
		t.Errorf("tab bar = %q, want no workspace bound while the pane is hidden", got)
	}
}
