// Package retro writes a group retro bundle: one directory holding a group's
// journal, its workspaces and a digest of every Claude session run inside
// them, plus a prompt that asks an agent to write the retro. Medusa calls no
// model itself; the bundle is the hand-off.
package retro

import (
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/Skowt/medusa/internal/journal"
	"github.com/Skowt/medusa/internal/skillstats"
)

const (
	journalFile    = "journal.md"
	workspacesFile = "workspaces.md"
	sessionsDir    = "sessions"
	promptFile     = "RETRO_PROMPT.md"
	readmeFile     = "README.md"

	bundleTimeLayout = "20060102-150405"
	entryTimeLayout  = "2006-01-02 15:04:05Z"
	dayLayout        = "2006-01-02"
)

// Workspace is a snapshot of one registry workspace. The caller takes it on
// the UI thread, so the build never reads a *data.Workspace that a reload may
// be writing at the same time.
type Workspace struct {
	Name          string
	Branch        string
	Status        string
	Repos         []string
	Roots         []string // Root() first, then each worktree root
	Created       time.Time
	StatusChanged time.Time
	ArchivedAt    time.Time
}

// Input is everything a bundle is built from.
type Input struct {
	Label       string
	Workspaces  []Workspace
	Journal     []journal.Entry
	Transcripts []skillstats.Transcript
	// WorkspacesRoot is where Medusa creates workspace directories. A
	// workspace deleted from the registry is known only by name, so its
	// sessions are matched against the directory it would have had there.
	WorkspacesRoot string
	OutRoot        string
	Now            time.Time
}

// Bundle describes a written retro bundle.
type Bundle struct {
	Dir     string
	Summary Summary
}

// Build writes the bundle under in.OutRoot and returns where it went.
func Build(in Input) (Bundle, error) {
	dir := filepath.Join(in.OutRoot, hex.EncodeToString([]byte(in.Label))+"-"+in.Now.Format(bundleTimeLayout))
	if err := os.MkdirAll(in.OutRoot, 0o755); err != nil {
		return Bundle{}, fmt.Errorf("retro: create %s: %w", in.OutRoot, err)
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		return Bundle{}, fmt.Errorf("retro: create %s: %w", dir, err)
	}

	journalOnly := journalOnlyWorkspaces(in.Journal, in.Workspaces)
	sessions := collectSessions(in.Transcripts, sessionTargets(in.Workspaces, journalOnly, in.WorkspacesRoot))
	digests, err := writeDigests(dir, sessions)
	if err != nil {
		return Bundle{}, err
	}

	summary := summarize(in, journalOnly, digests)
	files := map[string]string{
		journalFile:    renderJournal(in.Label, in.Journal),
		workspacesFile: renderWorkspaces(in.Label, in.Workspaces, journalOnly, digests, in.WorkspacesRoot),
		promptFile:     renderPrompt(in.Label, summary),
		readmeFile:     renderReadme(in.Label, in.Now, summary),
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			return Bundle{}, fmt.Errorf("retro: write %s: %w", name, err)
		}
	}

	return Bundle{Dir: dir, Summary: summary}, nil
}

// journalOnlyWorkspace is a workspace name the journal mentions but the
// registry no longer holds.
type journalOnlyWorkspace struct {
	Name         string
	Entries      int
	FirstMention time.Time
	LastMention  time.Time
}

// journalOnlyWorkspaces lists the journal's workspace names that are missing
// from the registry, in order of first mention.
func journalOnlyWorkspaces(entries []journal.Entry, workspaces []Workspace) []journalOnlyWorkspace {
	inRegistry := make(map[string]bool, len(workspaces))
	for _, ws := range workspaces {
		inRegistry[ws.Name] = true
	}

	var names []journalOnlyWorkspace
	index := map[string]int{}
	for _, entry := range sortedEntries(entries) {
		if entry.Workspace == "" || inRegistry[entry.Workspace] {
			continue
		}
		position, seen := index[entry.Workspace]
		if !seen {
			position = len(names)
			index[entry.Workspace] = position
			names = append(names, journalOnlyWorkspace{Name: entry.Workspace, FirstMention: entry.Ts})
		}
		names[position].Entries++
		names[position].LastMention = entry.Ts
	}

	return names
}

// Summary holds the counts and the coverage window the README and the prompt
// report.
type Summary struct {
	RegistryWorkspaces    int
	JournalOnlyWorkspaces int
	JournalEntries        int
	Sessions              int
	TruncatedSessions     int
	EarliestSession       time.Time
	LatestSession         time.Time
	EarliestActivity      time.Time // earliest workspace creation or journal entry
}

func summarize(in Input, journalOnly []journalOnlyWorkspace, digests []writtenDigest) Summary {
	summary := Summary{
		RegistryWorkspaces:    len(in.Workspaces),
		JournalOnlyWorkspaces: len(journalOnly),
		JournalEntries:        len(in.Journal),
		Sessions:              len(digests),
	}
	for _, digest := range digests {
		if digest.Truncated {
			summary.TruncatedSessions++
		}
		summary.EarliestSession = earlier(summary.EarliestSession, digest.First)
		summary.LatestSession = later(summary.LatestSession, digest.Last)
	}

	for _, ws := range in.Workspaces {
		summary.EarliestActivity = earlier(summary.EarliestActivity, ws.Created)
	}
	for _, entry := range in.Journal {
		summary.EarliestActivity = earlier(summary.EarliestActivity, entry.Ts)
	}

	return summary
}

// earlier returns the earlier of two times, treating the zero time as unset.
func earlier(current, candidate time.Time) time.Time {
	if candidate.IsZero() || (!current.IsZero() && current.Before(candidate)) {
		return current
	}
	return candidate
}

// later returns the later of two times, treating the zero time as unset.
func later(current, candidate time.Time) time.Time {
	if candidate.After(current) {
		return candidate
	}
	return current
}
