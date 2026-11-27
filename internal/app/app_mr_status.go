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
	"github.com/Skowt/medusa/internal/ui/dashboard"
)

// mrStatusFirstDelay is how soon after startup the first MR/CI pass runs; the
// rest follow every mergePollInterval.
const mrStatusFirstDelay = 10 * time.Second

// mrChecksState is the App's MR/CI state (app_mr_status.go, app_checks*.go).
type mrChecksState struct {
	pollInFlight bool
	overlay      *checks.Overlay
	pending      pendingPaste
	paster       agentPaster // nil means the center pane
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
	a.mrChecks.pollInFlight = true
	return []tea.Cmd{fetchMRStatus(a.mrCandidates()), rearm}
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
// no upstream is skipped: it cannot have an MR yet.
func fetchMRStatus(candidates []mrCandidate) tea.Cmd {
	return func() tea.Msg {
		result := mrStatusResult{checks: map[data.WorkspaceID][]git.RepoChecks{}}
		for _, c := range candidates {
			result.checks[c.id] = fetchRepoChecks(c.repos, false)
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

// handleMRStatusResult re-resolves every workspace by ID and replaces the
// dashboard's badges, so a workspace whose MR closed loses its badge.
func (a *App) handleMRStatusResult(msg mrStatusResult) {
	a.mrChecks.pollInFlight = false
	badges := map[string]dashboard.MRBadge{}
	for id, repos := range msg.checks {
		if a.findWorkspaceByID(string(id)) == nil {
			continue
		}
		if badge, ok := mrBadge(repos); ok {
			badges[string(id)] = badge
		}
	}
	if a.dashboard != nil {
		a.dashboard.SetMRBadges(badges)
	}
}

// mrBadge summarises a workspace's repos as its worst state.
func mrBadge(repos []git.RepoChecks) (dashboard.MRBadge, bool) {
	worst, count, ok := git.WorstChecks(repos)
	if !ok {
		return dashboard.MRBadge{}, false
	}
	badge := dashboard.MRBadge{State: worst.State, More: count - 1}
	if worst.MR != nil {
		badge.IID = worst.MR.IID
	}
	return badge, true
}
