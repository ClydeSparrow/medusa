package retro

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Skowt/medusa/internal/journal"
	"github.com/Skowt/medusa/internal/skillstats"
)

// writeTranscript writes a two-line session transcript run in cwd.
func writeTranscript(t *testing.T, path, cwd, prompt string) {
	t.Helper()
	lines := `{"type":"user","cwd":"` + cwd + `","timestamp":"2026-11-17T10:00:00Z","message":{"content":"` + prompt + `"}}` + "\n" +
		`{"type":"assistant","cwd":"` + cwd + `","timestamp":"2026-11-17T10:01:00Z","message":{"content":[{"type":"text","text":"on it"}]}}` + "\n"
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestShouldWriteEveryBundleFileForAGroup(t *testing.T) {
	base := t.TempDir()
	workspacesRoot := filepath.Join(base, "workspaces")
	profilesRoot := filepath.Join(base, "profiles")
	projects := filepath.Join(profilesRoot, "work", "projects", "p")
	member := filepath.Join(workspacesRoot, "PE-1")
	deleted := filepath.Join(workspacesRoot, "PE-9")
	sibling := filepath.Join(workspacesRoot, "PE-12")
	for _, dir := range []string{member, deleted, sibling} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeTranscript(t, filepath.Join(projects, "s-member.jsonl"), member, "member prompt")
	writeTranscript(t, filepath.Join(projects, "s-deleted.jsonl"), deleted, "deleted prompt")
	writeTranscript(t, filepath.Join(projects, "s-other.jsonl"), sibling, "other prompt")
	writeTranscript(t, filepath.Join(projects, "s-member", "subagents", "agent-a.jsonl"), member, "subagent prompt")

	now := time.Date(2026, 11, 27, 9, 30, 0, 0, time.UTC)
	in := Input{
		Label: "ship",
		Workspaces: []Workspace{{
			Name: "PE-1", Branch: "pe-1", Status: "archived", Repos: []string{"medusa"},
			Roots: []string{member}, Created: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
		}},
		Journal: []journal.Entry{
			{Ts: time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC), Workspace: "PE-9", Kind: journal.KindDecision, Text: "use the v2 API"},
			{Ts: time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC), Workspace: "PE-1", Kind: journal.KindSystem, Text: "workspace created"},
		},
		Transcripts:    skillstats.DiscoverTranscripts(profilesRoot, ""),
		WorkspacesRoot: workspacesRoot,
		OutRoot:        filepath.Join(base, "retros"),
		Now:            now,
	}

	bundle, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}

	expectedDir := filepath.Join(in.OutRoot, hex.EncodeToString([]byte("ship"))+"-20261127-093000")
	if bundle.Dir != expectedDir {
		t.Fatalf("bundle dir = %s, want %s", bundle.Dir, expectedDir)
	}
	expectedContent := map[string]string{
		readmeFile:     "Summary: 2 workspaces (1 in the registry, 1 only in the journal) · 2 journal entries · 2 sessions (0 truncated)",
		promptFile:     "The group's history reaches back to 2026-11-01",
		journalFile:    "2026-11-02 00:00:00Z · system · PE-1: workspace created\n- 2026-11-16",
		workspacesFile: "### PE-9 (deleted from the registry)",
		filepath.Join(sessionsDir, "PE-1", "s-member.md"):  "member prompt",
		filepath.Join(sessionsDir, "PE-9", "s-deleted.md"): "deleted prompt",
	}
	for name, fragment := range expectedContent {
		content, err := os.ReadFile(filepath.Join(bundle.Dir, name))
		if err != nil {
			t.Fatalf("missing %s: %v", name, err)
		}
		if !strings.Contains(string(content), fragment) {
			t.Errorf("%s lacks %q:\n%s", name, fragment, content)
		}
	}

	sessionDirs, err := os.ReadDir(filepath.Join(bundle.Dir, sessionsDir))
	if err != nil {
		t.Fatal(err)
	}
	if len(sessionDirs) != 2 {
		t.Errorf("sessions/ holds %d workspace dirs, want 2: the sibling PE-12 must not match", len(sessionDirs))
	}
	memberDigests, err := os.ReadDir(filepath.Join(bundle.Dir, sessionsDir, "PE-1"))
	if err != nil {
		t.Fatal(err)
	}
	if len(memberDigests) != 1 {
		t.Errorf("sessions/PE-1 holds %d digests, want 1: neither the subagent transcript nor the sibling PE-12 belongs there", len(memberDigests))
	}
}
