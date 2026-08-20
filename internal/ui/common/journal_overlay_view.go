package common

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
)

// View renders the journal overlay.
func (j *JournalOverlay) View() string {
	if !j.visible {
		return ""
	}

	boxWidth := j.boxWidth()
	title := lipgloss.NewStyle().
		Bold(true).
		Foreground(ColorPrimary).
		Render("Journal — " + j.label)

	lines := []string{title, ""}
	if len(j.lines) == 0 {
		lines = append(lines, j.emptyLine())
	} else {
		lines = append(lines, j.visibleLines()...)
	}

	divider := lipgloss.NewStyle().
		Foreground(ColorBorder).
		Render(strings.Repeat("─", max(j.textWidth(), 1)))
	lines = append(lines, divider, j.footer())

	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(ColorBorderFocused).
		Padding(1, 2).
		Width(boxWidth).
		Render(strings.Join(lines, "\n"))

	j.dialogWidth = lipgloss.Width(box)
	j.dialogHeight = lipgloss.Height(box)
	return box
}

// emptyLine centers the empty-journal prompt in the content width.
func (j *JournalOverlay) emptyLine() string {
	indent := (j.textWidth() - lipgloss.Width(journalEmptyText)) / 2
	if indent < 0 {
		indent = 0
	}
	return strings.Repeat(" ", indent) + j.styles.Muted.Render(journalEmptyText)
}

// footer shows the entry count, plus the key hints unless they are turned off.
func (j *JournalOverlay) footer() string {
	text := fmt.Sprintf("%d entries", len(j.entries))
	if j.showKeymapHints {
		text += " · j/k scroll · a add note · esc close"
	}
	return j.styles.Help.Render(text)
}

// ContainsClick reports whether absolute screen coordinates fall inside the
// overlay box.
func (j *JournalOverlay) ContainsClick(x, y int) bool {
	if !j.visible || j.dialogWidth == 0 || j.dialogHeight == 0 {
		return false
	}
	boxX := max((j.width-j.dialogWidth)/2, 0)
	boxY := max((j.height-j.dialogHeight)/2, 0)
	return x >= boxX && x < boxX+j.dialogWidth &&
		y >= boxY && y < boxY+j.dialogHeight
}
