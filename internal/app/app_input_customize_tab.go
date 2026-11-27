package app

import (
	tea "charm.land/bubbletea/v2"

	"github.com/Skowt/medusa/internal/messages"
	"github.com/Skowt/medusa/internal/ui/common"
)

// launchFromCustomizeTab turns a confirmed New Claude Tab dialog into a
// LaunchAgent. Every checkbox is saved as the sticky default for the next
// dialog before the launch is dispatched.
func (a *App) launchFromCustomizeTab(result common.DialogResult) tea.Cmd {
	if a.activeWorkspace == nil {
		return nil
	}
	launch := messages.LaunchAgent{
		Assistant:                "claude",
		Workspace:                a.activeWorkspace,
		Isolated:                 result.CheckboxValue,
		AllowUnsandboxedCommands: result.Checkbox2Value,
		PermissionMode:           defaultPermissionMode(result.SelectValue),
		Fullscreen:               result.Checkbox3Value,
		Chrome:                   result.Checkbox4Value,
	}
	a.config.UI.LastIsolated = launch.Isolated
	a.config.UI.LastAllowUnsandboxedCommands = launch.AllowUnsandboxedCommands
	a.config.UI.LastPermissionMode = launch.PermissionMode
	a.config.UI.LastFullscreen = launch.Fullscreen
	a.config.UI.LastChrome = launch.Chrome
	_ = a.config.SaveUISettings()
	return func() tea.Msg { return launch }
}
