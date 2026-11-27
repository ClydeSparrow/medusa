package app

import (
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/Skowt/medusa/internal/config"
	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/messages"
	"github.com/Skowt/medusa/internal/process"
	"github.com/Skowt/medusa/internal/ui/common"
)

func newCommandTestApp(t *testing.T, commands ...config.UserCommand) (*App, *data.Workspace) {
	t.Helper()
	tmp := t.TempDir()
	root := filepath.Join(tmp, "ws")
	ws := data.NewWorkspace("ws", "ws", "main", filepath.Join(tmp, "repo"), root)
	a := &App{
		config:          &config.Config{Paths: &config.Paths{ConfigPath: filepath.Join(tmp, "config.json")}, Commands: commands},
		keymap:          DefaultKeyMap(),
		toast:           common.NewToastModel(),
		scripts:         process.NewScriptRunner(6200, 10),
		allWorkspaces:   []*data.Workspace{ws},
		activeWorkspace: ws,
		tmuxAvailable:   true,
	}
	a.loadUserCommands()
	return a, ws
}

func prefixKey(r rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: r, Text: string(r)}
}

func launchFrom(t *testing.T, cmd tea.Cmd) messages.LaunchScript {
	t.Helper()
	if cmd == nil {
		t.Fatal("expected a command, got nil")
	}
	launch, ok := cmd().(messages.LaunchScript)
	if !ok {
		t.Fatalf("expected LaunchScript, got %T", cmd())
	}
	return launch
}

// Breaks if the picker key opens an empty picker instead of explaining the
// config when no commands are configured.
func TestShouldExplainConfigWhenPickerKeyHasNoCommands(t *testing.T) {
	a, _ := newCommandTestApp(t)

	handled, _ := a.handlePrefixCommand(prefixKey('c'))

	if !handled || a.dialog != nil {
		t.Fatalf("handled=%v dialog=%v; want handled with no picker", handled, a.dialog)
	}
	if view := a.toast.View(200); !strings.Contains(view, "config.json") {
		t.Fatalf("toast should point at config.json, got %q", view)
	}
}

// Breaks if a picked command runs outside the workspace it was picked for, or
// without the env run scripts get, or ignores keep_open — or if App.Update
// stops routing the picker's DialogResult to handleDialogResult, which once
// dropped every pick on the floor.
func TestShouldLaunchPickedCommandInWorkspaceRootWithRunScriptEnv(t *testing.T) {
	a, ws := newCommandTestApp(t,
		config.UserCommand{Name: "lazygit", Command: "lazygit"},
		config.UserCommand{Name: "tests", Command: "make test-race", KeepOpen: true},
	)
	if _, cmd := a.handlePrefixCommand(prefixKey('c')); cmd != nil || a.dialog == nil {
		t.Fatalf("picker key should open the picker")
	}

	_, cmd := a.Update(common.DialogResult{ID: DialogRunCommand, Confirmed: true, Index: 1})
	launch := launchFrom(t, cmd)

	if launch.Workspace.Root() != ws.Root() || launch.Command != "make test-race" {
		t.Fatalf("launch = %+v, want make test-race in %s", launch, ws.Root())
	}
	if launch.Env["MEDUSA_WORKSPACE_ROOT"] != ws.Root() || launch.Env["ROOT_WORKSPACE_PATH"] == "" || launch.Env["WORKSPACE_PORT"] == "" {
		t.Fatalf("env misses run-script vars: %v", launch.Env)
	}
	if !launch.UserCommand || launch.CloseOnExit {
		t.Fatalf("keep_open command: UserCommand=%v CloseOnExit=%v, want true/false", launch.UserCommand, launch.CloseOnExit)
	}
}

// Breaks if a command's own key stops starting it after the prefix.
func TestShouldStartCommandFromItsOwnPrefixKey(t *testing.T) {
	a, _ := newCommandTestApp(t, config.UserCommand{Name: "lazygit", Command: "lazygit", Key: "G"})

	handled, cmd := a.handlePrefixCommand(prefixKey('G'))

	launch := launchFrom(t, cmd)
	if !handled || launch.Command != "lazygit" || !launch.CloseOnExit {
		t.Fatalf("handled=%v launch=%+v; want lazygit closing on exit", handled, launch)
	}
}

// Breaks if a command bound to a built-in prefix key is dropped from the
// picker, keeps a key that could never run it, or gives the user no hint why.
func TestShouldDropOnlyTheKeyOfCommandBoundToBuiltInPrefixKey(t *testing.T) {
	a, _ := newCommandTestApp(t,
		config.UserCommand{Name: "lazygit", Command: "lazygit", Key: "g"},
		config.UserCommand{Name: "tests", Command: "make test"},
	)

	if len(a.userCommands) != 2 || a.userCommands[0].Name != "lazygit" || a.userCommands[0].Key != "" {
		t.Fatalf("userCommands = %+v, want lazygit without its key, then tests", a.userCommands)
	}
	if len(a.userCommandWarnings) != 1 || !strings.Contains(a.userCommandWarnings[0], "lazygit") {
		t.Fatalf("warnings = %q, want one naming lazygit", a.userCommandWarnings)
	}
}
