package hooks

import (
	"bufio"
	"encoding/json"
	"net"
	"path/filepath"
	"testing"
	"time"
)

// stubPostServer answers every journal_post line with resp, optionally after a
// delay, and publishes the requests it saw.
func stubPostServer(t *testing.T, resp JournalPostResponse, delay time.Duration) (socket string, requests chan map[string]any) {
	t.Helper()
	socket = filepath.Join(shortTempDir(t), "medusa.sock")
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
				out, _ := json.Marshal(resp)
				_, _ = conn.Write(append(out, '\n'))
			}()
		}
	}()
	return socket, requests
}

// TestPostJournalEntrySendsTypedRequest verifies the wire request carries the
// journal_post discriminator and the caller's fields.
func TestPostJournalEntrySendsTypedRequest(t *testing.T) {
	socket, requests := stubPostServer(t, JournalPostResponse{OK: true}, 0)

	resp, reachable := PostJournalEntry(socket, JournalPostRequest{Cwd: "/wt/api", Kind: "contract", Text: "renamed it"})
	if !reachable || !resp.OK {
		t.Fatalf("resp = %+v, reachable = %v", resp, reachable)
	}

	select {
	case req := <-requests:
		if req["type"] != RequestJournalPost || req["cwd"] != "/wt/api" || req["kind"] != "contract" {
			t.Errorf("request = %+v", req)
		}
	case <-time.After(time.Second):
		t.Fatal("server never saw the request")
	}
}

// TestPostJournalEntryRejectionIsReachable verifies a refusal is reported as a
// reached server with a reason, not as an unreachable one: the caller renders
// the two differently and only one of them is the agent's to fix.
func TestPostJournalEntryRejectionIsReachable(t *testing.T) {
	socket, _ := stubPostServer(t, JournalPostResponse{Error: "rate limited"}, 0)

	resp, reachable := PostJournalEntry(socket, JournalPostRequest{Cwd: "/wt/api", Kind: "contract", Text: "x"})
	if !reachable {
		t.Fatal("a rejection must report reachable=true")
	}
	if resp.OK || resp.Error != "rate limited" {
		t.Errorf("resp = %+v", resp)
	}
}

// TestPostJournalEntryNoSocket verifies Medusa being stopped reports
// reachable=false rather than blocking or panicking.
func TestPostJournalEntryNoSocket(t *testing.T) {
	socket := filepath.Join(shortTempDir(t), "medusa.sock")
	if _, reachable := PostJournalEntry(socket, JournalPostRequest{Cwd: "/wt/api"}); reachable {
		t.Error("expected reachable=false with no socket listening")
	}
}

// TestPostJournalEntryDeadline verifies a server slower than the read deadline
// is abandoned: this runs inside a live agent turn, so it must cost a second,
// not the whole tool-call budget.
func TestPostJournalEntryDeadline(t *testing.T) {
	prev := journalReadTimeout
	journalReadTimeout = 50 * time.Millisecond
	t.Cleanup(func() { journalReadTimeout = prev })

	socket, _ := stubPostServer(t, JournalPostResponse{OK: true}, 500*time.Millisecond)

	start := time.Now()
	if _, reachable := PostJournalEntry(socket, JournalPostRequest{Cwd: "/wt/api"}); reachable {
		t.Error("expected reachable=false when the server is slower than the deadline")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("PostJournalEntry took %v, want it bounded by journalReadTimeout", elapsed)
	}
}
