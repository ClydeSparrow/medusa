package app

import (
	tea "charm.land/bubbletea/v2"

	"github.com/Skowt/medusa/internal/messages"
	"github.com/Skowt/medusa/internal/ui/common"
)

// resizeOverlays hands the new screen size to the overlays that hit-test
// against their own stored geometry. An overlay left out here keeps answering
// ContainsClick from the pre-resize screen, so clicks inside the box read as
// clicks outside it and dismiss it.
func (a *App) resizeOverlays() {
	if a.helpOverlay.Visible() {
		a.helpOverlay.SetSize(a.width, a.height)
	}
	if a.creationOverlay != nil {
		a.creationOverlay.SetSize(a.width, a.height)
	}
	if a.journalOverlay != nil {
		a.journalOverlay.SetSize(a.width, a.height)
	}
	if a.mrChecks.overlay != nil {
		a.mrChecks.overlay.SetSize(a.width, a.height)
	}
	if a.mrChecks.monitor != nil {
		a.mrChecks.monitor.SetSize(a.width, a.height)
	}
	if a.launch.repoOverlay != nil {
		a.launch.repoOverlay.SetSize(a.width, a.height)
	}
	if a.launch.ticket != nil {
		a.launch.ticket.SetSize(a.width, a.height)
	}
}

// routeOverlayInput sends msg to any visible overlay and returns handled=true
// if the overlay consumed the message (blocking further processing).
// Accumulated commands are appended to *cmds.
func (a *App) routeOverlayInput(msg tea.Msg, cmds *[]tea.Cmd) bool {
	// Handle toast updates
	if _, ok := msg.(common.ToastDismissed); ok {
		newToast, cmd := a.toast.Update(msg)
		a.toast = newToast
		*cmds = append(*cmds, cmd)
	}

	// Block input while creation overlay is visible
	if a.creationOverlay != nil && a.creationOverlay.Visible() {
		if _, ok := msg.(tea.KeyPressMsg); ok {
			return true
		}
		if _, ok := msg.(tea.MouseClickMsg); ok {
			return true
		}
	}

	// Handle dialog input if visible
	if a.dialog != nil && a.dialog.Visible() {
		newDialog, cmd := a.dialog.Update(msg)
		a.dialog = newDialog
		if cmd != nil {
			*cmds = append(*cmds, cmd)
		}
		if _, ok := msg.(tea.KeyPressMsg); ok {
			return true
		}
		if _, ok := msg.(tea.PasteMsg); ok {
			return true
		}
		if _, ok := msg.(tea.MouseClickMsg); ok {
			return true
		}
	}

	// Handle file picker if visible
	if a.filePicker != nil && a.filePicker.Visible() {
		newPicker, cmd := a.filePicker.Update(msg)
		a.filePicker = newPicker
		if cmd != nil {
			*cmds = append(*cmds, cmd)
		}
		if _, ok := msg.(tea.KeyPressMsg); ok {
			return true
		}
		if _, ok := msg.(tea.PasteMsg); ok {
			return true
		}
		if _, ok := msg.(tea.MouseClickMsg); ok {
			return true
		}
	}

	// Handle settings dialog if visible
	if a.settingsDialog != nil && a.settingsDialog.Visible() {
		newSettings, cmd := a.settingsDialog.Update(msg)
		a.settingsDialog = newSettings
		if cmd != nil {
			*cmds = append(*cmds, cmd)
		}
		if _, ok := msg.(tea.KeyPressMsg); ok {
			return true
		}
		if _, ok := msg.(tea.MouseClickMsg); ok {
			return true
		}
	}

	// Handle theme dialog if visible
	if a.themeDialog != nil && a.themeDialog.Visible() {
		newTheme, cmd := a.themeDialog.Update(msg)
		a.themeDialog = newTheme
		if cmd != nil {
			*cmds = append(*cmds, cmd)
		}
		if _, ok := msg.(tea.KeyPressMsg); ok {
			return true
		}
		if _, ok := msg.(tea.MouseClickMsg); ok {
			return true
		}
	}

	// Handle sound picker if visible
	if a.soundPicker != nil && a.soundPicker.Visible() {
		newPicker, cmd := a.soundPicker.Update(msg)
		a.soundPicker = newPicker
		if cmd != nil {
			*cmds = append(*cmds, cmd)
		}
		if _, ok := msg.(tea.KeyPressMsg); ok {
			return true
		}
		if _, ok := msg.(tea.MouseClickMsg); ok {
			return true
		}
	}

	// Handle IDE picker if visible
	if a.idePicker != nil && a.idePicker.Visible() {
		newPicker, cmd := a.idePicker.Update(msg)
		a.idePicker = newPicker
		if cmd != nil {
			*cmds = append(*cmds, cmd)
		}
		if _, ok := msg.(tea.KeyPressMsg); ok {
			return true
		}
		if _, ok := msg.(tea.MouseClickMsg); ok {
			return true
		}
	}

	// Handle profile manager if visible
	if a.profileManager != nil && a.profileManager.Visible() {
		newManager, cmd := a.profileManager.Update(msg)
		a.profileManager = newManager
		if cmd != nil {
			*cmds = append(*cmds, cmd)
		}
		if _, ok := msg.(tea.KeyPressMsg); ok {
			return true
		}
		if _, ok := msg.(tea.MouseClickMsg); ok {
			return true
		}
	}

	// Handle journal overlay if visible
	if a.journalOverlay != nil && a.journalOverlay.Visible() {
		newOverlay, result, cmd := a.journalOverlay.Update(msg)
		a.journalOverlay = newOverlay
		if cmd != nil {
			*cmds = append(*cmds, cmd)
		}
		if result == common.JournalResultAddNote {
			label := a.journalOverlay.Label()
			*cmds = append(*cmds, func() tea.Msg {
				return messages.ShowJournalPostDialog{Label: label}
			})
		}
		if click, ok := msg.(tea.MouseClickMsg); ok {
			if !a.journalOverlay.ContainsClick(click.X, click.Y) {
				a.journalOverlay.Hide()
			}
			return true
		}
		if _, ok := msg.(tea.KeyPressMsg); ok {
			return true
		}
		if _, ok := msg.(tea.MouseWheelMsg); ok {
			return true
		}
	}

	if a.routeRepoOverlayInput(msg) {
		return true
	}
	if handled, cmd := a.routeTicketDialogInput(msg); handled {
		*cmds = append(*cmds, cmd)
		return true
	}
	if a.routeChecksOverlayInput(msg, cmds) {
		return true
	}
	return a.routeMRMonitorInput(msg, cmds)
}

// routeChecksOverlayInput gives the checks overlay every key while it is up.
// A click outside it closes it; wheel and paste are swallowed so they cannot
// reach the agent behind it.
func (a *App) routeChecksOverlayInput(msg tea.Msg, cmds *[]tea.Cmd) bool {
	if !a.checksOverlayVisible() {
		return false
	}
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		*cmds = append(*cmds, a.handleChecksKey(msg))
	case tea.MouseClickMsg:
		if !a.checksOverlayContains(msg.X, msg.Y) {
			a.mrChecks.overlay.Hide()
		}
	case tea.MouseWheelMsg, tea.PasteMsg:
	default:
		return false
	}
	return true
}

// routeHelpOverlayInput gives the help overlay the input it owns while it is
// showing: keys, the wheel, and left clicks (a click outside it closes it).
// handled is false for anything else, which carries on through normal routing.
func (a *App) routeHelpOverlayInput(msg tea.Msg) (tea.Cmd, bool) {
	if !a.helpOverlay.Visible() {
		return nil, false
	}
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		var cmd tea.Cmd
		a.helpOverlay, _, cmd = a.helpOverlay.Update(msg)
		return cmd, true
	case tea.MouseWheelMsg:
		a.helpOverlay, _, _ = a.helpOverlay.Update(msg)
		return nil, true
	case tea.MouseClickMsg:
		if msg.Button != tea.MouseLeft {
			return nil, false
		}
		// First check if clicking on a link inside the dialog
		var cmd tea.Cmd
		a.helpOverlay, _, cmd = a.helpOverlay.Update(msg)
		if cmd != nil {
			return cmd, true
		}
		if !a.helpOverlay.ContainsClick(msg.X, msg.Y) {
			a.helpOverlay.Hide()
		}
		return nil, true
	}
	return nil, false
}
