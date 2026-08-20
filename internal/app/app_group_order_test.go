package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/Skowt/medusa/internal/config"
	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/messages"
	"github.com/Skowt/medusa/internal/ui/common"
	"github.com/Skowt/medusa/internal/ui/dashboard"
)

// newOrderTestApp builds an App with a real workspace store backed by a temp
// dir, holding the given workspaces.
func newOrderTestApp(t *testing.T, workspaces ...*data.Workspace) *App {
	t.Helper()
	tmp := t.TempDir()
	cfg := &config.Config{Paths: &config.Paths{
		Home:         tmp,
		MetadataRoot: filepath.Join(tmp, "workspaces-metadata"),
		ConfigPath:   filepath.Join(tmp, "config.json"),
	}}
	store := data.NewWorkspaceStore(cfg.Paths.MetadataRoot)
	for _, ws := range workspaces {
		if err := store.Save(ws); err != nil {
			t.Fatalf("Save workspace: %v", err)
		}
	}
	return &App{
		config:        cfg,
		workspaces:    store,
		allWorkspaces: workspaces,
		dashboard:     dashboard.New(),
		toast:         common.NewToastModel(),
	}
}

func orderTestWS(name, group string, created time.Time) *data.Workspace {
	return &data.Workspace{
		Name:      name,
		Group:     group,
		Created:   created,
		Repos:     []data.RepoRef{{Name: "medusa", Path: "/src/medusa"}},
		Worktrees: []data.WorktreeRef{{Root: "/wt/" + name, Branch: name, Base: "main"}},
	}
}

func TestMoveWorkspace_ReindexesSectionOnFirstMove(t *testing.T) {
	a := orderTestWS("a", "ship", time.Unix(1, 0))
	b := orderTestWS("b", "ship", time.Unix(2, 0))
	c := orderTestWS("c", "ship", time.Unix(3, 0))
	app := newOrderTestApp(t, a, b, c)

	app.handleMoveWorkspace(messages.MoveWorkspace{Workspace: c, Delta: -1})

	if a.Order != 1 || c.Order != 2 || b.Order != 3 {
		t.Fatalf("orders a=%d b=%d c=%d, want a=1 c=2 b=3", a.Order, b.Order, c.Order)
	}
}

func TestMoveWorkspace_ClampsAtSectionEdge(t *testing.T) {
	a := orderTestWS("a", "ship", time.Unix(1, 0))
	b := orderTestWS("b", "ship", time.Unix(2, 0))
	app := newOrderTestApp(t, a, b)

	app.handleMoveWorkspace(messages.MoveWorkspace{Workspace: a, Delta: -1})

	if a.Order != 0 || b.Order != 0 {
		t.Fatalf("a move past the top edge reindexed the section: a=%d b=%d", a.Order, b.Order)
	}
	if a.Group != "ship" {
		t.Fatalf("group changed to %q; moves must clamp, never regroup", a.Group)
	}
}

// Only the section the workspace belongs to is touched.
func TestMoveWorkspace_LeavesOtherSectionsAlone(t *testing.T) {
	a := orderTestWS("a", "ship", time.Unix(1, 0))
	b := orderTestWS("b", "ship", time.Unix(2, 0))
	loose := orderTestWS("loose", "", time.Unix(3, 0))
	app := newOrderTestApp(t, a, b, loose)

	app.handleMoveWorkspace(messages.MoveWorkspace{Workspace: a, Delta: 1})

	if loose.Order != 0 {
		t.Fatalf("ungrouped workspace got Order %d", loose.Order)
	}
	if b.Order != 1 || a.Order != 2 {
		t.Fatalf("orders a=%d b=%d, want b=1 a=2", a.Order, b.Order)
	}
}

// Archived workspaces order themselves by ArchivedAt, so they must not be
// pulled into a section's manual numbering.
func TestMoveWorkspace_SkipsArchivedMembers(t *testing.T) {
	a := orderTestWS("a", "ship", time.Unix(1, 0))
	gone := orderTestWS("gone", "ship", time.Unix(2, 0))
	gone.Status = data.StatusArchived
	gone.ArchivedAt = time.Unix(5, 0)
	b := orderTestWS("b", "ship", time.Unix(3, 0))
	app := newOrderTestApp(t, a, gone, b)

	app.handleMoveWorkspace(messages.MoveWorkspace{Workspace: b, Delta: -1})

	if gone.Order != 0 {
		t.Fatalf("archived workspace got Order %d", gone.Order)
	}
	if b.Order != 1 || a.Order != 2 {
		t.Fatalf("orders a=%d b=%d, want b=1 a=2", a.Order, b.Order)
	}
}

func TestMoveGroup_SwapsAndPersists(t *testing.T) {
	app := newOrderTestApp(t)

	app.handleMoveGroup(messages.MoveGroup{
		Label: "",
		Order: []string{"alpha", "bravo", ""},
		Delta: -1,
	})

	got := app.config.UI.GroupOrder
	want := []string{"alpha", "", "bravo"}
	if len(got) != len(want) {
		t.Fatalf("group order = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("group order = %v, want %v", got, want)
		}
	}
}

func TestMoveGroup_ClampsAtEnds(t *testing.T) {
	app := newOrderTestApp(t)

	app.handleMoveGroup(messages.MoveGroup{
		Label: "alpha",
		Order: []string{"alpha", "bravo"},
		Delta: -1,
	})

	if app.config.UI.GroupOrder != nil {
		t.Fatalf("clamped move still persisted %v", app.config.UI.GroupOrder)
	}
}

func TestRenameGroup_KeepsManualPosition(t *testing.T) {
	ws := orderTestWS("a", "ship", time.Unix(1, 0))
	app := newOrderTestApp(t, ws)
	app.config.UI.GroupOrder = []string{"", "ship", "other"}

	app.handleRenameGroup(messages.RenameGroup{OldLabel: "ship", NewLabel: "freight"})

	got := app.config.UI.GroupOrder
	want := []string{"", "freight", "other"}
	for i := range want {
		if i >= len(got) || got[i] != want[i] {
			t.Fatalf("group order = %v, want %v", got, want)
		}
	}
}

func TestDeleteGroup_DropsManualPosition(t *testing.T) {
	ws := orderTestWS("a", "ship", time.Unix(1, 0))
	app := newOrderTestApp(t, ws)
	app.config.UI.GroupOrder = []string{"", "ship", "other"}

	app.handleDeleteGroup(messages.DeleteGroup{Label: "ship"})

	got := app.config.UI.GroupOrder
	want := []string{"", "other"}
	if len(got) != len(want) {
		t.Fatalf("group order = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("group order = %v, want %v", got, want)
		}
	}
}
