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
// out the rest of the digest. maxEntryFiles and maxEntryFilesText bound the
// files suffix under the same rule: an entry may carry maxPostFiles names of
// maxPostFileName runes each, which unbounded is several KB of one digest line.
const (
	maxEntryText      = 300
	maxEntryFiles     = 3
	maxEntryFilesText = 200
)

// journalPostHint tells a starting session that the journal is writable and
// searchable, and how. It rides on the start digest only: a delta lands on every prompt for the
// rest of the session, and repeating the hint there would read as a standing
// instruction to post rather than a one-time orientation.
const journalPostHint = "(post decisions with the medusa post tool — kinds: decision, contract, heads-up; " +
	"look up older entries with the medusa search tool)"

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
		ws := resolveJournalWorkspace(workspaces, req.Cwd)
		if ws == nil || ws.Group == "" {
			return ""
		}
		group := ws.Group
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
		selected, elided := selectJournalEntries(all, cursor, mode, ws.Name)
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

// resolveJournalWorkspace finds the workspace owning cwd, or nil. Both callers
// need the workspace itself and not just its group: the post handler reports
// different errors for "no workspace" and "ungrouped workspace", and the
// puller needs the name to leave the caller's own entries out of the reply.
func resolveJournalWorkspace(workspaces *data.WorkspaceStore, cwd string) *data.Workspace {
	abs, err := filepath.Abs(cwd)
	if err != nil {
		return nil
	}
	// Claude reports a symlink-resolved cwd while the registry keeps the raw
	// path the workspace was created with (/var vs /private/var on macOS), so
	// both sides go through the repo's one normalizer or nothing ever matches
	// and the whole push path is a silent no-op.
	abs = data.NormalizePath(abs)
	all, err := workspaces.ListAll()
	if err != nil {
		logging.Warn("Journal: list workspaces: %v", err)
		return nil
	}
	// Roots can nest, so the longest match wins: the innermost workspace is
	// the one cwd is actually in. Archived and orphaned workspaces match like
	// any other — a session still running in one is still working on that
	// group's problem.
	best := ""
	var owner *data.Workspace
	for _, ws := range all {
		if ws == nil {
			continue
		}
		// Root() must be in the candidate set, not just AllRoots(): a multi-repo
		// workspace runs the agent (and its MCP bridge) from the umbrella dir that
		// is the PARENT of every per-repo worktree, so matching only AllRoots()
		// rejects the cwd every such session actually reports. Longest match still
		// wins, so a cwd inside one repo resolves to that repo's workspace.
		roots := ws.AllRoots()
		if r := ws.Root(); r != "" {
			roots = append(roots, r)
		}
		for _, root := range roots {
			norm := data.NormalizePath(root)
			if len(norm) <= len(best) || !pathWithin(norm, abs) {
				continue
			}
			best, owner = norm, ws
		}
	}
	return owner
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
// arrived after it. self is the reading workspace's name: its own posts are
// left out, since replaying an agent's entry back to it says nothing it does
// not already know and spends digest budget a sibling's entry could use.
//
// Only agent posts are filtered that way. A merge entry is Medusa's own record
// — "alpha merged — squashed into main" — and the session working in alpha is
// exactly who needs to read it, so it is delivered like any other. Every other
// system entry (created, archived, regrouped, renamed) is left out for every
// reader: they made up most of the journal and crowded agent posts out of the
// cap. Both filters run before the cap, so the cap and the elided count see
// only what could be delivered.
//
// A delta whose only new entries are filtered selects nothing, so the cursor
// stays put. Those entries are filtered again on every later pull and can
// never come back as a flood.
func selectJournalEntries(all []journal.Entry, cursor time.Time, mode, self string) ([]journal.Entry, int) {
	var candidates []journal.Entry
	for _, e := range all {
		if e.Kind == journal.KindSystem && !e.IsMerge() {
			continue
		}
		if self != "" && e.Workspace == self && !isProtectedEntry(e) {
			continue
		}
		// Strictly after, so an entry stamped the same nanosecond as the
		// cursor counts as already delivered and is dropped. Every producer
		// stamps time.Now() at nanosecond resolution, so a real collision
		// needs two entries written in the same nanosecond; the alternative
		// (>=) would redeliver the cursor entry on every single pull. Start
		// mode ignores the cursor entirely.
		if mode != hooks.JournalModeStart && !e.Ts.After(cursor) {
			continue
		}
		candidates = append(candidates, e)
	}
	return capJournalEntries(candidates)
}

// isProtectedEntry reports whether an entry is Medusa's or the human's rather
// than an agent's. journal.Kind.isProtected is unexported — the cap is the
// store's business — so the two kinds are named again here.
func isProtectedEntry(e journal.Entry) bool {
	return e.Kind == journal.KindSystem || e.Kind == journal.KindUser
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
	fmt.Fprintf(&b, "[medusa journal — group %s] %s\n", journal.SanitizeText(group), headline)
	if elided > 0 {
		fmt.Fprintf(&b, "(… %d older entries elided — press N on the group header for the full journal)\n", elided)
	}
	for _, e := range entries {
		b.WriteString(formatJournalEntry(e, now))
		b.WriteByte('\n')
	}
	if mode == hooks.JournalModeStart {
		b.WriteString(journalPostHint + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// formatJournalEntry renders one entry as a single line.
func formatJournalEntry(e journal.Entry, now time.Time) string {
	var b strings.Builder
	b.WriteString("- ")
	b.WriteString(formatEntryTime(e.Ts, now))
	if ticket := journal.SanitizeText(e.Ticket); ticket != "" {
		b.WriteString(" " + ticket)
	}
	fmt.Fprintf(&b, " (%s): %s", journal.SanitizeText(string(e.Kind)), truncateEntryText(e.Text))
	b.WriteString(formatEntryFiles(e.Files))
	return b.String()
}

// formatEntryFiles renders the bracketed files suffix within a fixed budget.
// The text is already capped so that one entry cannot crowd out the digest,
// and an uncapped file list walks straight around that cap — a measured digest
// reached 29 KB this way. Only the first maxEntryFiles are named; the rest are
// counted, since a reader who needs the full list has the N overlay.
func formatEntryFiles(files []string) string {
	if len(files) == 0 {
		return ""
	}
	shown, elided := files, 0
	if len(shown) > maxEntryFiles {
		shown, elided = shown[:maxEntryFiles], len(shown)-maxEntryFiles
	}
	names := make([]string, len(shown))
	for i, f := range shown {
		names[i] = journal.SanitizeText(f)
	}
	joined := truncateRunes(strings.Join(names, ", "), maxEntryFilesText)
	if elided > 0 {
		joined += fmt.Sprintf(" +%d more", elided)
	}
	return " [" + joined + "]"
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

// truncateEntryText caps one entry's text. It sanitizes first — the entry may
// predate the post-time sanitizer or have been edited by hand on disk, and
// this block is pasted verbatim into a live agent's context.
func truncateEntryText(text string) string {
	return truncateRunes(journal.SanitizeText(text), maxEntryText)
}

// truncateRunes caps text at limit, counting runes so a multi-byte character
// is never cut in half.
func truncateRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "…"
}
