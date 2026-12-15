package app

import (
	tea "charm.land/bubbletea/v2"

	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/messages"
	"github.com/Skowt/medusa/internal/ui/common"
)

// chromeDescription explains the New Claude Tab dialog's Chrome checkbox.
const chromeDescription = "Launches Claude with Claude in Chrome (--chrome) so it can drive your browser. " +
	"Off passes --no-chrome. Adds tools to every session's context."

// configureChromeField adds the Chrome checkbox to the Claude fields of the
// New Tab dialog. It is checkbox 3: the sandbox pair holds 1 and 2.
func (a *App) configureChromeField() {
	a.dialog.SetCheckbox3("Chrome", a.config.UI.LastChrome)
	a.dialog.SetCheckboxDescription(3, chromeDescription)
}

// applyChromeChoice copies the Chrome checkbox onto a Claude launch and saves
// it as the next dialog's default. The caller saves the settings file.
func (a *App) applyChromeChoice(launch *messages.LaunchAgent, result common.DialogResult) {
	launch.Chrome = result.Checkbox3Value
	a.config.UI.LastChrome = launch.Chrome
}

// autoLaunchCmd starts the first agent of a freshly activated workspace. A
// ticket launch's first prompt is a Claude skill, so it always opens Claude.
func (a *App) autoLaunchCmd(ws *data.Workspace, firstPrompt string) tea.Cmd {
	assistant := a.stickyAssistant(ws)
	if firstPrompt != "" {
		assistant = assistantClaude
	}
	launch := a.lastUsedLaunch(ws, assistant)
	launch.FirstPrompt = firstPrompt
	return func() tea.Msg { return launch }
}
