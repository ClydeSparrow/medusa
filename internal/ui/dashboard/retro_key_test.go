package dashboard

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/Skowt/medusa/internal/messages"
)

func pressT(m *Model) tea.Msg {
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'T', Text: "T", Mod: tea.ModShift})
	if cmd == nil {
		return nil
	}
	return cmd()
}

func TestShouldRequestRetroOnlyWhenEnabledOnANamedGroup(t *testing.T) {
	cases := []struct {
		name            string
		enabled         bool
		header          string
		expectedMessage tea.Msg
	}{
		{"setting off", false, "ship", nil},
		{"setting on, named group", true, "ship", messages.BuildGroupRetro{Label: "ship"}},
		{"setting on, Ungrouped", true, ungroupedLabel, nil},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := journalKeyModel(t)
			m.SetGroupRetroEnabled(c.enabled)
			m.cursor = rowIndex(t, m, func(r Row) bool { return r.Type == RowSectionHeader && r.Label == c.header })

			if got := pressT(m); got != c.expectedMessage {
				t.Fatalf("T produced %#v, want %#v", got, c.expectedMessage)
			}
		})
	}
}

func TestShouldHideRetroHintWhileSettingIsOff(t *testing.T) {
	m := journalKeyModel(t)
	m.showKeymapHints = true
	m.cursor = rowIndex(t, m, func(r Row) bool {
		return r.Type == RowSectionHeader && r.IsUserGroup && r.Label == "ship"
	})

	if strings.Contains(strings.Join(m.helpLines(200), " "), "retro") {
		t.Error("retro hint shown while the setting is off")
	}
	m.SetGroupRetroEnabled(true)
	if !strings.Contains(strings.Join(m.helpLines(200), " "), "retro") {
		t.Error("retro hint missing while the setting is on")
	}
}
