package ticketlaunch

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Skowt/medusa/internal/ui/common"
)

const (
	boxWidth    = 80
	minBoxWidth = 44
	// chromeLines is border, padding, title, the five field lines, dividers,
	// error, footer and the checklist's own filter lines.
	chromeLines = 18
	maxRows     = 14
	// presetBlockLines is the presets block at its largest: header, five
	// presets and a blank line.
	presetBlockLines = 7
)

// View renders the dialog box.
func (d *Dialog) View() string {
	if !d.Visible() {
		return ""
	}
	width := d.boxWidth() - 6
	title := lipgloss.NewStyle().Bold(true).Foreground(common.ColorPrimary).Render("New Ticket Workspace")
	lines := []string{title, "", "Ticket:  " + d.input.View(), d.keyLine(width)}
	lines = append(lines,
		fit("Skill:   "+d.skill()+muted("   tab to change"), width),
		fit("Profile: "+d.profile()+muted("   ctrl+p to change"), width),
		fit(muted("Prompt:  "+d.prompt()), width),
		divider(width),
	)
	lines = append(lines, d.list.Lines(width, d.rows(), d.focus == focusRepos)...)
	lines = append(lines, divider(width), d.footer(width))
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(common.ColorBorderFocused).
		Padding(1, 2).
		Width(d.boxWidth()).
		Render(strings.Join(lines, "\n"))
}

// keyLine shows the inline error, else the workspace and branch the key gives.
func (d *Dialog) keyLine(width int) string {
	if d.errText != "" {
		return lipgloss.NewStyle().Foreground(common.ColorError).Render(fit("         "+d.errText, width))
	}
	if d.key == "" {
		return ""
	}
	return muted(fit("         → workspace and branch "+d.key, width))
}

func (d *Dialog) prompt() string {
	if d.key == "" || d.cfg.Link == nil {
		return d.skill() + " <link>"
	}
	return d.skill() + " " + d.cfg.Link(d.key)
}

func (d *Dialog) footer(width int) string {
	if !d.showKeymapHints {
		return muted("enter create & start · esc cancel")
	}
	return muted(fit("↓ repos · type filter · space tick · 1–5 recent · enter create & start · esc", width))
}

func (d *Dialog) boxWidth() int {
	width := boxWidth
	if d.width > 0 {
		width = min(width, d.width-4)
	}
	return max(width, minBoxWidth)
}

func (d *Dialog) rows() int {
	rows := maxRows
	if d.height > 0 {
		rows = min(rows, d.height-chromeLines-presetBlockLines)
	}
	return max(rows, 3)
}

func divider(width int) string { return muted(strings.Repeat("─", width)) }

func muted(text string) string {
	return lipgloss.NewStyle().Foreground(common.ColorMuted).Render(text)
}

func fit(text string, width int) string { return ansi.Truncate(text, width, "…") }
