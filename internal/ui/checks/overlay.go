// Package checks renders the MR & CI checks overlay: one workspace's merge
// requests, pipeline jobs and unresolved review threads, plus the picker and
// preview used to paste a job log or chosen threads into the agent tab. It is
// a pure view: data arrives through its setters and the App acts on the
// returned Action.
package checks

import (
	"sort"

	tea "charm.land/bubbletea/v2"

	"github.com/Skowt/medusa/internal/git"
)

// Mode is which screen the overlay shows.
type Mode int

const (
	ModeSummary Mode = iota
	ModeThreads
	ModePreview
)

// ActionKind tells the App what a key press asks for.
type ActionKind int

const (
	ActionNone ActionKind = iota
	ActionClose
	ActionSendJob
	ActionPreviewThreads
	ActionPaste
	ActionOpenMR
	ActionRefresh
)

// JobRef is one job together with the repo it ran for.
type JobRef struct {
	Repo git.RepoChecks
	Job  git.Job
}

// ThreadRef is one thread together with the repo and MR it belongs to.
type ThreadRef struct {
	Repo   git.RepoChecks
	Thread git.Discussion
}

// Action is the result of one key press.
type Action struct {
	Kind    ActionKind
	Job     JobRef
	Threads []ThreadRef
	URL     string
}

// Overlay is the checks overlay state.
type Overlay struct {
	visible         bool
	width, height   int
	showKeymapHints bool

	workspaceID, workspaceName string
	repo                       string // "" shows every repo
	mrIID                      int    // 0 shows every MR of the repo
	loading                    bool
	repos                      []git.RepoChecks
	jobs                       []JobRef
	threads                    []ThreadRef
	picked                     map[int]bool

	mode         Mode
	previewFrom  Mode
	jobCursor    int
	threadCursor int
	scroll       int
	note         string
	previewTab   string
	previewText  string
}

// New returns a hidden overlay.
func New() *Overlay { return &Overlay{} }

// Open shows the overlay for a workspace in its loading state.
func (o *Overlay) Open(workspaceID, workspaceName string) {
	*o = Overlay{width: o.width, height: o.height, showKeymapHints: o.showKeymapHints}
	o.visible, o.loading = true, true
	o.workspaceID, o.workspaceName = workspaceID, workspaceName
}

// OpenMR shows the overlay for one MR of a workspace repo; loads that list
// every repo and MR are filtered down to it. iid 0 keeps every MR of repo.
func (o *Overlay) OpenMR(workspaceID, workspaceName, repo string, iid int) {
	o.Open(workspaceID, workspaceName)
	o.repo, o.mrIID = repo, iid
}

// Repo returns the repo the overlay is limited to, or "".
func (o *Overlay) Repo() string { return o.repo }

// MRIID returns the MR the overlay is limited to, or 0.
func (o *Overlay) MRIID() int { return o.mrIID }

// SetRepos replaces the displayed data after a load or refresh.
func (o *Overlay) SetRepos(repos []git.RepoChecks) {
	o.loading, o.note = false, ""
	o.repos = o.shownRepos(repos)
	repos = o.repos
	o.jobs, o.threads = nil, nil
	o.picked = map[int]bool{}
	for _, r := range repos {
		for _, job := range shownJobs(r.Pipeline) {
			o.jobs = append(o.jobs, JobRef{Repo: r, Job: job})
		}
		for _, d := range r.Threads {
			o.threads = append(o.threads, ThreadRef{Repo: r, Thread: d})
		}
	}
	o.jobCursor, o.threadCursor = clamp(o.jobCursor, len(o.jobs)), clamp(o.threadCursor, len(o.threads))
}

func (o *Overlay) shownRepos(repos []git.RepoChecks) []git.RepoChecks {
	if o.repo == "" {
		return repos
	}
	var shown []git.RepoChecks
	for _, r := range repos {
		if r.Repo == o.repo && (o.mrIID == 0 || r.MR != nil && r.MR.IID == o.mrIID) {
			shown = append(shown, r)
		}
	}
	return shown
}

// MarkLoading shows "Refreshing…" over data already on screen.
func (o *Overlay) MarkLoading() { o.loading = true }

// SendFailedJob is the `s` key from outside the overlay: it asks to send the
// selected failed job, or the only one.
func (o *Overlay) SendFailedJob() Action { return o.sendJob() }

// jobOrder ranks job statuses for display: failures first.
var jobOrder = map[string]int{"failed": 0, "running": 1, "pending": 2, "canceled": 3, "success": 4}

// shownJobs lists the jobs worth showing, failures first. Skipped, manual
// and not-yet-created jobs are left out: they say nothing about the change.
func shownJobs(p *git.Pipeline) []git.Job {
	if p == nil {
		return nil
	}
	var jobs []git.Job
	for _, j := range p.Jobs {
		if _, ok := jobOrder[j.Status]; ok {
			jobs = append(jobs, j)
		}
	}
	sort.SliceStable(jobs, func(a, b int) bool { return jobOrder[jobs[a].Status] < jobOrder[jobs[b].Status] })
	return jobs
}

// ShowPreview switches to the paste preview for the named tab.
func (o *Overlay) ShowPreview(tabName, text string) {
	if o.mode != ModePreview {
		o.previewFrom = o.mode
	}
	o.mode, o.scroll = ModePreview, 0
	o.previewTab, o.previewText = tabName, text
}

// SetNote shows a one-line message under the current screen.
func (o *Overlay) SetNote(note string) { o.note = note }

// WorkspaceID returns the workspace the overlay shows.
func (o *Overlay) WorkspaceID() string { return o.workspaceID }

// Visible reports whether the overlay is shown.
func (o *Overlay) Visible() bool { return o.visible }

// Hide closes the overlay.
func (o *Overlay) Hide() { o.visible = false }

// SetSize sets the screen size the overlay centres in.
func (o *Overlay) SetSize(width, height int) { o.width, o.height = width, height }

// SetShowKeymapHints controls whether the footer lists keys.
func (o *Overlay) SetShowKeymapHints(show bool) { o.showKeymapHints = show }

// Update handles one key press.
func (o *Overlay) Update(msg tea.KeyPressMsg) Action {
	if !o.visible {
		return Action{}
	}
	o.note = ""
	switch o.mode {
	case ModeThreads:
		return o.updateThreads(msg.String())
	case ModePreview:
		return o.updatePreview(msg.String())
	}
	return o.updateSummary(msg.String())
}

func clamp(i, n int) int {
	if i >= n {
		i = n - 1
	}
	if i < 0 {
		return 0
	}
	return i
}
