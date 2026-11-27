package checks

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Skowt/medusa/internal/git"
	"github.com/Skowt/medusa/internal/journal"
	"github.com/Skowt/medusa/internal/ui/common"
)

const (
	boxWidth    = 88
	minBoxWidth = 40
	// chromeLines is every line spent on border, padding, title, divider,
	// note and footer.
	chromeLines  = 9
	maxBodyLines = 24
)

var (
	jobSymbols = map[string]string{"failed": "✗", "success": "✓", "running": "●", "pending": "●", "canceled": "⊘"}
	stateText  = map[git.CheckState]string{
		git.CheckPassed: "✓ passed", git.CheckFailed: "✗ failed", git.CheckRunning: "● running",
		git.CheckNoPipeline: "no pipeline", git.CheckUnknown: "? unknown", git.CheckMRClosed: "MR not open",
	}
)

// View renders the overlay box.
func (o *Overlay) View() string {
	if !o.visible {
		return ""
	}
	body, cursorLine := o.body()
	lines := append([]string{o.title(), ""}, o.window(body, cursorLine)...)
	lines = append(lines, muted(strings.Repeat("─", o.textWidth())), o.noteLine(), o.footer())
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(common.ColorBorderFocused).
		Padding(1, 2).
		Width(o.boxWidth()).
		Render(strings.Join(lines, "\n"))
}

func (o *Overlay) title() string {
	text := "Checks — " + o.workspaceName
	if o.repo != "" {
		text += " · " + o.repo
	}
	if o.mrIID != 0 {
		text += fmt.Sprintf(" !%d", o.mrIID)
	}
	switch o.mode {
	case ModeThreads:
		text = "Pick review threads to send"
	case ModePreview:
		text = fmt.Sprintf("Paste into tab %q — Enter pastes, nothing is submitted", o.previewTab)
	}
	return lipgloss.NewStyle().Bold(true).Foreground(common.ColorPrimary).Render(o.fit(text))
}

// body returns the current screen's lines and the line the cursor is on.
func (o *Overlay) body() ([]string, int) {
	switch {
	case o.mode == ModeThreads:
		return o.threadLines()
	case o.mode == ModePreview:
		lines := strings.Split(o.previewText, "\n")
		for i, line := range lines {
			lines[i] = o.fit(previewLine(line))
		}
		o.scroll = min(o.scroll, max(len(lines)-1, 0))
		return lines, -1
	case o.loading && o.repos == nil:
		return []string{muted("Loading from GitLab…")}, -1
	}
	return o.summaryLines()
}

func (o *Overlay) summaryLines() ([]string, int) {
	var lines []string
	cursorLine := -1
	if len(o.repos) == 0 {
		return []string{muted("No open MR for this workspace's branches")}, -1
	}
	jobIndex := 0
	for _, r := range o.repos {
		if len(o.repos) > 1 {
			lines = append(lines, lipgloss.NewStyle().Bold(true).Render(r.Repo))
		}
		lines = append(lines, o.repoHeader(r)...)
		for _, job := range shownJobs(r.Pipeline) {
			if jobIndex == o.jobCursor {
				cursorLine = len(lines)
			}
			lines = append(lines, o.jobLine(job, jobIndex == o.jobCursor))
			jobIndex++
		}
	}
	return lines, cursorLine
}

func (o *Overlay) repoHeader(r git.RepoChecks) []string {
	if r.State == git.CheckUnknown {
		return []string{o.fit("? glab failed: " + firstLine(r.Err))}
	}
	if r.MR == nil {
		return []string{muted(o.fit("No open MR for " + r.Branch))}
	}
	mr := fmt.Sprintf("MR !%d  %s    %s · %s", r.MR.IID, clean(r.MR.Title), mrStateText(r.MR.State), plural(len(r.Threads), "unresolved thread"))
	pipeline := "Pipeline: none yet"
	if r.Pipeline != nil {
		pipeline = fmt.Sprintf("Pipeline #%d  %s", r.Pipeline.ID, stateText[r.State])
	}
	return []string{o.fit(mr), o.fit(pipeline)}
}

func (o *Overlay) jobLine(job git.Job, selected bool) string {
	symbol := jobSymbols[job.Status]
	text := fmt.Sprintf("  %s %-24s %s", symbol, clean(job.Name), (time.Duration(job.Duration) * time.Second).String())
	if job.Failed() && job.AllowFailure {
		text += "  (allowed to fail)"
	}
	return o.cursorStyle(selected).Render(o.fit(text))
}

func (o *Overlay) threadLines() ([]string, int) {
	lines := make([]string, 0, len(o.threads))
	for i, t := range o.threads {
		box := "[ ]"
		if o.picked[i] {
			box = "[x]"
		}
		text := fmt.Sprintf("%s !%d @%s", box, t.Repo.MR.IID, clean(t.Thread.Author()))
		if loc := t.Thread.Location(); loc != "" {
			text += "  " + clean(loc)
		}
		text += "  " + clean(t.Thread.FirstLine())
		lines = append(lines, o.cursorStyle(i == o.threadCursor).Render(o.fit(text)))
	}
	return lines, o.threadCursor
}

// window returns the slice of body that fits, keeping the cursor in view.
func (o *Overlay) window(body []string, cursorLine int) []string {
	height := o.bodyHeight()
	if len(body) <= height {
		return body
	}
	start := o.scroll
	if cursorLine >= 0 {
		start = max(cursorLine-height+1, 0)
	}
	start = min(start, len(body)-height)
	return body[start : start+height]
}

func (o *Overlay) noteLine() string {
	if o.loading && o.repos != nil {
		return muted("Refreshing…")
	}
	return lipgloss.NewStyle().Foreground(common.ColorWarning).Render(o.fit(o.note))
}

func (o *Overlay) footer() string {
	if !o.showKeymapHints {
		return muted("esc close")
	}
	hints := map[Mode]string{
		ModeSummary: "s send failed job log · t pick threads · o open MR · r refresh · esc",
		ModeThreads: "space pick · a all · enter preview · esc back",
		ModePreview: "enter paste (not submitted) · j/k scroll · esc back",
	}
	return muted(o.fit(hints[o.mode]))
}

func (o *Overlay) cursorStyle(selected bool) lipgloss.Style {
	if !selected {
		return lipgloss.NewStyle()
	}
	return lipgloss.NewStyle().Bold(true).Background(common.ColorSelection)
}

func (o *Overlay) boxWidth() int {
	width := boxWidth
	if o.width > 0 {
		width = min(width, o.width-4)
	}
	return max(width, minBoxWidth)
}

func (o *Overlay) textWidth() int { return o.boxWidth() - 6 }

func (o *Overlay) bodyHeight() int {
	height := maxBodyLines
	if o.height > 0 {
		height = min(height, o.height-chromeLines)
	}
	return max(height, 1)
}

func (o *Overlay) fit(text string) string { return ansi.Truncate(text, o.textWidth(), "…") }

// clean strips control bytes from GitLab text before it reaches the frame.
func clean(text string) string { return journal.SanitizeText(text) }

// previewLine strips control bytes but keeps a log line's indentation.
func previewLine(line string) string {
	line = strings.ReplaceAll(line, "\t", "    ")
	return strings.Map(func(r rune) rune {
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
			return -1
		}
		return r
	}, line)
}

// mrStateText shortens GitLab's "opened" to the "open" people say.
func mrStateText(state string) string {
	if state == "opened" {
		return "open"
	}
	return clean(state)
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func firstLine(err error) string {
	if err == nil {
		return ""
	}
	line, _, _ := strings.Cut(err.Error(), "\n")
	return clean(line)
}

func muted(text string) string { return lipgloss.NewStyle().Foreground(common.ColorMuted).Render(text) }
