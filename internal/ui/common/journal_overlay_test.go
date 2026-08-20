package common

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Skowt/medusa/internal/journal"
)

// showJournal builds a visible overlay sized for a roomy terminal.
func showJournal(t *testing.T, entries ...journal.Entry) *JournalOverlay {
	t.Helper()
	o := NewJournalOverlay()
	o.SetShowKeymapHints(true)
	o.SetSize(100, 24)
	o.SetEntries("shipping", entries)
	o.Show()
	return o
}

func journalView(t *testing.T, o *JournalOverlay) string {
	t.Helper()
	return ansi.Strip(o.View())
}

func TestJournalOverlayRendersEntryColumns(t *testing.T) {
	o := showJournal(t, journal.Entry{
		Ts:     time.Now(),
		Ticket: "PE-1231",
		Kind:   journal.KindContract,
		Text:   "margin_bps renamed to margin_ppm",
		Files:  []string{"protos/quote.proto"},
	})

	view := journalView(t, o)
	for _, want := range []string{"Journal — shipping", "[contract]", "PE-1231", "margin_bps renamed to margin_ppm", "↳ protos/quote.proto"} {
		if !strings.Contains(view, want) {
			t.Errorf("view missing %q:\n%s", want, view)
		}
	}
}

// The text column starts at a fixed offset, so a wrapped line and a file line
// must both line up under the first line's text.
func TestJournalOverlayIndentsContinuationToTextColumn(t *testing.T) {
	o := showJournal(t, journal.Entry{
		Ts:     time.Now(),
		Ticket: "PE-1231",
		Kind:   journal.KindContract,
		Text:   strings.Repeat("alpha ", 30),
		Files:  []string{"protos/quote.proto"},
	})

	lines := strings.Split(journalView(t, o), "\n")
	var textCol, contCol, fileCol int
	for _, line := range lines {
		switch {
		case strings.Contains(line, "[contract]"):
			textCol = strings.Index(line, "alpha")
		case strings.Contains(line, "↳ "):
			fileCol = strings.Index(line, "↳")
		case strings.Contains(line, "alpha") && contCol == 0:
			contCol = strings.Index(line, "alpha")
		}
	}
	if textCol <= 0 {
		t.Fatalf("no entry line found:\n%s", strings.Join(lines, "\n"))
	}
	if contCol != textCol {
		t.Errorf("continuation starts at column %d, want %d", contCol, textCol)
	}
	if fileCol != textCol {
		t.Errorf("file line starts at column %d, want %d", fileCol, textCol)
	}
}

func TestJournalOverlayTimeColumnDatesOlderEntries(t *testing.T) {
	today := time.Now()
	old := today.AddDate(0, 0, -8)
	o := showJournal(t,
		journal.Entry{Ts: old, Kind: journal.KindSystem, Text: "older entry"},
		journal.Entry{Ts: today, Kind: journal.KindSystem, Text: "todays entry"},
	)

	view := journalView(t, o)
	if !strings.Contains(view, old.Format("Jan 02 15:04")+"  ") {
		t.Errorf("older entry lost its date:\n%s", view)
	}
	if !strings.Contains(view, today.Format("15:04")) {
		t.Errorf("today's entry lost its clock:\n%s", view)
	}
}

func TestJournalOverlayEmptyStatePrompts(t *testing.T) {
	o := showJournal(t)

	view := journalView(t, o)
	if !strings.Contains(view, journalEmptyText) {
		t.Errorf("empty journal missing its prompt:\n%s", view)
	}
	if !strings.Contains(view, "0 entries") {
		t.Errorf("empty journal missing its count:\n%s", view)
	}
}

func TestJournalOverlayFooterHidesHintsWhenOff(t *testing.T) {
	o := showJournal(t, journal.Entry{Ts: time.Now(), Kind: journal.KindUser, Text: "note"})
	o.SetShowKeymapHints(false)

	view := journalView(t, o)
	if !strings.Contains(view, "1 entries") {
		t.Errorf("entry count dropped with hints off:\n%s", view)
	}
	if strings.Contains(view, "esc close") {
		t.Errorf("hints rendered while turned off:\n%s", view)
	}
}

func TestJournalOverlayShowStartsAtNewestEntry(t *testing.T) {
	var entries []journal.Entry
	for i := 0; i < 40; i++ {
		entries = append(entries, journal.Entry{
			Ts:   time.Now(),
			Kind: journal.KindSystem,
			Text: fmt.Sprintf("entry-%02d", i),
		})
	}
	o := showJournal(t, entries...)

	view := journalView(t, o)
	if !strings.Contains(view, "entry-39") {
		t.Errorf("newest entry not visible on open:\n%s", view)
	}
	if strings.Contains(view, "entry-00") {
		t.Errorf("oldest entry visible on open; overlay did not scroll to the bottom:\n%s", view)
	}

	for i := 0; i < 60; i++ {
		o, _, _ = o.Update(tea.KeyPressMsg{Code: 'k', Text: "k"})
	}
	view = journalView(t, o)
	if !strings.Contains(view, "entry-00") {
		t.Errorf("scrolling up never reached the oldest entry:\n%s", view)
	}
}

func TestJournalOverlayUpdateResults(t *testing.T) {
	o := showJournal(t, journal.Entry{Ts: time.Now(), Kind: journal.KindUser, Text: "note"})

	o, result, _ := o.Update(tea.KeyPressMsg{Code: 'a', Text: "a"})
	if result != JournalResultAddNote {
		t.Fatalf("'a' returned %v, want JournalResultAddNote", result)
	}
	if !o.Visible() {
		t.Error("'a' hid the overlay; the app owns that decision")
	}

	o, result, _ = o.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if result != JournalResultClosed {
		t.Fatalf("esc returned %v, want JournalResultClosed", result)
	}
	if o.Visible() {
		t.Error("esc left the overlay visible")
	}
}
