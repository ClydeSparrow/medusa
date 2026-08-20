package hooks

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// startPostServer starts a server with the event, pull and post callbacks
// wired, returning the events and the requests the poster saw.
func startPostServer(t *testing.T, socketPath string, poster func(JournalPostRequest) JournalPostResponse) (chan HookEvent, chan JournalPostRequest) {
	t.Helper()
	events := make(chan HookEvent, 16)
	posts := make(chan JournalPostRequest, 16)
	srv, err := NewServer(socketPath, func(he HookEvent) { events <- he })
	if err != nil {
		t.Fatal(err)
	}
	srv.SetJournalPuller(func(JournalPullRequest) string { return "pull still works" })
	if poster != nil {
		srv.SetJournalPoster(func(req JournalPostRequest) JournalPostResponse {
			posts <- req
			return poster(req)
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = srv.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		_ = srv.Close()
	})
	return events, posts
}

// postResponse sends line and decodes the post response.
func postResponse(t *testing.T, socketPath, line string) JournalPostResponse {
	t.Helper()
	reply := request(t, socketPath, line)
	if reply == "" {
		t.Fatalf("request %q got no response", line)
	}
	var resp JournalPostResponse
	if err := json.Unmarshal([]byte(reply), &resp); err != nil {
		t.Fatalf("response %q: %v", reply, err)
	}
	return resp
}

// TestJournalPostRoundTrips verifies a post request reaches the poster intact
// and its verdict comes back on the same connection.
func TestJournalPostRoundTrips(t *testing.T) {
	sock := filepath.Join(shortTempDir(t), SocketName)
	events, posts := startPostServer(t, sock, func(JournalPostRequest) JournalPostResponse {
		return JournalPostResponse{OK: true}
	})

	resp := postResponse(t, sock, `{"type":"journal_post","cwd":"/wt/api","kind":"decision","text":"dropped the retry","files":["a/b.go"]}`)

	if !resp.OK || resp.Error != "" {
		t.Errorf("response = %+v, want ok", resp)
	}
	select {
	case req := <-posts:
		if req.Cwd != "/wt/api" || req.Kind != "decision" || req.Text != "dropped the retry" {
			t.Errorf("request = %+v", req)
		}
		if len(req.Files) != 1 || req.Files[0] != "a/b.go" {
			t.Errorf("files = %v", req.Files)
		}
	case <-time.After(time.Second):
		t.Fatal("poster was never called")
	}
	select {
	case he := <-events:
		t.Errorf("post request reached the event callback: %+v", he)
	case <-time.After(200 * time.Millisecond):
	}
}

// TestJournalPostRelaysRejection verifies a refusal reaches the caller as a
// reason string — the bridge has nothing else to hand the agent.
func TestJournalPostRelaysRejection(t *testing.T) {
	sock := filepath.Join(shortTempDir(t), SocketName)
	startPostServer(t, sock, func(JournalPostRequest) JournalPostResponse {
		return JournalPostResponse{Error: "text is required"}
	})

	resp := postResponse(t, sock, `{"type":"journal_post","cwd":"/wt/api","kind":"decision","text":""}`)

	if resp.OK || resp.Error != "text is required" {
		t.Errorf("response = %+v, want the rejection relayed", resp)
	}
}

// TestJournalPostMalformedAnswers verifies a broken line is answered rather
// than dropped: a silent close would leave the agent unable to tell a rejected
// entry from a filed one.
func TestJournalPostMalformedAnswers(t *testing.T) {
	sock := filepath.Join(shortTempDir(t), SocketName)
	_, posts := startPostServer(t, sock, func(JournalPostRequest) JournalPostResponse {
		return JournalPostResponse{OK: true}
	})

	resp := postResponse(t, sock, `{"type":"journal_post","cwd":{"oops":1},"kind":"decision","text":"x"}`)

	if resp.OK || resp.Error == "" {
		t.Errorf("response = %+v, want a refusal", resp)
	}
	select {
	case req := <-posts:
		t.Errorf("malformed request reached the poster: %+v", req)
	case <-time.After(200 * time.Millisecond):
	}
}

// TestJournalPostNilPosterRefuses verifies a server with no poster still
// answers, so the hook side is never left waiting.
func TestJournalPostNilPosterRefuses(t *testing.T) {
	sock := filepath.Join(shortTempDir(t), SocketName)
	startPostServer(t, sock, nil)

	resp := postResponse(t, sock, `{"type":"journal_post","cwd":"/wt/api","kind":"decision","text":"x"}`)

	if resp.OK || resp.Error != "journal unavailable" {
		t.Errorf("response = %+v, want the unavailable refusal", resp)
	}
}

// TestJournalPostLeavesSiblingsAlone verifies the new type discriminator does
// not disturb the two shapes already sharing the socket.
func TestJournalPostLeavesSiblingsAlone(t *testing.T) {
	sock := filepath.Join(shortTempDir(t), SocketName)
	events, posts := startPostServer(t, sock, func(JournalPostRequest) JournalPostResponse {
		return JournalPostResponse{OK: true}
	})

	var pull journalPullResponse
	reply := request(t, sock, `{"type":"journal_pull","session_id":"sid-1","cwd":"/wt/api","mode":"delta"}`)
	if err := json.Unmarshal([]byte(reply), &pull); err != nil {
		t.Fatalf("pull response %q: %v", reply, err)
	}
	if pull.Context != "pull still works" {
		t.Errorf("pull context = %q", pull.Context)
	}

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
	case req := <-posts:
		t.Errorf("a sibling shape reached the poster: %+v", req)
	case <-time.After(200 * time.Millisecond):
	}
}
