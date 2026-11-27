package mrmonitor

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Skowt/medusa/internal/git"
	"github.com/Skowt/medusa/internal/journal"
	"github.com/Skowt/medusa/internal/ui/common"
)

const (
	title         = "MR & CI — all workspaces"
	maxNameColumn = 18
	mrColumn      = 7
	stateColumn   = 11
	noMRText      = "—"
	threadNoun    = "thread"
)

var stateLabels = map[git.CheckState]string{
	git.CheckFailed: "✗ failed", git.CheckRunning: "● running", git.CheckUnknown: "? unknown",
	git.CheckPassed: "✓ passed", git.CheckNoPipeline: "no pipeline", git.CheckNoMR: "no MR",
}

var stateColors = map[git.CheckState]color.Color{
	git.CheckFailed: common.ColorError, git.CheckRunning: common.ColorWarning, git.CheckPassed: common.ColorSuccess,
}

// View renders the whole screen. now is passed in so "refreshed Xm ago" is
// testable.
func (m *Model) View(now time.Time) string {
	if !m.visible {
		return ""
	}
	lines := []string{m.titleLine(now), ""}
	lines = append(lines, m.bodyLines()...)
	for len(lines) < m.height-2 {
		lines = append(lines, "")
	}
	lines = append(lines, m.noteLine(), m.footer())
	return lipgloss.NewStyle().Width(m.width).Height(m.height).MaxHeight(m.height).
		Background(common.ColorBackground).Render(strings.Join(lines, "\n"))
}

func (m *Model) titleLine(now time.Time) string {
	left := lipgloss.NewStyle().Bold(true).Foreground(common.ColorPrimary).Render(title)
	right := muted(refreshedText(m.polledAt, now, m.refreshing))
	gap := max(m.width-lipgloss.Width(left)-lipgloss.Width(right), 1)
	return left + strings.Repeat(" ", gap) + right
}

// refreshedText says how old the cache is.
func refreshedText(polledAt, now time.Time, refreshing bool) string {
	text := "waiting for the first poll"
	if !polledAt.IsZero() {
		age := now.Sub(polledAt)
		switch {
		case age < time.Minute:
			text = "refreshed just now"
		case age < time.Hour:
			text = fmt.Sprintf("refreshed %dm ago", int(age.Minutes()))
		default:
			text = fmt.Sprintf("refreshed %dh ago", int(age.Hours()))
		}
	}
	if refreshing {
		text += " · refreshing…"
	}
	return text
}

func (m *Model) bodyLines() []string {
	if len(m.lines) == 0 {
		return []string{muted("No live workspaces")}
	}
	nameWidth, repoWidth := m.columnWidths()
	start := m.offset()
	end := min(start+m.bodyHeight(), len(m.lines))
	out := make([]string, 0, end-start)
	for i := start; i < end; i++ {
		out = append(out, m.renderLine(m.lines[i], i == m.cursor, nameWidth, repoWidth))
	}
	return out
}

func (m *Model) columnWidths() (nameWidth, repoWidth int) {
	for _, l := range m.lines {
		nameWidth = max(nameWidth, lipgloss.Width(l.WorkspaceName))
		repoWidth = max(repoWidth, lipgloss.Width(l.Repo.Name))
	}
	return min(nameWidth, maxNameColumn), min(repoWidth, maxNameColumn)
}

func (m *Model) renderLine(l Line, selected bool, nameWidth, repoWidth int) string {
	name := ""
	if l.FirstOfGroup {
		name = clean(l.WorkspaceName)
	}
	state := git.CheckNoMR
	if l.Repo.Checks != nil {
		state = l.Repo.Checks.State
	}
	cells := pad(name, nameWidth) + "  " + pad(clean(l.Repo.Name), repoWidth) + "  " + pad(mrText(l.Repo.Checks), mrColumn)
	stateStyle := lipgloss.NewStyle().Foreground(stateColor(state))
	base := lipgloss.NewStyle()
	if selected {
		base = base.Bold(true).Background(common.ColorSelection)
		stateStyle = stateStyle.Bold(true).Background(common.ColorSelection)
	}
	rest := detailText(l.Repo.Checks)
	text := base.Render(cells+" ") + stateStyle.Render(pad(stateLabels[state], stateColumn)) + base.Render(" "+rest)
	return ansi.Truncate(text, m.width, "…")
}

func stateColor(state git.CheckState) color.Color {
	if c, ok := stateColors[state]; ok {
		return c
	}
	return common.ColorMuted
}

func mrText(rc *git.RepoChecks) string {
	if rc == nil || rc.MR == nil {
		return noMRText
	}
	return fmt.Sprintf("!%d", rc.MR.IID)
}

// detailText is what follows the state: the failed job, the running job and
// progress, or why the lookup failed, then the open thread count when known.
func detailText(rc *git.RepoChecks) string {
	if rc == nil {
		return ""
	}
	var parts []string
	switch rc.State {
	case git.CheckFailed:
		parts = append(parts, clean(FailedJobName(rc.Pipeline)))
	case git.CheckRunning:
		parts = append(parts, clean(RunningProgress(rc.Pipeline)))
	case git.CheckUnknown:
		parts = append(parts, errLine(rc.Err))
	}
	if rc.ThreadsLoaded && len(rc.Threads) > 0 {
		parts = append(parts, plural(len(rc.Threads), threadNoun))
	}
	return strings.Join(nonEmpty(parts), "   ")
}

func (m *Model) noteLine() string {
	return lipgloss.NewStyle().Foreground(common.ColorWarning).Render(m.note)
}

func (m *Model) footer() string {
	if !m.showKeymapHints {
		return muted("esc close")
	}
	return muted("j/k move · enter checks · s send failed log · o open MR · r refresh · esc close")
}

func pad(text string, width int) string {
	text = ansi.Truncate(text, width, "…")
	return text + strings.Repeat(" ", max(width-lipgloss.Width(text), 0))
}

func nonEmpty(parts []string) []string {
	out := parts[:0]
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func errLine(err error) string {
	if err == nil {
		return ""
	}
	line, _, _ := strings.Cut(err.Error(), "\n")
	return clean(line)
}

// clean strips control bytes from GitLab and user text before the frame.
func clean(text string) string { return journal.SanitizeText(text) }

func muted(text string) string { return lipgloss.NewStyle().Foreground(common.ColorMuted).Render(text) }
