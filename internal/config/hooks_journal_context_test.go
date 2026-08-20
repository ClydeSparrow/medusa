package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestInjectHooksJournalContextInstalled verifies journal-context hooks land
// under SessionStart and UserPromptSubmit alongside the existing
// event-forwarding rule, invoking the binary's journal-context subcommand.
func TestInjectHooksJournalContextInstalled(t *testing.T) {
	dir := t.TempDir()
	profileDir := filepath.Join(dir, "profile")
	_ = os.MkdirAll(profileDir, 0755)
	hooksDir := filepath.Join(dir, "hooks")
	emitBin := "/opt/medusa/medusa-hook-emit"

	if err := InjectHooks(profileDir, hooksDir, emitBin); err != nil {
		t.Fatal(err)
	}

	cmds := collectMedusaCommands(t, profileDir)
	for _, event := range []string{"SessionStart", "UserPromptSubmit"} {
		var found bool
		for _, cmd := range cmds[event] {
			if strings.Contains(cmd, `"`+emitBin+`" journal-context -socket "`+hooksDir) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: no journal-context command among %v", event, cmds[event])
		}
	}
	// SessionStart keeps its lifecycle-event rule too — journal-context is an
	// addition, not a replacement.
	if n := len(cmds["SessionStart"]); n != 2 {
		t.Errorf("expected 2 SessionStart rules (event + journal-context), got %d", n)
	}
	if n := len(cmds["UserPromptSubmit"]); n != 2 {
		t.Errorf("expected 2 UserPromptSubmit rules (event + journal-context), got %d", n)
	}
}

// TestInjectHooksJournalContextTimeoutIsSeconds pins the journal-context
// rule's timeout to a plausible number of SECONDS, which is the unit Claude
// Code reads the field in. A millisecond-shaped value here would mean the
// hook effectively has no timeout on a wedged binary.
func TestInjectHooksJournalContextTimeoutIsSeconds(t *testing.T) {
	dir := t.TempDir()
	profileDir := filepath.Join(dir, "profile")
	_ = os.MkdirAll(profileDir, 0755)
	emitBin := "/opt/medusa/medusa-hook-emit"

	if err := InjectHooks(profileDir, filepath.Join(dir, "hooks"), emitBin); err != nil {
		t.Fatal(err)
	}

	timeout, found := journalContextRuleTimeout(t, profileDir, "UserPromptSubmit")
	if !found {
		t.Fatal("no journal-context rule under UserPromptSubmit")
	}
	if timeout != journalContextTimeout {
		t.Errorf("timeout = %v, want %d seconds", timeout, journalContextTimeout)
	}
}

// journalContextRuleTimeout returns the timeout of the journal-context rule
// installed under event.
func journalContextRuleTimeout(t *testing.T, profileDir, event string) (float64, bool) {
	t.Helper()
	settings := readSettings(t, profileDir)
	hooks, _ := settings["hooks"].(map[string]any)
	arr, _ := hooks[event].([]any)
	for _, entry := range arr {
		rule, _ := entry.(map[string]any)
		innerHooks, _ := rule["hooks"].([]any)
		for _, h := range innerHooks {
			hm, _ := h.(map[string]any)
			if cmd, _ := hm["command"].(string); !strings.Contains(cmd, "journal-context") {
				continue
			}
			timeout, ok := hm["timeout"].(float64)
			return timeout, ok
		}
	}
	return 0, false
}

// TestInjectHooksJournalContextSkippedWithoutBinary verifies the missing-
// binary case: journal-context has no legacy fallback (it needs a response),
// so it is skipped entirely rather than falling back to a shell pipeline.
func TestInjectHooksJournalContextSkippedWithoutBinary(t *testing.T) {
	dir := t.TempDir()
	profileDir := filepath.Join(dir, "profile")
	_ = os.MkdirAll(profileDir, 0755)
	hooksDir := filepath.Join(dir, "hooks")

	if err := InjectHooks(profileDir, hooksDir, ""); err != nil {
		t.Fatal(err)
	}

	cmds := collectMedusaCommands(t, profileDir)
	for _, event := range []string{"SessionStart", "UserPromptSubmit"} {
		for _, cmd := range cmds[event] {
			if strings.Contains(cmd, "journal-context") {
				t.Errorf("%s: journal-context command present without a binary: %s", event, cmd)
			}
		}
		if n := len(cmds[event]); n != 1 {
			t.Errorf("%s: expected exactly 1 rule (event only) without a binary, got %d", event, n)
		}
	}
}

// TestInjectHooksJournalContextReinjectionNoDuplicates verifies re-running
// InjectHooks replaces journal-context rules instead of accumulating them.
func TestInjectHooksJournalContextReinjectionNoDuplicates(t *testing.T) {
	dir := t.TempDir()
	profileDir := filepath.Join(dir, "profile")
	_ = os.MkdirAll(profileDir, 0755)
	hooksDir := filepath.Join(dir, "hooks")
	emitBin := "/opt/medusa/medusa-hook-emit"

	for i := 0; i < 3; i++ {
		if err := InjectHooks(profileDir, hooksDir, emitBin); err != nil {
			t.Fatal(err)
		}
	}

	cmds := collectMedusaCommands(t, profileDir)
	if n := len(cmds["SessionStart"]); n != 2 {
		t.Errorf("expected 2 SessionStart rules after 3 injections, got %d", n)
	}
	if n := len(cmds["UserPromptSubmit"]); n != 2 {
		t.Errorf("expected 2 UserPromptSubmit rules after 3 injections, got %d", n)
	}
}

// TestInjectHooksJournalContextRemoval verifies stripMedusaHookRules — run at
// the top of every InjectHooks call — strips journal-context rules the same
// way it strips lifecycle-event ones, so switching the binary off removes
// both in one call.
func TestInjectHooksJournalContextRemoval(t *testing.T) {
	dir := t.TempDir()
	profileDir := filepath.Join(dir, "profile")
	_ = os.MkdirAll(profileDir, 0755)
	hooksDir := filepath.Join(dir, "hooks")
	emitBin := "/opt/medusa/medusa-hook-emit"

	if err := InjectHooks(profileDir, hooksDir, emitBin); err != nil {
		t.Fatal(err)
	}
	if err := InjectHooks(profileDir, hooksDir, ""); err != nil {
		t.Fatal(err)
	}

	cmds := collectMedusaCommands(t, profileDir)
	for _, event := range []string{"SessionStart", "UserPromptSubmit"} {
		for _, cmd := range cmds[event] {
			if strings.Contains(cmd, "journal-context") {
				t.Errorf("%s: journal-context command survived binary removal: %s", event, cmd)
			}
		}
	}
}
