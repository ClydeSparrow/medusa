package app

import (
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
)

// Requesting kitty event-type reporting makes the terminal send key releases,
// and ultraviolet decodes the release form of the CSI "~" keys as a second
// press — one Delete keystroke then deletes two characters in the agent. No
// view may ask for it while that holds.
func TestViewsDoNotRequestKeyEventTypes(t *testing.T) {
	modes := []string{HarnessCenter, HarnessSidebar, HarnessMonitor}
	for _, mode := range modes {
		h, err := NewHarness(HarnessOptions{Mode: mode, Tabs: 1, Width: 120, Height: 40})
		if err != nil {
			t.Fatalf("NewHarness(%s): %v", mode, err)
		}
		if h.Render().KeyboardEnhancements.ReportEventTypes {
			t.Errorf("%s view requests ReportEventTypes; releases decode as extra presses", mode)
		}
	}
}

// Tripwire on the upstream defect the setting above works around: the kitty
// release form of a tilde key must stay indistinguishable from its press
// before re-enabling event types is worth considering.
func TestUltravioletStillMisdecodesTildeKeyReleases(t *testing.T) {
	var d uv.EventDecoder

	if _, ev := d.Decode([]byte("\x1b[127;1:3u")); !isRelease(ev) {
		t.Fatalf("CSI u release decoded as %T, want KeyReleaseEvent", ev)
	}

	_, ev := d.Decode([]byte("\x1b[3;1:3~"))
	if isRelease(ev) {
		t.Errorf("ultraviolet now decodes tilde releases as %T — event types can be reconsidered", ev)
	}
}

func isRelease(ev uv.Event) bool {
	_, ok := ev.(uv.KeyReleaseEvent)
	return ok
}
