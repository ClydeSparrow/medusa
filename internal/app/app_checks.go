package app

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/git"
	"github.com/Skowt/medusa/internal/logging"
	"github.com/Skowt/medusa/internal/ui/center"
	"github.com/Skowt/medusa/internal/ui/checks"
)

// openURLTimeout bounds the `open` call that shows an MR in the browser.
const openURLTimeout = 5 * time.Second

// agentPaster finds a workspace's agent tab and pastes into it. The center
// model is the real one; tests substitute a recorder.
type agentPaster interface {
	AgentPasteTarget(wsID string) (center.PasteTarget, bool)
	PasteToAgent(target center.PasteTarget, text string) error
}

// pendingPaste is the text shown in the preview, waiting for Enter.
type pendingPaste struct {
	target center.PasteTarget
	text   string
}

// checksLoaded carries a fresh load for the overlay, keyed by workspace ID.
type checksLoaded struct {
	workspaceID data.WorkspaceID
	repos       []git.RepoChecks
}

// checksTraceLoaded carries a fetched job log tail.
type checksTraceLoaded struct {
	workspaceID string
	job         checks.JobRef
	tail        string
	err         error
}

func (a *App) paster() agentPaster {
	if a.mrChecks.paster != nil {
		return a.mrChecks.paster
	}
	return a.center
}

// openChecksOverlay shows the active workspace's MR and CI checks and starts a
// fresh load; the overlay shows "Loading" until it arrives.
func (a *App) openChecksOverlay() tea.Cmd {
	ws := a.activeWorkspace
	switch {
	case ws == nil:
		return a.toast.ShowInfo("Select a workspace to see its checks")
	case !git.GlabAvailable():
		return a.toast.ShowInfo("MR & CI checks need the glab CLI")
	}
	return a.showChecksOverlay(ws, "", 0)
}

// openChecksForMR opens the overlay for one MR of a workspace repo (iid 0:
// the whole repo), filled from the cache at once and then reloaded.
func (a *App) openChecksForMR(workspaceID, repo string, iid int) tea.Cmd {
	ws := a.findWorkspaceByID(workspaceID)
	if ws == nil {
		return a.toast.ShowWarning("The workspace was removed")
	}
	cmd := a.showChecksOverlay(ws, repo, iid)
	if cached, ok := a.mrChecks.cache[ws.ID()]; ok {
		a.mrChecks.overlay.SetRepos(cached)
		a.mrChecks.overlay.MarkLoading()
	}
	return cmd
}

func (a *App) showChecksOverlay(ws *data.Workspace, repo string, iid int) tea.Cmd {
	if a.mrChecks.overlay == nil {
		a.mrChecks.overlay = checks.New()
	}
	a.mrChecks.overlay.OpenMR(string(ws.ID()), ws.Name, repo, iid)
	a.mrChecks.overlay.SetSize(a.width, a.height)
	a.mrChecks.overlay.SetShowKeymapHints(a.config == nil || a.config.UI.ShowKeymapHints)
	a.mrChecks.pending = pendingPaste{}
	return loadChecks(ws, a.rootOwners())
}

func loadChecks(ws *data.Workspace, owners []rootOwner) tea.Cmd {
	candidate := newMRCandidate(ws, owners)
	return func() tea.Msg {
		return checksLoaded{workspaceID: candidate.id, repos: newMRPass(true).workspace(candidate)}
	}
}

// handleChecksLoaded refreshes the workspace's cache entry and, when the
// overlay still shows that workspace, its contents.
func (a *App) handleChecksLoaded(msg checksLoaded) {
	if a.findWorkspaceByID(string(msg.workspaceID)) == nil {
		return
	}
	if a.mrChecks.cache == nil {
		a.mrChecks.cache = map[data.WorkspaceID][]git.RepoChecks{}
	}
	a.mrChecks.cache[msg.workspaceID] = msg.repos
	a.refreshMRMonitor()
	if o := a.mrChecks.overlay; o != nil && o.Visible() && o.WorkspaceID() == string(msg.workspaceID) {
		o.SetRepos(msg.repos)
	}
}

func (a *App) checksOverlayVisible() bool {
	return a.mrChecks.overlay != nil && a.mrChecks.overlay.Visible()
}

// handleChecksKey runs one key press through the overlay and acts on it.
func (a *App) handleChecksKey(msg tea.KeyPressMsg) tea.Cmd {
	return a.runChecksAction(a.mrChecks.overlay.Update(msg))
}

// runChecksAction acts on what the overlay asked for.
func (a *App) runChecksAction(action checks.Action) tea.Cmd {
	switch action.Kind {
	case checks.ActionClose:
		a.mrChecks.pending = pendingPaste{}
	case checks.ActionRefresh:
		return a.refreshChecks()
	case checks.ActionOpenMR:
		return openURL(action.URL)
	case checks.ActionSendJob:
		return a.sendJobLog(action.Job)
	case checks.ActionPreviewThreads:
		return a.previewPaste(threadsPayload(action.Threads))
	case checks.ActionPaste:
		return a.pasteChecks()
	}
	return nil
}

func (a *App) refreshChecks() tea.Cmd {
	ws := a.findWorkspaceByID(a.mrChecks.overlay.WorkspaceID())
	if ws == nil {
		a.mrChecks.overlay.Hide()
		return a.toast.ShowWarning("The workspace was removed")
	}
	return loadChecks(ws, a.rootOwners())
}

// pasteTarget resolves the agent tab, or explains why there is none.
func (a *App) pasteTarget() (center.PasteTarget, tea.Cmd) {
	target, ok := a.paster().AgentPasteTarget(a.mrChecks.overlay.WorkspaceID())
	if !ok {
		return target, a.toast.ShowWarning("No Claude tab in this workspace to paste into (Ctrl-a a opens one)")
	}
	return target, nil
}

// sendJobLog fetches the job's log off the UI thread. The target is checked
// first so a workspace without an agent tab costs no glab call.
func (a *App) sendJobLog(job checks.JobRef) tea.Cmd {
	if _, refusal := a.pasteTarget(); refusal != nil {
		return refusal
	}
	wsID := a.mrChecks.overlay.WorkspaceID()
	a.mrChecks.overlay.SetNote("Fetching the " + job.Job.Name + " log…")
	return func() tea.Msg {
		tail, err := git.FetchJobTrace(job.Repo.Dir, job.Repo.Branch, job.Job.ID, traceTailLines)
		return checksTraceLoaded{workspaceID: wsID, job: job, tail: tail, err: err}
	}
}

func (a *App) handleChecksTraceLoaded(msg checksTraceLoaded) tea.Cmd {
	if !a.checksOverlayVisible() || a.mrChecks.overlay.WorkspaceID() != msg.workspaceID {
		return nil
	}
	if msg.err != nil {
		logging.Warn("Checks: fetching job %d log failed: %v", msg.job.Job.ID, msg.err)
		a.mrChecks.overlay.SetNote("Could not fetch the job log; see the medusa log")
		return nil
	}
	return a.previewPaste(jobLogPayload(msg.job, msg.tail))
}

// previewPaste shows text in the preview with the tab it would go to.
func (a *App) previewPaste(text string) tea.Cmd {
	target, refusal := a.pasteTarget()
	if refusal != nil {
		return refusal
	}
	a.mrChecks.pending = pendingPaste{target: target, text: text}
	a.mrChecks.overlay.ShowPreview(target.Name, text)
	return nil
}

// pasteChecks pastes the previewed text. Enter is never sent.
func (a *App) pasteChecks() tea.Cmd {
	pending := a.mrChecks.pending
	if pending.text == "" {
		return nil
	}
	if err := a.paster().PasteToAgent(pending.target, pending.text); err != nil {
		return a.toast.ShowError("Paste failed: " + err.Error())
	}
	a.mrChecks.pending = pendingPaste{}
	a.mrChecks.overlay.Hide()
	return a.toast.ShowSuccess(fmt.Sprintf("Pasted into %q; review it there and press Enter to send", pending.target.Name))
}

// openURL opens an MR page with macOS `open`. Only web URLs are passed on.
func openURL(url string) tea.Cmd {
	if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), openURLTimeout)
		defer cancel()
		if err := exec.CommandContext(ctx, "open", url).Run(); err != nil {
			logging.Warn("Checks: open %s failed: %v", url, err)
		}
		return nil
	}
}

// checksOverlayContains reports whether a click landed inside the overlay box.
func (a *App) checksOverlayContains(x, y int) bool {
	width, height := viewDimensions(a.mrChecks.overlay.View())
	boxX, boxY := a.centeredPosition(width, height)
	return x >= boxX && x < boxX+width && y >= boxY && y < boxY+height
}
