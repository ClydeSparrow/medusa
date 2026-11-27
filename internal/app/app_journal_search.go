package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/hooks"
	"github.com/Skowt/medusa/internal/journal"
	"github.com/Skowt/medusa/internal/logging"
)

// A search returns defaultSearchLimit entries unless asked for more, and never
// more than maxSearchLimit: the reply lands in the agent's context, and a
// search that wants more than that wants a narrower query.
const (
	defaultSearchLimit = 10
	maxSearchLimit     = 30
)

// maxSearchReplyBytes caps the whole reply, header and note included. The
// entry limit alone does not bound it, since each line may run to several
// hundred bytes. searchReplyReserve is the share kept for the header and the
// truncation note, and maxSearchGroupLabel keeps the header inside it.
// maxSearchWorkspaceLabel bounds the workspace name each result line carries.
const (
	maxSearchReplyBytes     = 8 << 10
	searchReplyReserve      = 640
	maxSearchGroupLabel     = 80
	maxSearchWorkspaceLabel = 60
)

// searchDateLayout is the date-only form `since` accepts besides RFC3339.
const searchDateLayout = "2006-01-02"

// noGroupJournalText answers a search from an ungrouped workspace. It is a
// result, not an error: the call was well-formed, there is just nothing to read.
const noGroupJournalText = "this workspace has no group, so there is no group journal to search"

// searchableKinds lists every journal kind. Unlike the push, search returns
// system entries too: "when was alpha merged" is a fair question to ask.
var searchableKinds = []journal.Kind{
	journal.KindSystem, journal.KindDecision, journal.KindContract, journal.KindHeadsUp, journal.KindUser,
}

var errEmptySearch = errors.New("give a query, a kind or a since date — an empty search would dump the whole journal")

// journalSearchFilter is a search request after validation. A zero kind or
// since means "any"; keywords are lower-cased and all of them must match.
// limitCapped records that the caller asked for more than maxSearchLimit, so
// the reply can say so instead of cutting silently.
type journalSearchFilter struct {
	keywords    []string
	kind        journal.Kind
	since       time.Time
	limit       int
	limitCapped bool
}

// newJournalSearcher builds the callback the hooks server invokes for
// journal_search requests. Like newJournalPoster it runs on socket connection
// goroutines and may only touch the stores it is given — never App fields.
func newJournalSearcher(workspaces *data.WorkspaceStore, store *journal.Store) func(hooks.JournalSearchRequest) hooks.JournalSearchResponse {
	if workspaces == nil || store == nil {
		return nil
	}
	return func(req hooks.JournalSearchRequest) hooks.JournalSearchResponse {
		filter, err := parseJournalSearchFilter(req)
		if err != nil {
			return hooks.JournalSearchResponse{Error: err.Error()}
		}

		// The group is derived from cwd exactly as a post's is, so a search
		// can read only the caller's own group.
		ws := resolveJournalWorkspace(workspaces, req.Cwd)
		if ws == nil {
			return hooks.JournalSearchResponse{Error: "cwd is not inside a medusa workspace"}
		}
		if ws.Group == "" {
			return hooks.JournalSearchResponse{Text: noGroupJournalText}
		}

		all, err := store.Read(ws.Group)
		if err != nil {
			logging.Warn("Journal search: read group %q: %v", ws.Group, err)
			return hooks.JournalSearchResponse{Error: "journal read failed"}
		}
		matches := matchJournalEntriesNewestFirst(all, filter)
		return hooks.JournalSearchResponse{Text: formatJournalSearch(ws.Group, matches, filter, time.Now())}
	}
}

// parseJournalSearchFilter validates the request's caller-supplied fields.
// Error messages never quote them back: they reach the agent's context.
func parseJournalSearchFilter(req hooks.JournalSearchRequest) (journalSearchFilter, error) {
	filter := journalSearchFilter{
		keywords:    strings.Fields(strings.ToLower(journal.SanitizeText(req.Query))),
		kind:        journal.Kind(req.Kind),
		limit:       clampSearchLimit(req.Limit),
		limitCapped: req.Limit > maxSearchLimit,
	}
	if filter.kind != "" && !slices.Contains(searchableKinds, filter.kind) {
		return journalSearchFilter{}, errors.New("unknown kind — use system, decision, contract, heads-up or user")
	}

	since, err := parseSearchSince(req.Since)
	if err != nil {
		return journalSearchFilter{}, err
	}
	filter.since = since

	if len(filter.keywords) == 0 && filter.kind == "" && filter.since.IsZero() {
		return journalSearchFilter{}, errEmptySearch
	}
	return filter, nil
}

// clampSearchLimit maps an absent or non-positive limit to the default and
// caps the rest at maxSearchLimit.
func clampSearchLimit(limit int) int {
	if limit <= 0 {
		return defaultSearchLimit
	}
	return min(limit, maxSearchLimit)
}

// parseSearchSince reads `since` as RFC3339 or as a local calendar date. An
// empty value is the zero time, which matches everything.
func parseSearchSince(since string) (time.Time, error) {
	if since == "" {
		return time.Time{}, nil
	}
	if ts, err := time.Parse(time.RFC3339, since); err == nil {
		return ts, nil
	}
	if day, err := time.ParseInLocation(searchDateLayout, since, time.Local); err == nil {
		return day, nil
	}
	return time.Time{}, errors.New("since must be a date (2025-01-31) or an RFC3339 timestamp")
}

// matchJournalEntriesNewestFirst returns the entries passing filter, newest
// first. The file is walked backwards before the stable sort, so entries with
// the same timestamp also come out latest-written first.
func matchJournalEntriesNewestFirst(all []journal.Entry, filter journalSearchFilter) []journal.Entry {
	var matches []journal.Entry
	for i := len(all) - 1; i >= 0; i-- {
		if journalEntryMatches(all[i], filter) {
			matches = append(matches, all[i])
		}
	}

	slices.SortStableFunc(matches, func(a, b journal.Entry) int { return b.Ts.Compare(a.Ts) })
	return matches
}

// journalEntryMatches applies every filter. Keywords may each match a
// different field, files included, but the newline join keeps one from
// spanning two fields.
func journalEntryMatches(e journal.Entry, filter journalSearchFilter) bool {
	if filter.kind != "" && e.Kind != filter.kind {
		return false
	}
	if e.Ts.Before(filter.since) {
		return false
	}

	fields := append([]string{e.Text, e.Ticket, e.Workspace}, e.Files...)
	searchable := strings.ToLower(strings.Join(fields, "\n"))
	for _, keyword := range filter.keywords {
		if !strings.Contains(searchable, keyword) {
			return false
		}
	}
	return true
}

// formatJournalSearch renders the reply: a header with the match count, up to
// filter.limit entry lines within maxSearchReplyBytes, and a note when that
// byte cap cut entries the limit would have shown.
func formatJournalSearch(group string, matches []journal.Entry, filter journalSearchFilter, now time.Time) string {
	label := truncateRunes(journal.SanitizeText(group), maxSearchGroupLabel)
	if len(matches) == 0 {
		return fmt.Sprintf("[medusa journal — group %s] no entries matched", label)
	}

	wanted := matches[:min(filter.limit, len(matches))]
	lines := journalLinesWithinBudget(wanted, now)
	capNote := ""
	if filter.limitCapped {
		capNote = fmt.Sprintf(" (limit capped at %d)", maxSearchLimit)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[medusa journal — group %s] %d matching entries, showing %d of %d%s, newest first:\n",
		label, len(matches), len(lines), len(matches), capNote)
	for _, line := range lines {
		b.WriteString(line + "\n")
	}
	if cut := len(wanted) - len(lines); cut > 0 {
		fmt.Fprintf(&b, "(… %d more cut by the %d KiB reply cap — narrow the query or add kind/since)\n",
			cut, maxSearchReplyBytes>>10)
	}
	return strings.TrimRight(b.String(), "\n")
}

// journalLinesWithinBudget renders entries in order until the next line would
// overrun the share of maxSearchReplyBytes left after searchReplyReserve.
func journalLinesWithinBudget(entries []journal.Entry, now time.Time) []string {
	budget := maxSearchReplyBytes - searchReplyReserve
	var lines []string
	for _, e := range entries {
		line := formatSearchEntry(e, now)
		if len(line)+1 > budget {
			break
		}
		budget -= len(line) + 1
		lines = append(lines, line)
	}
	return lines
}

// formatSearchEntry is the push's entry line with the workspace name in front.
// The push leaves it out because its reader knows its siblings by ticket; a
// search result may have matched on the workspace name alone.
func formatSearchEntry(e journal.Entry, now time.Time) string {
	line := formatJournalEntry(e, now)
	workspace := truncateRunes(journal.SanitizeText(e.Workspace), maxSearchWorkspaceLabel)
	if workspace == "" {
		return line
	}
	return "- " + workspace + " · " + strings.TrimPrefix(line, "- ")
}
