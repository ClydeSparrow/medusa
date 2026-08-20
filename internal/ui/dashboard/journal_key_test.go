package dashboard

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/messages"
)

// journalKeyModel builds a dashboard holding one grouped and one ungrouped
// workspace, so both kinds of header row exist.
func journalKeyModel(t *testing.T) *Model {
	t.Helper()
	m := New()
	m.focused = true
	m.workspaces = []*data.Workspace{
		mkWS("tagged", "ship", []string{"medusa"}, time.Unix(1, 0)),
		mkWS("loose", "", []string{"medusa"}, time.Unix(2, 0)),
	}
	m.rebuildRows()
	return m
}

// rowIndex returns the index of the first row matching pred.
func rowIndex(t *testing.T, m *Model, pred func(Row) bool) int {
	t.Helper()
	for i, row := range m.rows {
		if pred(row) {
			return i
		}
	}
	t.Fatal("no matching row")
	return -1
}

func pressN(m *Model) tea.Msg {
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'N', Text: "N", Mod: tea.ModShift})
	if cmd == nil {
		return nil
	}
	return cmd()
}

func TestDashboardN_OnGroupHeaderRequestsJournal(t *testing.T) {
	m := journalKeyModel(t)
	m.cursor = rowIndex(t, m, func(r Row) bool {
		return r.Type == RowSectionHeader && r.IsUserGroup && r.Label == "ship"
	})

	got := pressN(m)
	msg, ok := got.(messages.ShowGroupJournal)
	if !ok {
		t.Fatalf("N on a group header produced %T, want ShowGroupJournal", got)
	}
	if msg.Label != "ship" {
		t.Fatalf("label = %q, want %q", msg.Label, "ship")
	}
}

func TestDashboardN_OnUngroupedHeaderDoesNothing(t *testing.T) {
	m := journalKeyModel(t)
	m.cursor = rowIndex(t, m, func(r Row) bool {
		return r.Type == RowSectionHeader && r.Label == ungroupedLabel
	})

	if msg := pressN(m); msg != nil {
		t.Fatalf("Ungrouped header produced %T, want nothing", msg)
	}
}

func TestDashboardHelpLines_OfferJournalOnNamedGroupsOnly(t *testing.T) {
	m := journalKeyModel(t)
	m.showKeymapHints = true

	m.cursor = rowIndex(t, m, func(r Row) bool {
		return r.Type == RowSectionHeader && r.IsUserGroup && r.Label == "ship"
	})
	if !strings.Contains(strings.Join(m.helpLines(200), " "), "journal") {
		t.Error("named group header has no journal hint")
	}

	m.cursor = rowIndex(t, m, func(r Row) bool {
		return r.Type == RowSectionHeader && r.Label == ungroupedLabel
	})
	if strings.Contains(strings.Join(m.helpLines(200), " "), "journal") {
		t.Error("Ungrouped header offers a journal it does not have")
	}
}

func TestDashboardN_OnWorkspaceRowDoesNothing(t *testing.T) {
	m := journalKeyModel(t)
	m.cursor = rowIndex(t, m, func(r Row) bool { return r.Type == RowWorkspace })

	if msg := pressN(m); msg != nil {
		t.Fatalf("workspace row produced %T, want nothing", msg)
	}
}
