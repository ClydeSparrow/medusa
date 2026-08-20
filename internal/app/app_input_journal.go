package app

import (
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/journal"
	"github.com/Skowt/medusa/internal/logging"
	"github.com/Skowt/medusa/internal/messages"
	"github.com/Skowt/medusa/internal/ui/common"
	"github.com/Skowt/medusa/internal/validation"
)

// ungroupedJournalName is how an absent group reads inside an entry's text.
const ungroupedJournalName = "Ungrouped"

// handleShowGroupJournal reads a group's journal and opens the overlay on it.
func (a *App) handleShowGroupJournal(msg messages.ShowGroupJournal) tea.Cmd {
	if msg.Label == "" {
		return nil
	}
	if a.journal == nil {
		logging.Warn("Journal store is unavailable; cannot open group %s", msg.Label)
		if a.toast == nil {
			return nil
		}
		return a.toast.ShowWarning("Journal is unavailable")
	}
	entries, err := a.journal.Read(msg.Label)
	if err != nil {
		logging.Error("Failed to read journal for group %s: %v", msg.Label, err)
		if a.toast == nil {
			return nil
		}
		return a.toast.ShowError("Failed to read journal")
	}

	if a.journalOverlay == nil {
		a.journalOverlay = common.NewJournalOverlay()
	}
	// Styles are re-applied on every open: the overlay outlives a theme change.
	a.journalOverlay.SetStyles(a.styles)
	if a.config != nil {
		a.journalOverlay.SetShowKeymapHints(a.config.UI.ShowKeymapHints)
	}
	a.journalOverlay.SetSize(a.width, a.height)
	a.journalOverlay.SetEntries(msg.Label, entries)
	a.journalOverlay.Show()
	return nil
}

// handleShowJournalPostDialog swaps the overlay for a one-line input dialog.
// The overlay is re-opened from the dialog result, so the new note is visible
// where the user left off.
func (a *App) handleShowJournalPostDialog(msg messages.ShowJournalPostDialog) {
	if msg.Label == "" {
		return
	}
	if a.journalOverlay != nil {
		a.journalOverlay.Hide()
	}
	a.dialogJournalGroup = msg.Label
	a.dialog = common.NewInputDialog(DialogJournalPost, "Journal Note", "")
	a.dialog.SetMessage(fmt.Sprintf("One line, added to %q's journal.", msg.Label))
	a.dialog.SetSize(a.width, a.height)
	if a.config != nil {
		a.dialog.SetShowKeymapHints(a.config.UI.ShowKeymapHints)
	}
	a.dialog.Show()
}

// handleJournalPostResult appends the typed note and re-opens the overlay. A
// cancelled or empty note re-opens it unchanged.
func (a *App) handleJournalPostResult(result common.DialogResult) tea.Cmd {
	label := a.dialogJournalGroup
	a.dialogJournalGroup = ""
	a.dialog = nil
	if label == "" {
		return nil
	}

	text := validation.SanitizeInput(result.Value)
	if result.Confirmed && text != "" && a.journal != nil {
		entry := journal.Entry{Kind: journal.KindUser, Text: text}
		if err := a.journal.Append(label, entry); err != nil {
			logging.Error("Failed to append journal note for group %s: %v", label, err)
			return a.toast.ShowError("Failed to save journal note")
		}
	}
	return a.handleShowGroupJournal(messages.ShowGroupJournal{Label: label})
}

// journalSystemEvent appends a medusa-generated entry to a group's journal.
// Ungrouped workspaces have no journal to write to, and a journal failure must
// never cost the operation that triggered it.
func (a *App) journalSystemEvent(group string, ws *data.Workspace, text string) {
	if a.journal == nil || group == "" {
		return
	}
	entry := journal.Entry{Kind: journal.KindSystem, Text: text}
	if ws != nil {
		entry.Workspace = ws.Name
		entry.Ticket = journal.TicketFrom(ws.Branch())
	}
	if err := a.journal.Append(group, entry); err != nil {
		logging.Warn("Failed to journal %q in group %s: %v", text, group, err)
	}
}

// migrateGroupJournal carries a group's journal across a rename and records
// the rename in it. An empty new label means the group is being dissolved:
// there is no label left to file the entries under, so they are archived aside
// rather than destroyed.
func (a *App) migrateGroupJournal(oldLabel, newLabel string) {
	if a.journal == nil || oldLabel == "" {
		return
	}
	if newLabel == "" {
		if err := a.journal.Archive(oldLabel); err != nil {
			logging.Warn("Failed to archive journal for group %s: %v", oldLabel, err)
		}
		return
	}
	if err := a.journal.Rename(oldLabel, newLabel); err != nil {
		logging.Warn("Failed to migrate journal from group %s to %s: %v", oldLabel, newLabel, err)
		return
	}
	a.journalSystemEvent(newLabel, nil, "group renamed from "+oldLabel)
}

// journalRegroup records a move on both sides: the group joined and the one
// left behind. Either call is a no-op when that side is Ungrouped.
func (a *App) journalRegroup(ws *data.Workspace, oldGroup, newGroup string) {
	a.journalSystemEvent(newGroup, ws, fmt.Sprintf("workspace %s joined from %s", ws.Name, journalGroupName(oldGroup)))
	a.journalSystemEvent(oldGroup, ws, fmt.Sprintf("workspace %s moved to %s", ws.Name, journalGroupName(newGroup)))
}

// journalGroupName renders a group label for entry text.
func journalGroupName(label string) string {
	if label == "" {
		return ungroupedJournalName
	}
	return label
}
