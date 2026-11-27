package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// Breaks if one bad entry crashes the load or drops its valid neighbours, if an
// invalid entry slips through without a warning, or if a duplicate key costs
// the whole command instead of only its key.
func TestShould_skip_invalid_command_entries_and_keep_the_rest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	body := `{"ui": {}, "commands": [
		{"name": "lazygit", "command": "lazygit", "key": "G"},
		{"command": "make test"},
		{"name": "no-cmd"},
		{"name": "dup", "command": "glab mr view", "key": "G"},
		{"name": "bad-type", "command": "x", "keep_open": "yes"},
		{"name": " tests ", "command": " make test-race ", "keep_open": true}
	]}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	commands, warnings := loadUserCommands(path)

	expectedOutput := []UserCommand{
		{Name: "lazygit", Command: "lazygit", Key: "G"},
		{Name: "dup", Command: "glab mr view"},
		{Name: "tests", Command: "make test-race", KeepOpen: true},
	}
	if !reflect.DeepEqual(commands, expectedOutput) {
		t.Fatalf("commands = %+v, want %+v", commands, expectedOutput)
	}
	if len(warnings) != 4 {
		t.Fatalf("want one warning per skipped entry or dropped key (4), got %d: %q", len(warnings), warnings)
	}
}
