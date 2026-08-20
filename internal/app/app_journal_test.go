package app

import (
	"encoding/hex"
	"path/filepath"
	"testing"
	"time"

	"github.com/Skowt/medusa/internal/config"
	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/journal"
	"github.com/Skowt/medusa/internal/messages"
	"github.com/Skowt/medusa/internal/ui/center"
	"github.com/Skowt/medusa/internal/ui/common"
	"github.com/Skowt/medusa/internal/ui/dashboard"
)

// newJournalTestApp builds an App with a real workspace store and a real
// journal store, both backed by temp dirs.
func newJournalTestApp(t *testing.T, workspaces ...*data.Workspace) *App {
	t.Helper()
	tmp := t.TempDir()
	cfg := &config.Config{Paths: &config.Paths{
		Home:         tmp,
		MetadataRoot: filepath.Join(tmp, "workspaces-metadata"),
		ConfigPath:   filepath.Join(tmp, "config.json"),
		JournalRoot:  filepath.Join(tmp, "journal"),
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
		center:        center.New(cfg),
		toast:         common.NewToastModel(),
		width:         100,
		height:        30,
	}
}

func journalTestWS(name, group string) *data.Workspace {
	return &data.Workspace{
		Name:      name,
		Group:     group,
		Created:   time.Unix(1, 0),
		Repos:     []data.RepoRef{{Name: "medusa", Path: "/src/medusa"}},
		Worktrees: []data.WorktreeRef{{Root: "/wt/" + name, Branch: "PE-1234-" + name, Base: "main"}},
	}
}

// readJournal returns the texts of a group's entries, oldest first.
func readJournal(t *testing.T, app *App, group string) []string {
	t.Helper()
	entries, err := app.journal.Read(group)
	if err != nil {
		t.Fatalf("Read journal for %q: %v", group, err)
	}
	texts := make([]string, len(entries))
	for i, e := range entries {
		texts[i] = e.Text
	}
	return texts
}

func TestShowGroupJournal_OpensOverlayWithEntries(t *testing.T) {
	app := newJournalTestApp(t)
	if err := app.journal.Append("ship", journal.Entry{Kind: journal.KindSystem, Text: "workspace a created"}); err != nil {
		t.Fatalf("Append: %v", err)
	}

	app.handleShowGroupJournal(messages.ShowGroupJournal{Label: "ship"})

	if app.journalOverlay == nil || !app.journalOverlay.Visible() {
		t.Fatal("journal overlay is not visible")
	}
	if got := app.journalOverlay.Label(); got != "ship" {
		t.Fatalf("overlay label = %q, want %q", got, "ship")
	}
	if view := app.journalOverlay.View(); view == "" {
		t.Fatal("overlay rendered nothing")
	}
}

// Ungrouped is a display bucket, not a label, so it has no journal to open.
func TestShowGroupJournal_IgnoresUngrouped(t *testing.T) {
	app := newJournalTestApp(t)

	app.handleShowGroupJournal(messages.ShowGroupJournal{Label: ""})

	if app.journalOverlay != nil {
		t.Fatal("Ungrouped opened a journal overlay")
	}
}

func TestJournalPostResult_AppendsUserEntryAndReopens(t *testing.T) {
	app := newJournalTestApp(t)
	app.handleShowJournalPostDialog(messages.ShowJournalPostDialog{Label: "ship"})

	app.handleJournalPostResult(common.DialogResult{
		ID:        DialogJournalPost,
		Confirmed: true,
		Value:     "hold PE-1234 until proto MR merges",
	})

	entries, err := app.journal.Read("ship")
	if err != nil {
		t.Fatalf("Read journal: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("journal has %d entries, want 1", len(entries))
	}
	if entries[0].Kind != journal.KindUser {
		t.Errorf("entry kind = %q, want %q", entries[0].Kind, journal.KindUser)
	}
	if entries[0].Text != "hold PE-1234 until proto MR merges" {
		t.Errorf("entry text = %q", entries[0].Text)
	}
	if app.journalOverlay == nil || !app.journalOverlay.Visible() {
		t.Fatal("overlay did not reopen after the note was posted")
	}
}

func TestJournalPostResult_CancelReopensWithoutAppending(t *testing.T) {
	app := newJournalTestApp(t)
	app.handleShowJournalPostDialog(messages.ShowJournalPostDialog{Label: "ship"})

	app.handleJournalPostResult(common.DialogResult{ID: DialogJournalPost, Value: "ignored"})

	if texts := readJournal(t, app, "ship"); len(texts) != 0 {
		t.Fatalf("cancelled dialog wrote %v", texts)
	}
	if app.journalOverlay == nil || !app.journalOverlay.Visible() {
		t.Fatal("overlay did not reopen after cancel")
	}
}

func TestRenameGroup_MigratesJournal(t *testing.T) {
	ws := journalTestWS("a", "ship")
	app := newJournalTestApp(t, ws)
	if err := app.journal.Append("ship", journal.Entry{Kind: journal.KindSystem, Text: "workspace a created"}); err != nil {
		t.Fatalf("Append: %v", err)
	}

	app.handleRenameGroup(messages.RenameGroup{OldLabel: "ship", NewLabel: "freight"})

	if texts := readJournal(t, app, "ship"); len(texts) != 0 {
		t.Fatalf("old journal survived the rename: %v", texts)
	}
	texts := readJournal(t, app, "freight")
	want := []string{"workspace a created", "group renamed from ship"}
	if len(texts) != len(want) {
		t.Fatalf("new journal = %v, want %v", texts, want)
	}
	for i := range want {
		if texts[i] != want[i] {
			t.Fatalf("new journal = %v, want %v", texts, want)
		}
	}
}

// Dissolving a group is a labelling decision; the decisions recorded under it
// are not, so the file is moved aside rather than destroyed.
func TestDeleteGroup_ArchivesJournal(t *testing.T) {
	ws := journalTestWS("a", "ship")
	app := newJournalTestApp(t, ws)
	if err := app.journal.Append("ship", journal.Entry{Kind: journal.KindSystem, Text: "workspace a created"}); err != nil {
		t.Fatalf("Append: %v", err)
	}

	app.handleDeleteGroup(messages.DeleteGroup{Label: "ship"})

	if texts := readJournal(t, app, "ship"); len(texts) != 0 {
		t.Fatalf("live journal survived the group delete: %v", texts)
	}
	pattern := filepath.Join(app.config.Paths.JournalRoot, hex.EncodeToString([]byte("ship"))+".jsonl.deleted-*")
	matches, err := filepath.Glob(pattern)
	if err != nil {
		t.Fatalf("Glob: %v", err)
	}
	if len(matches) != 1 {
		t.Fatalf("archived journals = %v, want exactly one", matches)
	}
}

func TestSetWorkspaceGroup_JournalsBothSides(t *testing.T) {
	ws := journalTestWS("a", "ship")
	app := newJournalTestApp(t, ws)

	app.handleSetWorkspaceGroup(messages.SetWorkspaceGroup{Workspace: ws, Label: "freight"})

	joined := readJournal(t, app, "freight")
	if len(joined) != 1 || joined[0] != "workspace a joined from ship" {
		t.Fatalf("new group journal = %v", joined)
	}
	left := readJournal(t, app, "ship")
	if len(left) != 1 || left[0] != "workspace a moved to freight" {
		t.Fatalf("old group journal = %v", left)
	}
}

func TestSetWorkspaceGroup_UngroupedSideIsSkipped(t *testing.T) {
	ws := journalTestWS("a", "")
	app := newJournalTestApp(t, ws)

	app.handleSetWorkspaceGroup(messages.SetWorkspaceGroup{Workspace: ws, Label: "ship"})

	joined := readJournal(t, app, "ship")
	if len(joined) != 1 || joined[0] != "workspace a joined from Ungrouped" {
		t.Fatalf("new group journal = %v", joined)
	}
}

func TestArchiveWorkspace_JournalsOnlyWhenGrouped(t *testing.T) {
	tests := []struct {
		name  string
		group string
		want  []string
	}{
		{name: "grouped", group: "ship", want: []string{"workspace a archived"}},
		{name: "ungrouped", group: "", want: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ws := journalTestWS("a", tt.group)
			app := newJournalTestApp(t, ws)

			app.handleArchiveWorkspace(messages.ArchiveWorkspace{Workspace: ws})

			got := readJournal(t, app, tt.group)
			if len(got) != len(tt.want) {
				t.Fatalf("journal = %v, want %v", got, tt.want)
			}
			for i := range tt.want {
				if got[i] != tt.want[i] {
					t.Fatalf("journal = %v, want %v", got, tt.want)
				}
			}
		})
	}
}

func TestWorkspaceCreated_JournalsIntoNamedGroup(t *testing.T) {
	ws := journalTestWS("a", "ship")
	app := newJournalTestApp(t, ws)

	app.handleWorkspaceCreated(messages.WorkspaceCreated{Workspace: ws})

	entries, err := app.journal.Read("ship")
	if err != nil {
		t.Fatalf("Read journal: %v", err)
	}
	if len(entries) != 1 || entries[0].Text != "workspace a created" {
		t.Fatalf("journal = %v", entries)
	}
	if entries[0].Ticket != "PE-1234" {
		t.Errorf("entry ticket = %q, want PE-1234", entries[0].Ticket)
	}
}
