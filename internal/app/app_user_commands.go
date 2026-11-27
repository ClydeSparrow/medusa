package app

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/Skowt/medusa/internal/config"
	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/messages"
	"github.com/Skowt/medusa/internal/ui/common"
)

// DialogRunCommand is the picker opened by the RunCommand prefix key.
const DialogRunCommand = "run_command"

const noCommandsMessage = `No commands configured. Add "commands": [{"name": "lazygit", "command": "lazygit", "key": "G"}] to %s`

// tabDigitKeys are the prefix keys that jump to tab N (handlePrefixCommand).
var tabDigitKeys = []string{"1", "2", "3", "4", "5", "6", "7", "8", "9"}

// reservedPrefixKeys lists every key handlePrefixCommand already answers to.
// A user command bound to one of them could never run.
func reservedPrefixKeys(km KeyMap) map[string]bool {
	reserved := map[string]bool{"esc": true}
	for _, binding := range []interface{ Keys() []string }{
		km.Prefix, km.Quit, km.MoveLeft, km.MoveRight, km.MoveUp, km.MoveDown,
		km.NextTab, km.PrevTab, km.CloseTab, km.RestartTab, km.CleanupTmux,
		km.NewAgentTab, km.NewTerminalTab, km.RunScript, km.RunCommand,
		km.Help, km.Monitor, km.GlobalPerms, km.Checks,
	} {
		for _, k := range binding.Keys() {
			reserved[k] = true
		}
	}
	for _, k := range tabDigitKeys {
		reserved[k] = true
	}
	return reserved
}

// usableUserCommands drops the key of every command bound to a built-in prefix
// key, returning a warning for each. The command stays in the picker.
func usableUserCommands(commands []config.UserCommand, reserved map[string]bool) ([]config.UserCommand, []string) {
	usable := make([]config.UserCommand, 0, len(commands))
	var warnings []string
	for _, uc := range commands {
		if uc.Key != "" && reserved[uc.Key] {
			warnings = append(warnings, fmt.Sprintf("command %q has no key: Ctrl-a %s is built in; run it from the Ctrl-a c picker", uc.Name, uc.Key))
			uc.Key = ""
		}
		usable = append(usable, uc)
	}
	return usable, warnings
}

// loadUserCommands takes the config's commands and the warnings to show once
// at startup. The ticket_launch warnings ride on the same toast.
func (a *App) loadUserCommands() {
	usable, warnings := usableUserCommands(a.config.Commands, reservedPrefixKeys(a.keymap))
	a.userCommands = usable
	a.userCommandWarnings = append(append([]string(nil), a.config.CommandWarnings...), warnings...)
	a.userCommandWarnings = append(a.userCommandWarnings, a.config.TicketLaunchWarnings...)
}

func (a *App) userCommandWarningToast() tea.Cmd {
	if len(a.userCommandWarnings) == 0 {
		return nil
	}
	return a.toast.ShowWarning("config.json: " + strings.Join(a.userCommandWarnings, "; "))
}

// userCommandForKey returns the command bound to a key pressed after the prefix.
func (a *App) userCommandForKey(pressed string) (config.UserCommand, bool) {
	for _, uc := range a.userCommands {
		if uc.Key != "" && uc.Key == pressed {
			return uc, true
		}
	}
	return config.UserCommand{}, false
}

// commandWorkspace returns the workspace a command would run in, or a toast
// saying why none can run. The dashboard's selected row is activeWorkspace.
func (a *App) commandWorkspace() (*data.Workspace, tea.Cmd) {
	switch {
	case len(a.userCommands) == 0:
		return nil, a.toast.ShowInfo(fmt.Sprintf(noCommandsMessage, a.configPath()))
	case a.activeWorkspace == nil:
		return nil, a.toast.ShowInfo("Select a workspace to run a command in")
	case a.activeWorkspace.Archived():
		return nil, a.toast.ShowInfo("Commands cannot run in an archived workspace")
	case !a.tmuxAvailable:
		return nil, a.toast.ShowError("tmux required to run commands. " + a.tmuxInstallHint)
	}
	return a.activeWorkspace, nil
}

func (a *App) configPath() string {
	if a.config == nil || a.config.Paths == nil {
		return "~/.medusa/config.json"
	}
	return a.config.Paths.ConfigPath
}

// openCommandPicker shows the command list for the active workspace. The
// workspace is kept by ID: the user may take a while to choose, and a
// workspace reload in between swaps every pointer.
func (a *App) openCommandPicker() tea.Cmd {
	ws, refusal := a.commandWorkspace()
	if ws == nil {
		return refusal
	}
	options := make([]string, len(a.userCommands))
	hints := make([]string, len(a.userCommands))
	for i, uc := range a.userCommands {
		options[i] = uc.Name + "  —  " + uc.Command
		hints[i] = commandHint(uc)
	}
	a.commandPickerWorkspaceID = string(ws.ID())
	a.dialog = common.NewSelectDialog(DialogRunCommand, "Run Command", "Opens in a new tab of "+ws.Name, options).
		SetVerticalLayout(true).
		SetOptionHints(hints)
	a.dialog.SetSize(a.width, a.height)
	a.dialog.SetShowKeymapHints(a.config.UI.ShowKeymapHints)
	a.dialog.Show()
	return nil
}

func commandHint(uc config.UserCommand) string {
	exit := "The tab closes when the command exits."
	if uc.KeepOpen {
		exit = "The tab stays open after the command exits."
	}
	if uc.Key == "" {
		return exit
	}
	return fmt.Sprintf("%s Ctrl-a %s runs it directly.", exit, uc.Key)
}

// handleRunCommandResult runs the chosen command in the workspace the picker
// was opened for.
func (a *App) handleRunCommandResult(index int) tea.Cmd {
	wsID := a.commandPickerWorkspaceID
	a.commandPickerWorkspaceID = ""
	if index < 0 || index >= len(a.userCommands) {
		return nil
	}
	ws := a.findWorkspaceByID(wsID)
	if ws == nil {
		return a.toast.ShowWarning("The workspace was removed before the command could start")
	}
	return a.launchUserCommand(ws, a.userCommands[index])
}

// runUserCommandKey starts a command from its own prefix key.
func (a *App) runUserCommandKey(uc config.UserCommand) tea.Cmd {
	ws, refusal := a.commandWorkspace()
	if ws == nil {
		return refusal
	}
	return a.launchUserCommand(ws, uc)
}

// launchUserCommand opens uc in a new tab of ws through the run-script path,
// with the env run scripts get.
func (a *App) launchUserCommand(ws *data.Workspace, uc config.UserCommand) tea.Cmd {
	launch := messages.LaunchScript{
		Workspace:   ws,
		Command:     uc.Command,
		DisplayName: uc.Name,
		Env:         a.scripts.CommandEnv(ws),
		UserCommand: true,
		CloseOnExit: !uc.KeepOpen,
	}
	return func() tea.Msg { return launch }
}
