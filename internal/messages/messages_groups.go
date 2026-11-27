package messages

import (
	"github.com/Skowt/medusa/internal/data"
)

// ShowSetWorkspaceGroupDialog requests showing the group-label input dialog for a workspace.
type ShowSetWorkspaceGroupDialog struct {
	Workspace *data.Workspace
}

// SetWorkspaceGroup requests setting a group label on a workspace. Empty label = ungrouped.
type SetWorkspaceGroup struct {
	Workspace *data.Workspace
	Label     string
}

// ShowRenameGroupDialog requests the rename dialog for a user group.
type ShowRenameGroupDialog struct {
	Label string
}

// RenameGroup relabels all workspaces whose Group == OldLabel to NewLabel.
// Empty NewLabel behaves as DeleteGroup (clear label on all members).
type RenameGroup struct {
	OldLabel string
	NewLabel string
}

// ShowDeleteGroupDialog requests the delete-group confirm dialog.
type ShowDeleteGroupDialog struct {
	Label string
}

// DeleteGroup clears the Group field on all workspaces whose Group == Label.
type DeleteGroup struct {
	Label string
}

// ToggleGroupCollapse flips the collapse state for the given group label.
// Empty label targets the Ungrouped section.
type ToggleGroupCollapse struct {
	Label string
}

// MoveWorkspace shifts a workspace by Delta positions inside its own section.
// Moves stop at the section edges — they never change the workspace's group.
type MoveWorkspace struct {
	Workspace *data.Workspace
	Delta     int
}

// MoveGroup shifts a section by Delta positions. Order lists every section key
// ("" = Ungrouped) as currently displayed, so groups the user never moved keep
// the position they are shown in.
type MoveGroup struct {
	Label string
	Order []string
	Delta int
}

// ShowGroupJournal opens the journal overlay for a group. The Ungrouped
// pseudo-group has no journal, so an empty Label is never sent.
type ShowGroupJournal struct {
	Label string
}

// BuildGroupRetro asks for a retro bundle of a group. Like the journal, the
// Ungrouped pseudo-group has none, so an empty Label is never sent.
type BuildGroupRetro struct {
	Label string
}

// ShowJournalPostDialog asks for a one-line user note to add to a group's journal.
type ShowJournalPostDialog struct {
	Label string
}

// DuplicateWorkspace triggers quick-duplication of a specific workspace.
type DuplicateWorkspace struct {
	Workspace *data.Workspace
}
