package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// Breaks if prefixes lose the order they were written in (the first one is the
// fallback skill), or a bad prefix or missing root costs the whole config.
func TestShouldKeepPrefixOrderAndDropOnlyBadParts(t *testing.T) {
	root := t.TempDir()
	path := writeConfig(t, `{"ticket_launch": {
		"repo_roots": ["`+root+`", "/does/not/exist"],
		"link_template": "https://jira.example/browse/{key}",
		"prefixes": {"TE": "/triage", "pe": "/lower", "PE": "/implement", "XE": ""}
	}}`)

	launch, warnings := loadTicketLaunch(path)

	expectedOutput := &TicketLaunch{
		RepoRoots:    []string{root},
		LinkTemplate: "https://jira.example/browse/{key}",
		Prefixes:     []TicketPrefix{{Prefix: "TE", Skill: "/triage"}, {Prefix: "PE", Skill: "/implement"}},
	}
	if !reflect.DeepEqual(launch, expectedOutput) {
		t.Fatalf("launch = %+v, want %+v", launch, expectedOutput)
	}
	if len(warnings) != 3 {
		t.Fatalf("want a warning for pe, XE and the missing root, got %q", warnings)
	}
}

// Breaks if a template without {key} is accepted: every launch would then send
// the same link whatever the ticket.
func TestShouldRejectLinkTemplateWithoutKey(t *testing.T) {
	path := writeConfig(t, `{"ticket_launch": {"link_template": "https://jira", "prefixes": {"PE": "/x"}}}`)

	launch, warnings := loadTicketLaunch(path)

	if launch != nil || len(warnings) != 1 {
		t.Fatalf("launch=%+v warnings=%q, want nil and one warning", launch, warnings)
	}
}

// Breaks if the prefix lookup stops falling back to the first configured skill
// for a project nobody mapped, or maps a known prefix to the wrong skill.
func TestShouldMapPrefixToSkillIndex(t *testing.T) {
	launch := &TicketLaunch{Prefixes: []TicketPrefix{
		{Prefix: "PE", Skill: "/implement"}, {Prefix: "OPS", Skill: "/implement"}, {Prefix: "TE", Skill: "/triage"},
	}}
	tests := []struct {
		prefix         string
		expectedOutput int
	}{
		{prefix: "PE", expectedOutput: 0},
		{prefix: "TE", expectedOutput: 1},
		{prefix: "ZZ", expectedOutput: 0},
	}
	for _, tc := range tests {
		if got := launch.SkillIndex(tc.prefix); got != tc.expectedOutput {
			t.Errorf("SkillIndex(%q) = %d, want %d", tc.prefix, got, tc.expectedOutput)
		}
	}
}

// Breaks if saving UI settings rewrites the whole file and drops the
// top-level ticket_launch object the user wrote by hand.
func TestShouldKeepTicketLaunchWhenSavingUISettings(t *testing.T) {
	path := writeConfig(t, `{"ticket_launch": {"link_template": "x/{key}"}, "ui": {}}`)

	if err := saveUISettings(path, UISettings{LastProfileByPrefix: map[string]string{"PE": "Work"}}); err != nil {
		t.Fatal(err)
	}

	var saved map[string]any
	raw, _ := os.ReadFile(path)
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	if _, ok := saved["ticket_launch"]; !ok {
		t.Fatalf("ticket_launch dropped on save: %s", raw)
	}
	if got := loadUISettings(path).LastProfileByPrefix["PE"]; got != "Work" {
		t.Fatalf("last_profile_by_prefix round trip = %q, want Work", got)
	}
}
