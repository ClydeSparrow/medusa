package app

import (
	"path/filepath"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Skowt/medusa/internal/config"
	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/journal"
	"github.com/Skowt/medusa/internal/messages"
	"github.com/Skowt/medusa/internal/ui/center"
	"github.com/Skowt/medusa/internal/ui/common"
	"github.com/Skowt/medusa/internal/ui/dashboard"
	"github.com/Skowt/medusa/internal/ui/layout"
	"github.com/Skowt/medusa/internal/ui/sidebar"
)

// The handler-level journal and merge tests call the handlers directly, so they
// cannot tell whether the routing layers actually reach them. These drive
// App.Update instead: a message in the wrong layer is silently shadowed by an
// overlay or never dispatched at all, and only the real update path shows it.

// newRoutingTestApp wires the components App.update touches for a dashboard
// keypress, a group message and a system message.
func newRoutingTestApp(t *testing.T) (*App, []*data.Workspace) {
	t.Helper()
	tmp := t.TempDir()
	cfg := &config.Config{Paths: &config.Paths{
		Home:         tmp,
		MetadataRoot: filepath.Join(tmp, "workspaces-metadata"),
		JournalRoot:  filepath.Join(tmp, "journal"),
		ConfigPath:   filepath.Join(tmp, "config.json"),
	}}
	store := data.NewWorkspaceStore(cfg.Paths.MetadataRoot)
	workspaces := []*data.Workspace{
		mergeTestWS("alpha", "ship", "PE-1234-alpha"),
		mergeTestWS("bravo", "ship", "PE-5678-bravo"),
	}
	workspaces[1].Created = time.Unix(2, 0)
	for _, ws := range workspaces {
		if err := store.Save(ws); err != nil {
			t.Fatalf("Save workspace: %v", err)
		}
	}

	layoutMgr := layout.NewManager()
	layoutMgr.Resize(200, 50)
	dash := dashboard.New()
	dash.SetSize(60, 50)
	dash.SetWorkspaces(workspaces)
	dash.Focus()

	app := &App{
		config:          cfg,
		layout:          layoutMgr,
		workspaces:      store,
		allWorkspaces:   workspaces,
		journal:         journal.NewStore(cfg.Paths.JournalRoot),
		dashboard:       dash,
		center:          center.New(cfg),
		sidebar:         sidebar.NewTabbedSidebar(),
		sidebarTerminal: sidebar.NewTerminalModel(),
		helpOverlay:     common.NewHelpOverlay(),
		toast:           common.NewToastModel(),
		styles:          common.DefaultStyles(),
		width:           200,
		height:          50,
	}
	return app, workspaces
}

func routingKey(r rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: r, Text: string(r)}
}

// ShowGroupJournal has no case in the main switch; it reaches its handler only
// through routeGroupMsg in the default branch.
func TestUpdate_ShowGroupJournalOpensTheOverlay(t *testing.T) {
	app, _ := newRoutingTestApp(t)
	if err := app.journal.Append("ship", journal.Entry{Kind: journal.KindSystem, Text: "workspace alpha created"}); err != nil {
		t.Fatalf("Append: %v", err)
	}

	app.Update(messages.ShowGroupJournal{Label: "ship"})

	if app.journalOverlay == nil || !app.journalOverlay.Visible() {
		t.Fatal("ShowGroupJournal did not open the overlay through App.Update")
	}
	if got := app.journalOverlay.Label(); got != "ship" {
		t.Fatalf("overlay label = %q, want %q", got, "ship")
	}
}

// routeOverlayInput runs before the main switch, so a visible journal overlay
// must swallow keys that would otherwise move the dashboard cursor.
func TestUpdate_VisibleJournalOverlayConsumesKeypresses(t *testing.T) {
	app, _ := newRoutingTestApp(t)

	// Control: with no overlay, "j" moves the cursor and the render changes.
	atRest := app.dashboard.View()
	app.Update(routingKey('j'))
	moved := app.dashboard.View()
	if moved == atRest {
		t.Fatal("control failed: \"j\" did not move the dashboard cursor")
	}

	app.Update(messages.ShowGroupJournal{Label: "ship"})
	app.Update(routingKey('j'))

	if app.dashboard.View() != moved {
		t.Fatal("keypress reached the dashboard through a visible journal overlay")
	}
	if !app.journalOverlay.Visible() {
		t.Fatal("overlay closed on a scroll key")
	}
}

// WorkspaceMergedDetected has no case in the main switch either; routeSystemMsg
// in the default branch is the only thing that dispatches it.
func TestUpdate_WorkspaceMergedDetectedFlipsTheStatus(t *testing.T) {
	app, workspaces := newRoutingTestApp(t)
	ws := workspaces[0]

	app.Update(messages.WorkspaceMergedDetected{
		ID:     ws.ID(),
		Name:   ws.Name,
		Reason: "remote branch deleted (!1638 merged)",
	})

	if ws.Status != data.StatusMerged {
		t.Fatalf("status = %q, want %q", ws.Status, data.StatusMerged)
	}
}

// The overlay hit-tests against the size it was last given, so a resize it
// never sees leaves ContainsClick describing the old geometry.
func TestUpdate_WindowResizeReachesTheJournalOverlay(t *testing.T) {
	app, _ := newRoutingTestApp(t)
	app.Update(messages.ShowGroupJournal{Label: "ship"})
	_ = app.journalOverlay.View() // stamps the box dimensions ContainsClick uses

	app.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	_ = app.journalOverlay.View()

	if !app.journalOverlay.ContainsClick(50, 15) {
		t.Fatal("the centre of the resized screen is outside the overlay box")
	}
	if app.journalOverlay.ContainsClick(199, 49) {
		t.Fatal("the overlay still hit-tests against the pre-resize screen")
	}
}
