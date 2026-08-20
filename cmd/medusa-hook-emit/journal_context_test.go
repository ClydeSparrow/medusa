package main

import (
	"reflect"
	"testing"
)

// TestJournalContextArgs covers the argv dispatch between the binary's two
// invocation shapes: which one runs is the whole decision main() makes, and
// getting it wrong turns either the journal push path or all of activity
// tracking into a silent no-op.
func TestJournalContextArgs(t *testing.T) {
	cases := []struct {
		name     string
		argv     []string
		wantRest []string
		wantOK   bool
	}{
		{
			name:     "subcommand present",
			argv:     []string{"medusa-hook-emit", "journal-context", "-socket", "/tmp/m.sock"},
			wantRest: []string{"-socket", "/tmp/m.sock"},
			wantOK:   true,
		},
		{
			name:     "subcommand with no further args",
			argv:     []string{"medusa-hook-emit", "journal-context"},
			wantRest: []string{},
			wantOK:   true,
		},
		{
			name:   "legacy event invocation",
			argv:   []string{"medusa-hook-emit", "-event", "Stop", "-socket", "/tmp/m.sock"},
			wantOK: false,
		},
		{
			name:   "no args at all",
			argv:   []string{"medusa-hook-emit"},
			wantOK: false,
		},
		{
			name:   "subcommand name only in a later position",
			argv:   []string{"medusa-hook-emit", "-event", "journal-context"},
			wantOK: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rest, ok := journalContextArgs(tc.argv)
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tc.wantOK)
			}
			if !ok {
				return
			}
			if !reflect.DeepEqual(rest, tc.wantRest) {
				t.Errorf("rest = %v, want %v", rest, tc.wantRest)
			}
		})
	}
}
