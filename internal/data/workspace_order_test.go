package data

import (
	"encoding/json"
	"testing"
)

// Breaks caught: a J/K-arranged sidebar losing its order on the switch to
// drag-and-drop, or the legacy key overriding a position set by dragging.
func TestShouldMigrateLegacyOrderIntoSortKey(t *testing.T) {
	cases := []struct {
		name           string
		payload        string
		expectedOutput int
	}{
		{"legacy order only", `{"name":"a","order":3}`, 30},
		{"stored sort key wins", `{"name":"a","order":3,"sort_key":15}`, 15},
		{"never moved stays unplaced", `{"name":"a"}`, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var ws Workspace
			if err := json.Unmarshal([]byte(tc.payload), &ws); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			if ws.SortKey != tc.expectedOutput {
				t.Errorf("SortKey = %d, want %d", ws.SortKey, tc.expectedOutput)
			}
		})
	}
}

// Break caught: the legacy key being written back, which would re-run the
// migration over a later drag-and-drop reset to zero.
func TestShouldNotWriteLegacyOrderBack(t *testing.T) {
	var ws Workspace
	if err := json.Unmarshal([]byte(`{"name":"a","order":2}`), &ws); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	out, err := json.Marshal(&ws)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var keys map[string]any
	_ = json.Unmarshal(out, &keys)
	if _, ok := keys["order"]; ok {
		t.Errorf("legacy order key written back: %s", out)
	}
}
