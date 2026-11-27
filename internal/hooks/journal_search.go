package hooks

import (
	"encoding/json"
	"net"
)

// RequestJournalSearch is the "type" discriminator of a journal-search request:
// an agent asking for the entries in its own group's journal that match.
const RequestJournalSearch = "journal_search"

// JournalSearchRequest is one journal-search line read off the socket. As with
// a post, the caller does not name a group: it is derived from Cwd, so an agent
// can read its own group's journal and no other.
type JournalSearchRequest struct {
	Cwd   string `json:"cwd"`
	Query string `json:"query,omitempty"`
	Kind  string `json:"kind,omitempty"`
	Since string `json:"since,omitempty"`
	Limit int    `json:"limit,omitempty"`
}

// JournalSearchResponse is the single line written back. Text is the rendered
// result, including "nothing matched" and "no group journal"; Error is set only
// when the agent must change the call.
type JournalSearchResponse struct {
	Text  string `json:"text,omitempty"`
	Error string `json:"error,omitempty"`
}

// SetJournalSearcher registers the callback answering journal-search requests.
// Like SetJournalPoster it must be called before Run, and the callback is
// invoked from connection goroutines, possibly several at once.
func (s *Server) SetJournalSearcher(searcher func(JournalSearchRequest) JournalSearchResponse) {
	s.journalSearcher = searcher
}

// handleJournalSearch answers one journal-search line. Every outcome gets a
// response, for the reason handleJournalPost gives.
func (s *Server) handleJournalSearch(conn net.Conn, line []byte) {
	var req JournalSearchRequest
	if err := json.Unmarshal(line, &req); err != nil {
		writeResponseLine(conn, JournalSearchResponse{Error: "malformed request"})
		return
	}

	if s.journalSearcher == nil {
		writeResponseLine(conn, JournalSearchResponse{Error: "journal unavailable"})
		return
	}

	writeResponseLine(conn, s.journalSearcher(req))
}
