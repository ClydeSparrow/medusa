package app

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/git"
	"github.com/Skowt/medusa/internal/messages"
	"github.com/Skowt/medusa/internal/ui/mrmonitor"
)

var keyEsc = tea.KeyPressMsg{Code: tea.KeyEscape}

// newMRMonitorTestApp has alpha (one repo, green) and bravo (offer failed,
// product green), with the monitor open on that cache.
func newMRMonitorTestApp(t *testing.T) (*App, []*data.Workspace) {
	t.Helper()
	a, workspaces := newRoutingTestApp(t)
	bravo := workspaces[1]
	bravo.Repos = []data.RepoRef{{Name: "offer"}, {Name: "product"}}
	bravo.Worktrees = []data.WorktreeRef{{Root: "/wt/bravo/offer", Branch: "b"}, {Root: "/wt/bravo/product", Branch: "b"}}
	a.mrChecks.cache = map[data.WorkspaceID][]git.RepoChecks{
		workspaces[0].ID(): {mrChecks("medusa", git.CheckPassed)},
		bravo.ID():         {mrChecks("offer", git.CheckFailed), mrChecks("product", git.CheckPassed)},
	}
	a.mrChecks.monitor = mrmonitor.New()
	a.mrChecks.monitor.SetSize(a.width, a.height)
	a.mrChecks.monitor.Show()
	a.refreshMRMonitor()
	return a, workspaces
}

func mrChecks(repo string, state git.CheckState) git.RepoChecks {
	return git.RepoChecks{Repo: repo, State: state, MR: &git.MergeRequest{IID: 7}}
}

func send(a *App, msgs ...tea.Msg) {
	for _, msg := range msgs {
		a.Update(msg)
	}
}

// Breaks if Enter opens the checks overlay on the wrong workspace, or on the
// whole workspace instead of the selected repo.
func TestShouldOpenChecksForSelectedWorkspaceAndRepo(t *testing.T) {
	a, workspaces := newMRMonitorTestApp(t)

	send(a, keyJ, keyEnter) // bravo/offer (failed) is first; j lands on bravo/product

	o := a.mrChecks.overlay
	if !a.checksOverlayVisible() || o.WorkspaceID() != string(workspaces[1].ID()) || o.Repo() != "product" {
		t.Fatalf("overlay visible=%v ws=%q repo=%q, want bravo/product", a.checksOverlayVisible(), o.WorkspaceID(), o.Repo())
	}
}

// Breaks if the monitor takes keys meant for the checks overlay it opened, so
// esc there closes both, or the overlay's close leaves no monitor behind.
func TestShouldCloseOnlyTheChecksOverlayOnEscFromTheMonitor(t *testing.T) {
	a, _ := newMRMonitorTestApp(t)

	send(a, keyEnter, keyEsc)

	if a.checksOverlayVisible() || !a.mrMonitorVisible() {
		t.Fatalf("overlay visible=%v monitor visible=%v, want only the monitor", a.checksOverlayVisible(), a.mrMonitorVisible())
	}
}

// Breaks if ToggleMRMonitor (toolbar button, prefix key) is not routed to the
// monitor through App.Update.
func TestShouldCloseTheMonitorOnToggleMessage(t *testing.T) {
	a, _ := newMRMonitorTestApp(t)

	send(a, messages.ToggleMRMonitor{})

	if a.mrMonitorVisible() {
		t.Fatal("monitor still visible after ToggleMRMonitor")
	}
}

// Breaks if a pass whose glab call failed leaves the earlier green on the
// monitor instead of `?`.
func TestShouldReplaceCachedGreenWithUnknownAfterFailedPass(t *testing.T) {
	a, workspaces := newMRMonitorTestApp(t)
	a.mrChecks.pollInFlight = true

	send(a, mrStatusResult{checks: map[data.WorkspaceID][]git.RepoChecks{
		workspaces[0].ID(): {{Repo: "medusa", State: git.CheckUnknown}},
	}})

	screen := ansi.Strip(a.mrChecks.monitor.View(time.Now()))
	if !strings.Contains(screen, "? unknown") || strings.Contains(screen, "passed") {
		t.Fatalf("monitor kept a green after a failed pass:\n%s", screen)
	}
}
