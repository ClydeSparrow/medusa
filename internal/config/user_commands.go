package config

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// UserCommand is one entry of the top-level "commands" array in
// ~/.medusa/config.json: a shell command medusa opens in a new tab of a
// workspace. Key is optional; KeepOpen leaves the tab up after the command
// exits instead of closing it.
type UserCommand struct {
	Name     string `json:"name"`
	Command  string `json:"command"`
	Key      string `json:"key"`
	KeepOpen bool   `json:"keep_open"`
}

// loadUserCommands reads the "commands" array from the config file. Entries
// are decoded one at a time so a single malformed entry costs only itself;
// entries without a name or command are dropped with a warning. An entry
// reusing an earlier entry's key stays in the list without its key, also with
// a warning. A missing file yields nothing and no warning.
func loadUserCommands(path string) ([]UserCommand, []string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil
	}
	var file struct {
		Commands []json.RawMessage `json:"commands"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, []string{fmt.Sprintf("commands ignored: %v", err)}
	}
	var commands []UserCommand
	var warnings []string
	usedKeys := map[string]string{}
	for i, entry := range file.Commands {
		cmd, problem := parseUserCommand(entry)
		if problem != "" {
			warnings = append(warnings, fmt.Sprintf("command #%d skipped: %s", i+1, problem))
			continue
		}
		if owner, taken := usedKeys[cmd.Key]; taken && cmd.Key != "" {
			warnings = append(warnings, fmt.Sprintf("command %q has no key: %q is already used by %q", cmd.Name, cmd.Key, owner))
			cmd.Key = ""
		}
		if cmd.Key != "" {
			usedKeys[cmd.Key] = cmd.Name
		}
		commands = append(commands, cmd)
	}
	return commands, warnings
}

// parseUserCommand decodes and validates one entry. It returns a non-empty
// problem when the entry must be skipped.
func parseUserCommand(entry json.RawMessage) (UserCommand, string) {
	var cmd UserCommand
	if err := json.Unmarshal(entry, &cmd); err != nil {
		return cmd, err.Error()
	}
	cmd.Name = strings.TrimSpace(cmd.Name)
	cmd.Command = strings.TrimSpace(cmd.Command)
	cmd.Key = strings.TrimSpace(cmd.Key)
	switch {
	case cmd.Name == "":
		return cmd, "missing name"
	case cmd.Command == "":
		return cmd, fmt.Sprintf("%q has no command", cmd.Name)
	}
	return cmd, ""
}
