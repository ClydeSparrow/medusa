package app

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/hooks"
	"github.com/Skowt/medusa/internal/journal"
	"github.com/Skowt/medusa/internal/logging"
)

// startDigestEntries is how many entries a session gets when it starts. A
// fresh or restarted session wants to know what it walked into, not a month
// of history.
const startDigestEntries = 15

// maxEntryText truncates a single journal line so one long entry cannot crowd
// out the rest of the digest.
const maxEntryText = 300

// newJournalPuller builds the callback the hooks server invokes for
// journal_pull requests. It runs on socket connection goroutines, so it may
// only touch the stores it is given — never App fields: a workspace-list
// reload swaps every pointer in App.allWorkspaces while this is reading.
// data.WorkspaceStore reads workspace.json from disk into fresh structs and
// journal.Store / journal.CursorStore are mutex-guarded, so all three are
// safe to call from here.
func newJournalPuller(workspaces *data.WorkspaceStore, entries *journal.Store, cursors *journal.CursorStore) func(hooks.JournalPullRequest) string {
	if workspaces == nil || entries == nil || cursors == nil {
		return nil
	}
	return func(req hooks.JournalPullRequest) string {
		if req.SessionID == "" || req.Cwd == "" {
			return ""
		}
		group := resolveJournalGroup(workspaces, req.Cwd)
		if group == "" {
			return ""
		}
		all, err := entries.Read(group)
		if err != nil {
			logging.Warn("Journal pull: read group %q: %v", group, err)
			return ""
		}
		cursor, hasCursor := cursors.Get(req.SessionID)
		mode := req.Mode
		if !hasCursor {
			// A session Medusa has never answered — a fresh id, or one whose
			// cursor was evicted. Its cursor is the zero time, so a delta
			// would select the entire journal; a digest is what the session
			// actually wants and what the eviction cap assumes it gets.
			mode = hooks.JournalModeStart
		}
		selected, elided := selectJournalEntries(all, cursor, mode)
		if len(selected) == 0 {
			return ""
		}
		newest := newestEntryTime(selected)
		// An empty delta never reaches here, and a start digest of entries
		// older than the cursor must not rewind it.
		if newest.After(cursor) {
			if err := cursors.Set(req.SessionID, newest); err != nil {
				logging.Warn("Journal pull: save cursor for %s: %v", req.SessionID, err)
			}
		}
		return formatJournalPull(group, selected, mode, elided, time.Now())
	}
}

// newestEntryTime is the maximum timestamp across the delivered entries.
// Taking the last element instead would trust the file to be chronological,
// and one out-of-order append would park the cursor behind entries already
// delivered — permanently, since every later pull would redeliver them.
func newestEntryTime(entries []journal.Entry) time.Time {
	var newest time.Time
	for _, e := range entries {
		if e.Ts.After(newest) {
			newest = e.Ts
		}
	}
	return newest
}

// resolveJournalGroup finds the group whose journal covers cwd, or "" when no
// workspace owns cwd or the owning one is ungrouped (Ungrouped is a display
// bucket, not a label, so it has no journal).
func resolveJournalGroup(workspaces *data.WorkspaceStore, cwd string) string {
	abs, err := filepath.Abs(cwd)
	if err != nil {
		return ""
	}
	// Claude reports a symlink-resolved cwd while the registry keeps the raw
	// path the workspace was created with (/var vs /private/var on macOS), so
	// both sides go through the repo's one normalizer or nothing ever matches
	// and the whole push path is a silent no-op.
	abs = data.NormalizePath(abs)
	all, err := workspaces.ListAll()
	if err != nil {
		logging.Warn("Journal pull: list workspaces: %v", err)
		return ""
	}
	// Roots can nest, so the longest match wins: the innermost workspace is
	// the one cwd is actually in. Archived and orphaned workspaces match like
	// any other — a session still running in one is still working on that
	// group's problem.
	best, group := "", ""
	for _, ws := range all {
		if ws == nil {
			continue
		}
		for _, root := range ws.AllRoots() {
			norm := data.NormalizePath(root)
			if len(norm) <= len(best) || !pathWithin(norm, abs) {
				continue
			}
			best, group = norm, ws.Group
		}
	}
	return group
}

// pathWithin reports whether path is root or sits under it. A prefix compare
// alone would match /work/api-2 against /work/api, so the relative path is
// what decides.
func pathWithin(root, path string) bool {
	if root == "" {
		return false
	}
	rel, err := filepath.Rel(filepath.Clean(root), path)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// selectJournalEntries picks the entries to deliver, oldest first, and
// reports how many older ones it dropped. Start mode returns the newest
// startDigestEntries regardless of the cursor; every other mode returns what
// arrived after it.
func selectJournalEntries(all []journal.Entry, cursor time.Time, mode string) ([]journal.Entry, int) {
	if mode == hooks.JournalModeStart {
		return capJournalEntries(all)
	}
	var fresh []journal.Entry
	for _, e := range all {
		// Strictly after, so an entry stamped the same nanosecond as the
		// cursor counts as already delivered and is dropped. Every producer
		// stamps time.Now() at nanosecond resolution, so a real collision
		// needs two entries written in the same nanosecond; the alternative
		// (>=) would redeliver the cursor entry on every single pull.
		if e.Ts.After(cursor) {
			fresh = append(fresh, e)
		}
	}
	return capJournalEntries(fresh)
}

// capJournalEntries keeps the newest startDigestEntries and reports how many
// it dropped. A delta is capped like a digest: a session that has been quiet
// while the group was busy would otherwise get the whole journal pasted into
// one prompt.
func capJournalEntries(all []journal.Entry) ([]journal.Entry, int) {
	if len(all) <= startDigestEntries {
		return all, 0
	}
	return all[len(all)-startDigestEntries:], len(all) - startDigestEntries
}

// formatJournalPull renders the entries as the text block the hook injects.
// The elided count is stated in the body: the cursor advances past those
// entries, so the overlay (N on the group header) is the only place left to
// read them.
func formatJournalPull(group string, entries []journal.Entry, mode string, elided int, now time.Time) string {
	headline := "new since your last check:"
	if mode == hooks.JournalModeStart {
		headline = "recent group activity:"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[medusa journal — group %s] %s\n", flattenNewlines(group), headline)
	if elided > 0 {
		fmt.Fprintf(&b, "(… %d older entries elided — press N on the group header for the full journal)\n", elided)
	}
	for _, e := range entries {
		b.WriteString(formatJournalEntry(e, now))
		b.WriteByte('\n')
	}
	return strings.TrimRight(b.String(), "\n")
}

// formatJournalEntry renders one entry as a single line.
func formatJournalEntry(e journal.Entry, now time.Time) string {
	var b strings.Builder
	b.WriteString("- ")
	b.WriteString(formatEntryTime(e.Ts, now))
	if e.Ticket != "" {
		b.WriteString(" " + flattenNewlines(e.Ticket))
	}
	fmt.Fprintf(&b, " (%s): %s", e.Kind, truncateEntryText(e.Text))
	if len(e.Files) > 0 {
		files := make([]string, len(e.Files))
		for i, f := range e.Files {
			files[i] = flattenNewlines(f)
		}
		fmt.Fprintf(&b, " [%s]", strings.Join(files, ", "))
	}
	return b.String()
}

// formatEntryTime drops the date for entries from today, which is where most
// of a delta lands.
func formatEntryTime(ts, now time.Time) string {
	y, m, d := ts.Date()
	ny, nm, nd := now.Date()
	if y == ny && m == nm && d == nd {
		return ts.Format("15:04")
	}
	return ts.Format("Jan 02 15:04")
}

// flattenNewlines collapses embedded newlines to spaces. Every field that
// reaches the injected block goes through it, so no group label, ticket, file
// name, or entry text can forge an extra line in what the agent reads.
func flattenNewlines(text string) string {
	return strings.ReplaceAll(text, "\n", " ")
}

// truncateEntryText caps one entry's text, counting runes so a multi-byte
// character is never cut in half.
func truncateEntryText(text string) string {
	text = flattenNewlines(text)
	runes := []rune(text)
	if len(runes) <= maxEntryText {
		return text
	}
	return string(runes[:maxEntryText]) + "…"
}
