package dashboard

import (
	"fmt"
	"image/color"

	"charm.land/lipgloss/v2"

	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/git"
	"github.com/Skowt/medusa/internal/ui/common"
)

// minNameWidthWithBadge is the narrowest the name may get before the badge is
// dropped: a sidebar too narrow for both keeps the name.
const minNameWidthWithBadge = 6

// MRBadge is the MR/CI summary shown after a workspace name. IID 0 means the
// MR lookup itself failed. More counts the workspace's other MRs.
type MRBadge struct {
	IID   int
	State git.CheckState
	More  int
}

// badgeSymbols maps a pipeline state to its mark. CheckNoPipeline has none.
var badgeSymbols = map[git.CheckState]string{
	git.CheckPassed:  "✓",
	git.CheckFailed:  "✗",
	git.CheckRunning: "●",
	git.CheckUnknown: "?",
}

// Text renders the badge, e.g. "!1834 ✗" or "!1834 ✓ +1".
func (b MRBadge) Text() string {
	text := "MR"
	if b.IID > 0 {
		text = fmt.Sprintf("!%d", b.IID)
	}
	if symbol := badgeSymbols[b.State]; symbol != "" {
		text += " " + symbol
	}
	if b.More > 0 {
		text += fmt.Sprintf(" +%d", b.More)
	}
	return text
}

func (b MRBadge) fg() color.Color {
	switch b.State {
	case git.CheckPassed:
		return common.ColorSuccess
	case git.CheckFailed:
		return common.ColorError
	case git.CheckRunning:
		return common.ColorWarning
	}
	return common.ColorMuted
}

// SetMRBadges replaces every workspace's badge, keyed by workspace ID. A
// workspace missing from the map shows none.
func (m *Model) SetMRBadges(badges map[string]MRBadge) {
	m.mrBadges = badges
}

// UpdateMRBadge sets or (ok false) clears one workspace's badge.
func (m *Model) UpdateMRBadge(wsID string, badge MRBadge, ok bool) {
	if m.mrBadges == nil {
		m.mrBadges = map[string]MRBadge{}
	}
	if !ok {
		delete(m.mrBadges, wsID)
		return
	}
	m.mrBadges[wsID] = badge
}

// mrBadgeText returns the badge for ws when it fits beside at least
// minNameWidthWithBadge columns of name. nameChunks and the renderer both
// call this, so the line count and the drawn row cannot disagree.
func (m *Model) mrBadgeText(ws *data.Workspace, contentWidth int) (MRBadge, string) {
	badge, ok := m.mrBadges[string(ws.ID())]
	if !ok || m.workspacePending(ws) {
		return MRBadge{}, ""
	}
	text := badge.Text()
	if contentWidth-nameIndent-lipgloss.Width(text)-1 < minNameWidthWithBadge {
		return MRBadge{}, ""
	}
	return badge, text
}

// renderMRBadge styles the badge with its leading space.
func renderMRBadge(badge MRBadge, text string, selected bool) string {
	style := lipgloss.NewStyle().Foreground(badge.fg())
	space := lipgloss.NewStyle()
	if selected {
		style = style.Background(common.ColorSelection)
		space = space.Background(common.ColorSelection)
	}
	return space.Render(" ") + style.Render(text)
}
