package journal

import (
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAppendReadRoundTrip(t *testing.T) {
	store := NewStore(t.TempDir())

	if err := store.Append("core", Entry{Kind: KindDecision, Text: "first"}); err != nil {
		t.Fatalf("Append() error = %v", err)
	}
	if err := store.Append("core", Entry{Kind: KindDecision, Text: "second"}); err != nil {
		t.Fatalf("Append() error = %v", err)
	}

	entries, err := store.Read("core")
	if err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("len(entries) = %d, want 2", len(entries))
	}
	if entries[0].Text != "first" || entries[1].Text != "second" {
		t.Errorf("entries out of order: %+v", entries)
	}
}

func TestAppendSetsTimestampWhenZero(t *testing.T) {
	store := NewStore(t.TempDir())

	before := time.Now()
	if err := store.Append("core", Entry{Kind: KindUser, Text: "note"}); err != nil {
		t.Fatalf("Append() error = %v", err)
	}
	after := time.Now()

	entries, err := store.Read("core")
	if err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("len(entries) = %d, want 1", len(entries))
	}
	ts := entries[0].Ts
	if ts.Before(before) || ts.After(after) {
		t.Errorf("Ts = %v, want between %v and %v", ts, before, after)
	}
}

func TestAppendRejectsEmptyGroup(t *testing.T) {
	store := NewStore(t.TempDir())
	err := store.Append("", Entry{Kind: KindUser, Text: "note"})
	if err == nil {
		t.Fatal("Append() with empty group: want error, got nil")
	}
}

func TestAppendRejectsEmptyText(t *testing.T) {
	store := NewStore(t.TempDir())
	err := store.Append("core", Entry{Kind: KindUser})
	if err == nil {
		t.Fatal("Append() with empty text: want error, got nil")
	}
}

func TestReadOfUnwrittenGroupReturnsNil(t *testing.T) {
	store := NewStore(t.TempDir())
	entries, err := store.Read("never-written")
	if err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	if entries != nil {
		t.Errorf("entries = %+v, want nil", entries)
	}
}

func TestReadSkipsMalformedLineInMiddle(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)

	if err := store.Append("core", Entry{Kind: KindUser, Text: "before"}); err != nil {
		t.Fatalf("Append() error = %v", err)
	}

	path := store.path("core")
	appendRaw(t, path, "not valid json\n")

	if err := store.Append("core", Entry{Kind: KindUser, Text: "after"}); err != nil {
		t.Fatalf("Append() error = %v", err)
	}

	entries, err := store.Read("core")
	if err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("len(entries) = %d, want 2: %+v", len(entries), entries)
	}
	if entries[0].Text != "before" || entries[1].Text != "after" {
		t.Errorf("entries = %+v, want [before after]", entries)
	}
}

// TestAppendCapKeepsProtectedEntriesAndTrimsAgentPosts verifies the cap is
// kind-aware. system and user entries are Medusa's lifecycle record and the
// human's notes — the records the journal exists to preserve — and a FIFO cap
// let one chatty agent overwrite them all with its own posts.
func TestAppendCapKeepsProtectedEntriesAndTrimsAgentPosts(t *testing.T) {
	store := NewStore(t.TempDir())
	base := time.Now().Add(-24 * time.Hour)
	protectedKinds := []Kind{KindUser, KindSystem}
	const total, protectedEvery = 610, 61
	wantProtected := 0
	for i := 0; i < total; i++ {
		e := Entry{Ts: base.Add(time.Duration(i) * time.Minute), Kind: KindDecision, Text: entryLabel(i)}
		if i%protectedEvery == 0 {
			e.Kind = protectedKinds[(i/protectedEvery)%2]
			wantProtected++
		}
		if err := store.Append("core", e); err != nil {
			t.Fatalf("Append(%d) error = %v", i, err)
		}
	}

	entries, err := store.Read("core")
	if err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	if len(entries) >= maxEntries {
		t.Fatalf("len(entries) = %d, want the file capped below %d", len(entries), maxEntries)
	}
	gotProtected := 0
	for _, e := range entries {
		if e.Kind.isProtected() {
			gotProtected++
		}
	}
	if gotProtected != wantProtected {
		t.Errorf("protected entries = %d, want all %d to survive", gotProtected, wantProtected)
	}
	for i := 1; i < len(entries); i++ {
		if entries[i].Ts.Before(entries[i-1].Ts) {
			t.Fatalf("entry %d (%s) is older than its predecessor — the rewrite lost chronological order", i, entries[i].Text)
		}
	}
	if last := entries[len(entries)-1]; last.Text != entryLabel(total-1) {
		t.Errorf("last entry = %q, want the newest agent post %q", last.Text, entryLabel(total-1))
	}
	for _, e := range entries {
		if e.Text == entryLabel(1) {
			t.Errorf("%q survived — the oldest agent posts must be the ones trimmed", e.Text)
		}
	}
}

// TestAppendCapsProtectedEntriesAtKeepEntries covers the pathological case the
// kind-aware cap must not turn into unbounded growth: when system and user
// entries alone fill the budget, the newest keepEntries of them survive and
// nothing else does.
func TestAppendCapsProtectedEntriesAtKeepEntries(t *testing.T) {
	store := NewStore(t.TempDir())
	for i := 0; i < 700; i++ {
		e := Entry{Kind: KindUser, Text: entryLabel(i)}
		if err := store.Append("core", e); err != nil {
			t.Fatalf("Append(%d) error = %v", i, err)
		}
	}

	entries, err := store.Read("core")
	if err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	if len(entries) != keepEntries {
		t.Fatalf("len(entries) = %d, want %d", len(entries), keepEntries)
	}
	if want := entryLabel(200); entries[0].Text != want {
		t.Errorf("entries[0].Text = %q, want %q", entries[0].Text, want)
	}
	if want := entryLabel(699); entries[len(entries)-1].Text != want {
		t.Errorf("last entry Text = %q, want %q", entries[len(entries)-1].Text, want)
	}
}

func entryLabel(i int) string {
	return fmt.Sprintf("entry-%d", i)
}

func TestRenameMovesEntries(t *testing.T) {
	store := NewStore(t.TempDir())
	if err := store.Append("old-name", Entry{Kind: KindUser, Text: "note"}); err != nil {
		t.Fatalf("Append() error = %v", err)
	}

	if err := store.Rename("old-name", "new-name"); err != nil {
		t.Fatalf("Rename() error = %v", err)
	}

	oldEntries, err := store.Read("old-name")
	if err != nil {
		t.Fatalf("Read(old) error = %v", err)
	}
	if oldEntries != nil {
		t.Errorf("Read(old) = %+v, want nil after rename", oldEntries)
	}

	newEntries, err := store.Read("new-name")
	if err != nil {
		t.Fatalf("Read(new) error = %v", err)
	}
	if len(newEntries) != 1 || newEntries[0].Text != "note" {
		t.Errorf("Read(new) = %+v, want [note]", newEntries)
	}
}

// Two journals merged into one must read as a single timeline. Concatenating
// them would put every migrated entry after entries it predates.
func TestRenameOntoExistingMergesAfter(t *testing.T) {
	store := NewStore(t.TempDir())
	base := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	appendAt := func(group, text string, offset time.Duration) {
		t.Helper()
		if err := store.Append(group, Entry{Ts: base.Add(offset), Kind: KindUser, Text: text}); err != nil {
			t.Fatalf("Append(%s) error = %v", group, err)
		}
	}
	appendAt("old-name", "old first", 0)
	appendAt("new-name", "new second", time.Hour)
	appendAt("old-name", "old third", 2*time.Hour)
	appendAt("new-name", "new fourth", 3*time.Hour)

	if err := store.Rename("old-name", "new-name"); err != nil {
		t.Fatalf("Rename() error = %v", err)
	}

	entries, err := store.Read("new-name")
	if err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	want := []string{"old first", "new second", "old third", "new fourth"}
	if len(entries) != len(want) {
		t.Fatalf("len(entries) = %d, want %d", len(entries), len(want))
	}
	for i, text := range want {
		if entries[i].Text != text {
			t.Fatalf("entry %d = %q, want %q (entries out of chronological order)", i, entries[i].Text, text)
		}
	}
	for i := 1; i < len(entries); i++ {
		if entries[i].Ts.Before(entries[i-1].Ts) {
			t.Fatalf("entry %d (%s) predates entry %d (%s)", i, entries[i].Ts, i-1, entries[i-1].Ts)
		}
	}
}

func TestArchiveMovesJournalAsideInsteadOfDeletingIt(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	if err := store.Append("ship", Entry{Kind: KindUser, Text: "note"}); err != nil {
		t.Fatalf("Append() error = %v", err)
	}

	if err := store.Archive("ship"); err != nil {
		t.Fatalf("Archive() error = %v", err)
	}

	if entries, err := store.Read("ship"); err != nil || entries != nil {
		t.Fatalf("Read() = %+v, %v; want the live journal gone", entries, err)
	}
	matches, err := filepath.Glob(filepath.Join(dir, hex.EncodeToString([]byte("ship"))+".jsonl.deleted-*"))
	if err != nil {
		t.Fatalf("Glob() error = %v", err)
	}
	if len(matches) != 1 {
		t.Fatalf("archived files = %v, want exactly one", matches)
	}
	body, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if !strings.Contains(string(body), "note") {
		t.Fatalf("archived file = %q, want the entry preserved", body)
	}
}

func TestArchiveOfMissingJournalIsNoOp(t *testing.T) {
	store := NewStore(t.TempDir())
	if err := store.Archive("never-existed"); err != nil {
		t.Fatalf("Archive() error = %v", err)
	}
}

func TestRenameOfMissingJournalIsNoOp(t *testing.T) {
	store := NewStore(t.TempDir())
	if err := store.Rename("never-existed", "also-new"); err != nil {
		t.Fatalf("Rename() error = %v", err)
	}
	entries, err := store.Read("also-new")
	if err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	if entries != nil {
		t.Errorf("entries = %+v, want nil", entries)
	}
}

func TestDeleteThenReadReturnsNil(t *testing.T) {
	store := NewStore(t.TempDir())
	if err := store.Append("core", Entry{Kind: KindUser, Text: "note"}); err != nil {
		t.Fatalf("Append() error = %v", err)
	}
	if err := store.Delete("core"); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}

	entries, err := store.Read("core")
	if err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	if entries != nil {
		t.Errorf("entries = %+v, want nil", entries)
	}
}

func TestDeleteOfMissingJournalIsNoOp(t *testing.T) {
	store := NewStore(t.TempDir())
	if err := store.Delete("never-existed"); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
}

func TestTicketFrom(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"ticket then suffix", "PE-1234-fix-thing", "PE-1234"},
		{"branch prefix", "feature/NOVA-77-x", "NOVA-77"},
		{"no ticket", "no-ticket-here", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := TicketFrom(tc.in); got != tc.want {
				t.Errorf("TicketFrom(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestConcurrentAppendDoesNotLoseEntries(t *testing.T) {
	store := NewStore(t.TempDir())
	const goroutines = 20
	const perGoroutine = 20

	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < perGoroutine; i++ {
				_ = store.Append("core", Entry{Kind: KindUser, Text: entryLabel(g*perGoroutine + i)})
			}
		}(g)
	}
	wg.Wait()

	entries, err := store.Read("core")
	if err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	if len(entries) != goroutines*perGoroutine {
		t.Fatalf("len(entries) = %d, want %d", len(entries), goroutines*perGoroutine)
	}
}

func appendRaw(t *testing.T, path, line string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer func() { _ = f.Close() }()
	if _, err := f.WriteString(line); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestStorePathIsHexEncoded(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	if err := store.Append("My Group", Entry{Kind: KindUser, Text: "note"}); err != nil {
		t.Fatalf("Append() error = %v", err)
	}
	want := filepath.Join(dir, "4d792047726f7570.jsonl")
	if got := store.path("My Group"); got != want {
		t.Errorf("path() = %q, want %q", got, want)
	}
}
