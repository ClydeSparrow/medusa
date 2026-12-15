package dashboard

import (
	tea "charm.land/bubbletea/v2"

	"github.com/Skowt/medusa/internal/messages"
)

// SetGroupRetroEnabled turns the opt-in group retro key and its hint on or off.
func (m *Model) SetGroupRetroEnabled(enabled bool) {
	m.groupRetroEnabled = enabled
}

// handleBuildRetro requests a retro bundle of the group header under the
// cursor. It does nothing while the setting is off, and Ungrouped has no retro
// for the same reason it has no journal: it is not a label.
func (m *Model) handleBuildRetro() tea.Cmd {
	if !m.groupRetroEnabled || m.cursor < 0 || m.cursor >= len(m.rows) {
		return nil
	}
	row := m.rows[m.cursor]
	if row.Type != RowSectionHeader || !row.IsUserGroup || row.Label == ungroupedLabel {
		return nil
	}
	label := labelToKey(row.Label)
	return func() tea.Msg {
		return messages.BuildGroupRetro{Label: label}
	}
}

// handleShowJournal opens the journal of the group header under the cursor.
// Ungrouped is a display bucket rather than a label, so it has no journal.
func (m *Model) handleShowJournal() tea.Cmd {
	if m.cursor < 0 || m.cursor >= len(m.rows) {
		return nil
	}
	row := m.rows[m.cursor]
	if row.Type != RowSectionHeader || !row.IsUserGroup || row.Label == ungroupedLabel {
		return nil
	}
	label := labelToKey(row.Label)
	return func() tea.Msg {
		return messages.ShowGroupJournal{Label: label}
	}
}
