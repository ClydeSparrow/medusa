package hooks

import (
	"bufio"
	"encoding/json"
	"net"
	"path/filepath"
	"testing"
	"time"
)

// TestParseJournalContextPayloadSessionStart verifies SessionStart maps to
// mode "start" and carries the session/cwd through unchanged.
func TestParseJournalContextPayloadSessionStart(t *testing.T) {
	stdin := []byte(`{"session_id":"sid-1","cwd":"/wt/api","hook_event_name":"SessionStart"}`)
	req, event, ok := ParseJournalContextPayload(stdin)
	if !ok {
		t.Fatal("expected ok=true")
	}
	if req.SessionID != "sid-1" || req.Cwd != "/wt/api" || req.Mode != JournalModeStart {
		t.Errorf("request = %+v", req)
	}
	if event != "SessionStart" {
		t.Errorf("hookEventName = %q", event)
	}
}

// TestParseJournalContextPayloadUserPromptSubmit verifies every other event
// name (UserPromptSubmit in particular) maps to mode "delta".
func TestParseJournalContextPayloadUserPromptSubmit(t *testing.T) {
	stdin := []byte(`{"session_id":"sid-2","cwd":"/wt/api","hook_event_name":"UserPromptSubmit"}`)
	req, event, ok := ParseJournalContextPayload(stdin)
	if !ok {
		t.Fatal("expected ok=true")
	}
	if req.Mode != JournalModeDelta {
		t.Errorf("mode = %q, want delta", req.Mode)
	}
	if event != "UserPromptSubmit" {
		t.Errorf("hookEventName = %q", event)
	}
}

// TestParseJournalContextPayloadInvalid verifies malformed or incomplete
// payloads are rejected rather than producing a half-filled request.
func TestParseJournalContextPayloadInvalid(t *testing.T) {
	for _, stdin := range []string{
		`not json`,
		`{}`,
		`{"session_id":"sid-1"}`,
		`{"hook_event_name":"SessionStart"}`,
	} {
		if _, _, ok := ParseJournalContextPayload([]byte(stdin)); ok {
			t.Errorf("payload %q: expected ok=false", stdin)
		}
	}
}

// stubPullServer starts a Unix listener that answers every journal_pull line
// with the given context (or hangs, when delay > 0, to exercise the read
// deadline). It returns the decoded requests it saw.
func stubPullServer(t *testing.T, context string, delay time.Duration) (socket string, requests chan map[string]any) {
	t.Helper()
	dir := shortTempDir(t)
	socket = filepath.Join(dir, "medusa.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	requests = make(chan map[string]any, 4)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				line, _ := bufio.NewReader(conn).ReadString('\n')
				var m map[string]any
				_ = json.Unmarshal([]byte(line), &m)
				requests <- m
				if delay > 0 {
					time.Sleep(delay)
				}
				resp, _ := json.Marshal(struct {
					Context string `json:"context"`
				}{Context: context})
				_, _ = conn.Write(append(resp, '\n'))
			}()
		}
	}()
	return socket, requests
}

// TestPullJournalContextSendsTypedRequest verifies the wire request carries
// the journal_pull discriminator and the parsed fields.
func TestPullJournalContextSendsTypedRequest(t *testing.T) {
	socket, requests := stubPullServer(t, "two new entries", 0)

	context, ok := PullJournalContext(socket, JournalPullRequest{SessionID: "sid-1", Cwd: "/wt/api", Mode: JournalModeDelta})
	if !ok || context != "two new entries" {
		t.Fatalf("context = %q, ok = %v", context, ok)
	}

	select {
	case req := <-requests:
		if req["type"] != RequestJournalPull || req["session_id"] != "sid-1" || req["mode"] != JournalModeDelta {
			t.Errorf("request = %+v", req)
		}
	case <-time.After(time.Second):
		t.Fatal("server never saw the request")
	}
}

// TestPullJournalContextNoSocket verifies a missing socket fails silently.
func TestPullJournalContextNoSocket(t *testing.T) {
	_, ok := PullJournalContext(filepath.Join(shortTempDir(t), "medusa.sock"), JournalPullRequest{SessionID: "sid-1", Mode: JournalModeDelta})
	if ok {
		t.Error("expected ok=false with no socket listening")
	}
}

// TestPullJournalContextDeadline verifies a response slower than the read
// deadline is abandoned rather than blocking forever.
func TestPullJournalContextDeadline(t *testing.T) {
	prev := journalReadTimeout
	journalReadTimeout = 50 * time.Millisecond
	t.Cleanup(func() { journalReadTimeout = prev })

	socket, _ := stubPullServer(t, "too slow", 500*time.Millisecond)

	start := time.Now()
	_, ok := PullJournalContext(socket, JournalPullRequest{SessionID: "sid-1", Mode: JournalModeDelta})
	if ok {
		t.Error("expected ok=false when the server is slower than the deadline")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("PullJournalContext took %v, want it bounded by journalReadTimeout", elapsed)
	}
}

// TestBuildJournalContextOutputNonEmpty verifies the full path from a
// SessionStart payload to the hookSpecificOutput JSON on stdout.
func TestBuildJournalContextOutputNonEmpty(t *testing.T) {
	socket, _ := stubPullServer(t, "[medusa journal] recent activity", 0)
	stdin := []byte(`{"session_id":"sid-1","cwd":"/wt/api","hook_event_name":"SessionStart"}`)

	out := BuildJournalContextOutput(stdin, socket)
	if out == nil {
		t.Fatal("expected output, got nil")
	}
	var decoded journalContextOutput
	if err := json.Unmarshal(out, &decoded); err != nil {
		t.Fatalf("output is not valid JSON: %v (%q)", err, out)
	}
	if decoded.HookSpecificOutput.HookEventName != "SessionStart" {
		t.Errorf("hookEventName = %q", decoded.HookSpecificOutput.HookEventName)
	}
	if decoded.HookSpecificOutput.AdditionalContext != "[medusa journal] recent activity" {
		t.Errorf("additionalContext = %q", decoded.HookSpecificOutput.AdditionalContext)
	}
}

// TestBuildJournalContextOutputEmptyContext verifies an empty delta prints
// nothing — there is no additionalContext worth injecting.
func TestBuildJournalContextOutputEmptyContext(t *testing.T) {
	socket, _ := stubPullServer(t, "", 0)
	stdin := []byte(`{"session_id":"sid-1","cwd":"/wt/api","hook_event_name":"UserPromptSubmit"}`)

	if out := BuildJournalContextOutput(stdin, socket); out != nil {
		t.Errorf("expected nil output for an empty context, got %q", out)
	}
}

// TestBuildJournalContextOutputNoSocket verifies Medusa being stopped is a
// silent no-op, not an error.
func TestBuildJournalContextOutputNoSocket(t *testing.T) {
	stdin := []byte(`{"session_id":"sid-1","cwd":"/wt/api","hook_event_name":"SessionStart"}`)
	socket := filepath.Join(shortTempDir(t), "medusa.sock")

	if out := BuildJournalContextOutput(stdin, socket); out != nil {
		t.Errorf("expected nil output with no socket, got %q", out)
	}
}

// TestBuildJournalContextOutputBadPayload verifies a payload missing the
// fields journal-context needs produces no output and does not panic.
func TestBuildJournalContextOutputBadPayload(t *testing.T) {
	socket, _ := stubPullServer(t, "should never be reached", 0)
	if out := BuildJournalContextOutput([]byte(`not json`), socket); out != nil {
		t.Errorf("expected nil output for a malformed payload, got %q", out)
	}
}
