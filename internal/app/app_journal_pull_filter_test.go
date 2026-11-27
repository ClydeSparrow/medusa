package app

import (
	"strings"
	"testing"
	"time"

	"github.com/Skowt/medusa/internal/hooks"
	"github.com/Skowt/medusa/internal/journal"
)

// TestJournalPullerInjectsMergesButNotOtherSystemEntries verifies the hook
// leaves out Medusa's lifecycle entries except the merge record, which a
// session still needs to see.
func TestJournalPullerInjectsMergesButNotOtherSystemEntries(t *testing.T) {
	workspaces, entries, cursors := newPullTestStores(t, pullTestWS("alpha", "ship", "/wt/alpha"))
	base := time.Now().Add(-time.Hour)
	created := journal.Entry{Ts: base, Workspace: "beta", Kind: journal.KindSystem, Text: "workspace beta created"}
	merged := journal.MergeEntry("beta", "", "squashed into main")
	merged.Ts = base.Add(time.Minute)
	appendPullEntryOfKind(t, entries, "ship", created)
	appendPullEntryOfKind(t, entries, "ship", merged)

	puller := newJournalPuller(workspaces, entries, cursors)
	got := puller(hooks.JournalPullRequest{SessionID: "sid-1", Cwd: "/wt/alpha", Mode: hooks.JournalModeStart})

	if strings.Contains(got, "workspace beta created") {
		t.Errorf("context = %q, want the creation entry left out", got)
	}
	if !strings.Contains(got, "beta merged — squashed into main") {
		t.Errorf("context = %q, want the merge entry delivered", got)
	}
}

// TestJournalPullerCapIgnoresFilteredSystemEntries verifies filtered entries
// neither take a slot under the cap nor count as elided.
func TestJournalPullerCapIgnoresFilteredSystemEntries(t *testing.T) {
	workspaces, entries, cursors := newPullTestStores(t, pullTestWS("alpha", "ship", "/wt/alpha"))
	base := time.Now().Add(-24 * time.Hour)
	if err := cursors.Set("sid-1", base.Add(-time.Minute)); err != nil {
		t.Fatalf("Set cursor: %v", err)
	}
	for i := 0; i < 5; i++ {
		appendPullEntryOfKind(t, entries, "ship", journal.Entry{
			Ts: base.Add(time.Duration(i) * time.Minute), Kind: journal.KindSystem, Text: "workspace alpha archived",
		})
	}
	for i := 0; i < startDigestEntries; i++ {
		appendPullEntry(t, entries, "ship", base.Add(time.Hour+time.Duration(i)*time.Minute), "decided")
	}

	puller := newJournalPuller(workspaces, entries, cursors)
	got := puller(hooks.JournalPullRequest{SessionID: "sid-1", Cwd: "/wt/alpha", Mode: hooks.JournalModeDelta})

	if strings.Contains(got, "elided") {
		t.Errorf("context = %q, want no elision note", got)
	}
	if lines := strings.Count(got, "\n- "); lines != startDigestEntries {
		t.Errorf("entry lines = %d, want %d", lines, startDigestEntries)
	}
}

// TestJournalPullerSkipsGroupWithOnlySystemEntries verifies a group whose
// journal holds nothing but lifecycle entries injects nothing at all, not an
// empty headline.
func TestJournalPullerSkipsGroupWithOnlySystemEntries(t *testing.T) {
	workspaces, entries, cursors := newPullTestStores(t, pullTestWS("alpha", "ship", "/wt/alpha"))
	appendPullEntryOfKind(t, entries, "ship", journal.Entry{Workspace: "beta", Kind: journal.KindSystem, Text: "workspace beta created"})
	appendPullEntryOfKind(t, entries, "ship", journal.Entry{Kind: journal.KindSystem, Text: "group renamed from bugs"})

	puller := newJournalPuller(workspaces, entries, cursors)
	got := puller(hooks.JournalPullRequest{SessionID: "sid-1", Cwd: "/wt/alpha", Mode: hooks.JournalModeStart})

	if got != "" {
		t.Errorf("context = %q, want nothing injected", got)
	}
}
