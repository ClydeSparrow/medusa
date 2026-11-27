package app

import (
	"path/filepath"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/git"
	"github.com/Skowt/medusa/internal/logging"
	"github.com/Skowt/medusa/internal/ui/checks"
	"github.com/Skowt/medusa/internal/ui/common"
	"github.com/Skowt/medusa/internal/ui/mrmonitor"
)

// mrStatusFirstDelay is how soon after startup the first MR/CI pass runs; the
// rest follow every mergePollInterval.
const mrStatusFirstDelay = 10 * time.Second

// mrChecksState is the App's MR/CI state (app_mr_status.go, app_checks*.go).
type mrChecksState struct {
	pollInFlight bool
	passQueued   bool // a refresh asked for while a pass was in flight
	overlay      *checks.Overlay
	monitor      *mrmonitor.Model
	pending      pendingPaste
	paster       agentPaster // nil means the center pane
	// cache is the last pass's result per workspace; polledAt is when it
	// arrived (zero before the first pass).
	cache    map[data.WorkspaceID][]git.RepoChecks
	polledAt time.Time
}

// mrStatusTick triggers an MR/CI pass. Like mergePollTick it stays in app.
type mrStatusTick struct{}

// mrStatusResult carries one pass's results keyed by workspace ID, never by
// pointer: the pass is slow and a reload in between swaps every pointer.
type mrStatusResult struct {
	checks map[data.WorkspaceID][]git.RepoChecks
}

// mrRepo is the snapshot one repo's lookup needs, read on the UI thread.
type mrRepo struct {
	name, dir, branch string
}

type mrCandidate struct {
	id    data.WorkspaceID
	repos []mrRepo
}

// startMRStatusPoller schedules the next pass. Without glab the feature stays
// silent: no pass, no badge.
func (a *App) startMRStatusPoller(delay time.Duration) tea.Cmd {
	if !git.GlabAvailable() {
		return nil
	}
	return common.SafeTick(delay, func(time.Time) tea.Msg { return mrStatusTick{} })
}

// handleMRStatusTick starts a pass unless the previous one is still running,
// and rearms the ticker either way.
func (a *App) handleMRStatusTick() []tea.Cmd {
	rearm := a.startMRStatusPoller(mergePollInterval)
	if a.mrChecks.pollInFlight {
		return []tea.Cmd{rearm}
	}
	return []tea.Cmd{a.startMRPass(), rearm}
}

// mrCandidates lists every pollable workspace with one entry per repo.
func (a *App) mrCandidates() []mrCandidate {
	var candidates []mrCandidate
	for _, ws := range a.allWorkspaces {
		if pollableBranch(ws) {
			candidates = append(candidates, mrCandidate{id: ws.ID(), repos: workspaceMRRepos(ws)})
		}
	}
	return candidates
}

// workspaceMRRepos pairs each worktree with its repo's name. glab runs in the
// worktree, which has the branch checked out and the repo's remotes.
func workspaceMRRepos(ws *data.Workspace) []mrRepo {
	repos := make([]mrRepo, 0, len(ws.Worktrees))
	for i, wt := range ws.Worktrees {
		name := filepath.Base(wt.Root)
		if i < len(ws.Repos) {
			name = ws.Repos[i].Name
		}
		repos = append(repos, mrRepo{name: name, dir: wt.Root, branch: wt.Branch})
	}
	return repos
}

// fetchMRStatus runs the lookups off the UI thread. A repo whose branch has
// no upstream is skipped: it cannot have an MR yet. withThreads adds one
// `mr view` per open MR; it is set only while the monitor is open.
func fetchMRStatus(candidates []mrCandidate, withThreads bool) tea.Cmd {
	return func() tea.Msg {
		result := mrStatusResult{checks: map[data.WorkspaceID][]git.RepoChecks{}}
		for _, c := range candidates {
			result.checks[c.id] = fetchRepoChecks(c.repos, withThreads)
		}
		return result
	}
}

func fetchRepoChecks(repos []mrRepo, withThreads bool) []git.RepoChecks {
	var checks []git.RepoChecks
	for _, r := range repos {
		if !git.HasUpstream(r.dir, r.branch) {
			continue
		}
		rc := git.FetchRepoChecks(r.name, r.dir, r.branch, withThreads)
		if rc.Err != nil {
			logging.Debug("MR status: %s on %s: %v", r.name, r.branch, rc.Err)
		}
		checks = append(checks, rc)
	}
	return checks
}

// handleMRStatusResult replaces the cache whole, keeping only workspaces that
// still exist, so a workspace whose MR closed drops out of the monitor. A
// refresh queued behind this pass starts now.
func (a *App) handleMRStatusResult(msg mrStatusResult) tea.Cmd {
	a.mrChecks.pollInFlight = false
	cache := make(map[data.WorkspaceID][]git.RepoChecks, len(msg.checks))
	for id, repos := range msg.checks {
		if a.findWorkspaceByID(string(id)) != nil {
			cache[id] = repos
		}
	}
	a.mrChecks.cache = cache
	a.mrChecks.polledAt = time.Now()
	var next tea.Cmd
	if a.mrChecks.passQueued {
		a.mrChecks.passQueued = false
		next = a.startMRPass()
	}
	a.refreshMRMonitor()
	return next
}
