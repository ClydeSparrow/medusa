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
	if launch.Dir != "" || launch.Env["MEDUSA_REPO_PATH"] != ws.Root() || launch.Env["MEDUSA_REPO_NAME"] != "repo" {
		t.Fatalf("single repo: dir=%q env=%v, want no dir override and the repo's path and name", launch.Dir, launch.Env)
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

func newMultiRepoCommandTestApp(t *testing.T, commands ...config.UserCommand) (*App, *data.Workspace) {
	t.Helper()
	a, single := newCommandTestApp(t, commands...)
	umbrella := filepath.Dir(single.Root())
	ws := data.NewMultiRepoWorkspace("PE-1",
		[]data.RepoRef{{Name: "medusa", Path: "/src/medusa"}, {Name: "offer", Path: "/src/offer"}},
		[]data.WorktreeRef{
			{Branch: "PE-1", Base: "main", Root: filepath.Join(umbrella, "PE-1", "medusa")},
			{Branch: "PE-1", Base: "main", Root: filepath.Join(umbrella, "PE-1", "offer")},
		})
	a.allWorkspaces = []*data.Workspace{ws}
	a.activeWorkspace = ws
	a.width, a.height = 120, 40
	return a, ws
}

// Breaks caught: a multi-repo command running straight in the umbrella root
// (not a git repo) instead of asking which repo, the repo picker's result not
// routed through App.Update, or the picked repo not becoming cwd, tab name
// and env.
func TestShouldRunMultiRepoCommandInPickedRepo(t *testing.T) {
	tests := []struct {
		name            string
		repoIndex       int
		expected_output messages.LaunchScript
	}{
		{name: "repo", repoIndex: 1, expected_output: messages.LaunchScript{DisplayName: "pipeline · offer", Dir: "offer"}},
		{name: "workspace root", repoIndex: 2, expected_output: messages.LaunchScript{DisplayName: "pipeline"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, ws := newMultiRepoCommandTestApp(t, config.UserCommand{Name: "pipeline", Command: "glab ci view"})
			a.handlePrefixCommand(prefixKey('c'))
			if _, cmd := a.Update(common.DialogResult{ID: DialogRunCommand, Confirmed: true, Index: 0}); cmd != nil {
				t.Fatalf("multi-repo pick should open the repo picker, not launch")
			}
			if view := a.dialog.View(); !strings.Contains(view, "offer  —  PE-1") || !strings.Contains(view, workspaceRootOption) {
				t.Fatalf("repo picker should list repos with branch and the workspace root, got:\n%s", view)
			}

			_, cmd := a.Update(common.DialogResult{ID: DialogRunCommandRepo, Confirmed: true, Index: tt.repoIndex})
			launch := launchFrom(t, cmd)

			wantDir, wantName := "", ""
			if tt.expected_output.Dir != "" {
				wantDir, wantName = filepath.Join(ws.Root(), tt.expected_output.Dir), tt.expected_output.Dir
			}
			if launch.Dir != wantDir || launch.DisplayName != tt.expected_output.DisplayName || launch.Command != "glab ci view" {
				t.Fatalf("launch dir=%q name=%q cmd=%q, want dir=%q name=%q", launch.Dir, launch.DisplayName, launch.Command, wantDir, tt.expected_output.DisplayName)
			}
			if launch.Env["MEDUSA_REPO_PATH"] != wantDir || launch.Env["MEDUSA_REPO_NAME"] != wantName || launch.Env["ROOT_WORKSPACE_PATH"] == "" {
				t.Fatalf("env = %v, want repo path %q name %q plus run-script vars", launch.Env, wantDir, wantName)
			}
		})
	}
}

// Breaks caught: a command's own key in a multi-repo workspace bypassing the
// repo picker.
func TestShouldAskForRepoWhenMultiRepoCommandStartsFromItsKey(t *testing.T) {
	a, _ := newMultiRepoCommandTestApp(t, config.UserCommand{Name: "pipeline", Command: "glab ci view", Key: "P"})

	handled, cmd := a.handlePrefixCommand(prefixKey('P'))

	if !handled || cmd != nil || a.dialog == nil || !a.dialog.Visible() || !strings.Contains(a.dialog.View(), "Run pipeline in") {
		t.Fatalf("handled=%v cmd=%v; want the repo picker open", handled, cmd != nil)
	}
}
