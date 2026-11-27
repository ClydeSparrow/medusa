// Package repolist is the repo checklist: the repos found under the
// configured roots, most used first, filtered by typing and ticked with space,
// with recent combinations as presets on 1–5. Checklist is the embeddable
// part (the ticket dialog uses it); Overlay wraps it as the standalone
// "Select repos" step of a new workspace.
package repolist

import (
	"fmt"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Skowt/medusa/internal/repoindex"
	"github.com/Skowt/medusa/internal/ui/common"
)

// MaxPresets is how many recent combinations get a digit key.
const MaxPresets = 5

const browseLabel = "Browse… (a repo outside the roots)"

// Preset is one recent repo combination.
type Preset struct {
	Paths []string
	Label string
}

// KeyResult tells the owner what a key did.
type KeyResult int

const (
	KeyIgnored KeyResult = iota // not a checklist key; the owner may use it
	KeyHandled
	KeyBrowse // the Browse row was activated
	KeyLeftTop
)

// Checklist holds the repos, the filter and the ticked paths. Selection order
// is kept: the first ticked repo becomes the workspace's primary repo.
type Checklist struct {
	repos       []repoindex.Repo
	presets     []Preset
	selected    []string
	filter      string
	cursor      int
	loading     bool
	allowBrowse bool
}

// New returns an empty checklist that shows "Scanning…" until SetRepos.
func New(allowBrowse bool) *Checklist {
	return &Checklist{loading: true, allowBrowse: allowBrowse}
}

// SetRepos replaces the offered repos; ticked paths survive.
func (c *Checklist) SetRepos(repos []repoindex.Repo) {
	c.repos = repos
	c.loading = false
	c.cursor = min(c.cursor, max(c.rowCount()-1, 0))
}

// SetPresets sets the recent combinations, newest first.
func (c *Checklist) SetPresets(presets []Preset) {
	c.presets = presets[:min(len(presets), MaxPresets)]
}

// Selected returns the ticked paths in the order they were ticked.
func (c *Checklist) Selected() []string { return append([]string(nil), c.selected...) }

// ApplyPreset replaces the selection with preset i (0-based).
func (c *Checklist) ApplyPreset(i int) bool {
	if i < 0 || i >= len(c.presets) {
		return false
	}
	c.selected = append([]string(nil), c.presets[i].Paths...)
	return true
}

// Filter returns the current filter text.
func (c *Checklist) Filter() string { return c.filter }

// ClearFilter empties the filter.
func (c *Checklist) ClearFilter() {
	c.filter = ""
	c.cursor = 0
}

// HandleKey applies one key press. Digits pick a preset only while the filter
// is empty, so a repo name with a digit in it can still be typed.
func (c *Checklist) HandleKey(msg tea.KeyPressMsg) KeyResult {
	switch msg.String() {
	case "up":
		if c.cursor == 0 {
			return KeyLeftTop
		}
		c.cursor--
	case "down":
		c.cursor = min(c.cursor+1, max(c.rowCount()-1, 0))
	case "space", " ":
		return c.toggle()
	case "backspace":
		if c.filter == "" {
			return KeyIgnored
		}
		c.filter = string([]rune(c.filter)[:len([]rune(c.filter))-1])
		c.cursor = 0
	default:
		return c.typeRune(msg.Text)
	}
	return KeyHandled
}

// OnBrowseRow reports whether the cursor is on the Browse row.
func (c *Checklist) OnBrowseRow() bool {
	return c.allowBrowse && c.cursor == len(c.visible())
}

func (c *Checklist) typeRune(text string) KeyResult {
	runes := []rune(text)
	if len(runes) != 1 || !unicode.IsPrint(runes[0]) {
		return KeyIgnored
	}
	if c.filter == "" && runes[0] >= '1' && runes[0] <= '0'+MaxPresets && c.ApplyPreset(int(runes[0]-'1')) {
		return KeyHandled
	}
	c.filter += text
	c.cursor = 0
	return KeyHandled
}

func (c *Checklist) toggle() KeyResult {
	if c.OnBrowseRow() {
		return KeyBrowse
	}
	visible := c.visible()
	if c.cursor >= len(visible) {
		return KeyHandled
	}
	path := visible[c.cursor].Path
	for i, p := range c.selected {
		if p == path {
			c.selected = append(c.selected[:i], c.selected[i+1:]...)
			return KeyHandled
		}
	}
	c.selected = append(c.selected, path)
	return KeyHandled
}

// visible returns the repos whose label contains the filter, ignoring case.
func (c *Checklist) visible() []repoindex.Repo {
	if c.filter == "" {
		return c.repos
	}
	needle := strings.ToLower(c.filter)
	var out []repoindex.Repo
	for _, r := range c.repos {
		if strings.Contains(strings.ToLower(r.Label), needle) {
			out = append(out, r)
		}
	}
	return out
}

func (c *Checklist) rowCount() int {
	n := len(c.visible())
	if c.allowBrowse {
		n++
	}
	return n
}

func (c *Checklist) isSelected(path string) bool {
	for _, p := range c.selected {
		if p == path {
			return true
		}
	}
	return false
}

// Lines renders the presets, filter and a window of rows. focused controls
// whether the cursor row is highlighted.
func (c *Checklist) Lines(width, rows int, focused bool) []string {
	lines := c.presetLines(width)
	filter := "Filter: " + c.filter
	if c.filter == "" {
		filter = muted("Filter: type to narrow, space to tick")
	}
	lines = append(lines, fit(filter, width), "")
	if c.loading {
		return append(lines, muted("Scanning repo roots…"))
	}
	body := c.rowLines(width, focused)
	start := max(min(c.cursor-rows+1, len(body)-rows), 0)
	end := min(start+rows, len(body))
	return append(lines, body[start:end]...)
}

func (c *Checklist) presetLines(width int) []string {
	if len(c.presets) == 0 {
		return nil
	}
	lines := []string{muted("Recent (press 1–5 to use):")}
	for i, p := range c.presets {
		lines = append(lines, fit(fmt.Sprintf("  %d  %s", i+1, p.Label), width))
	}
	return append(lines, "")
}

func (c *Checklist) rowLines(width int, focused bool) []string {
	visible := c.visible()
	lines := make([]string, 0, len(visible)+1)
	for i, r := range visible {
		box := "[ ]"
		if c.isSelected(r.Path) {
			box = "[x]"
		}
		text := fmt.Sprintf("%s %s", box, r.Label)
		if r.Uses > 0 {
			text += muted(fmt.Sprintf("  ×%d", r.Uses))
		}
		lines = append(lines, cursorStyle(focused && i == c.cursor).Render(fit(text, width)))
	}
	if len(visible) == 0 {
		lines = append(lines, muted("No repo matches"))
	}
	if c.allowBrowse {
		lines = append(lines, cursorStyle(focused && c.OnBrowseRow()).Render(fit("    "+browseLabel, width)))
	}
	return lines
}

func cursorStyle(selected bool) lipgloss.Style {
	if !selected {
		return lipgloss.NewStyle()
	}
	return lipgloss.NewStyle().Bold(true).Background(common.ColorSelection)
}

func muted(text string) string {
	return lipgloss.NewStyle().Foreground(common.ColorMuted).Render(text)
}

func fit(text string, width int) string { return ansi.Truncate(text, width, "…") }
