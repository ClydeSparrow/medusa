package app

import (
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/git"
	"github.com/Skowt/medusa/internal/journal"
	"github.com/Skowt/medusa/internal/logging"
	"github.com/Skowt/medusa/internal/messages"
	"github.com/Skowt/medusa/internal/ui/common"
)

// mergePollInterval is how often every live workspace is checked for a merged
// branch. A pass shells out to git (and possibly the network) once per
// workspace, so it is deliberately far slower than the git-status ticker.
const mergePollInterval = 3 * time.Minute

// mergePollTick triggers a merge-detection pass. It stays in this package
// because nothing outside app schedules or observes it.
type mergePollTick struct{}

// mergeCandidate is the snapshot one workspace's check needs. The fields are
// read on the UI thread: Workspace's value-receiver methods copy the whole
// struct, so calling them from the polling goroutine would race with any
// concurrent field write.
type mergeCandidate struct {
	id     data.WorkspaceID
	name   string
	repo   string
	branch string
	base   string
}

// startMergePoller schedules the next merge-detection pass.
func (a *App) startMergePoller() tea.Cmd {
	return common.SafeTick(mergePollInterval, func(time.Time) tea.Msg {
		return mergePollTick{}
	})
}

// handleMergePollTick snapshots the candidates on the UI thread, hands them to
// a background command, and rearms the ticker.
func (a *App) handleMergePollTick() []tea.Cmd {
	return []tea.Cmd{
		a.detectMergedWorkspaces(a.mergeCandidates()),
		a.startMergePoller(),
	}
}

// mergeCandidates lists the workspaces worth checking: live, not already
// merged, and backed by a repo and worktree to check against.
//
// A workspace sitting on the repo's own checkout, or on the base branch itself,
// is never a candidate: "has main been merged into main" is meaningless and any
// answer it produces is a false positive.
func (a *App) mergeCandidates() []mergeCandidate {
	var candidates []mergeCandidate
	for _, ws := range a.allWorkspaces {
		if !pollableBranch(ws) {
			continue
		}
		candidates = append(candidates, mergeCandidate{
			id:     ws.ID(),
			name:   ws.Name,
			repo:   ws.Repos[0].Path,
			branch: ws.Worktrees[0].Branch,
			base:   ws.Worktrees[0].Base,
		})
	}
	return candidates
}

// pollableBranch reports whether ws's branch is worth polling against its
// remote: live, not already merged, backed by a repo and worktree, and not the
// repo's own checkout or base branch. The MR status poll shares the rules.
func pollableBranch(ws *data.Workspace) bool {
	if ws == nil || ws.Archived() || ws.IsOrphaned() || ws.Status == data.StatusMerged {
		return false
	}
	if len(ws.Repos) == 0 || len(ws.Worktrees) == 0 {
		return false
	}
	return !ws.IsPrimaryCheckout() && !ws.IsMainBranch() && ws.Branch() != ws.Base()
}

// detectMergedWorkspaces runs the detection pass off the UI thread and reports
// one WorkspaceMergedDetected per hit. Failures (offline, missing remote, a
// branch that has since been deleted) are logged and skipped — a merge check
// must never interrupt the user with a toast.
func (a *App) detectMergedWorkspaces(candidates []mergeCandidate) tea.Cmd {
	if len(candidates) == 0 {
		return nil
	}
	return func() tea.Msg {
		var cmds []tea.Cmd
		for _, candidate := range candidates {
			if err := git.FetchForMergeCheck(candidate.repo); err != nil {
				logging.Debug("Merge check: fetch %s failed: %v", candidate.repo, err)
			}
			check, err := git.DetectMerged(candidate.repo, candidate.branch, candidate.base)
			if err != nil {
				logging.Debug("Merge check: %s: %v", candidate.branch, err)
				continue
			}
			if !check.Merged {
				continue
			}
			logging.Info("Merge detected for %s: %s", candidate.branch, check.Reason)
			msg := messages.WorkspaceMergedDetected{
				ID:     candidate.id,
				Name:   candidate.name,
				Reason: check.Reason,
			}
			cmds = append(cmds, func() tea.Msg { return msg })
		}
		if len(cmds) == 0 {
			return nil
		}
		// The runtime unpacks a BatchMsg before Update sees it, so one pass can
		// report several workspaces without a batching message of our own.
		return tea.BatchMsg(cmds)
	}
}

// handleWorkspaceMergedDetected records an automatically detected merge.
//
// The workspace is resolved from the live list by ID rather than carried on the
// message: a reload during the detection pass swaps every pointer, and saving
// the snapshot taken minutes ago would undo whatever the user changed since.
func (a *App) handleWorkspaceMergedDetected(msg messages.WorkspaceMergedDetected) tea.Cmd {
	ws := a.findWorkspaceByID(string(msg.ID))
	if ws == nil {
		logging.Debug("Merge check: workspace %s is gone; dropping the merge result", msg.Name)
		return nil
	}
	// The detection pass started minutes ago; the user may have archived the
	// workspace or marked it merged in the meantime.
	if ws.Archived() || ws.Status == data.StatusMerged {
		return nil
	}

	ws.Status = data.StatusMerged
	ws.StatusChanged = time.Now()
	if err := a.workspaces.Save(ws); err != nil {
		logging.Error("Failed to save merged workspace %s: %v", ws.Name, err)
	}
	a.journalMerge(ws, msg.Reason)

	if a.dashboard != nil {
		a.dashboard.SetWorkspaces(a.allWorkspaces)
	}
	if a.toast == nil {
		return nil
	}
	return a.toast.ShowInfo(fmt.Sprintf("workspace %s merged", ws.Name))
}

// journalMerge appends the merge to the group's journal. Ungrouped workspaces
// have no journal to write to, and a journal failure must not cost the status
// change.
func (a *App) journalMerge(ws *data.Workspace, reason string) {
	if a.journal == nil || ws.Group == "" {
		return
	}
	entry := journal.MergeEntry(ws.Name, journal.TicketFrom(ws.Branch()), reason)
	if err := a.journal.Append(ws.Group, entry); err != nil {
		logging.Warn("Failed to journal merge of %s in group %s: %v", ws.Name, ws.Group, err)
	}
}
