package hooks

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

// TestSearchJournalRoundTripsThroughServer drives the client against the real
// server: the request must be routed to the searcher, not read as an activity
// event or a post, and the searcher's reply must come back intact.
func TestSearchJournalRoundTripsThroughServer(t *testing.T) {
	sock := filepath.Join(shortTempDir(t), SocketName)
	events := make(chan HookEvent, 4)
	searches := make(chan JournalSearchRequest, 4)
	srv, err := NewServer(sock, func(he HookEvent) { events <- he })
	if err != nil {
		t.Fatal(err)
	}
	srv.SetJournalPoster(func(JournalPostRequest) JournalPostResponse {
		return JournalPostResponse{Error: "search was routed to the poster"}
	})
	srv.SetJournalSearcher(func(req JournalSearchRequest) JournalSearchResponse {
		searches <- req
		return JournalSearchResponse{Text: "1 matching entry"}
	})
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = srv.Run(ctx) }()
	t.Cleanup(func() { cancel(); _ = srv.Close() })

	resp, reachable := SearchJournal(sock, JournalSearchRequest{Cwd: "/wt/api", Query: "margin", Kind: "contract", Since: "2025-01-31", Limit: 5})

	if !reachable || resp.Text != "1 matching entry" || resp.Error != "" {
		t.Fatalf("resp = %+v, reachable = %v", resp, reachable)
	}
	got := <-searches
	want := JournalSearchRequest{Cwd: "/wt/api", Query: "margin", Kind: "contract", Since: "2025-01-31", Limit: 5}
	if got != want {
		t.Errorf("searcher saw %+v, want %+v", got, want)
	}
	select {
	case he := <-events:
		t.Errorf("search request reached the event callback: %+v", he)
	case <-time.After(100 * time.Millisecond):
	}
}
