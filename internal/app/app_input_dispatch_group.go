package app

import (
	tea "charm.land/bubbletea/v2"

	"github.com/Skowt/medusa/internal/messages"
)

// routeGroupMsg dispatches workspace-group related messages (Set/Rename/Delete
// group, collapse toggle, journal, duplicate-workspace). Returns handled=true
// when the message was consumed here.
func (a *App) routeGroupMsg(msg tea.Msg, cmds *[]tea.Cmd) bool {
	switch msg := msg.(type) {
	case messages.ShowSetWorkspaceGroupDialog:
		a.handleShowSetWorkspaceGroupDialog(msg)
	case messages.SetWorkspaceGroup:
		if cmd := a.handleSetWorkspaceGroup(msg); cmd != nil {
			*cmds = append(*cmds, cmd)
		}
	case messages.ShowRenameGroupDialog:
		a.handleShowRenameGroupDialog(msg)
	case messages.RenameGroup:
		if cmd := a.handleRenameGroup(msg); cmd != nil {
			*cmds = append(*cmds, cmd)
		}
	case messages.ShowDeleteGroupDialog:
		a.handleShowDeleteGroupDialog(msg)
	case messages.DeleteGroup:
		if cmd := a.handleDeleteGroup(msg); cmd != nil {
			*cmds = append(*cmds, cmd)
		}
	case messages.MoveWorkspace:
		if cmd := a.handleMoveWorkspace(msg); cmd != nil {
			*cmds = append(*cmds, cmd)
		}
	case messages.MoveGroup:
		if cmd := a.handleMoveGroup(msg); cmd != nil {
			*cmds = append(*cmds, cmd)
		}
	case messages.ToggleGroupCollapse:
		if cmd := a.handleToggleGroupCollapse(msg); cmd != nil {
			*cmds = append(*cmds, cmd)
		}
	case messages.ShowGroupJournal:
		if cmd := a.handleShowGroupJournal(msg); cmd != nil {
			*cmds = append(*cmds, cmd)
		}
	case messages.ShowJournalPostDialog:
		a.handleShowJournalPostDialog(msg)
	case messages.BuildGroupRetro:
		if cmd := a.handleBuildGroupRetro(msg); cmd != nil {
			*cmds = append(*cmds, cmd)
		}
	case messages.DuplicateWorkspace:
		if cmd := a.handleDuplicateWorkspace(msg); cmd != nil {
			*cmds = append(*cmds, cmd)
		}
	default:
		return false
	}
	return true
}
