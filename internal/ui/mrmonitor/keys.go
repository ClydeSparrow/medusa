package mrmonitor

import (
	tea "charm.land/bubbletea/v2"

	"github.com/Skowt/medusa/internal/git"
)

// headerLines is the title line plus the blank line under it; list rows
// start below them. Click and View both use it.
const headerLines = 2

// Update handles one key press.
func (m *Model) Update(msg tea.KeyPressMsg) Action {
	if !m.visible {
		return Action{}
	}
	m.note = ""
	switch msg.String() {
	case "esc", "q":
		m.Hide()
		return Action{Kind: ActionClose}
	case "j", "down":
		m.cursor = clamp(m.cursor+1, len(m.lines))
	case "k", "up":
		m.cursor = clamp(m.cursor-1, len(m.lines))
	case "enter":
		return m.selectedAction(ActionOpenChecks)
	case "s":
		return m.sendJob()
	case "o":
		return m.openMR()
	case "r":
		m.refreshing = true
		return Action{Kind: ActionRefresh}
	case "a":
		return m.selectedAction(ActionPinMR)
	case "x":
		return m.unpin()
	}
	return Action{}
}

func (m *Model) selectedAction(kind ActionKind) Action {
	line, ok := m.Selected()
	if !ok {
		return Action{}
	}
	return Action{Kind: kind, WorkspaceID: line.WorkspaceID, Repo: line.Repo, Checks: line.Checks}
}

func (m *Model) unpin() Action {
	action := m.selectedAction(ActionUnpinMR)
	if action.Checks == nil || action.Checks.MR == nil || action.Checks.Relations&git.RelPinned == 0 {
		m.note = "Only a pinned MR can be unpinned"
		return Action{}
	}
	return action
}

func (m *Model) sendJob() Action {
	action := m.selectedAction(ActionSendJob)
	if action.Checks == nil || action.Checks.State != git.CheckFailed {
		m.note = "Select an MR whose pipeline failed"
		return Action{}
	}
	return action
}

func (m *Model) openMR() Action {
	action := m.selectedAction(ActionOpenMR)
	if action.Checks == nil || action.Checks.MR == nil || action.Checks.MR.WebURL == "" {
		m.note = "No MR on this line"
		return Action{}
	}
	return action
}

// Click selects the line at screen row y. The monitor fills the screen, so
// y is already relative to its top.
func (m *Model) Click(y int) {
	index := m.offset() + y - headerLines
	if y >= headerLines && y-headerLines < m.bodyHeight() && index < len(m.lines) {
		m.cursor = index
	}
}

// offset is the first line shown, keeping the cursor in view.
func (m *Model) offset() int {
	return max(m.cursor-m.bodyHeight()+1, 0)
}

// bodyHeight is the rows left after the header, note and footer.
func (m *Model) bodyHeight() int {
	return max(m.height-headerLines-2, 1)
}
