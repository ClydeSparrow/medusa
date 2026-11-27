package app

import (
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/git"
	"github.com/Skowt/medusa/internal/logging"
	"github.com/Skowt/medusa/internal/ui/common"
)

// DialogPinMR asks for the iid of an MR to pin to a workspace repo from the
// MR & CI monitor.
const DialogPinMR = "pin_mr"

// pinTarget is the workspace repo the pin dialog was opened for, held by ID
// and re-resolved when the result arrives.
type pinTarget struct {
	workspaceID string
	repo        string
}

// showPinMRDialog opens the iid input over the monitor.
func (a *App) showPinMRDialog(workspaceID, repo string) tea.Cmd {
	ws := a.findWorkspaceByID(workspaceID)
	if ws == nil {
		return a.toast.ShowWarning("The workspace was removed")
	}
	a.mrChecks.pinTarget = pinTarget{workspaceID: workspaceID, repo: repo}
	a.dialog = common.NewInputDialog(DialogPinMR, fmt.Sprintf("Pin MR to %s · %s: !", ws.Name, repo), "MR number, e.g. 3629")
	a.dialog.SetMessage("The MR shows under this repo in the monitor until you unpin it with x.")
	a.dialog.SetSize(a.width, a.height)
	a.dialog.SetShowKeymapHints(a.config == nil || a.config.UI.ShowKeymapHints)
	a.dialog.Show()
	return nil
}

// handlePinMRResult saves the pin and runs a pass so the MR shows.
func (a *App) handlePinMRResult(result common.DialogResult) tea.Cmd {
	target := a.mrChecks.pinTarget
	a.mrChecks.pinTarget = pinTarget{}
	a.dialog = nil
	if !result.Confirmed {
		return nil
	}
	iid, err := parseMRIID(result.Value)
	if err != nil {
		return a.toast.ShowWarning(err.Error())
	}
	ws := a.findWorkspaceByID(target.workspaceID)
	if ws == nil {
		return a.toast.ShowWarning("The workspace was removed")
	}
	if !ws.PinMR(target.repo, iid) {
		return a.toast.ShowInfo(fmt.Sprintf("!%d is already pinned", iid))
	}
	if cmd := a.savePins(ws); cmd != nil {
		return cmd
	}
	return tea.Batch(a.toast.ShowSuccess(fmt.Sprintf("Pinned !%d to %s · %s", iid, ws.Name, target.repo)), a.startMRPass())
}

// parseMRIID accepts "3629" or "!3629".
func parseMRIID(value string) (int, error) {
	text := strings.TrimPrefix(strings.TrimSpace(value), "!")
	iid, err := strconv.Atoi(text)
	if err != nil || iid <= 0 {
		return 0, fmt.Errorf("%q is not an MR number", value)
	}
	return iid, nil
}

// unpinMR drops the pin and the pin's relation from the cached line, so the
// monitor updates without waiting for a pass.
func (a *App) unpinMR(workspaceID, repo string, iid int) tea.Cmd {
	ws := a.findWorkspaceByID(workspaceID)
	if ws == nil || !ws.UnpinMR(repo, iid) {
		return nil
	}
	if cmd := a.savePins(ws); cmd != nil {
		return cmd
	}
	if cached, ok := a.mrChecks.cache[ws.ID()]; ok {
		a.mrChecks.cache[ws.ID()] = withoutPin(cached, repo, iid)
	}
	a.refreshMRMonitor()
	return a.toast.ShowInfo(fmt.Sprintf("Unpinned !%d", iid))
}

func (a *App) savePins(ws *data.Workspace) tea.Cmd {
	if err := a.workspaces.Save(ws); err != nil {
		logging.Error("Failed to save MR pins for %s: %v", ws.Name, err)
		return a.toast.ShowError("Failed to save the pin")
	}
	return nil
}

// withoutPin clears the pinned relation; an MR listed only for its pin goes.
func withoutPin(cached []git.RepoChecks, repo string, iid int) []git.RepoChecks {
	out := make([]git.RepoChecks, 0, len(cached))
	for _, rc := range cached {
		if rc.Repo == repo && rc.MR != nil && rc.MR.IID == iid {
			rc.Relations &^= git.RelPinned
			if rc.Relations == 0 {
				continue
			}
		}
		out = append(out, rc)
	}
	return out
}
