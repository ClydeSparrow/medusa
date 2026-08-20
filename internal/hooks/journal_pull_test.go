package hooks

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// startPullServer starts a server with both callbacks wired, returning the
// event channel and the requests the puller saw.
func startPullServer(t *testing.T, socketPath string, puller func(JournalPullRequest) string) (chan HookEvent, chan JournalPullRequest) {
	t.Helper()
	events := make(chan HookEvent, 16)
	pulls := make(chan JournalPullRequest, 16)
	srv, err := NewServer(socketPath, func(he HookEvent) { events <- he })
	if err != nil {
		t.Fatal(err)
	}
	if puller != nil {
		srv.SetJournalPuller(func(req JournalPullRequest) string {
			pulls <- req
			return puller(req)
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = srv.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		_ = srv.Close()
	})
	return events, pulls
}

// request writes one line and reads the response line, returning "" when the
// server closed the connection without answering.
func request(t *testing.T, socketPath, line string) string {
	t.Helper()
	conn, err := net.DialTimeout("unix", socketPath, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.Write([]byte(line + "\n")); err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	reply, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil && reply == "" {
		return ""
	}
	return reply
}

// TestJournalPullResponds verifies a pull request is answered on the same
// connection and never reaches the activity-event callback.
func TestJournalPullResponds(t *testing.T) {
	sock := filepath.Join(shortTempDir(t), SocketName)
	events, pulls := startPullServer(t, sock, func(JournalPullRequest) string { return "two new entries" })

	reply := request(t, sock, `{"type":"journal_pull","session_id":"sid-1","cwd":"/wt/api","mode":"delta"}`)

	var resp journalPullResponse
	if err := json.Unmarshal([]byte(reply), &resp); err != nil {
		t.Fatalf("response %q: %v", reply, err)
	}
	if resp.Context != "two new entries" {
		t.Errorf("context = %q, want %q", resp.Context, "two new entries")
	}

	select {
	case req := <-pulls:
		if req.SessionID != "sid-1" || req.Cwd != "/wt/api" || req.Mode != JournalModeDelta {
			t.Errorf("request = %+v", req)
		}
	case <-time.After(time.Second):
		t.Fatal("puller was never called")
	}
	select {
	case he := <-events:
		t.Errorf("pull request reached the event callback: %+v", he)
	case <-time.After(200 * time.Millisecond):
	}
}

// TestJournalPullLegacyEventStillDispatches verifies an event line is
// unaffected by the pull branch. The line is built by BuildEventLine — the
// real emitter — rather than hand-written, so if a "type" field ever appears
// in the event shape this test catches the collision instead of passing on a
// literal that no longer matches production.
func TestJournalPullLegacyEventStillDispatches(t *testing.T) {
	sock := filepath.Join(shortTempDir(t), SocketName)
	events, pulls := startPullServer(t, sock, func(JournalPullRequest) string { return "unexpected" })

	line := BuildEventLine("Stop", "medusa-ws1-tab1", []byte(`{"background_tasks":[]}`), time.Now())
	if line == nil {
		t.Fatal("BuildEventLine returned nothing")
	}
	sendLine(t, sock, strings.TrimSuffix(string(line), "\n"))

	select {
	case he := <-events:
		if he.Event != EventStop {
			t.Errorf("Event = %q, want Stop", he.Event)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for the legacy event")
	}
	select {
	case req := <-pulls:
		t.Errorf("legacy event reached the puller: %+v", req)
	case <-time.After(200 * time.Millisecond):
	}
}

// TestJournalPullNilPullerEmptyContext verifies a server with no puller still
// answers, so the hook side is never left waiting.
func TestJournalPullNilPullerEmptyContext(t *testing.T) {
	sock := filepath.Join(shortTempDir(t), SocketName)
	startPullServer(t, sock, nil)

	reply := request(t, sock, `{"type":"journal_pull","session_id":"sid-1","cwd":"/wt/api","mode":"start"}`)

	var resp journalPullResponse
	if err := json.Unmarshal([]byte(reply), &resp); err != nil {
		t.Fatalf("response %q: %v", reply, err)
	}
	if resp.Context != "" {
		t.Errorf("context = %q, want empty", resp.Context)
	}
}

// TestJournalPullMalformedClosesConnection verifies a broken pull line closes
// the connection without a response and without taking the server down.
func TestJournalPullMalformedClosesConnection(t *testing.T) {
	sock := filepath.Join(shortTempDir(t), SocketName)
	events, _ := startPullServer(t, sock, func(JournalPullRequest) string { return "should not run" })

	// Truncated JSON fails the outer parse; a session_id of the wrong type
	// fails the request parse, which is the deeper of the two paths.
	for _, line := range []string{
		`{"type":"journal_pull","session_id":`,
		`{"type":"journal_pull","session_id":{"oops":1},"cwd":"/wt/api"}`,
	} {
		if reply := request(t, sock, line); reply != "" {
			t.Errorf("reply to malformed request %q = %q, want none", line, reply)
		}
	}

	sendLine(t, sock, `{"event":"Stop","ts":1700000000,"session":"medusa-ws1-tab1"}`)
	select {
	case <-events:
	case <-time.After(3 * time.Second):
		t.Fatal("server stopped serving after a malformed pull request")
	}
}
