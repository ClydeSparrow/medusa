package git

import (
	"encoding/json"
	"fmt"
	"strings"
)

// CheckState is the summary of one merge request's CI.
type CheckState int

const (
	// CheckNoMR means the branch has no open merge request.
	CheckNoMR CheckState = iota
	CheckPassed
	// CheckNoPipeline means an open MR whose pipeline does not exist yet.
	CheckNoPipeline
	CheckRunning
	// CheckUnknown means a glab call failed. It is never shown as green.
	CheckUnknown
	CheckFailed
	// CheckMRClosed is a pinned MR that is merged or closed: no pipeline is
	// fetched, the line stays until the user unpins it.
	CheckMRClosed
)

// mrStateOpened is GitLab's state for an open MR.
const mrStateOpened = "opened"

// MergeRequest is the part of a `glab mr list -F json` entry medusa reads.
type MergeRequest struct {
	IID    int    `json:"iid"`
	Title  string `json:"title"`
	WebURL string `json:"web_url"`
	State  string `json:"state"`
	Draft  bool   `json:"draft"`

	SourceBranch string `json:"source_branch"`
	TargetBranch string `json:"target_branch"`
}

// Open reports whether the MR is still open.
func (mr MergeRequest) Open() bool { return mr.State == mrStateOpened }

// Pipeline is the part of `glab ci get -d -F json` medusa reads.
type Pipeline struct {
	ID     int    `json:"id"`
	Status string `json:"status"`
	WebURL string `json:"web_url"`
	Jobs   []Job  `json:"jobs"`
}

// Job is one pipeline job. Duration is in seconds.
type Job struct {
	ID           int     `json:"id"`
	Name         string  `json:"name"`
	Stage        string  `json:"stage"`
	Status       string  `json:"status"`
	Duration     float64 `json:"duration"`
	AllowFailure bool    `json:"allow_failure"`
}

// Failed reports whether the job failed, allowed to or not.
func (j Job) Failed() bool { return j.Status == "failed" }

// Discussion is one MR thread from `glab mr view --unresolved -F json`.
type Discussion struct {
	ID    string `json:"id"`
	Notes []Note `json:"notes"`
}

// Note is one comment of a thread.
type Note struct {
	Body       string        `json:"body"`
	Author     NoteAuthor    `json:"author"`
	Position   *NotePosition `json:"position"`
	System     bool          `json:"system"`
	Resolvable bool          `json:"resolvable"`
	Resolved   bool          `json:"resolved"`
}

// NoteAuthor names who wrote a note.
type NoteAuthor struct {
	Username string `json:"username"`
	Name     string `json:"name"`
}

// NotePosition is where a diff note sits. Old* is set for a removed line.
type NotePosition struct {
	NewPath string `json:"new_path"`
	NewLine int    `json:"new_line"`
	OldPath string `json:"old_path"`
	OldLine int    `json:"old_line"`
}

// Location returns "file:line" for a diff note, or "" for a general comment.
func (d Discussion) Location() string {
	if len(d.Notes) == 0 || d.Notes[0].Position == nil {
		return ""
	}
	p := d.Notes[0].Position
	switch {
	case p.NewPath != "" && p.NewLine > 0:
		return fmt.Sprintf("%s:%d", p.NewPath, p.NewLine)
	case p.OldPath != "" && p.OldLine > 0:
		return fmt.Sprintf("%s:%d", p.OldPath, p.OldLine)
	}
	return p.NewPath
}

// Author returns the username that opened the thread.
func (d Discussion) Author() string {
	if len(d.Notes) == 0 {
		return ""
	}
	return d.Notes[0].Author.Username
}

// FirstLine returns the first non-blank line of the thread's opening note.
func (d Discussion) FirstLine() string {
	if len(d.Notes) == 0 {
		return ""
	}
	for _, line := range strings.Split(d.Notes[0].Body, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// ParseMRList decodes `glab mr list -F json`.
func ParseMRList(raw []byte) ([]MergeRequest, error) {
	var mrs []MergeRequest
	if err := json.Unmarshal(raw, &mrs); err != nil {
		return nil, fmt.Errorf("glab mr list: %w", err)
	}
	return mrs, nil
}

// ParseMRView decodes `glab mr view <iid> -F json`.
func ParseMRView(raw []byte) (*MergeRequest, error) {
	var mr MergeRequest
	if err := json.Unmarshal(raw, &mr); err != nil {
		return nil, fmt.Errorf("glab mr view: %w", err)
	}
	return &mr, nil
}

// ParsePipeline decodes `glab ci get -d -F json`.
func ParsePipeline(raw []byte) (*Pipeline, error) {
	var p Pipeline
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("glab ci get: %w", err)
	}
	return &p, nil
}

// ParseUnresolvedThreads decodes the Discussions of `glab mr view
// --unresolved -F json`. The flag already filters, but the check is repeated
// here so a glab that ignores it cannot hand resolved or system notes on.
func ParseUnresolvedThreads(raw []byte) ([]Discussion, error) {
	var view struct {
		Discussions []Discussion `json:"Discussions"`
	}
	if err := json.Unmarshal(raw, &view); err != nil {
		return nil, fmt.Errorf("glab mr view: %w", err)
	}
	var open []Discussion
	for _, d := range view.Discussions {
		if len(d.Notes) == 0 {
			continue
		}
		first := d.Notes[0]
		if first.Resolvable && !first.Resolved && !first.System {
			open = append(open, d)
		}
	}
	return open, nil
}

// pipelineStates maps GitLab pipeline statuses to a CheckState. A status
// missing here reads as CheckUnknown, so a new GitLab status is never green.
var pipelineStates = map[string]CheckState{
	"success":              CheckPassed,
	"failed":               CheckFailed,
	"canceled":             CheckFailed,
	"running":              CheckRunning,
	"pending":              CheckRunning,
	"created":              CheckRunning,
	"preparing":            CheckRunning,
	"waiting_for_resource": CheckRunning,
	"scheduled":            CheckRunning,
	"manual":               CheckRunning,
	"skipped":              CheckNoPipeline,
}

// PipelineState summarises a pipeline's status.
func PipelineState(p *Pipeline) CheckState {
	if p == nil {
		return CheckNoPipeline
	}
	if state, ok := pipelineStates[p.Status]; ok {
		return state
	}
	return CheckUnknown
}

// RepoChecks is one related MR of a repo with its pipeline and (when asked
// for) open threads, or the repo alone when it has no MR. Branch is the MR's
// source branch, else the workspace branch. Err is set whenever State is
// CheckUnknown. ThreadsLoaded tells "no open threads" apart from "threads not
// fetched". Relations, Checkouts and BaseMissing say why the MR is listed.
type RepoChecks struct {
	Repo          string
	Dir           string
	Branch        string
	MR            *MergeRequest
	Relations     Relation
	Checkouts     []string
	BaseMissing   bool
	Pipeline      *Pipeline
	Threads       []Discussion
	ThreadsLoaded bool
	State         CheckState
	Err           error
}
