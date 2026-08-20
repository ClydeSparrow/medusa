package common

import (
	"fmt"
	"image/color"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Skowt/medusa/internal/journal"
)

const (
	// journalBadgeWidth is the width of the kind column. "[heads-up]" is the
	// widest badge, and a fixed column is what keeps the text column aligned
	// across entries of different kinds.
	journalBadgeWidth = 10
	// journalChromeLines is every line the box spends on framing: border,
	// vertical padding, title, the blank line under it, divider and footer.
	journalChromeLines  = 8
	journalBoxWidth     = 78
	journalMinBoxWidth  = 40
	journalMinTextWidth = 12
	journalMaxBodyLines = 24
	journalEmptyText    = "No entries yet — press a to add one"
)

// JournalOverlay renders one group's journal as a flat timeline. It is a pure
// view: entries arrive through SetEntries and it never reads the store itself.
type JournalOverlay struct {
	visible         bool
	width           int
	height          int
	styles          Styles
	showKeymapHints bool

	label   string
	entries []journal.Entry

	// lines is the rendered timeline, rebuilt whenever the entries, the size
	// or the styles change; scrollOffset indexes into it.
	lines        []string
	scrollOffset int

	// Cached dialog dimensions for hit testing.
	dialogWidth  int
	dialogHeight int
}

// NewJournalOverlay creates an empty, hidden journal overlay.
func NewJournalOverlay() *JournalOverlay {
	return &JournalOverlay{styles: DefaultStyles()}
}

// SetStyles updates the overlay styles (for theme changes).
func (j *JournalOverlay) SetStyles(styles Styles) {
	j.styles = styles
	j.rebuild()
}

// SetShowKeymapHints controls whether the footer renders its key hints.
func (j *JournalOverlay) SetShowKeymapHints(show bool) {
	j.showKeymapHints = show
}

// SetSize sets the overlay size.
func (j *JournalOverlay) SetSize(width, height int) {
	j.width = width
	j.height = height
	j.rebuild()
}

// SetEntries replaces the displayed group and its entries, oldest first.
//
// Every displayed field is sanitized on the way in rather than at render time,
// so nothing downstream — the title, the timeline, ansi.Wrap — can be handed a
// control byte. Journals written by older builds or edited by hand are still on
// disk, and one escape sequence in an entry corrupts the whole overlay frame.
// The store's entries are left untouched: this builds its own copies.
func (j *JournalOverlay) SetEntries(label string, entries []journal.Entry) {
	j.label = journal.SanitizeText(label)
	j.entries = make([]journal.Entry, len(entries))
	for i, e := range entries {
		e.Kind = journal.Kind(journal.SanitizeText(string(e.Kind)))
		e.Ticket = journal.SanitizeText(e.Ticket)
		e.Text = journal.SanitizeText(e.Text)
		e.Files = sanitizeFiles(e.Files)
		j.entries[i] = e
	}
	j.rebuild()
}

// sanitizeFiles returns a sanitized copy of an entry's file list.
func sanitizeFiles(files []string) []string {
	if len(files) == 0 {
		return nil
	}
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = journal.SanitizeText(f)
	}
	return out
}

// Label returns the group label currently displayed.
func (j *JournalOverlay) Label() string { return j.label }

// Visible returns whether the overlay is visible.
func (j *JournalOverlay) Visible() bool { return j.visible }

// Show reveals the overlay scrolled to the newest entry.
func (j *JournalOverlay) Show() {
	j.visible = true
	j.rebuild()
	j.scrollOffset = j.maxScroll()
}

// Hide hides the overlay and resets its scroll position.
func (j *JournalOverlay) Hide() {
	j.visible = false
	j.scrollOffset = 0
}

// JournalResult indicates what happened after Update.
type JournalResult int

const (
	JournalResultNone    JournalResult = iota // No action needed
	JournalResultClosed                       // Overlay was closed
	JournalResultAddNote                      // User asked to add a note
)

// Update handles keyboard and mouse input for the journal overlay.
func (j *JournalOverlay) Update(msg tea.Msg) (*JournalOverlay, JournalResult, tea.Cmd) {
	if !j.visible {
		return j, JournalResultNone, nil
	}

	switch msg := msg.(type) {
	case tea.MouseWheelMsg:
		switch msg.Button {
		case tea.MouseWheelUp:
			j.scroll(-1)
		case tea.MouseWheelDown:
			j.scroll(1)
		}
		return j, JournalResultNone, nil

	case tea.KeyPressMsg:
		switch {
		case key.Matches(msg, key.NewBinding(key.WithKeys("esc", "q"))):
			j.Hide()
			return j, JournalResultClosed, nil
		case key.Matches(msg, key.NewBinding(key.WithKeys("j", "down"))):
			j.scroll(1)
		case key.Matches(msg, key.NewBinding(key.WithKeys("k", "up"))):
			j.scroll(-1)
		case key.Matches(msg, key.NewBinding(key.WithKeys("g", "home"))):
			j.scrollOffset = 0
		case key.Matches(msg, key.NewBinding(key.WithKeys("G", "end"))):
			j.scrollOffset = j.maxScroll()
		case key.Matches(msg, key.NewBinding(key.WithKeys("a"))):
			return j, JournalResultAddNote, nil
		}
	}

	return j, JournalResultNone, nil
}

func (j *JournalOverlay) scroll(delta int) {
	j.scrollOffset += delta
	j.clampScroll()
}

func (j *JournalOverlay) clampScroll() {
	if j.scrollOffset > j.maxScroll() {
		j.scrollOffset = j.maxScroll()
	}
	if j.scrollOffset < 0 {
		j.scrollOffset = 0
	}
}

func (j *JournalOverlay) maxScroll() int {
	if over := len(j.lines) - j.bodyHeight(); over > 0 {
		return over
	}
	return 0
}

// bodyHeight is how many timeline lines fit between the title and the footer.
func (j *JournalOverlay) bodyHeight() int {
	height := journalMaxBodyLines
	if j.height > 0 && j.height-journalChromeLines < height {
		height = j.height - journalChromeLines
	}
	if height < 1 {
		height = 1
	}
	return height
}

// boxWidth is the content width of the bordered box, terminal permitting.
func (j *JournalOverlay) boxWidth() int {
	width := journalBoxWidth
	if j.width > 0 && width > j.width-4 {
		width = j.width - 4
	}
	if width < journalMinBoxWidth && j.width > 0 {
		width = min(journalMinBoxWidth, j.width-2)
	}
	if width < 20 {
		width = 20
	}
	return width
}

// textWidth is the usable width inside the box's border and horizontal
// padding, matching the allowance HelpOverlay's divider uses.
func (j *JournalOverlay) textWidth() int {
	return j.boxWidth() - 6
}

// visibleLines returns the timeline slice the current scroll position shows.
func (j *JournalOverlay) visibleLines() []string {
	j.clampScroll()
	end := j.scrollOffset + j.bodyHeight()
	if end > len(j.lines) {
		end = len(j.lines)
	}
	return j.lines[j.scrollOffset:end]
}

// rebuild re-renders the timeline and re-clamps the scroll position.
func (j *JournalOverlay) rebuild() {
	j.lines = j.renderTimeline(time.Now())
	j.clampScroll()
}

// renderTimeline lays every entry out as time, kind badge, ticket and wrapped
// text, with continuation and file lines indented to the text column.
func (j *JournalOverlay) renderTimeline(now time.Time) []string {
	if len(j.entries) == 0 {
		return nil
	}

	stamps := make([]string, len(j.entries))
	timeWidth, ticketWidth := 0, 0
	for i, entry := range j.entries {
		stamps[i] = formatJournalTime(entry.Ts, now)
		timeWidth = max(timeWidth, len(stamps[i]))
		ticketWidth = max(ticketWidth, len(entry.Ticket))
	}

	prefixWidth := 1 + timeWidth + 2 + journalBadgeWidth + 1
	if ticketWidth > 0 {
		prefixWidth += ticketWidth + 2
	}
	textWidth := max(j.textWidth()-prefixWidth, journalMinTextWidth)
	indent := strings.Repeat(" ", prefixWidth)

	var lines []string
	for i, entry := range j.entries {
		head := " " + j.styles.Muted.Render(pad(stamps[i], timeWidth)) + "  " + renderJournalBadge(entry.Kind)
		if ticketWidth > 0 {
			head += lipgloss.NewStyle().Foreground(ColorInfo).Render(pad(entry.Ticket, ticketWidth)) + "  "
		}

		body := strings.Split(ansi.Wrap(entry.Text, textWidth, " "), "\n")
		textStyle := lipgloss.NewStyle().Foreground(ColorForeground)
		for n, line := range body {
			if n == 0 {
				lines = append(lines, head+textStyle.Render(line))
				continue
			}
			lines = append(lines, indent+textStyle.Render(line))
		}
		for _, file := range entry.Files {
			lines = append(lines, indent+j.styles.Muted.Render("↳ "+ansi.Truncate(file, textWidth-2, "…")))
		}
	}
	return lines
}

// renderJournalBadge renders the kind badge padded to a fixed column width.
func renderJournalBadge(kind journal.Kind) string {
	badge := "[" + string(kind) + "]"
	trailing := journalBadgeWidth - len(badge) + 1
	if trailing < 1 {
		trailing = 1
	}
	return lipgloss.NewStyle().Foreground(journalKindColor(kind)).Render(badge) + strings.Repeat(" ", trailing)
}

// journalKindColor maps a kind to its theme color. Heads-up takes the theme's
// secondary accent rather than a second yellow, so it stays distinct from the
// contract badge next to it.
func journalKindColor(kind journal.Kind) color.Color {
	switch kind {
	case journal.KindContract:
		return ColorWarning
	case journal.KindDecision:
		return ColorInfo
	case journal.KindHeadsUp:
		return ColorSecondary
	case journal.KindUser:
		return ColorSuccess
	default:
		return ColorMuted
	}
}

// formatJournalTime shows the clock for entries from today and adds the date
// for older ones.
func formatJournalTime(ts, now time.Time) string {
	if ts.Year() == now.Year() && ts.YearDay() == now.YearDay() {
		return ts.Format("15:04")
	}
	return ts.Format("Jan 02 15:04")
}

func pad(s string, width int) string {
	return fmt.Sprintf("%-*s", width, s)
}
