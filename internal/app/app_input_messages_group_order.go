package app

import (
	tea "charm.land/bubbletea/v2"

	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/logging"
	"github.com/Skowt/medusa/internal/messages"
)

// sectionMembers returns the live workspaces of one sidebar section in display
// order. Archived and orphaned workspaces are excluded: they render in their own
// sections, which order themselves.
func (a *App) sectionMembers(group string) []*data.Workspace {
	members := make([]*data.Workspace, 0, len(a.allWorkspaces))
	for _, ws := range a.allWorkspaces {
		if ws == nil || ws.Group != group || ws.Archived() || ws.IsOrphaned() {
			continue
		}
		members = append(members, ws)
	}
	data.SortByOrder(members)
	return members
}

// handleMoveWorkspace shifts a workspace within its own section and persists the
// new positions. The whole section is reindexed 1..n, which is also what turns a
// never-ordered section (all zeros, ordered by Created) into an explicit one on
// the first move. Only the workspaces whose Order actually changed are saved, so
// the steady-state cost of a move is two writes. Uses the same
// snapshot-and-rollback as the other group handlers: a failed save reverts the
// ones already written.
func (a *App) handleMoveWorkspace(msg messages.MoveWorkspace) tea.Cmd {
	if msg.Workspace == nil || msg.Delta == 0 {
		return nil
	}

	members := a.sectionMembers(msg.Workspace.Group)
	from := -1
	for i, ws := range members {
		if ws == msg.Workspace {
			from = i
			break
		}
	}
	if from == -1 {
		return nil
	}
	to := from + msg.Delta
	if to < 0 || to >= len(members) {
		return nil // clamped at the section edge; moves never change the group
	}
	members[from], members[to] = members[to], members[from]

	type target struct {
		ws       *data.Workspace
		oldOrder int
	}
	var saved []target
	for i, ws := range members {
		order := i + 1
		if ws.Order == order {
			continue
		}
		old := ws.Order
		ws.Order = order
		if err := a.workspaces.Save(ws); err != nil {
			logging.Error("Failed to save workspace order: %v", err)
			ws.Order = old
			for _, t := range saved {
				t.ws.Order = t.oldOrder
				if rerr := a.workspaces.Save(t.ws); rerr != nil {
					logging.Error("Rollback failed for workspace order: %v", rerr)
				}
			}
			return a.toast.ShowError("Failed to move workspace: " + err.Error())
		}
		saved = append(saved, target{ws: ws, oldOrder: old})
	}

	if a.dashboard != nil {
		a.dashboard.SetWorkspaces(a.allWorkspaces)
	}
	return nil
}

// handleMoveGroup shifts a whole section among the others. msg.Order is the
// sidebar's current display order, so groups the user never moved keep the
// position they were shown in once the list becomes explicit.
func (a *App) handleMoveGroup(msg messages.MoveGroup) tea.Cmd {
	if msg.Delta == 0 {
		return nil
	}

	order := append([]string(nil), msg.Order...)
	from := -1
	for i, label := range order {
		if label == msg.Label {
			from = i
			break
		}
	}
	if from == -1 {
		return nil
	}
	to := from + msg.Delta
	if to < 0 || to >= len(order) {
		return nil
	}
	order[from], order[to] = order[to], order[from]

	a.config.UI.GroupOrder = order
	if a.dashboard != nil {
		a.dashboard.SetGroupOrder(order)
		a.dashboard.SetWorkspaces(a.allWorkspaces)
	}
	if err := a.config.SaveUISettings(); err != nil {
		return a.toast.ShowWarning("Failed to save group order")
	}
	return nil
}

// renameGroupOrder returns order with oldLabel relabelled, preserving position.
func renameGroupOrder(order []string, oldLabel, newLabel string) []string {
	for i, label := range order {
		if label == oldLabel {
			order[i] = newLabel
		}
	}
	return order
}

// removeGroupOrder returns order without label.
func removeGroupOrder(order []string, label string) []string {
	kept := order[:0]
	for _, l := range order {
		if l != label {
			kept = append(kept, l)
		}
	}
	return kept
}
