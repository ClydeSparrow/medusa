package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/Skowt/medusa/internal/config"
	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/journal"
	"github.com/Skowt/medusa/internal/messages"
	"github.com/Skowt/medusa/internal/ui/common"
	"github.com/Skowt/medusa/internal/ui/dashboard"
)

// newMergeTestApp builds an App with a real workspace store and journal, both
// backed by a temp dir.
func newMergeTestApp(t *testing.T, workspaces ...*data.Workspace) *App {
	t.Helper()
	tmp := t.TempDir()
	cfg := &config.Config{Paths: &config.Paths{
		Home:         tmp,
		MetadataRoot: filepath.Join(tmp, "workspaces-metadata"),
		JournalRoot:  filepath.Join(tmp, "journal"),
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
		journal:       journal.NewStore(cfg.Paths.JournalRoot),
		dashboard:     dashboard.New(),
		toast:         common.NewToastModel(),
	}
}

func mergeTestWS(name, group, branch string) *data.Workspace {
	return &data.Workspace{
		Name:      name,
		Group:     group,
		Created:   time.Unix(1, 0),
		Repos:     []data.RepoRef{{Name: "medusa", Path: "/src/medusa"}},
		Worktrees: []data.WorktreeRef{{Root: "/wt/" + name, Branch: branch, Base: "main"}},
	}
}

func TestWorkspaceMergedDetected_MarksAndPersistsTheStatus(t *testing.T) {
	ws := mergeTestWS("alpha", "", "PE-1234-alpha")
	app := newMergeTestApp(t, ws)

	app.handleWorkspaceMergedDetected(messages.WorkspaceMergedDetected{
		ID:     ws.ID(),
		Name:   ws.Name,
		Reason: "merged into origin/main by 1a2b3c4d",
	})

	if ws.Status != data.StatusMerged {
		t.Fatalf("status = %q, want %q", ws.Status, data.StatusMerged)
	}
	if ws.StatusChanged.IsZero() {
		t.Fatal("StatusChanged was not stamped")
	}
	reloaded, err := app.workspaces.Load(ws.ID())
	if err != nil {
		t.Fatalf("Load workspace: %v", err)
	}
	if reloaded.Status != data.StatusMerged {
		t.Fatalf("persisted status = %q, want %q", reloaded.Status, data.StatusMerged)
	}
}

func TestWorkspaceMergedDetected_JournalsTheMergeForAGroup(t *testing.T) {
	ws := mergeTestWS("alpha", "ship", "PE-1234-alpha")
	app := newMergeTestApp(t, ws)

	app.handleWorkspaceMergedDetected(messages.WorkspaceMergedDetected{
		ID:     ws.ID(),
		Name:   ws.Name,
		Reason: "remote branch deleted (!1638 merged)",
	})

	entries, err := app.journal.Read("ship")
	if err != nil {
		t.Fatalf("Read journal: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("journal has %d entries, want 1", len(entries))
	}
	entry := entries[0]
	if entry.Kind != journal.KindSystem {
		t.Fatalf("kind = %q, want %q", entry.Kind, journal.KindSystem)
	}
	if entry.Workspace != "alpha" || entry.Ticket != "PE-1234" {
		t.Fatalf("entry workspace=%q ticket=%q, want alpha/PE-1234", entry.Workspace, entry.Ticket)
	}
	if entry.Text == "" {
		t.Fatal("entry text is empty")
	}
}

// An ungrouped workspace has no journal to write to.
func TestWorkspaceMergedDetected_SkipsTheJournalWhenUngrouped(t *testing.T) {
	ws := mergeTestWS("alpha", "", "PE-1234-alpha")
	app := newMergeTestApp(t, ws)

	app.handleWorkspaceMergedDetected(messages.WorkspaceMergedDetected{ID: ws.ID(), Name: ws.Name, Reason: "merged"})

	if entries, err := app.journal.Read(""); err != nil || len(entries) != 0 {
		t.Fatalf("ungrouped merge wrote %d journal entries (err %v)", len(entries), err)
	}
}

// The detection pass started minutes earlier; a workspace archived since then
// must be left alone.
func TestWorkspaceMergedDetected_IgnoresAnArchivedWorkspace(t *testing.T) {
	ws := mergeTestWS("alpha", "ship", "PE-1234-alpha")
	ws.Status = data.StatusArchived
	app := newMergeTestApp(t, ws)

	app.handleWorkspaceMergedDetected(messages.WorkspaceMergedDetected{ID: ws.ID(), Name: ws.Name, Reason: "merged"})

	if ws.Status != data.StatusArchived {
		t.Fatalf("status = %q, want %q", ws.Status, data.StatusArchived)
	}
	if entries, _ := app.journal.Read("ship"); len(entries) != 0 {
		t.Fatalf("archived workspace produced %d journal entries", len(entries))
	}
}

func TestMergeCandidates_SkipsWorkspacesWithNothingToCheck(t *testing.T) {
	live := mergeTestWS("live", "", "feature")
	merged := mergeTestWS("merged", "", "feature")
	merged.Status = data.StatusMerged
	archived := mergeTestWS("archived", "", "feature")
	archived.Status = data.StatusArchived
	orphan := mergeTestWS("orphan", "", "feature")
	orphan.Orphan = data.OrphanMetadata
	bare := &data.Workspace{Name: "bare"}
	app := newMergeTestApp(t, live, merged, archived, orphan, bare)

	candidates := app.mergeCandidates()

	if len(candidates) != 1 || candidates[0].id != live.ID() {
		t.Fatalf("candidates = %d, want only the live workspace", len(candidates))
	}
	if candidates[0].repo != "/src/medusa" || candidates[0].branch != "feature" || candidates[0].base != "main" {
		t.Fatalf("candidate snapshot = %+v", candidates[0])
	}
}

// "Has main been merged into main" has no meaningful answer, so a workspace on
// the base branch or on the repo's own checkout must never be polled.
func TestMergeCandidates_SkipsMainAndPrimaryCheckouts(t *testing.T) {
	onMain := mergeTestWS("on-main", "", "main")
	onBase := mergeTestWS("on-base", "", "release")
	onBase.Worktrees[0].Base = "release"
	primary := mergeTestWS("primary", "", "feature")
	primary.Worktrees[0].Root = primary.Repos[0].Path
	app := newMergeTestApp(t, onMain, onBase, primary)

	if candidates := app.mergeCandidates(); len(candidates) != 0 {
		t.Fatalf("candidates = %+v, want none", candidates)
	}
}

// A workspace-list reload during the detection pass replaces every pointer.
// The handler must find the live struct by ID and leave the stale one alone.
func TestWorkspaceMergedDetected_UsesTheLiveWorkspaceAfterAReload(t *testing.T) {
	stale := mergeTestWS("alpha", "ship", "PE-1234-alpha")
	app := newMergeTestApp(t, stale)

	// The reload: same identity, fresh struct, carrying a note the stale copy
	// never saw.
	live := mergeTestWS("alpha", "ship", "PE-1234-alpha")
	live.Note = "waiting on the proto MR"
	app.allWorkspaces = []*data.Workspace{live}

	app.handleWorkspaceMergedDetected(messages.WorkspaceMergedDetected{
		ID:     stale.ID(),
		Name:   stale.Name,
		Reason: "remote branch deleted (!1638 merged)",
	})

	if live.Status != data.StatusMerged {
		t.Fatalf("live workspace status = %q, want %q", live.Status, data.StatusMerged)
	}
	if stale.Status == data.StatusMerged {
		t.Fatal("the stale snapshot was mutated")
	}
	reloaded, err := app.workspaces.Load(live.ID())
	if err != nil {
		t.Fatalf("Load workspace: %v", err)
	}
	if reloaded.Note != "waiting on the proto MR" {
		t.Fatalf("persisted note = %q; the stale record overwrote the live one", reloaded.Note)
	}
	if reloaded.Status != data.StatusMerged {
		t.Fatalf("persisted status = %q, want %q", reloaded.Status, data.StatusMerged)
	}
}

// A workspace deleted while the pass ran leaves nothing to flag.
func TestWorkspaceMergedDetected_DropsAnUnknownWorkspace(t *testing.T) {
	gone := mergeTestWS("alpha", "ship", "PE-1234-alpha")
	app := newMergeTestApp(t)

	app.handleWorkspaceMergedDetected(messages.WorkspaceMergedDetected{
		ID:     gone.ID(),
		Name:   gone.Name,
		Reason: "merged",
	})

	if entries, _ := app.journal.Read("ship"); len(entries) != 0 {
		t.Fatalf("a vanished workspace produced %d journal entries", len(entries))
	}
}
