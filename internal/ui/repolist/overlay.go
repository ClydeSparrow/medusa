package repolist

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/Skowt/medusa/internal/repoindex"
	"github.com/Skowt/medusa/internal/ui/common"
)

const (
	boxWidth    = 72
	minBoxWidth = 40
	// chromeLines is border, padding, title, blank, note and footer.
	chromeLines = 8
	maxRows     = 16
)

// ActionKind is what the App should do after a key.
type ActionKind int

const (
	ActionNone ActionKind = iota
	ActionClose
	ActionSubmit // Paths holds the ticked repos
	ActionBrowse // open the file browser instead
)

// Action is the result of one key press.
type Action struct {
	Kind  ActionKind
	Paths []string
}

// Overlay is the standalone checklist shown for "Select repos…".
type Overlay struct {
	list            *Checklist
	visible         bool
	width, height   int
	showKeymapHints bool
	note            string
}

// NewOverlay returns a visible overlay waiting for its scan result.
func NewOverlay() *Overlay {
	return &Overlay{list: New(true), visible: true}
}

// SetPresets sets the recent combinations offered on 1–5.
func (o *Overlay) SetPresets(presets []Preset) { o.list.SetPresets(presets) }

// SetRepos hands the scan result to the checklist.
func (o *Overlay) SetRepos(repos []repoindex.Repo) { o.list.SetRepos(repos) }

// SetSize sets the screen size.
func (o *Overlay) SetSize(width, height int) { o.width, o.height = width, height }

// SetShowKeymapHints controls the footer.
func (o *Overlay) SetShowKeymapHints(show bool) { o.showKeymapHints = show }

// Visible reports whether the overlay is up.
func (o *Overlay) Visible() bool { return o != nil && o.visible }

// Hide closes the overlay.
func (o *Overlay) Hide() { o.visible = false }

// Update handles one key press.
func (o *Overlay) Update(msg tea.KeyPressMsg) Action {
	o.note = ""
	switch msg.String() {
	case "esc":
		if o.list.Filter() != "" {
			o.list.ClearFilter()
			return Action{}
		}
		o.Hide()
		return Action{Kind: ActionClose}
	case "enter":
		return o.submit()
	}
	if o.list.HandleKey(msg) == KeyBrowse {
		o.Hide()
		return Action{Kind: ActionBrowse}
	}
	return Action{}
}

func (o *Overlay) submit() Action {
	if o.list.OnBrowseRow() {
		o.Hide()
		return Action{Kind: ActionBrowse}
	}
	paths := o.list.Selected()
	if len(paths) == 0 {
		o.note = "Tick at least one repo with space"
		return Action{}
	}
	o.Hide()
	return Action{Kind: ActionSubmit, Paths: paths}
}

// View renders the overlay box.
func (o *Overlay) View() string {
	if !o.Visible() {
		return ""
	}
	width := o.boxWidth() - 6
	title := lipgloss.NewStyle().Bold(true).Foreground(common.ColorPrimary).Render("Select Repos")
	lines := append([]string{title, ""}, o.list.Lines(width, o.rows(), true)...)
	lines = append(lines, "", lipgloss.NewStyle().Foreground(common.ColorWarning).Render(o.note), o.footer(width))
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(common.ColorBorderFocused).
		Padding(1, 2).
		Width(o.boxWidth()).
		Render(strings.Join(lines, "\n"))
}

func (o *Overlay) footer(width int) string {
	if !o.showKeymapHints {
		return muted("enter next · esc cancel")
	}
	return muted(fit("type filter · ↑/↓ move · space tick · 1–5 recent · enter next · esc cancel", width))
}

func (o *Overlay) boxWidth() int {
	width := boxWidth
	if o.width > 0 {
		width = min(width, o.width-4)
	}
	return max(width, minBoxWidth)
}

func (o *Overlay) rows() int {
	rows := maxRows
	if o.height > 0 {
		rows = min(rows, o.height-chromeLines-len(o.list.presets)-4)
	}
	return max(rows, 3)
}
