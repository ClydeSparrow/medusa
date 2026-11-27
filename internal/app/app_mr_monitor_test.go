package app

import (
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/git"
	"github.com/Skowt/medusa/internal/messages"
	"github.com/Skowt/medusa/internal/ui/common"
	"github.com/Skowt/medusa/internal/ui/mrmonitor"
)

var keyEsc = tea.KeyPressMsg{Code: tea.KeyEscape}

// newMRMonitorTestApp has alpha (one repo, green) and bravo (offer: branch
// MR !7 failed and stacked MR !8 green; product green), with the monitor
// open on that cache.
func newMRMonitorTestApp(t *testing.T) (*App, []*data.Workspace) {
	t.Helper()
	a, workspaces := newRoutingTestApp(t)
	bravo := workspaces[1]
	bravo.Repos = []data.RepoRef{{Name: "offer"}, {Name: "product"}}
	bravo.Worktrees = []data.WorktreeRef{{Root: "/wt/bravo/offer", Branch: "b"}, {Root: "/wt/bravo/product", Branch: "b"}}
	a.mrChecks.cache = map[data.WorkspaceID][]git.RepoChecks{
		workspaces[0].ID(): {mrChecks("medusa", git.CheckPassed)},
		bravo.ID(): {
			mrChecks("offer", git.CheckFailed),
			{Repo: "offer", State: git.CheckPassed, MR: &git.MergeRequest{IID: 8}, Relations: git.RelStacked | git.RelPinned},
			mrChecks("product", git.CheckPassed),
		},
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

// Breaks if Enter opens the checks overlay on the wrong workspace, on the
// whole repo instead of the selected MR, or on the repo's first MR.
func TestShouldOpenChecksForSelectedMR(t *testing.T) {
	a, workspaces := newMRMonitorTestApp(t)

	send(a, keyJ, keyEnter) // bravo/offer !7 (failed) is first; j lands on bravo/offer !8

	o := a.mrChecks.overlay
	if !a.checksOverlayVisible() || o.WorkspaceID() != string(workspaces[1].ID()) || o.Repo() != "offer" || o.MRIID() != 8 {
		t.Fatalf("overlay visible=%v ws=%q repo=%q mr=%d, want bravo/offer !8", a.checksOverlayVisible(), o.WorkspaceID(), o.Repo(), o.MRIID())
	}
}

// Breaks if the pin dialog's result is not routed through App.Update to the
// workspace the dialog was opened for, if "!" is refused, or if the pin is
// not saved to the workspace record.
func TestShouldPinTypedMRToSelectedWorkspaceRepo(t *testing.T) {
	a, workspaces := newMRMonitorTestApp(t)
	keyA := tea.KeyPressMsg{Code: 'a', Text: "a"}
	send(a, keyJ, keyJ, keyA) // bravo/product
	for _, r := range "!3629" {
		send(a, tea.KeyPressMsg{Code: r, Text: string(r)})
	}

	_, cmd := a.Update(keyEnter)
	result, ok := cmd().(common.DialogResult)
	if !ok {
		t.Fatalf("Enter in the pin dialog returned %T, want a DialogResult", cmd())
	}
	send(a, result)

	saved, err := a.workspaces.Load(workspaces[1].ID())
	if err != nil || !reflect.DeepEqual(saved.PinnedMRs, map[string][]int{"product": {3629}}) || !a.mrMonitorVisible() {
		t.Fatalf("saved pins = %v (err %v), monitor visible=%v; want product: [3629] with the monitor still up", saved.PinnedMRs, err, a.mrMonitorVisible())
	}
}

// Breaks if x unpins the wrong MR, leaves the pin saved, or keeps a line
// listed only for its pin.
func TestShouldUnpinSelectedMR(t *testing.T) {
	a, workspaces := newMRMonitorTestApp(t)
	bravo := workspaces[1]
	bravo.PinMR("offer", 8)
	bravo.PinMR("offer", 9)
	a.mrChecks.cache[bravo.ID()] = append(a.mrChecks.cache[bravo.ID()],
		git.RepoChecks{Repo: "offer", State: git.CheckMRClosed, MR: &git.MergeRequest{IID: 9, State: "merged"}, Relations: git.RelPinned})
	a.refreshMRMonitor()

	send(a, keyJ, keyJ, tea.KeyPressMsg{Code: 'x', Text: "x"}) // bravo/offer !9, merged pin

	saved, _ := a.workspaces.Load(bravo.ID())
	screen := ansi.Strip(a.mrChecks.monitor.View(time.Now()))
	if !reflect.DeepEqual(saved.PinnedMRs, map[string][]int{"offer": {8}}) || strings.Contains(screen, "!9") {
		t.Fatalf("saved pins = %v, screen:\n%s", saved.PinnedMRs, screen)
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
