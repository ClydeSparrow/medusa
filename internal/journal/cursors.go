package journal

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// cursorsFilename is the cursor map's file inside the journal directory.
const cursorsFilename = "cursors.json"

// maxCursors bounds the persisted map: a Claude session id is minted per
// session, so without a cap the file would grow forever with sessions that
// ended months ago. The least recently pulled cursors are evicted first, and
// a session whose cursor is gone is answered with a start-mode digest rather
// than a replay of the whole journal (the no-cursor branch in
// internal/app/app_journal_pull.go).
const maxCursors = 500

// cursorRecord is what one session stores: the newest journal entry it has
// been shown, and when that delivery happened. The two are independent —
// eviction ranks by UpdatedAt, because a live session watching a quiet group
// carries an old Cursor and must outlive a dead session that once watched a
// busy one.
type cursorRecord struct {
	Cursor    time.Time `json:"cursor"`
	UpdatedAt time.Time `json:"updated_at"`
}

// CursorStore records, per Claude session id, the timestamp of the newest
// journal entry that session has already been shown. It is keyed by session
// rather than by workspace or group because a session watches exactly one
// workspace at a time; a regrouped workspace only changes which journal is
// read, and a timestamp stays meaningful across that move.
//
// All methods are safe for concurrent use.
type CursorStore struct {
	mu      sync.Mutex
	dir     string
	loaded  bool
	cursors map[string]cursorRecord
}

// NewCursorStore creates a CursorStore rooted at dir. The file is read on
// first use and the directory created on first write, not here.
func NewCursorStore(dir string) *CursorStore {
	return &CursorStore{dir: dir, cursors: make(map[string]cursorRecord)}
}

// path returns the cursor file path.
func (s *CursorStore) path() string {
	return filepath.Join(s.dir, cursorsFilename)
}

// Get returns the newest entry timestamp delivered to sessionID, and whether
// the session has a cursor at all.
func (s *CursorStore) Get(sessionID string) (time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	rec, ok := s.cursors[sessionID]
	return rec.Cursor, ok
}

// Set records t as the newest entry delivered to sessionID and persists the
// map.
func (s *CursorStore) Set(sessionID string, t time.Time) error {
	if sessionID == "" {
		return errors.New("journal: cursor session id must not be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	s.cursors[sessionID] = cursorRecord{Cursor: t, UpdatedAt: time.Now()}
	s.trimLocked()
	return s.saveLocked()
}

// loadLocked reads the cursor file once per store. A missing or corrupted
// file starts an empty map: cursors are a convenience, and losing them costs
// one redundant digest, not correctness.
func (s *CursorStore) loadLocked() {
	if s.loaded {
		return
	}
	s.loaded = true
	raw, err := os.ReadFile(s.path())
	if err != nil {
		return
	}
	var stored map[string]json.RawMessage
	if json.Unmarshal(raw, &stored) != nil {
		return
	}
	now := time.Now()
	for id, value := range stored {
		rec, ok := decodeCursorRecord(value, now)
		if !ok {
			continue
		}
		s.cursors[id] = rec
	}
}

// decodeCursorRecord reads one stored value in either format: the current
// {cursor, updated_at} object, or the bare RFC3339Nano string written before
// eviction started ranking by liveness. An adopted old-format value gets
// UpdatedAt=now, which grants it one eviction cycle of undeserved seniority
// and nothing worse.
func decodeCursorRecord(value json.RawMessage, now time.Time) (cursorRecord, bool) {
	var rec cursorRecord
	if json.Unmarshal(value, &rec) == nil && !rec.Cursor.IsZero() {
		if rec.UpdatedAt.IsZero() {
			rec.UpdatedAt = now
		}
		return rec, true
	}
	var text string
	if json.Unmarshal(value, &text) != nil {
		return cursorRecord{}, false
	}
	ts, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		return cursorRecord{}, false
	}
	return cursorRecord{Cursor: ts, UpdatedAt: now}, true
}

// trimLocked evicts the least recently updated cursors once the map exceeds
// maxCursors. Ranking by the stored journal timestamp instead would evict a
// live session in a quiet group ahead of a dead one in a busy group.
func (s *CursorStore) trimLocked() {
	if len(s.cursors) <= maxCursors {
		return
	}
	ids := make([]string, 0, len(s.cursors))
	for id := range s.cursors {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		return s.cursors[ids[i]].UpdatedAt.Before(s.cursors[ids[j]].UpdatedAt)
	})
	for _, id := range ids[:len(ids)-maxCursors] {
		delete(s.cursors, id)
	}
}

// saveLocked writes the map via a temp file plus rename in the same
// directory, so an interrupted write cannot leave a truncated file behind.
func (s *CursorStore) saveLocked() error {
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return fmt.Errorf("journal: create dir: %w", err)
	}
	buf, err := json.Marshal(s.cursors)
	if err != nil {
		return fmt.Errorf("journal: marshal cursors: %w", err)
	}
	path := s.path()
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, buf, 0o644); err != nil {
		return fmt.Errorf("journal: write temp cursors: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("journal: rename temp cursors: %w", err)
	}
	return nil
}
