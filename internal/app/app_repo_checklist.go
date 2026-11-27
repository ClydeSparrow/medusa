package app

import (
	"os"
	"path/filepath"

	tea "charm.land/bubbletea/v2"

	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/logging"
	"github.com/Skowt/medusa/internal/repoindex"
	"github.com/Skowt/medusa/internal/ui/repolist"
	"github.com/Skowt/medusa/internal/ui/ticketlaunch"
)

// launchState holds the repo checklist overlay and the ticket dialog.
type launchState struct {
	repoOverlay *repolist.Overlay
	ticket      *ticketlaunch.Dialog
	// prompts holds a ticket launch's first prompt by workspace name until
	// that workspace's first agent tab launches; takeFirstPrompt removes it.
	prompts map[string]string
}

// repoScanResult is the checklist data, built off the UI thread.
type repoScanResult struct {
	repos   []repoindex.Repo
	presets []repolist.Preset
}

// repoRoots returns the configured roots, or nil without ticket_launch.
func (a *App) repoRoots() []string {
	if a.config == nil || a.config.TicketLaunch == nil {
		return nil
	}
	return a.config.TicketLaunch.RepoRoots
}

// showRepoFilePicker opens the "Select repos" step of a new workspace: the
// checklist when repo roots are configured, else the file browser. The
// returned command scans the roots.
func (a *App) showRepoFilePicker() tea.Cmd {
	if len(a.repoRoots()) == 0 {
		a.showRepoFileBrowser()
		return nil
	}
	logging.Info("Showing repo checklist")
	a.launch.repoOverlay = repolist.NewOverlay()
	a.launch.repoOverlay.SetSize(a.width, a.height)
	a.launch.repoOverlay.SetShowKeymapHints(a.config.UI.ShowKeymapHints)
	return a.scanReposCmd()
}

// scanReposCmd discovers and ranks repos in a tea.Cmd. Usage comes from every
// registry workspace (archived included) plus the recents, whose combinations
// also become the presets. Only paths cross into the command, never a
// workspace pointer.
func (a *App) scanReposCmd() tea.Cmd {
	roots := append([]string(nil), a.repoRoots()...)
	var repoSets [][]string
	for _, ws := range a.allWorkspaces {
		repoSets = append(repoSets, repoPaths(ws.Repos))
	}
	recents := a.recents
	return func() tea.Msg {
		var presets []repolist.Preset
		if recents != nil {
			entries, _ := recents.List()
			for _, entry := range entries {
				repoSets = append(repoSets, repoPaths(entry.Repos))
				presets = append(presets, repolist.Preset{Paths: repoPaths(entry.Repos), Label: formatRecentLabel(entry.Repos)})
			}
		}
		return repoScanResult{repos: repoindex.Scan(roots, repoSets), presets: presets}
	}
}

func repoPaths(repos []data.RepoRef) []string {
	paths := make([]string, len(repos))
	for i, r := range repos {
		paths[i] = r.Path
	}
	return paths
}

func repoRefs(paths []string) []data.RepoRef {
	repos := make([]data.RepoRef, len(paths))
	for i, p := range paths {
		repos[i] = data.RepoRef{Path: p, Name: filepath.Base(p)}
	}
	return repos
}

// handleRepoScanResult feeds whichever checklist is waiting for it.
func (a *App) handleRepoScanResult(msg repoScanResult) {
	if a.launch.repoOverlay.Visible() {
		a.launch.repoOverlay.SetPresets(msg.presets)
		a.launch.repoOverlay.SetRepos(msg.repos)
	}
	if a.launch.ticket.Visible() {
		a.launch.ticket.SetRepos(msg.repos, msg.presets)
	}
}

// routeRepoOverlayInput gives the checklist overlay every key while it is up.
func (a *App) routeRepoOverlayInput(msg tea.Msg) bool {
	if !a.launch.repoOverlay.Visible() {
		return false
	}
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		a.applyRepoOverlayAction(a.launch.repoOverlay.Update(msg))
	case tea.MouseClickMsg, tea.MouseWheelMsg, tea.PasteMsg:
	default:
		return false
	}
	return true
}

func (a *App) applyRepoOverlayAction(action repolist.Action) {
	switch action.Kind {
	case repolist.ActionSubmit:
		a.showNameWorkspaceDialog(repoRefs(action.Paths))
	case repolist.ActionBrowse:
		a.showRepoFileBrowser()
	}
}

// userHome is the file browser's starting directory.
func userHome() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "/"
	}
	return home
}
