package app

import (
	tea "charm.land/bubbletea/v2"

	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/git"
	"github.com/Skowt/medusa/internal/ui/mrmonitor"
)

func (a *App) mrMonitorVisible() bool { return a.mrChecks.monitor.Visible() }

// toggleMRMonitor opens the full-screen MR & CI monitor, or closes it.
func (a *App) toggleMRMonitor() tea.Cmd {
	if a.mrMonitorVisible() {
		a.mrChecks.monitor.Hide()
		return nil
	}
	if !git.GlabAvailable() {
		return a.toast.ShowInfo("The MR & CI monitor needs the glab CLI")
	}
	if a.mrChecks.monitor == nil {
		a.mrChecks.monitor = mrmonitor.New()
	}
	m := a.mrChecks.monitor
	m.SetSize(a.width, a.height)
	m.SetShowKeymapHints(a.config == nil || a.config.UI.ShowKeymapHints)
	m.Show()
	a.refreshMRMonitor()
	return a.startMRPass()
}

// startMRPass runs a pass now, or queues one behind the pass in flight. While
// the monitor is open a pass also fetches thread counts.
func (a *App) startMRPass() tea.Cmd {
	if a.mrChecks.pollInFlight {
		a.mrChecks.passQueued = true
		return nil
	}
	a.mrChecks.pollInFlight = true
	if a.mrMonitorVisible() {
		a.mrChecks.monitor.SetRefreshing(true)
	}
	return fetchMRStatus(a.mrCandidates(), a.mrMonitorVisible())
}

// refreshMRMonitor rebuilds the monitor's lines from the cache.
func (a *App) refreshMRMonitor() {
	if !a.mrMonitorVisible() {
		return
	}
	a.mrChecks.monitor.SetRefreshing(a.mrChecks.pollInFlight)
	a.mrChecks.monitor.SetData(a.mrMonitorWorkspaces(), a.mrChecks.polledAt)
}

// mrMonitorWorkspaces lists live workspaces in dashboard order, each repo
// paired with its cached MRs. A repo with no cache entry shows no MR.
func (a *App) mrMonitorWorkspaces() []mrmonitor.Workspace {
	if a.dashboard == nil {
		return nil
	}
	var out []mrmonitor.Workspace
	for _, ws := range a.dashboard.LiveWorkspaces() {
		out = append(out, mrmonitor.Workspace{ID: string(ws.ID()), Name: ws.Name, Repos: a.cachedRepoStatus(ws)})
	}
	return out
}

func (a *App) cachedRepoStatus(ws *data.Workspace) []mrmonitor.RepoStatus {
	cached := a.mrChecks.cache[ws.ID()]
	var repos []mrmonitor.RepoStatus
	for _, r := range workspaceMRRepos(ws) {
		status := mrmonitor.RepoStatus{Name: r.name}
		for _, rc := range cached {
			if rc.Repo == r.name {
				status.MRs = append(status.MRs, rc)
			}
		}
		repos = append(repos, status)
	}
	return repos
}

// handleMRMonitorKey runs a key through the monitor and acts on it. Enter
// and `s` go through the checks overlay, limited to the selected MR, so its
// preview and paste-only rules apply unchanged.
func (a *App) handleMRMonitorKey(msg tea.KeyPressMsg) tea.Cmd {
	action := a.mrChecks.monitor.Update(msg)
	switch action.Kind {
	case mrmonitor.ActionRefresh:
		return a.startMRPass()
	case mrmonitor.ActionOpenChecks:
		return a.openChecksForMR(action.WorkspaceID, action.Repo, actionIID(action))
	case mrmonitor.ActionSendJob:
		open := a.openChecksForMR(action.WorkspaceID, action.Repo, actionIID(action))
		if !a.checksOverlayVisible() {
			return open
		}
		return tea.Batch(open, a.runChecksAction(a.mrChecks.overlay.SendFailedJob()))
	case mrmonitor.ActionOpenMR:
		return openURL(action.Checks.MR.WebURL)
	case mrmonitor.ActionPinMR:
		return a.showPinMRDialog(action.WorkspaceID, action.Repo)
	case mrmonitor.ActionUnpinMR:
		return a.unpinMR(action.WorkspaceID, action.Repo, actionIID(action))
	}
	return nil
}

func actionIID(action mrmonitor.Action) int {
	if action.Checks == nil || action.Checks.MR == nil {
		return 0
	}
	return action.Checks.MR.IID
}

// routeMRMonitorInput gives the full-screen monitor every key, click, wheel
// and paste while it is up, so none reach the panes under it.
func (a *App) routeMRMonitorInput(msg tea.Msg, cmds *[]tea.Cmd) bool {
	if !a.mrMonitorVisible() {
		return false
	}
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		*cmds = append(*cmds, a.handleMRMonitorKey(msg))
	case tea.MouseClickMsg:
		a.mrChecks.monitor.Click(msg.Y)
	case tea.MouseWheelMsg, tea.MouseMotionMsg, tea.MouseReleaseMsg, tea.PasteMsg:
	default:
		return false
	}
	return true
}
