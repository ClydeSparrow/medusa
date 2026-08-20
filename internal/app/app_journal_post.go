package app

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/hooks"
	"github.com/Skowt/medusa/internal/journal"
	"github.com/Skowt/medusa/internal/logging"
)

// Limits on one agent-posted entry. Text is rejected rather than truncated:
// the agent is the only one who can shorten a line without losing its point,
// and it only learns to when the post fails.
const (
	maxPostText     = 500
	maxPostFiles    = 8
	maxPostFileName = 120
)

// A workspace may file postRateLimit entries per postRateWindow. Journal text
// lands verbatim in every sibling session's context, so an agent stuck in a
// loop would otherwise flood every other agent in the group with its own
// noise, and nothing in the group could get work done until a human noticed.
const (
	postRateLimit  = 30
	postRateWindow = time.Hour
)

// newJournalPoster builds the callback the hooks server invokes for
// journal_post requests. Like newJournalPuller it runs on socket connection
// goroutines and may only touch the stores it is given — never App fields.
func newJournalPoster(workspaces *data.WorkspaceStore, store *journal.Store) func(hooks.JournalPostRequest) hooks.JournalPostResponse {
	if workspaces == nil || store == nil {
		return nil
	}
	limiter := newPostRateLimiter()
	return func(req hooks.JournalPostRequest) hooks.JournalPostResponse {
		entry, err := validatedPostEntry(req)
		if err != nil {
			return postRejected(err)
		}
		ws := resolveJournalWorkspace(workspaces, req.Cwd)
		if ws == nil {
			return postRejected(errors.New("cwd is not inside a medusa workspace"))
		}
		if ws.Group == "" {
			return postRejected(errors.New("workspace has no group — journal requires a named group"))
		}
		key := string(ws.ID())
		if !limiter.check(key, time.Now()) {
			return postRejected(errors.New("rate limited"))
		}
		// Identity is derived, never taken from the request: the journal is a
		// trusted input channel, so a caller must not be able to file an entry
		// under a sibling workspace's name.
		entry.Workspace = ws.Name
		entry.Ticket = journal.TicketFrom(ws.Branch())
		if err := store.Append(ws.Group, entry); err != nil {
			logging.Warn("Journal post: append to group %q: %v", ws.Group, err)
			return postRejected(errors.New("journal write failed"))
		}
		// Recorded only now: a post that failed to land wrote nothing for the
		// budget to protect anyone from, and charging for it would let a broken
		// journal file silence a workspace for the rest of the window.
		limiter.record(key, time.Now())
		return hooks.JournalPostResponse{OK: true}
	}
}

// postRejected renders one refusal. The reason is a single line: it reaches
// the agent as a tool error, which is all it has to correct the call with.
func postRejected(err error) hooks.JournalPostResponse {
	return hooks.JournalPostResponse{Error: err.Error()}
}

// agentPostableKinds are the kinds an agent may file. system and user are
// Medusa's and the human's identities respectively, and an agent claiming
// either would make the journal unreadable as a record of who decided what.
var agentPostableKinds = map[journal.Kind]bool{
	journal.KindDecision: true,
	journal.KindContract: true,
	journal.KindHeadsUp:  true,
}

// validatedPostEntry builds the entry from the request's caller-supplied
// fields, or reports why it cannot. Workspace and Ticket are filled in by the
// poster afterwards.
func validatedPostEntry(req hooks.JournalPostRequest) (journal.Entry, error) {
	kind := journal.Kind(req.Kind)
	if !agentPostableKinds[kind] {
		return journal.Entry{}, fmt.Errorf("kind %q is not postable — use decision, contract or heads-up", req.Kind)
	}
	// Sanitized before the length check, so the cap counts the runes that will
	// actually be stored rather than the control bytes that were stripped.
	text := journal.SanitizeText(req.Text)
	if text == "" {
		return journal.Entry{}, errors.New("text is required")
	}
	if n := len([]rune(text)); n > maxPostText {
		return journal.Entry{}, fmt.Errorf("text is %d characters, max %d — shorten it to the decision itself", n, maxPostText)
	}
	files, err := validatedPostFiles(req.Files)
	if err != nil {
		return journal.Entry{}, err
	}
	return journal.Entry{Kind: kind, Text: text, Files: files}, nil
}

// validatedPostFiles flattens and caps the file list.
func validatedPostFiles(files []string) ([]string, error) {
	if len(files) > maxPostFiles {
		return nil, fmt.Errorf("%d files listed, max %d", len(files), maxPostFiles)
	}
	var out []string
	for _, f := range files {
		f = journal.SanitizeText(f)
		if f == "" {
			continue
		}
		if runes := []rune(f); len(runes) > maxPostFileName {
			f = string(runes[:maxPostFileName])
		}
		out = append(out, f)
	}
	return out, nil
}

// postRateLimiter is a sliding per-workspace counter over postRateWindow. It
// lives in the poster closure, so the budget resets when Medusa restarts —
// acceptable, since the flood it guards against is a runaway loop inside one
// session, not a slow drip across days.
type postRateLimiter struct {
	mu    sync.Mutex
	posts map[string][]time.Time
}

func newPostRateLimiter() *postRateLimiter {
	return &postRateLimiter{posts: make(map[string][]time.Time)}
}

// check reports whether another post for key fits the budget, expiring the
// posts that have fallen out of the window. It does not charge for the post:
// only a post that actually reached the journal does, via record.
func (l *postRateLimiter) check(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.pruneLocked(key, now)) < postRateLimit
}

// record charges one post to key's budget.
func (l *postRateLimiter) record(key string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.posts[key] = append(l.pruneLocked(key, now), now)
}

// pruneLocked drops key's posts older than the window, stores the result and
// returns it. The caller must hold the mutex.
func (l *postRateLimiter) pruneLocked(key string, now time.Time) []time.Time {
	cutoff := now.Add(-postRateWindow)
	recent := l.posts[key][:0]
	for _, ts := range l.posts[key] {
		if ts.After(cutoff) {
			recent = append(recent, ts)
		}
	}
	l.posts[key] = recent
	return recent
}
