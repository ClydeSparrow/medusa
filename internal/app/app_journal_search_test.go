package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Skowt/medusa/internal/hooks"
	"github.com/Skowt/medusa/internal/journal"
)

// searchTestBase is a fixed past instant, so entry times render with a date
// and never collide with time.Now().
var searchTestBase = time.Date(2025, 3, 1, 9, 0, 0, 0, time.Local)

// appendSearchEntries files entries into group, the nth stamped n minutes
// after searchTestBase.
func appendSearchEntries(t *testing.T, store *journal.Store, group string, entries ...journal.Entry) {
	t.Helper()
	for i, e := range entries {
		e.Ts = searchTestBase.Add(time.Duration(i) * time.Minute)
		if err := store.Append(group, e); err != nil {
			t.Fatalf("Append: %v", err)
		}
	}
}

// entryLines returns the reply's entry lines, header and notes dropped.
func entryLines(reply string) []string {
	var lines []string
	for _, line := range strings.Split(reply, "\n") {
		if strings.HasPrefix(line, "- ") {
			lines = append(lines, line)
		}
	}
	return lines
}

// TestJournalSearcherMatchesEveryKeywordCaseInsensitively verifies keywords
// are ANDed, matched without case, may each hit a different field, and that
// filters narrow the result. System entries are searchable, unlike the push.
func TestJournalSearcherMatchesEveryKeywordCaseInsensitively(t *testing.T) {
	workspaces, store := newPostTestStores(t, pullTestWS("alpha", "ship", "/wt/alpha"))
	appendSearchEntries(t, store, "ship",
		journal.Entry{Workspace: "alpha", Ticket: "PE-77", Kind: journal.KindDecision, Text: "Margin kept in bps"},
		journal.Entry{Workspace: "beta", Ticket: "PE-88", Kind: journal.KindContract, Text: "margin renamed to ppm"},
		journal.Entry{Workspace: "gamma", Kind: journal.KindSystem, Text: "gamma created"},
		journal.Entry{Workspace: "delta", Kind: journal.KindContract, Text: "rate field renamed", Files: []string{"protos/quote.proto"}},
	)
	tests := []struct {
		name           string
		request        hooks.JournalSearchRequest
		expectedOutput []string
	}{
		{name: "all keywords must match", request: hooks.JournalSearchRequest{Query: "MARGIN renamed"}, expectedOutput: []string{"margin renamed to ppm"}},
		{name: "keywords span fields", request: hooks.JournalSearchRequest{Query: "pe-77 margin"}, expectedOutput: []string{"Margin kept in bps"}},
		{name: "workspace name matches", request: hooks.JournalSearchRequest{Query: "Beta"}, expectedOutput: []string{"margin renamed to ppm"}},
		{name: "kind filters", request: hooks.JournalSearchRequest{Query: "margin", Kind: "decision"}, expectedOutput: []string{"Margin kept in bps"}},
		{name: "path only in files matches", request: hooks.JournalSearchRequest{Query: "quote.proto"}, expectedOutput: []string{"[protos/quote.proto]"}},
		{name: "system entries are searchable", request: hooks.JournalSearchRequest{Kind: "system"}, expectedOutput: []string{"gamma created"}},
		{name: "since filters", request: hooks.JournalSearchRequest{Query: "margin", Since: searchTestBase.Add(30 * time.Second).Format(time.RFC3339)}, expectedOutput: []string{"margin renamed to ppm"}},
		{name: "no match", request: hooks.JournalSearchRequest{Query: "margin retry"}, expectedOutput: nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.request.Cwd = "/wt/alpha"

			resp := newJournalSearcher(workspaces, store)(tc.request)

			if resp.Error != "" {
				t.Fatalf("Error = %q", resp.Error)
			}
			lines := entryLines(resp.Text)
			if len(lines) != len(tc.expectedOutput) {
				t.Fatalf("lines = %q, want %d", lines, len(tc.expectedOutput))
			}
			for i, want := range tc.expectedOutput {
				if !strings.HasSuffix(lines[i], want) {
					t.Errorf("line %d = %q, want it to end with %q", i, lines[i], want)
				}
			}
		})
	}
}

// TestJournalSearcherReadsOnlyOwnGroup verifies an entry filed under another
// group is never returned, however well it matches.
func TestJournalSearcherReadsOnlyOwnGroup(t *testing.T) {
	workspaces, store := newPostTestStores(t,
		pullTestWS("alpha", "ship", "/wt/alpha"),
		pullTestWS("delta", "other", "/wt/delta"),
	)
	appendSearchEntries(t, store, "ship", journal.Entry{Kind: journal.KindDecision, Text: "ship uses margin_ppm"})
	appendSearchEntries(t, store, "other", journal.Entry{Kind: journal.KindDecision, Text: "other uses margin_bps"})

	resp := newJournalSearcher(workspaces, store)(hooks.JournalSearchRequest{Cwd: "/wt/alpha", Query: "margin"})

	if strings.Contains(resp.Text, "other uses") {
		t.Errorf("reply = %q, leaked an entry from another group", resp.Text)
	}
	if lines := entryLines(resp.Text); len(lines) != 1 {
		t.Errorf("lines = %q, want only the ship entry", lines)
	}
}

// TestJournalSearcherCapsByLimitNewestFirst verifies the default limit holds,
// the header counts every match, and the newest entries are the ones shown.
func TestJournalSearcherCapsByLimitNewestFirst(t *testing.T) {
	workspaces, store := newPostTestStores(t, pullTestWS("alpha", "ship", "/wt/alpha"))
	var entries []journal.Entry
	for i := range 15 {
		entries = append(entries, journal.Entry{Kind: journal.KindDecision, Text: fmt.Sprintf("decision %02d", i)})
	}
	appendSearchEntries(t, store, "ship", entries...)

	resp := newJournalSearcher(workspaces, store)(hooks.JournalSearchRequest{Cwd: "/wt/alpha", Query: "decision"})

	lines := entryLines(resp.Text)
	if len(lines) != defaultSearchLimit {
		t.Fatalf("lines = %d, want %d", len(lines), defaultSearchLimit)
	}
	if !strings.Contains(resp.Text, "15 matching entries, showing 10 of 15") {
		t.Errorf("reply = %q, want the match count in the header", resp.Text)
	}
	if !strings.HasSuffix(lines[0], "decision 14") || !strings.HasSuffix(lines[9], "decision 05") {
		t.Errorf("first/last = %q / %q, want newest first", lines[0], lines[9])
	}
}

// TestJournalSearcherCapsReplyBytes verifies a reply the entry limit alone
// would let past maxSearchReplyBytes is cut, and says so.
func TestJournalSearcherCapsReplyBytes(t *testing.T) {
	workspaces, store := newPostTestStores(t, pullTestWS("alpha", "ship", "/wt/alpha"))
	var entries []journal.Entry
	for range maxSearchLimit {
		entries = append(entries, journal.Entry{Kind: journal.KindDecision, Text: "margin " + strings.Repeat("x", maxEntryText)})
	}
	appendSearchEntries(t, store, "ship", entries...)

	resp := newJournalSearcher(workspaces, store)(hooks.JournalSearchRequest{Cwd: "/wt/alpha", Query: "margin", Limit: maxSearchLimit})

	if len(resp.Text) > maxSearchReplyBytes {
		t.Errorf("reply is %d bytes, cap is %d", len(resp.Text), maxSearchReplyBytes)
	}
	shown := len(entryLines(resp.Text))
	if shown == 0 || shown >= maxSearchLimit {
		t.Fatalf("shown = %d, want the byte cap to cut some of %d", shown, maxSearchLimit)
	}
	note := fmt.Sprintf("(… %d more cut by the 8 KiB reply cap", maxSearchLimit-shown)
	if !strings.Contains(resp.Text, note) {
		t.Errorf("reply = %q, want the truncation note %q", resp.Text, note)
	}
}

// TestJournalSearcherShowsWorkspaceInResults verifies each result line names
// its workspace, which the push format omits: an entry with no ticket that
// matched on the workspace name would otherwise show no reason it matched.
func TestJournalSearcherShowsWorkspaceInResults(t *testing.T) {
	workspaces, store := newPostTestStores(t, pullTestWS("alpha", "ship", "/wt/alpha"))
	appendSearchEntries(t, store, "ship", journal.Entry{Workspace: "beta", Kind: journal.KindDecision, Text: "dropped the retry"})

	resp := newJournalSearcher(workspaces, store)(hooks.JournalSearchRequest{Cwd: "/wt/alpha", Query: "beta"})

	lines := entryLines(resp.Text)
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "- beta · ") {
		t.Errorf("lines = %q, want the workspace name leading the line", lines)
	}
}

// TestJournalSearcherSaysWhenLimitIsCapped verifies a limit above
// maxSearchLimit is reported in the header rather than cut silently.
func TestJournalSearcherSaysWhenLimitIsCapped(t *testing.T) {
	workspaces, store := newPostTestStores(t, pullTestWS("alpha", "ship", "/wt/alpha"))
	appendSearchEntries(t, store, "ship", journal.Entry{Kind: journal.KindDecision, Text: "margin kept"})

	resp := newJournalSearcher(workspaces, store)(hooks.JournalSearchRequest{Cwd: "/wt/alpha", Query: "margin", Limit: maxSearchLimit + 1})

	if !strings.Contains(resp.Text, "(limit capped at 30)") {
		t.Errorf("reply = %q, want the cap stated", resp.Text)
	}
}

// TestJournalSearcherRefusesUnfilteredSearch verifies a search with nothing to
// narrow it is refused rather than answered with the whole journal.
func TestJournalSearcherRefusesUnfilteredSearch(t *testing.T) {
	workspaces, store := newPostTestStores(t, pullTestWS("alpha", "ship", "/wt/alpha"))
	appendSearchEntries(t, store, "ship", journal.Entry{Kind: journal.KindDecision, Text: "anything"})
	tests := []struct {
		name           string
		query          string
		expectedOutput string
	}{
		{name: "empty", query: "", expectedOutput: errEmptySearch.Error()},
		{name: "only whitespace and control bytes", query: " \n\t\x1b ", expectedOutput: errEmptySearch.Error()},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp := newJournalSearcher(workspaces, store)(hooks.JournalSearchRequest{Cwd: "/wt/alpha", Query: tc.query})

			if resp.Error != tc.expectedOutput || resp.Text != "" {
				t.Errorf("response = %+v, want refusal %q", resp, tc.expectedOutput)
			}
		})
	}
}

// TestJournalSearcherUngroupedWorkspaceIsAResult verifies an ungrouped
// workspace gets a plain answer, not an error the agent would try to fix.
func TestJournalSearcherUngroupedWorkspaceIsAResult(t *testing.T) {
	workspaces, store := newPostTestStores(t, pullTestWS("alpha", "", "/wt/alpha"))

	resp := newJournalSearcher(workspaces, store)(hooks.JournalSearchRequest{Cwd: "/wt/alpha", Query: "margin"})

	if resp.Error != "" || resp.Text != noGroupJournalText {
		t.Errorf("response = %+v, want the no-group text", resp)
	}
}
