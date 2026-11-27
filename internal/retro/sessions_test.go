package retro

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestShouldKeepOnlyPromptsAndAssistantTextInDigest(t *testing.T) {
	cases := []struct {
		name         string
		line         string
		expectedText string // empty means the line is dropped
	}{
		{"user prompt as a string",
			`{"type":"user","timestamp":"2026-11-17T10:00:00Z","message":{"content":"fix the upload"}}`,
			"fix the upload"},
		{"user prompt as text blocks",
			`{"type":"user","timestamp":"2026-11-17T10:00:00Z","message":{"content":[{"type":"text","text":"and add a test"}]}}`,
			"and add a test"},
		{"assistant text kept, tool_use and thinking dropped",
			`{"type":"assistant","timestamp":"2026-11-17T10:00:01Z","message":{"content":[{"type":"thinking","thinking":"hmm"},{"type":"text","text":"Done."},{"type":"tool_use","name":"Bash","input":{}}]}}`,
			"Done."},
		{"assistant with only a tool call",
			`{"type":"assistant","timestamp":"2026-11-17T10:00:01Z","message":{"content":[{"type":"tool_use","name":"Bash","input":{}}]}}`,
			""},
		{"tool result",
			`{"type":"user","timestamp":"2026-11-17T10:00:02Z","message":{"content":[{"type":"tool_result","content":"ok"}]}}`,
			""},
		{"meta turn",
			`{"type":"user","isMeta":true,"timestamp":"2026-11-17T10:00:03Z","message":{"content":"<system-reminder>x</system-reminder>"}}`,
			""},
		{"slash-command wrapper",
			`{"type":"user","timestamp":"2026-11-17T10:00:04Z","message":{"content":"<command-name>/clear</command-name>"}}`,
			""},
		{"background task notice",
			`{"type":"user","timestamp":"2026-11-17T10:00:04Z","message":{"content":"<task-notification>done</task-notification>"}}`,
			""},
		{"subagent turn",
			`{"type":"user","isSidechain":true,"timestamp":"2026-11-17T10:00:05Z","message":{"content":"subtask"}}`,
			""},
		{"non-message entry",
			`{"type":"system","timestamp":"2026-11-17T10:00:06Z","message":{"content":"hook ran"}}`,
			""},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			message, ok := parseDigestLine([]byte(c.line))
			if c.expectedText == "" {
				if ok {
					t.Fatalf("kept %q, want it dropped", message.text)
				}
				return
			}
			if !ok || message.text != c.expectedText {
				t.Fatalf("got (%q, %v), want %q", message.text, ok, c.expectedText)
			}
		})
	}
}

func TestShouldTruncateDigestAtLimitWithNote(t *testing.T) {
	start := time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)
	var messages []digestMessage
	for i := range 20 {
		messages = append(messages, digestMessage{at: start.Add(time.Duration(i) * time.Minute), role: "user", text: strings.Repeat("x", 100)})
	}
	messages[19].text = "LAST MESSAGE"
	current := session{id: "s1", workspace: "PE-1", path: "/t/s1.jsonl", messages: messages}

	content, truncated := renderDigest(current, 1024)

	if !truncated {
		t.Fatal("digest over the limit was not reported as truncated")
	}
	if !strings.Contains(content, "Digest truncated at 1 KiB") || !strings.Contains(content, "of 20 messages are not shown") {
		t.Fatalf("missing truncation note:\n%s", content)
	}
	if strings.Contains(content, "LAST MESSAGE") {
		t.Fatal("a message past the limit was rendered")
	}
}

func TestShouldMatchSessionsOnWholePathComponents(t *testing.T) {
	base := t.TempDir()
	realRoot := filepath.Join(base, "real")
	for _, name := range []string{"PE-1", "PE-12", "PE-123"} {
		if err := os.MkdirAll(filepath.Join(realRoot, name, "sub"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// The registry stores the path through a symlink, the transcript the
	// resolved one, as macOS does with /var and /private/var.
	linkRoot := filepath.Join(base, "link")
	if err := os.Symlink(realRoot, linkRoot); err != nil {
		t.Fatal(err)
	}
	workspaces := []Workspace{
		{Name: "PE-1", Roots: []string{filepath.Join(linkRoot, "PE-1")}},
		{Name: "PE-12", Roots: []string{filepath.Join(linkRoot, "PE-12")}},
	}
	targets := sessionTargets(workspaces, nil, "")

	cases := []struct {
		cwd               string
		expectedWorkspace string
	}{
		{filepath.Join(realRoot, "PE-1"), "PE-1"},
		{filepath.Join(realRoot, "PE-1", "sub"), "PE-1"},
		{filepath.Join(realRoot, "PE-12"), "PE-12"},
		{filepath.Join(realRoot, "PE-12", "sub"), "PE-12"},
		{filepath.Join(realRoot, "PE-123"), ""},
	}
	for _, c := range cases {
		workspace, _ := matchWorkspace(c.cwd, targets)
		if workspace != c.expectedWorkspace {
			t.Errorf("cwd %s matched %q, want %q", c.cwd, workspace, c.expectedWorkspace)
		}
	}
}
