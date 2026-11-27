package app

import (
	"path/filepath"

	tea "charm.land/bubbletea/v2"

	"github.com/Skowt/medusa/internal/config"
	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/messages"
	"github.com/Skowt/medusa/internal/ui/common"
)

// DialogRunCommandRepo picks the repo a user command runs in, for a
// multi-repo workspace whose root is not a git repo.
const DialogRunCommandRepo = "run_command_repo"

const (
	workspaceRootOption = "workspace root"
	envRepoPath         = "MEDUSA_REPO_PATH"
	envRepoName         = "MEDUSA_REPO_NAME"
	tabNameRepoSep      = " · "
)

// commandPickerState spans the command picker and the repo picker. It holds
// the workspace by ID and each repo by worktree root, never pointers: a
// workspace reload while a dialog is open swaps every pointer.
type commandPickerState struct {
	workspaceID string
	command     config.UserCommand
	repoRoots   []string // worktree root per repo-picker option; "" = workspace root
}

// commandRepo is the repo a command runs in. The zero value is the workspace
// root.
type commandRepo struct {
	name   string
	branch string
	root   string // worktree root
}

func workspaceRepos(ws *data.Workspace) []commandRepo {
	repos := make([]commandRepo, 0, len(ws.Worktrees))
	for i, wt := range ws.Worktrees {
		name := filepath.Base(wt.Root)
		if i < len(ws.Repos) && ws.Repos[i].Name != "" {
			name = ws.Repos[i].Name
		}
		repos = append(repos, commandRepo{name: name, branch: wt.Branch, root: wt.Root})
	}
	return repos
}

// repoByRoot re-resolves a picked repo in the current workspace. An empty
// root is the workspace root and always resolves.
func repoByRoot(ws *data.Workspace, root string) (commandRepo, bool) {
	if root == "" {
		return commandRepo{}, true
	}
	for _, repo := range workspaceRepos(ws) {
		if repo.root == root {
			return repo, true
		}
	}
	return commandRepo{}, false
}

// chooseCommandRepo runs uc in a single-repo workspace's only repo, and asks
// which repo first in a multi-repo one.
func (a *App) chooseCommandRepo(ws *data.Workspace, uc config.UserCommand) tea.Cmd {
	if ws.IsMultiRepo() {
		return a.openCommandRepoPicker(ws, uc)
	}
	var repo commandRepo
	if repos := workspaceRepos(ws); len(repos) > 0 {
		repo = repos[0]
	}
	return a.launchUserCommand(ws, uc, repo)
}

func (a *App) openCommandRepoPicker(ws *data.Workspace, uc config.UserCommand) tea.Cmd {
	repos := workspaceRepos(ws)
	options := make([]string, 0, len(repos)+1)
	roots := make([]string, 0, len(repos)+1)
	for _, repo := range repos {
		options = append(options, repo.name+"  —  "+repo.branch)
		roots = append(roots, repo.root)
	}
	options = append(options, workspaceRootOption)
	roots = append(roots, "")
	a.commandPicker = commandPickerState{workspaceID: string(ws.ID()), command: uc, repoRoots: roots}
	a.dialog = common.NewSelectDialog(DialogRunCommandRepo, "Run "+uc.Name+" in", ws.Name+" spans several repos", options).
		SetVerticalLayout(true)
	a.dialog.SetSize(a.width, a.height)
	a.dialog.SetShowKeymapHints(a.config.UI.ShowKeymapHints)
	a.dialog.Show()
	return nil
}

// handleRunCommandRepoResult runs the pending command in the picked repo,
// re-resolving both the workspace and the repo first.
func (a *App) handleRunCommandRepoResult(index int) tea.Cmd {
	picker := a.commandPicker
	a.commandPicker = commandPickerState{}
	if index < 0 || index >= len(picker.repoRoots) {
		return nil
	}
	ws := a.findWorkspaceByID(picker.workspaceID)
	if ws == nil {
		return a.toast.ShowWarning("The workspace was removed before the command could start")
	}
	repo, ok := repoByRoot(ws, picker.repoRoots[index])
	if !ok {
		return a.toast.ShowWarning("The repo left the workspace before the command could start")
	}
	return a.launchUserCommand(ws, picker.command, repo)
}

// launchUserCommand opens uc in a new tab of ws through the run-script path,
// with the env run scripts get plus the chosen repo's path and name.
func (a *App) launchUserCommand(ws *data.Workspace, uc config.UserCommand, repo commandRepo) tea.Cmd {
	env := a.scripts.CommandEnv(ws)
	env[envRepoPath] = repo.root
	env[envRepoName] = repo.name
	launch := messages.LaunchScript{
		Workspace:   ws,
		Command:     uc.Command,
		DisplayName: uc.Name,
		Env:         env,
		UserCommand: true,
		CloseOnExit: !uc.KeepOpen,
	}
	if repo.root != "" && repo.root != ws.Root() {
		launch.Dir = repo.root
		launch.DisplayName = uc.Name + tabNameRepoSep + repo.name
	}
	return func() tea.Msg { return launch }
}
