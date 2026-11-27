// Package journal implements a per-group append-only decision journal.
// A "group" is a user label on workspaces (data.Workspace.Group); journals
// exist only for named groups.
package journal

import (
	"bufio"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Kind classifies a journal entry.
type Kind string

const (
	KindSystem   Kind = "system" // medusa-generated (merges, archives, creations)
	KindDecision Kind = "decision"
	KindContract Kind = "contract"
	KindHeadsUp  Kind = "heads-up"
	KindUser     Kind = "user" // typed by the human in the TUI
)

// isProtected reports whether the cap must never evict this kind. system and
// user are the two identities nothing else can reproduce — Medusa's own
// lifecycle record and the human's notes — and both are low volume, whereas an
// agent can post its whole budget in an hour. A kind-blind FIFO would let one
// chatty workspace push exactly the records the journal exists to preserve out
// of the file.
func (k Kind) isProtected() bool {
	return k == KindSystem || k == KindUser
}

// Entry is one line of a group's journal.
type Entry struct {
	Ts        time.Time `json:"ts"`
	Workspace string    `json:"workspace,omitempty"` // workspace name, empty for user/system-wide entries
	Ticket    string    `json:"ticket,omitempty"`    // e.g. "PE-1234", parsed from branch
	Kind      Kind      `json:"kind"`
	Text      string    `json:"text"`
	Files     []string  `json:"files,omitempty"`
}

// mergedSeparator joins the workspace name and the reason in a merge entry's
// text. IsMerge matches on it because entries written before MergeEntry
// existed carry no other marker.
const mergedSeparator = " merged — "

// MergeEntry builds the system entry Medusa writes when it detects that a
// workspace's branch was merged.
func MergeEntry(workspace, ticket, reason string) Entry {
	return Entry{
		Workspace: workspace,
		Ticket:    ticket,
		Kind:      KindSystem,
		Text:      workspace + mergedSeparator + reason,
	}
}

// IsMerge reports whether e is an entry MergeEntry built.
func (e Entry) IsMerge() bool {
	return e.Kind == KindSystem && e.Workspace != "" && strings.HasPrefix(e.Text, e.Workspace+mergedSeparator)
}

// maxEntries triggers a rewrite when a journal file grows past it at Append
// time; keepEntries is the ceiling on how many entries survive that rewrite.
// Which ones survive is capLocked's kind-aware policy, not simply the newest.
const (
	maxEntries  = 600
	keepEntries = 500
)

// Store is a mutex-guarded collection of per-group JSONL journal files under
// dir. All methods are safe for concurrent use.
type Store struct {
	mu  sync.Mutex
	dir string
}

// NewStore creates a Store rooted at dir. The directory is created lazily on
// first write, not here.
func NewStore(dir string) *Store {
	return &Store{dir: dir}
}

// path returns the journal file path for a group label.
func (s *Store) path(group string) string {
	return filepath.Join(s.dir, hex.EncodeToString([]byte(group))+".jsonl")
}

// Append adds e to group's journal, creating the file and directory on
// demand. It sets e.Ts to time.Now() when zero and errors on an empty group
// or empty Text.
func (s *Store) Append(group string, e Entry) error {
	if group == "" {
		return errors.New("journal: group must not be empty")
	}
	if e.Text == "" {
		return errors.New("journal: entry text must not be empty")
	}
	if e.Ts.IsZero() {
		e.Ts = time.Now()
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return fmt.Errorf("journal: create dir: %w", err)
	}

	path := s.path(group)
	if err := appendLine(path, e); err != nil {
		return err
	}
	return capLocked(path)
}

// appendLine writes one JSON-encoded entry followed by a newline.
func appendLine(path string, e Entry) error {
	buf, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("journal: marshal entry: %w", err)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("journal: open %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()
	if _, err := f.Write(append(buf, '\n')); err != nil {
		return fmt.Errorf("journal: write %s: %w", path, err)
	}
	return nil
}

// capLocked rewrites path once it reaches maxEntries, keeping at most
// keepEntries. Malformed lines are skipped rather than failing the count,
// matching Read's tolerance for a corrupted file.
//
// The policy is kind-aware, not FIFO: every protected entry (system and user)
// survives, and the remainder of the budget goes to the newest agent-posted
// ones. keepEntries is a hard ceiling either way — when protected entries
// alone reach it, the newest keepEntries of them survive and agent entries are
// dropped outright, so a journal can never grow past the cap.
func capLocked(path string) error {
	entries, err := readEntries(path)
	if err != nil {
		return err
	}
	if len(entries) < maxEntries {
		return nil
	}
	return rewrite(path, applyCap(entries))
}

// applyCap selects the entries that survive a rewrite, in the order they
// appear in the file. Selecting by index rather than sorting the two sets back
// together keeps a journal whose lines are already chronological chronological,
// and leaves an out-of-order append where its author put it.
func applyCap(entries []Entry) []Entry {
	protected := make([]int, 0, len(entries))
	agent := make([]int, 0, len(entries))
	for i, e := range entries {
		if e.Kind.isProtected() {
			protected = append(protected, i)
		} else {
			agent = append(agent, i)
		}
	}
	if len(protected) >= keepEntries {
		protected = protected[len(protected)-keepEntries:]
		agent = nil
	} else if budget := keepEntries - len(protected); len(agent) > budget {
		agent = agent[len(agent)-budget:]
	}

	keep := make(map[int]bool, len(protected)+len(agent))
	for _, i := range protected {
		keep[i] = true
	}
	for _, i := range agent {
		keep[i] = true
	}
	out := make([]Entry, 0, len(keep))
	for i, e := range entries {
		if keep[i] {
			out = append(out, e)
		}
	}
	return out
}

// readEntries reads every well-formed entry from path, oldest first. A
// missing file yields (nil, nil); malformed lines are skipped.
func readEntries(path string) ([]Entry, error) {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("journal: open %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()

	var entries []Entry
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64<<10), 1<<20)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var e Entry
		if json.Unmarshal(line, &e) != nil {
			continue
		}
		entries = append(entries, e)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("journal: scan %s: %w", path, err)
	}
	return entries, nil
}

// rewrite replaces path's contents with entries via a temp file plus rename
// in the same directory, so an interrupted rewrite cannot truncate history.
func rewrite(path string, entries []Entry) error {
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return fmt.Errorf("journal: create temp for %s: %w", path, err)
	}
	w := bufio.NewWriter(f)
	for _, e := range entries {
		buf, err := json.Marshal(e)
		if err != nil {
			continue
		}
		if _, err := w.Write(append(buf, '\n')); err != nil {
			_ = f.Close()
			_ = os.Remove(tmp)
			return fmt.Errorf("journal: write temp for %s: %w", path, err)
		}
	}
	flushErr := w.Flush()
	closeErr := f.Close()
	if flushErr != nil || closeErr != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("journal: finalize temp for %s: %w", path, errors.Join(flushErr, closeErr))
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("journal: rename temp for %s: %w", path, err)
	}
	return nil
}

// Read returns group's entries oldest first. A journal that was never
// written returns (nil, nil); malformed lines are skipped, not fatal.
func (s *Store) Read(group string) ([]Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return readEntries(s.path(group))
}

// Rename migrates the journal file from oldLabel to newLabel. If newLabel
// already has a journal, the two sets are merged and re-sorted by timestamp,
// so the surviving file reads chronologically; concatenating them would
// interleave two histories out of order. Ties keep their original file order
// (newLabel's entries first). The old file is then removed. A missing old
// journal is a no-op.
func (s *Store) Rename(oldLabel, newLabel string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	oldPath := s.path(oldLabel)
	newPath := s.path(newLabel)

	if _, statErr := os.Stat(oldPath); errors.Is(statErr, os.ErrNotExist) {
		return nil
	}

	oldEntries, err := readEntries(oldPath)
	if err != nil {
		return err
	}

	newEntries, err := readEntries(newPath)
	if err != nil {
		return err
	}

	merged := make([]Entry, 0, len(newEntries)+len(oldEntries))
	merged = append(merged, newEntries...)
	merged = append(merged, oldEntries...)
	sort.SliceStable(merged, func(i, j int) bool { return merged[i].Ts.Before(merged[j].Ts) })
	if err := rewrite(newPath, merged); err != nil {
		return err
	}
	if err := os.Remove(oldPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("journal: remove old journal %s: %w", oldPath, err)
	}
	return nil
}

// Archive renames group's journal aside as "<file>.deleted-<unix>" instead of
// removing it. Deleting or dissolving a group is a labelling decision; the
// decisions recorded under that label are not, and there is no undo for them.
// A missing file is a no-op.
func (s *Store) Archive(group string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	path := s.path(group)
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	archived := fmt.Sprintf("%s.deleted-%d", path, time.Now().Unix())
	if err := os.Rename(path, archived); err != nil {
		return fmt.Errorf("journal: archive %s: %w", group, err)
	}
	return nil
}

// Delete removes group's journal file. A missing file is a no-op.
func (s *Store) Delete(group string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.Remove(s.path(group)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("journal: delete %s: %w", group, err)
	}
	return nil
}

var ticketPattern = regexp.MustCompile(`[A-Z][A-Z0-9]+-[0-9]+`)

// TicketFrom extracts a ticket key like "PE-1234" from a branch or workspace
// name, or returns "" if none is found.
func TicketFrom(s string) string {
	return ticketPattern.FindString(s)
}
