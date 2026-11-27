package dashboard

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/messages"
)

func ticketRowModel(enabled bool) *Model {
	m := New()
	old := mkWS("old", "", []string{"medusa"}, time.Unix(2, 0))
	old.Status = data.StatusArchived
	old.ArchivedAt = time.Unix(100, 0)
	m.workspaces = []*data.Workspace{mkWS("alpha", "", []string{"medusa"}, time.Unix(1, 0)), old}
	m.SetSize(40, 30)
	m.Focus()
	m.SetTicketLaunchEnabled(enabled)
	return m
}

func rowOfType(m *Model, kind RowType) int {
	for i, r := range m.rows {
		if r.Type == kind {
			return i
		}
	}
	return -1
}

// Breaks caught: the row shown without ticket_launch, or placed anywhere but
// directly under "+ New Workspace" (above the archived divider).
func TestShouldShowTicketRowUnderNewWorkspaceOnlyWhenConfigured(t *testing.T) {
	tests := []struct {
		name            string
		enabled         bool
		expected_output int // offset of the ticket row from RowCreate; -1 = absent
	}{
		{name: "configured", enabled: true, expected_output: 1},
		{name: "not configured", enabled: false, expected_output: -1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := ticketRowModel(tt.enabled)
			got := -1
			if idx := rowOfType(m, RowCreateFromTicket); idx != -1 {
				got = idx - rowOfType(m, RowCreate)
			}
			if got != tt.expected_output {
				t.Fatalf("ticket row offset = %d, want %d (rows %+v)", got, tt.expected_output, m.rows)
			}
		})
	}
}

func cmdMsg(t *testing.T, cmd tea.Cmd) tea.Msg {
	t.Helper()
	if cmd == nil {
		t.Fatal("expected a command")
	}
	return cmd()
}

// Breaks caught: Enter or a click on the row not opening the ticket dialog,
// e.g. a hit-test that misses the new row or an activateRow without its case.
func TestShouldOpenTicketLaunchFromTicketRow(t *testing.T) {
	m := ticketRowModel(true)
	idx := rowOfType(m, RowCreateFromTicket)
	_ = m.View()

	y := 1 // border
	for i := 0; i < idx; i++ {
		y += m.rowLineCount(i)
	}
	_, cmd := m.Update(tea.MouseClickMsg{X: 3, Y: y, Button: tea.MouseLeft})
	if _, ok := cmdMsg(t, cmd).(messages.ShowTicketLaunch); !ok {
		t.Fatalf("click on ticket row: want ShowTicketLaunch, cursor=%d idx=%d", m.cursor, idx)
	}

	m.cursor = rowOfType(m, RowCreate)
	m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	if m.cursor != idx {
		t.Fatalf("j from New Workspace: cursor %d, want ticket row %d", m.cursor, idx)
	}
	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if _, ok := cmdMsg(t, cmd).(messages.ShowTicketLaunch); !ok {
		t.Fatal("enter on ticket row: want ShowTicketLaunch")
	}
}
