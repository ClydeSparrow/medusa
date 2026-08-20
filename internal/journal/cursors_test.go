package journal

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// TestCursorStoreRoundTrip verifies a cursor survives a reload from disk with
// its nanoseconds intact.
func TestCursorStoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	ts := time.Date(2026, 8, 17, 9, 12, 3, 456789, time.UTC)

	store := NewCursorStore(dir)
	if _, ok := store.Get("sid-1"); ok {
		t.Fatal("unknown session reported a cursor")
	}
	if err := store.Set("sid-1", ts); err != nil {
		t.Fatalf("Set: %v", err)
	}

	reloaded := NewCursorStore(dir)
	got, ok := reloaded.Get("sid-1")
	if !ok {
		t.Fatal("cursor did not survive a reload")
	}
	if !got.Equal(ts) {
		t.Errorf("cursor = %v, want %v", got, ts)
	}
	if _, ok := reloaded.Get("sid-2"); ok {
		t.Error("unrelated session reported a cursor")
	}
}

// TestCursorStoreSetOverwrites verifies a later Set replaces the stored value
// rather than accumulating.
func TestCursorStoreSetOverwrites(t *testing.T) {
	dir := t.TempDir()
	store := NewCursorStore(dir)
	first := time.Date(2026, 8, 17, 9, 0, 0, 0, time.UTC)
	second := first.Add(time.Hour)

	if err := store.Set("sid-1", first); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if err := store.Set("sid-1", second); err != nil {
		t.Fatalf("Set: %v", err)
	}

	got, _ := NewCursorStore(dir).Get("sid-1")
	if !got.Equal(second) {
		t.Errorf("cursor = %v, want %v", got, second)
	}
}

// TestCursorStoreConcurrentSet verifies concurrent writers neither race nor
// leave a truncated file behind (run under -race).
func TestCursorStoreConcurrentSet(t *testing.T) {
	dir := t.TempDir()
	store := NewCursorStore(dir)
	base := time.Date(2026, 8, 17, 9, 0, 0, 0, time.UTC)

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if err := store.Set(fmt.Sprintf("sid-%d", i), base.Add(time.Duration(i)*time.Minute)); err != nil {
				t.Errorf("Set: %v", err)
			}
			store.Get(fmt.Sprintf("sid-%d", i))
		}(i)
	}
	wg.Wait()

	reloaded := NewCursorStore(dir)
	for i := 0; i < 20; i++ {
		if _, ok := reloaded.Get(fmt.Sprintf("sid-%d", i)); !ok {
			t.Fatalf("cursor sid-%d is missing after concurrent writes", i)
		}
	}
}

// TestCursorStoreCapDropsLeastRecentlyUpdated verifies the map stays bounded
// and that eviction ranks by when a session last pulled, not by the journal
// timestamp it stored: the sessions written first here carry the *newest*
// cursors, and they are still the ones dropped.
func TestCursorStoreCapDropsLeastRecentlyUpdated(t *testing.T) {
	dir := t.TempDir()
	store := NewCursorStore(dir)
	base := time.Date(2026, 8, 17, 9, 0, 0, 0, time.UTC)

	total := maxCursors + 10
	for i := 0; i < total; i++ {
		// Cursor runs backwards while UpdatedAt runs forwards, so the two
		// orderings disagree on every single session.
		cursor := base.Add(time.Duration(total-i) * time.Minute)
		if err := store.Set(fmt.Sprintf("sid-%d", i), cursor); err != nil {
			t.Fatalf("Set: %v", err)
		}
	}

	if got := len(store.cursors); got != maxCursors {
		t.Errorf("cursor count = %d, want %d", got, maxCursors)
	}
	for i := 0; i < 10; i++ {
		if _, ok := store.Get(fmt.Sprintf("sid-%d", i)); ok {
			t.Errorf("least recently updated cursor sid-%d survived the cap", i)
		}
	}
	if _, ok := store.Get(fmt.Sprintf("sid-%d", total-1)); !ok {
		t.Error("most recently updated cursor was dropped by the cap")
	}
}

// TestCursorStoreLoadsLegacyStringFormat verifies a cursors.json written
// before the record shape — a bare RFC3339Nano string per session — still
// loads, so an upgrade does not hand every live session a redundant digest.
func TestCursorStoreLoadsLegacyStringFormat(t *testing.T) {
	dir := t.TempDir()
	ts := time.Date(2026, 8, 17, 9, 12, 3, 456789, time.UTC)
	legacy := fmt.Sprintf(`{"sid-1":%q}`, ts.Format(time.RFC3339Nano))
	if err := os.WriteFile(filepath.Join(dir, cursorsFilename), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}

	store := NewCursorStore(dir)
	got, ok := store.Get("sid-1")
	if !ok {
		t.Fatal("old-format cursor did not load")
	}
	if !got.Equal(ts) {
		t.Errorf("cursor = %v, want %v", got, ts)
	}
	if store.cursors["sid-1"].UpdatedAt.IsZero() {
		t.Error("adopted cursor has no UpdatedAt, so eviction cannot rank it")
	}
}

// TestCursorStoreCorruptFileStartsEmpty verifies an unreadable cursor file
// degrades to an empty map rather than to an error — a session with no cursor
// is answered with a digest, not with the whole journal.
func TestCursorStoreCorruptFileStartsEmpty(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, cursorsFilename), []byte(`{"sid-1": not json`), 0o644); err != nil {
		t.Fatal(err)
	}

	store := NewCursorStore(dir)
	if _, ok := store.Get("sid-1"); ok {
		t.Error("corrupt file yielded a cursor")
	}
	if err := store.Set("sid-1", time.Now()); err != nil {
		t.Fatalf("Set after a corrupt load: %v", err)
	}
}
