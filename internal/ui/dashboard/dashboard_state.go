package dashboard

import (
	"sort"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/hooks"
	"github.com/Skowt/medusa/internal/ui/common"
)

// ungroupedLabel is the display label for workspaces without a Group value.
// It maps to the empty-string key in the collapsedGroups map and in
// ToggleGroupCollapse/RenameGroup/DeleteGroup messages.
const ungroupedLabel = "Ungrouped"

// labelToKey converts a displayed group label back to its message-key form
// (empty string for Ungrouped, passthrough otherwise).
func labelToKey(label string) string {
	if label == ungroupedLabel {
		return ""
	}
	return label
}

// tickSpinner returns a command that ticks the spinner
func (m *Model) tickSpinner() tea.Cmd {
	return common.SafeTick(spinnerInterval, func(t time.Time) tea.Msg {
		return SpinnerTickMsg{}
	})
}

// startSpinnerIfNeeded starts spinner ticks if we have pending activity or running agents.
func (m *Model) startSpinnerIfNeeded() tea.Cmd {
	if m.spinnerActive {
		return nil
	}
	if len(m.creatingWorkspaces) == 0 && len(m.deletingWorkspaces) == 0 && !m.hasActiveAgents() {
		return nil
	}
	m.spinnerActive = true
	return m.tickSpinner()
}

// hasActiveAgents returns true if any workspace has an actively processing agent
// (detected via hook lifecycle events).
func (m *Model) hasActiveAgents() bool {
	for _, state := range m.hookStates {
		if hooks.IsActiveEvent(hooks.EventType(state)) {
			return true
		}
	}
	return false
}

// StartSpinnerIfNeeded is the public version for external callers.
func (m *Model) StartSpinnerIfNeeded() tea.Cmd {
	return m.startSpinnerIfNeeded()
}

// SetWorkspaceCreating marks a workspace as creating (or clears it).
func (m *Model) SetWorkspaceCreating(ws *data.Workspace, creating bool) tea.Cmd {
	if ws == nil {
		return nil
	}
	if creating {
		m.creatingWorkspaces[ws.Root()] = ws
		m.rebuildRows()
		for i, row := range m.rows {
			if row.Type == RowWorkspace && row.Workspace != nil && row.Workspace.Root() == ws.Root() {
				m.cursor = i
				break
			}
		}
		return m.startSpinnerIfNeeded()
	}
	delete(m.creatingWorkspaces, ws.Root())
	m.rebuildRows()
	return nil
}

// SetWorkspaceDeleting marks a workspace as deleting (or clears it).
func (m *Model) SetWorkspaceDeleting(root string, deleting bool) tea.Cmd {
	if deleting {
		m.deletingWorkspaces[root] = true
		return m.startSpinnerIfNeeded()
	}
	delete(m.deletingWorkspaces, root)
	return nil
}

// rebuildRows rebuilds the row list from workspaces
func (m *Model) rebuildRows() {
	// Remember the row at the current cursor so we can re-anchor after rebuild.
	// Group headers are anchored as well as workspaces: without it, moving a
	// group leaves the cursor on whatever row inherits the old index.
	var prevCursorRoot, prevCursorGroup string
	if m.cursor >= 0 && m.cursor < len(m.rows) {
		switch row := m.rows[m.cursor]; {
		case row.Type == RowWorkspace && row.Workspace != nil:
			prevCursorRoot = row.Workspace.Root()
		case row.Type == RowSectionHeader && row.IsUserGroup:
			prevCursorGroup = row.Label
		}
	}

	m.rows = []Row{
		{Type: RowHome},
	}

	// Separate orphaned and archived workspaces from normal ones
	var orphans []*data.Workspace
	var archived []*data.Workspace
	all := make([]*data.Workspace, 0, len(m.workspaces)+len(m.creatingWorkspaces))
	existingRoots := make(map[string]bool)
	for _, ws := range m.workspaces {
		if ws.Archived() {
			archived = append(archived, ws)
			continue
		}
		if ws.IsOrphaned() {
			orphans = append(orphans, ws)
			continue
		}
		existingRoots[ws.Root()] = true
		all = append(all, ws)
	}

	// Add creating workspaces that aren't in the list yet
	for _, ws := range m.creatingWorkspaces {
		if ws == nil || existingRoots[ws.Root()] {
			continue
		}
		all = append(all, ws)
	}

	// Sort by Created ascending (oldest first, newest at bottom)
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].Created.Equal(all[j].Created) {
			return all[i].Name < all[j].Name
		}
		return all[i].Created.Before(all[j].Created)
	})

	// Partition workspaces by user group. Groups are derived from distinct non-empty Group values.
	groupMembers := make(map[string][]*data.Workspace)
	var ungrouped []*data.Workspace

	for _, ws := range all {
		if ws.Group == "" {
			ungrouped = append(ungrouped, ws)
			continue
		}
		groupMembers[ws.Group] = append(groupMembers[ws.Group], ws)
	}

	if len(ungrouped) > 0 {
		groupMembers[""] = ungrouped
	}

	// Sections come out in the user's manual order first, then alphabetically —
	// see orderedGroupLabels. The Ungrouped pseudo-section is a section like any
	// other so it can be moved too; unmoved, it stays last.
	labels := make([]string, 0, len(groupMembers))
	for g := range groupMembers {
		labels = append(labels, g)
	}
	for _, key := range orderedGroupLabels(labels, m.groupOrder) {
		members := groupMembers[key]
		data.SortByOrder(members)
		label := key
		if key == "" {
			label = ungroupedLabel
		}
		collapsed := m.collapsedGroups[key]
		header := Row{
			Type:        RowSectionHeader,
			Label:       label,
			IsUserGroup: true,
			Collapsed:   collapsed,
		}
		if collapsed {
			header.MemberCount = len(members)
		}
		m.rows = append(m.rows, header)
		if !collapsed {
			for _, ws := range members {
				m.rows = append(m.rows, Row{Type: RowWorkspace, Workspace: ws})
			}
		}
		m.rows = append(m.rows, Row{Type: RowSpacer})
	}

	// Orphans section
	if len(orphans) > 0 {
		m.rows = append(m.rows, Row{Type: RowSectionHeader, Label: "orphans"})
		for _, ws := range orphans {
			m.rows = append(m.rows, Row{
				Type:      RowWorkspace,
				Workspace: ws,
			})
		}
		m.rows = append(m.rows, Row{Type: RowSpacer})
	}

	m.rows = append(m.rows, Row{Type: RowCreate})
	if m.ticketLaunchOn {
		m.rows = append(m.rows, Row{Type: RowCreateFromTicket})
	}

	// Archived section (below "+ New Workspace" with a divider)
	if len(archived) > 0 {
		// Sort by ArchivedAt descending (newest first)
		sort.Slice(archived, func(i, j int) bool {
			return archived[i].ArchivedAt.After(archived[j].ArchivedAt)
		})
		m.rows = append(m.rows, Row{Type: RowSectionHeader, Label: "archived"})
		for _, ws := range archived {
			m.rows = append(m.rows, Row{
				Type:      RowWorkspace,
				Workspace: ws,
			})
		}
		m.rows = append(m.rows, Row{Type: RowSectionHeader, Label: "archived-footer"})
	}

	// Try to re-anchor cursor to the previously selected workspace or group.
	if prevCursorRoot != "" || prevCursorGroup != "" {
		found := false
		for i, row := range m.rows {
			switch {
			case prevCursorRoot != "" && row.Type == RowWorkspace && row.Workspace != nil && row.Workspace.Root() == prevCursorRoot:
			case prevCursorGroup != "" && row.Type == RowSectionHeader && row.IsUserGroup && row.Label == prevCursorGroup:
			default:
				continue
			}
			m.cursor = i
			found = true
			break
		}
		if !found {
			// Row was removed — clamp index so it lands on a neighbor.
			if m.cursor >= len(m.rows) {
				m.cursor = len(m.rows) - 1
			}
			if m.cursor < 0 {
				m.cursor = 0
			}
			if len(m.rows) > 0 && !isSelectable(m.rows[m.cursor]) {
				if next := m.findSelectableRow(m.cursor, -1); next != -1 {
					m.cursor = next
				} else if next := m.findSelectableRow(m.cursor, 1); next != -1 {
					m.cursor = next
				}
			}
		}
	} else {
		// No previous anchor — just clamp.
		if m.cursor >= len(m.rows) {
			m.cursor = len(m.rows) - 1
		}
		if m.cursor < 0 {
			m.cursor = 0
		}
		if len(m.rows) > 0 && !isSelectable(m.rows[m.cursor]) {
			if next := m.findSelectableRow(m.cursor, 1); next != -1 {
				m.cursor = next
			} else if prev := m.findSelectableRow(m.cursor, -1); prev != -1 {
				m.cursor = prev
			}
		}
	}

	m.clampScrollOffset()
}

// clampScrollOffset ensures scrollOffset stays within valid bounds.
// archivedSectionStart returns the row index where the archived section begins,
// or -1 if there is no archived section.
func (m *Model) archivedSectionStart() int {
	for i, row := range m.rows {
		if row.Type == RowSectionHeader && row.Label == "archived" {
			return i
		}
	}
	return -1
}

// archivedSectionLineCount returns total display lines for the archived section.
func (m *Model) archivedSectionLineCount() int {
	start := m.archivedSectionStart()
	if start < 0 {
		return 0
	}
	total := 0
	for i := start; i < len(m.rows); i++ {
		total += m.rowLineCount(i)
	}
	return total
}

func (m *Model) clampScrollOffset() {
	archivedStart := m.archivedSectionStart()
	mainRowEnd := len(m.rows)
	if archivedStart >= 0 {
		mainRowEnd = archivedStart
	}
	mainLines := 0
	for i := 0; i < mainRowEnd; i++ {
		mainLines += m.rowLineCount(i)
	}
	archivedLines := m.archivedSectionLineCount()
	scrollableHeight := m.visibleHeight() - archivedLines
	if scrollableHeight < 1 {
		scrollableHeight = 1
	}
	maxOffset := mainLines - scrollableHeight
	if maxOffset < 0 {
		maxOffset = 0
	}
	if m.scrollOffset > maxOffset {
		m.scrollOffset = maxOffset
	}
	if m.scrollOffset < 0 {
		m.scrollOffset = 0
	}
}
