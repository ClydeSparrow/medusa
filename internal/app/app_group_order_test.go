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
