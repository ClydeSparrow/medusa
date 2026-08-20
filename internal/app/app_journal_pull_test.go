package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/hooks"
	"github.com/Skowt/medusa/internal/journal"
)

// newPullTestStores builds the three stores the puller reads, backed by temp
// dirs, with the given workspaces persisted.
func newPullTestStores(t *testing.T, workspaces ...*data.Workspace) (*data.WorkspaceStore, *journal.Store, *journal.CursorStore) {
	t.Helper()
	tmp := t.TempDir()
	store := data.NewWorkspaceStore(filepath.Join(tmp, "workspaces-metadata"))
	for _, ws := range workspaces {
		if err := store.Save(ws); err != nil {
			t.Fatalf("Save workspace: %v", err)
		}
	}
	journalRoot := filepath.Join(tmp, "journal")
	return store, journal.NewStore(journalRoot), journal.NewCursorStore(journalRoot)
}

// pullTestWS builds a single-repo workspace rooted at root.
func pullTestWS(name, group, root string) *data.Workspace {
	return &data.Workspace{
		Name:      name,
		Group:     group,
		Created:   time.Unix(1, 0),
		Repos:     []data.RepoRef{{Name: "medusa", Path: "/src/medusa"}},
		Worktrees: []data.WorktreeRef{{Root: root, Branch: "PE-1231-" + name, Base: "main"}},
	}
}

// appendPullEntry adds one entry with an explicit timestamp.
func appendPullEntry(t *testing.T, store *journal.Store, group string, ts time.Time, text string) {
	t.Helper()
	if err := store.Append(group, journal.Entry{Ts: ts, Kind: journal.KindSystem, Text: text}); err != nil {
		t.Fatalf("Append: %v", err)
	}
}

// TestJournalPullerDeliversDelta verifies a session that already has a cursor
// gets the entries after it rendered as injectable context.
func TestJournalPullerDeliversDelta(t *testing.T) {
	workspaces, entries, cursors := newPullTestStores(t, pullTestWS("alpha", "ship", "/wt/alpha"))
	if err := cursors.Set("sid-1", time.Now().Add(-2*time.Hour)); err != nil {
		t.Fatalf("Set cursor: %v", err)
	}
	appendPullEntry(t, entries, "ship", time.Now().Add(-time.Hour), "workspace alpha created")

	puller := newJournalPuller(workspaces, entries, cursors)
	got := puller(hooks.JournalPullRequest{SessionID: "sid-1", Cwd: "/wt/alpha", Mode: hooks.JournalModeDelta})

	if !strings.HasPrefix(got, "[medusa journal — group ship] new since your last check:\n") {
		t.Fatalf("context = %q", got)
	}
	if !strings.Contains(got, "(system): workspace alpha created") {
		t.Errorf("context = %q, want the entry rendered", got)
	}
}

// TestJournalPullerDeltaWithoutCursorDigests verifies a delta request from a
// session Medusa has never answered is served as a start digest. A delta
// against the zero cursor would deliver the entire journal in one prompt.
func TestJournalPullerDeltaWithoutCursorDigests(t *testing.T) {
	workspaces, entries, cursors := newPullTestStores(t, pullTestWS("alpha", "ship", "/wt/alpha"))
	base := time.Now().Add(-48 * time.Hour)
	for i := 0; i < startDigestEntries+20; i++ {
		appendPullEntry(t, entries, "ship", base.Add(time.Duration(i)*time.Minute), fmt.Sprintf("entry %d", i))
	}

	puller := newJournalPuller(workspaces, entries, cursors)
	got := puller(hooks.JournalPullRequest{SessionID: "sid-new", Cwd: "/wt/alpha", Mode: hooks.JournalModeDelta})

	if !strings.HasPrefix(got, "[medusa journal — group ship] recent group activity:\n") {
		t.Fatalf("context = %q, want the start-mode headline", got)
	}
	if lines := strings.Count(got, "\n- "); lines != startDigestEntries {
		t.Errorf("entry lines = %d, want %d", lines, startDigestEntries)
	}
	if strings.Contains(got, "entry 0") {
		t.Errorf("context = %q, want the oldest entries dropped", got)
	}
}

// TestJournalPullerDeltaElidesBeyondCap verifies an oversized delta is capped
// at startDigestEntries with a note naming what was dropped, and that the
// cursor still advances past the elided entries so they never come back.
func TestJournalPullerDeltaElidesBeyondCap(t *testing.T) {
	workspaces, entries, cursors := newPullTestStores(t, pullTestWS("alpha", "ship", "/wt/alpha"))
	base := time.Now().Add(-24 * time.Hour)
	if err := cursors.Set("sid-1", base.Add(-time.Minute)); err != nil {
		t.Fatalf("Set cursor: %v", err)
	}
	const extra = 7
	for i := 0; i < startDigestEntries+extra; i++ {
		appendPullEntry(t, entries, "ship", base.Add(time.Duration(i)*time.Minute), fmt.Sprintf("entry %d", i))
	}

	puller := newJournalPuller(workspaces, entries, cursors)
	req := hooks.JournalPullRequest{SessionID: "sid-1", Cwd: "/wt/alpha", Mode: hooks.JournalModeDelta}
	got := puller(req)

	want := fmt.Sprintf("(… %d older entries elided — press N on the group header for the full journal)", extra)
	if !strings.Contains(got, want) {
		t.Errorf("context = %q, want the elision note %q", got, want)
	}
	if lines := strings.Count(got, "\n- "); lines != startDigestEntries {
		t.Errorf("entry lines = %d, want %d", lines, startDigestEntries)
	}
	if strings.Contains(got, "entry 0 ") || strings.HasSuffix(got, "entry 0") {
		t.Errorf("context = %q, want the elided entries absent", got)
	}
	if again := puller(req); again != "" {
		t.Errorf("second pull = %q, want empty — the elided entries must not come back", again)
	}
}

// TestJournalPullerCursorUsesNewestTimestamp verifies the cursor lands on the
// maximum timestamp delivered, not on the last line of the file. An
// out-of-order append would otherwise park the cursor in the past forever.
func TestJournalPullerCursorUsesNewestTimestamp(t *testing.T) {
	workspaces, entries, cursors := newPullTestStores(t, pullTestWS("alpha", "ship", "/wt/alpha"))
	newest := time.Now().Add(-time.Hour)
	if err := cursors.Set("sid-1", newest.Add(-2*time.Hour)); err != nil {
		t.Fatalf("Set cursor: %v", err)
	}
	appendPullEntry(t, entries, "ship", newest, "newest entry")
	appendPullEntry(t, entries, "ship", newest.Add(-30*time.Minute), "late-arriving older entry")

	puller := newJournalPuller(workspaces, entries, cursors)
	req := hooks.JournalPullRequest{SessionID: "sid-1", Cwd: "/wt/alpha", Mode: hooks.JournalModeDelta}
	if got := puller(req); !strings.Contains(got, "newest entry") {
		t.Fatalf("first pull = %q", got)
	}
	if got := puller(req); got != "" {
		t.Errorf("second pull = %q, want empty — the cursor took the last line, not the newest", got)
	}
	if got, _ := cursors.Get("sid-1"); !got.Equal(newest) {
		t.Errorf("cursor = %v, want %v", got, newest)
	}
}

// TestJournalPullerResolvesSymlinkedCwd verifies a cwd reported through a
// symlink — which is what Claude sends, since it resolves cwd, while the
// registry keeps the raw creation path — still finds the workspace.
func TestJournalPullerResolvesSymlinkedCwd(t *testing.T) {
	tmp := t.TempDir()
	real := filepath.Join(tmp, "real")
	if err := os.MkdirAll(filepath.Join(real, "wt"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(tmp, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	// The registry stores the path through the symlink; the session reports
	// the resolved one, exactly as macOS /var vs /private/var does.
	workspaces, entries, cursors := newPullTestStores(t, pullTestWS("alpha", "ship", filepath.Join(link, "wt")))
	appendPullEntry(t, entries, "ship", time.Now(), "workspace alpha created")

	puller := newJournalPuller(workspaces, entries, cursors)
	got := puller(hooks.JournalPullRequest{
		SessionID: "sid-1",
		Cwd:       filepath.Join(real, "wt"),
		Mode:      hooks.JournalModeDelta,
	})

	if !strings.Contains(got, "workspace alpha created") {
		t.Errorf("context = %q, want the group resolved through the symlink", got)
	}
}

// TestJournalPullerMatchesArchivedWorkspace verifies an archived workspace
// still resolves: a session running in one is still working on that group's
// problem, so it keeps getting the group's journal.
func TestJournalPullerMatchesArchivedWorkspace(t *testing.T) {
	ws := pullTestWS("alpha", "ship", "/wt/alpha")
	ws.Status = data.StatusArchived
	ws.ArchivedAt = time.Now()
	workspaces, entries, cursors := newPullTestStores(t, ws)
	appendPullEntry(t, entries, "ship", time.Now(), "workspace alpha created")

	puller := newJournalPuller(workspaces, entries, cursors)
	got := puller(hooks.JournalPullRequest{SessionID: "sid-1", Cwd: "/wt/alpha", Mode: hooks.JournalModeDelta})

	if !strings.Contains(got, "workspace alpha created") {
		t.Errorf("context = %q, want an archived workspace to still resolve", got)
	}
}

// TestJournalPullerPrefersLongestRoot verifies nested roots resolve to the
// innermost workspace, not to whichever the registry listed first.
func TestJournalPullerPrefersLongestRoot(t *testing.T) {
	outer := pullTestWS("outer", "platform", "/wt/alpha")
	inner := pullTestWS("inner", "ship", "/wt/alpha/services/api")
	workspaces, entries, cursors := newPullTestStores(t, outer, inner)
	appendPullEntry(t, entries, "ship", time.Now(), "inner group entry")
	appendPullEntry(t, entries, "platform", time.Now(), "outer group entry")

	puller := newJournalPuller(workspaces, entries, cursors)
	got := puller(hooks.JournalPullRequest{SessionID: "sid-1", Cwd: "/wt/alpha/services/api/handlers", Mode: hooks.JournalModeDelta})

	if !strings.Contains(got, "inner group entry") {
		t.Errorf("context = %q, want the innermost workspace's group", got)
	}
}

// TestJournalPullerAdvancesCursor verifies delivery moves the cursor: a
// repeated pull is empty, and a later entry comes back alone.
func TestJournalPullerAdvancesCursor(t *testing.T) {
	workspaces, entries, cursors := newPullTestStores(t, pullTestWS("alpha", "ship", "/wt/alpha"))
	appendPullEntry(t, entries, "ship", time.Now().Add(-time.Hour), "workspace alpha created")

	puller := newJournalPuller(workspaces, entries, cursors)
	req := hooks.JournalPullRequest{SessionID: "sid-1", Cwd: "/wt/alpha", Mode: hooks.JournalModeDelta}
	if got := puller(req); got == "" {
		t.Fatal("first pull returned nothing")
	}
	if got := puller(req); got != "" {
		t.Fatalf("second pull = %q, want empty", got)
	}

	appendPullEntry(t, entries, "ship", time.Now(), "margin_bps renamed to margin_ppm")
	got := puller(req)
	if !strings.Contains(got, "margin_bps renamed to margin_ppm") {
		t.Errorf("context = %q, want the new entry", got)
	}
	if strings.Contains(got, "workspace alpha created") {
		t.Errorf("context = %q, want only the entry after the cursor", got)
	}
}

// TestJournalPullerStartModeCapsDigest verifies a starting session gets the
// newest entries only, with the digest headline, and that the cursor lands on
// the newest entry so the next delta is empty.
func TestJournalPullerStartModeCapsDigest(t *testing.T) {
	workspaces, entries, cursors := newPullTestStores(t, pullTestWS("alpha", "ship", "/wt/alpha"))
	base := time.Now().Add(-24 * time.Hour)
	for i := 0; i < startDigestEntries+5; i++ {
		appendPullEntry(t, entries, "ship", base.Add(time.Duration(i)*time.Minute), fmt.Sprintf("entry %d", i))
	}

	puller := newJournalPuller(workspaces, entries, cursors)
	got := puller(hooks.JournalPullRequest{SessionID: "sid-1", Cwd: "/wt/alpha", Mode: hooks.JournalModeStart})

	if !strings.HasPrefix(got, "[medusa journal — group ship] recent group activity:\n") {
		t.Fatalf("context = %q", got)
	}
	if lines := strings.Count(got, "\n- "); lines != startDigestEntries {
		t.Errorf("entry lines = %d, want %d", lines, startDigestEntries)
	}
	if strings.Contains(got, "entry 4\n") {
		t.Errorf("context = %q, want the oldest entries dropped", got)
	}
	if got := puller(hooks.JournalPullRequest{SessionID: "sid-1", Cwd: "/wt/alpha", Mode: hooks.JournalModeDelta}); got != "" {
		t.Errorf("delta after a start digest = %q, want empty", got)
	}
}

// TestJournalPullerResolvesSubdirectory verifies a cwd below the worktree root
// still resolves to the workspace's group.
func TestJournalPullerResolvesSubdirectory(t *testing.T) {
	workspaces, entries, cursors := newPullTestStores(t, pullTestWS("alpha", "ship", "/wt/alpha"))
	appendPullEntry(t, entries, "ship", time.Now(), "workspace alpha created")

	puller := newJournalPuller(workspaces, entries, cursors)
	got := puller(hooks.JournalPullRequest{SessionID: "sid-1", Cwd: "/wt/alpha/services/api", Mode: hooks.JournalModeDelta})

	if !strings.Contains(got, "workspace alpha created") {
		t.Errorf("context = %q, want the group resolved from a subdirectory", got)
	}
}

// TestJournalPullerIgnoresUnknownCwd verifies a cwd owned by no workspace, and
// a sibling path that merely shares a prefix, both yield nothing.
func TestJournalPullerIgnoresUnknownCwd(t *testing.T) {
	workspaces, entries, cursors := newPullTestStores(t, pullTestWS("alpha", "ship", "/wt/alpha"))
	appendPullEntry(t, entries, "ship", time.Now(), "workspace alpha created")

	puller := newJournalPuller(workspaces, entries, cursors)
	for _, cwd := range []string{"/elsewhere/project", "/wt/alpha-2"} {
		if got := puller(hooks.JournalPullRequest{SessionID: "sid-1", Cwd: cwd, Mode: hooks.JournalModeDelta}); got != "" {
			t.Errorf("context for cwd %q = %q, want empty", cwd, got)
		}
	}
}

// TestJournalPullerIgnoresUngroupedWorkspace verifies Ungrouped has no journal
// to pull from.
func TestJournalPullerIgnoresUngroupedWorkspace(t *testing.T) {
	workspaces, entries, cursors := newPullTestStores(t, pullTestWS("alpha", "", "/wt/alpha"))

	puller := newJournalPuller(workspaces, entries, cursors)
	if got := puller(hooks.JournalPullRequest{SessionID: "sid-1", Cwd: "/wt/alpha", Mode: hooks.JournalModeDelta}); got != "" {
		t.Errorf("context = %q, want empty", got)
	}
}

// TestFormatJournalPullRendersEntryFields verifies the line shape: same-day
// entries drop the date, older ones keep it, and ticket, kind, files and the
// text cap all land where the hook expects them.
func TestFormatJournalPullRendersEntryFields(t *testing.T) {
	now := time.Date(2026, 8, 19, 14, 0, 0, 0, time.UTC)
	entries := []journal.Entry{
		{
			Ts:     time.Date(2026, 8, 19, 12, 40, 0, 0, time.UTC),
			Ticket: "PE-1231",
			Kind:   journal.KindContract,
			Text:   "QuoteRate.margin_bps renamed to margin_ppm",
			Files:  []string{"protos/quote.proto"},
		},
		{
			Ts:   time.Date(2026, 8, 17, 9, 12, 0, 0, time.UTC),
			Kind: journal.KindSystem,
			Text: strings.Repeat("x", maxEntryText+50),
		},
	}

	got := formatJournalPull("ship", entries, hooks.JournalModeDelta, 0, now)

	lines := strings.Split(got, "\n")
	if len(lines) != 3 {
		t.Fatalf("lines = %d, want 3: %q", len(lines), got)
	}
	want := "- 12:40 PE-1231 (contract): QuoteRate.margin_bps renamed to margin_ppm [protos/quote.proto]"
	if lines[1] != want {
		t.Errorf("line = %q, want %q", lines[1], want)
	}
	if !strings.HasPrefix(lines[2], "- Aug 17 09:12 (system): ") {
		t.Errorf("older entry line = %q", lines[2])
	}
	if !strings.HasSuffix(lines[2], "…") || len([]rune(lines[2])) != len("- Aug 17 09:12 (system): ")+maxEntryText+1 {
		t.Errorf("long entry was not truncated to %d runes: %q", maxEntryText, lines[2])
	}
}
