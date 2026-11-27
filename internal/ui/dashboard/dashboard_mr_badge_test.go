package dashboard

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/git"
)

// Breaks if the badge pushes the name line past the row width instead of
// taking its columns from the name.
func TestShouldFitMRBadgeInsideRowWidth(t *testing.T) {
	ws := data.NewWorkspace("a-very-long-workspace-name-that-overflows", "feature", "main", "/repo", "/wt")
	m := New()
	m.SetMRBadges(map[string]MRBadge{string(ws.ID()): {IID: 1834, State: git.CheckFailed}})
	const contentWidth = 30

	line := m.renderWorkspaceNameLines(ws, false, contentWidth)[0]

	plain := ansi.Strip(line)
	if !strings.HasSuffix(plain, " !1834 ✗") || lipgloss.Width(line) > contentWidth {
		t.Fatalf("line %q (width %d) should end with the badge within %d columns", plain, lipgloss.Width(line), contentWidth)
	}
}
