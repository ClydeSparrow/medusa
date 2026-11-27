// Package mrmonitor renders the full-screen MR & CI monitor: one line per
// related MR, grouped by workspace then repo, worst workspace first. It is a pure view over the
// App's MR-status cache; the App acts on the returned Action.
package mrmonitor

import (
	"sort"
	"time"

	"github.com/Skowt/medusa/internal/git"
)

// ActionKind tells the App what a key press asks for.
type ActionKind int

const (
	ActionNone ActionKind = iota
	ActionClose
	ActionOpenChecks
	ActionSendJob
	ActionOpenMR
	ActionRefresh
	ActionPinMR
	ActionUnpinMR
)

// Action is the result of one key press. WorkspaceID and Repo name the
// selected line; Checks is its cached MR status (nil for a repo with no
// entry).
type Action struct {
	Kind        ActionKind
	WorkspaceID string
	Repo        string
	Checks      *git.RepoChecks
}

// RepoStatus is one repo of a workspace and its cached MRs in display
// order. No entries means the repo was not polled yet.
type RepoStatus struct {
	Name string
	MRs  []git.RepoChecks
}

// Workspace is one live workspace in dashboard order.
type Workspace struct {
	ID    string
	Name  string
	Repos []RepoStatus
}

// Line is one rendered row: one MR (or a repo without one), led by its
// workspace name on the workspace's first line and its repo name on the
// repo's first.
type Line struct {
	WorkspaceID   string
	WorkspaceName string
	FirstOfGroup  bool
	FirstOfRepo   bool
	Repo          string
	Checks        *git.RepoChecks
}

// IID is the line's MR number, or 0.
func (l Line) IID() int {
	if l.Checks == nil || l.Checks.MR == nil {
		return 0
	}
	return l.Checks.MR.IID
}

// stateRank orders the monitor: failed, running, unknown, passed, MR without
// a pipeline, merged or closed pin, then no MR.
var stateRank = map[git.CheckState]int{
	git.CheckFailed: 0, git.CheckRunning: 1, git.CheckUnknown: 2,
	git.CheckPassed: 3, git.CheckNoPipeline: 4, git.CheckMRClosed: 5, git.CheckNoMR: 6,
}

func workspaceRank(ws Workspace) int {
	rank := stateRank[git.CheckNoMR]
	for _, r := range ws.Repos {
		for _, mr := range r.MRs {
			rank = min(rank, stateRank[mr.State])
		}
	}
	return rank
}

// BuildLines sorts workspaces by their worst MR, keeping dashboard order
// within a state, and lists each workspace's repos in repo order with their
// MRs in the order given.
func BuildLines(workspaces []Workspace) []Line {
	sorted := append([]Workspace(nil), workspaces...)
	sort.SliceStable(sorted, func(i, j int) bool { return workspaceRank(sorted[i]) < workspaceRank(sorted[j]) })
	var lines []Line
	for _, ws := range sorted {
		first := len(lines)
		for _, r := range ws.Repos {
			lines = append(lines, repoLines(ws, r)...)
		}
		if len(lines) > first {
			lines[first].FirstOfGroup = true
		}
	}
	return lines
}

func repoLines(ws Workspace, r RepoStatus) []Line {
	line := Line{WorkspaceID: ws.ID, WorkspaceName: ws.Name, FirstOfRepo: true, Repo: r.Name}
	if len(r.MRs) == 0 {
		return []Line{line}
	}
	lines := make([]Line, 0, len(r.MRs))
	for i := range r.MRs {
		line.Checks = &r.MRs[i]
		lines = append(lines, line)
		line.FirstOfRepo = false
	}
	return lines
}

// Model is the monitor's state.
type Model struct {
	visible         bool
	width, height   int
	showKeymapHints bool
	lines           []Line
	cursor          int
	polledAt        time.Time
	refreshing      bool
	note            string
}

// New returns a hidden monitor.
func New() *Model { return &Model{} }

// Show makes the monitor visible with the cursor on the first line.
func (m *Model) Show() { m.visible, m.cursor, m.note = true, 0, "" }

// Hide closes the monitor.
func (m *Model) Hide() { m.visible = false }

// Visible reports whether the monitor is shown.
func (m *Model) Visible() bool { return m != nil && m.visible }

// SetSize sets the full-screen size.
func (m *Model) SetSize(width, height int) { m.width, m.height = width, height }

// SetShowKeymapHints controls whether the footer lists keys.
func (m *Model) SetShowKeymapHints(show bool) { m.showKeymapHints = show }

// SetRefreshing marks a pass in flight.
func (m *Model) SetRefreshing(refreshing bool) { m.refreshing = refreshing }

// SetData replaces the lines, keeping the cursor on the same workspace, repo
// and MR when it is still listed.
func (m *Model) SetData(workspaces []Workspace, polledAt time.Time) {
	var selected Line
	if m.cursor < len(m.lines) {
		selected = m.lines[m.cursor]
	}
	m.lines, m.polledAt = BuildLines(workspaces), polledAt
	m.cursor = clamp(m.cursor, len(m.lines))
	for i, l := range m.lines {
		if l.WorkspaceID == selected.WorkspaceID && l.Repo == selected.Repo && l.IID() == selected.IID() {
			m.cursor = i
			return
		}
	}
}

// Selected returns the line under the cursor.
func (m *Model) Selected() (Line, bool) {
	if m.cursor >= len(m.lines) {
		return Line{}, false
	}
	return m.lines[m.cursor], true
}

func clamp(i, n int) int {
	if i >= n {
		i = n - 1
	}
	return max(i, 0)
}
