package retro

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Skowt/medusa/internal/journal"
)

// claudeTranscriptRetentionDays is Claude Code's default cleanupPeriodDays:
// transcripts older than this are deleted at startup.
const claudeTranscriptRetentionDays = 30

// sortedEntries returns the entries oldest first. Appends can land out of
// order, so file order is not trusted to be chronological.
func sortedEntries(entries []journal.Entry) []journal.Entry {
	sorted := append([]journal.Entry(nil), entries...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Ts.Before(sorted[j].Ts) })
	return sorted
}

func renderJournal(label string, entries []journal.Entry) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Journal: %s\n\n", label)
	fmt.Fprintf(&b, "%d entries, oldest first. Kinds: `system` is Medusa, `user` is the human, "+
		"`decision`, `contract` and `heads-up` are agents.\n\n", len(entries))

	for _, entry := range sortedEntries(entries) {
		fields := []string{formatTime(entry.Ts), string(entry.Kind)}
		if entry.Ticket != "" {
			fields = append(fields, entry.Ticket)
		}
		if entry.Workspace != "" {
			fields = append(fields, entry.Workspace)
		}
		text := strings.ReplaceAll(entry.Text, "\n", "\n  ")
		fmt.Fprintf(&b, "- %s: %s\n", strings.Join(fields, " · "), text)
		if len(entry.Files) > 0 {
			fmt.Fprintf(&b, "  files: %s\n", strings.Join(entry.Files, ", "))
		}
	}

	return b.String()
}

func renderWorkspaces(label string, workspaces []Workspace, journalOnly []journalOnlyWorkspace, digests []writtenDigest, workspacesRoot string) string {
	sessionCounts := map[string]int{}
	for _, digest := range digests {
		sessionCounts[digest.Workspace]++
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# Workspaces: %s\n\n", label)
	fmt.Fprintf(&b, "%d in the registry (archived and merged ones included), %d known only from the journal.\n",
		len(workspaces), len(journalOnly))

	for _, ws := range workspaces {
		fmt.Fprintf(&b, "\n## %s\n\n", ws.Name)
		fmt.Fprintf(&b, "- Status: %s (changed %s)\n", statusName(ws.Status), formatTime(ws.StatusChanged))
		fmt.Fprintf(&b, "- Branch: %s\n- Repos: %s\n", ws.Branch, strings.Join(ws.Repos, ", "))
		fmt.Fprintf(&b, "- Created: %s\n- Archived: %s\n", formatTime(ws.Created), formatTime(ws.ArchivedAt))
		fmt.Fprintf(&b, "- Directories: %s\n", strings.Join(ws.Roots, ", "))
		fmt.Fprintf(&b, "- Sessions found: %d\n", sessionCounts[ws.Name])
	}

	if len(journalOnly) == 0 {
		return b.String()
	}
	b.WriteString("\n## Only in the journal\n\nDeleted from the registry. Their branch, repos and dates are gone; " +
		"the journal entries are all that is left.\n")
	for _, ws := range journalOnly {
		fmt.Fprintf(&b, "\n### %s (deleted from the registry)\n\n", ws.Name)
		fmt.Fprintf(&b, "- Journal entries: %d, %s to %s\n", ws.Entries, formatTime(ws.FirstMention), formatTime(ws.LastMention))
		fmt.Fprintf(&b, "- Sessions found: %d (matched by its default directory under %s)\n", sessionCounts[ws.Name], workspacesRoot)
	}

	return b.String()
}

func statusName(status string) string {
	if status == "" {
		return "none"
	}
	return status
}

func renderReadme(label string, now time.Time, summary Summary) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Group retro: %s\n\n", label)
	fmt.Fprintf(&b, "Collected by Medusa on %s. No model has read these files yet: hand `%s` to an agent.\n\n",
		formatTime(now), promptFile)
	fmt.Fprintf(&b, "%s\n\n", summaryLine(summary))
	b.WriteString("| File | Contents |\n|---|---|\n")
	fmt.Fprintf(&b, "| `%s` | What to write and how to cite it |\n", promptFile)
	fmt.Fprintf(&b, "| `%s` | The group's full journal, oldest first |\n", journalFile)
	fmt.Fprintf(&b, "| `%s` | Every workspace of the group, deleted ones included |\n", workspacesFile)
	fmt.Fprintf(&b, "| `%s/<workspace>/<session-id>.md` | Prompts and assistant replies per Claude session |\n", sessionsDir)
	return b.String()
}

func summaryLine(summary Summary) string {
	return fmt.Sprintf("Summary: %d workspaces (%d in the registry, %d only in the journal) · %d journal entries · "+
		"%d sessions (%d truncated) · sessions from %s to %s.",
		summary.RegistryWorkspaces+summary.JournalOnlyWorkspaces, summary.RegistryWorkspaces,
		summary.JournalOnlyWorkspaces, summary.JournalEntries, summary.Sessions, summary.TruncatedSessions,
		formatDay(summary.EarliestSession), formatDay(summary.LatestSession))
}

func renderPrompt(label string, summary Summary) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Write a retro for the %q group\n\n", label)
	b.WriteString("You are writing a retrospective of the work done in one group of Medusa workspaces. " +
		"Everything you need is in this directory.\n\n")
	b.WriteString("## Read\n\n")
	fmt.Fprintf(&b, "1. `%s` for the counts and the coverage window.\n", readmeFile)
	fmt.Fprintf(&b, "2. `%s` for the workspaces, their status and dates.\n", workspacesFile)
	fmt.Fprintf(&b, "3. `%s` for the decisions, contracts and heads-ups the agents and the human recorded.\n", journalFile)
	fmt.Fprintf(&b, "4. Every file under `%s/` for what was asked and answered in each session.\n\n", sessionsDir)
	b.WriteString("## Write\n\nA retro with these sections:\n\n")
	b.WriteString("1. **Timeline**: what happened, in order, per workspace where that helps.\n")
	b.WriteString("2. **What went well**.\n")
	b.WriteString("3. **Pain points**: rework, blockers, misunderstandings, repeated corrections.\n")
	b.WriteString("4. **Decisions**: which held and which were reversed, and what reversed them.\n")
	b.WriteString("5. **Recommendations**: concrete changes for the next group of work.\n")
	b.WriteString("6. **Coverage**: what these files cannot tell you (see below).\n\n")
	b.WriteString("## Rules\n\n")
	b.WriteString("- Cite the file path for every claim, e.g. `sessions/PE-12/<id>.md` or `journal.md`, " +
		"with the timestamp of the line you rely on.\n")
	b.WriteString("- Mark anything you infer rather than read as your inference.\n")
	b.WriteString("- Do not invent events to fill a gap. Say the gap exists.\n\n")
	b.WriteString("## Coverage gap\n\n")
	b.WriteString(coverageNote(summary))
	return b.String()
}

// coverageNote states which part of the group's history has no transcripts.
// Claude Code deletes old transcripts, so the journal can reach further back
// than the sessions do.
func coverageNote(summary Summary) string {
	retention := fmt.Sprintf("Claude Code deletes session transcripts older than about %d days "+
		"(its `cleanupPeriodDays` setting), so older sessions are not in this bundle.", claudeTranscriptRetentionDays)
	if summary.Sessions == 0 {
		return retention + " No session transcripts were found for this group: the retro rests on " +
			"the journal and the workspace list alone. State that in the Coverage section.\n"
	}

	note := fmt.Sprintf("%s The earliest session found starts %s; the latest ends %s.",
		retention, formatDay(summary.EarliestSession), formatDay(summary.LatestSession))
	// Compared by day, the precision the note prints, so it never names an
	// empty range.
	if !summary.EarliestActivity.IsZero() && formatDay(summary.EarliestActivity) < formatDay(summary.EarliestSession) {
		note += fmt.Sprintf(" The group's history reaches back to %s, so everything between %s and %s "+
			"is covered by the journal and the workspace list only.",
			formatDay(summary.EarliestActivity), formatDay(summary.EarliestActivity), formatDay(summary.EarliestSession))
	}
	if summary.TruncatedSessions > 0 {
		note += fmt.Sprintf(" %d session digests were truncated; each names its full transcript.", summary.TruncatedSessions)
	}

	return note + " Name this gap in the Coverage section.\n"
}
