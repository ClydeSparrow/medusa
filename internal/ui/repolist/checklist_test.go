package repolist

import (
	"reflect"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/Skowt/medusa/internal/repoindex"
)

func press(r rune) tea.KeyPressMsg {
	if r == ' ' {
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	}
	return tea.KeyPressMsg{Code: r, Text: string(r)}
}

// Breaks if a preset digit adds to the current ticks instead of replacing
// them, or if a digit typed into a non-empty filter is taken as a preset.
func TestShouldReplaceSelectionWithPresetOnlyWhileFilterIsEmpty(t *testing.T) {
	list := New(false)
	list.SetRepos([]repoindex.Repo{
		{Path: "/p/services/offer", Label: "services/offer"},
		{Path: "/p/services/s3-sync", Label: "services/s3-sync"},
	})
	list.SetPresets([]Preset{{Paths: []string{"/p/frontends/product", "/p/services/offer"}, Label: "product, offer"}})
	list.HandleKey(press(' ')) // tick services/offer

	list.HandleKey(press('1'))

	expectedOutput := []string{"/p/frontends/product", "/p/services/offer"}
	if got := list.Selected(); !reflect.DeepEqual(got, expectedOutput) {
		t.Fatalf("after preset 1: Selected = %v, want %v", got, expectedOutput)
	}

	list.HandleKey(press('s'))
	list.HandleKey(press('3'))
	if list.Filter() != "s3" || !reflect.DeepEqual(list.Selected(), expectedOutput) {
		t.Fatalf("filter=%q selected=%v; digit after text must filter, not pick a preset", list.Filter(), list.Selected())
	}
}
