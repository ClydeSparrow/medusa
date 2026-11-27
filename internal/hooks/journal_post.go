package hooks

import (
	"encoding/json"
	"net"
	"time"
)

// RequestJournalPost is the "type" discriminator of a journal-post request:
// an agent asking Medusa to file one entry in its group's journal.
const RequestJournalPost = "journal_post"

// JournalPostRequest is one journal-post line read off the socket. The caller
// names neither the group nor the workspace: both are derived from Cwd, so an
// agent cannot file an entry under another workspace's name.
type JournalPostRequest struct {
	Cwd   string   `json:"cwd"`
	Kind  string   `json:"kind"`
	Text  string   `json:"text"`
	Files []string `json:"files,omitempty"`
}

// JournalPostResponse is the single line written back on the same connection.
// Error carries a short reason the bridge relays to the agent, which is the
// only way it learns to correct the call.
type JournalPostResponse struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// SetJournalPoster registers the callback handling journal-post requests. Like
// SetJournalPuller it must be called before Run, and the callback is invoked
// from connection goroutines, possibly several at once.
func (s *Server) SetJournalPoster(poster func(JournalPostRequest) JournalPostResponse) {
	s.journalPoster = poster
}

// handleJournalPost answers one journal-post line. Unlike a pull, every
// outcome gets a response: a silent close would leave the agent unable to tell
// a rejected entry from a filed one.
func (s *Server) handleJournalPost(conn net.Conn, line []byte) {
	var req JournalPostRequest
	if err := json.Unmarshal(line, &req); err != nil {
		writeResponseLine(conn, JournalPostResponse{Error: "malformed request"})
		return
	}
	if s.journalPoster == nil {
		writeResponseLine(conn, JournalPostResponse{Error: "journal unavailable"})
		return
	}
	writeResponseLine(conn, s.journalPoster(req))
}

// writeResponseLine writes one JSON response line, the reply shape every
// request type on the socket shares.
func writeResponseLine(conn net.Conn, resp any) {
	buf, err := json.Marshal(resp)
	if err != nil {
		return
	}
	_ = conn.SetWriteDeadline(time.Now().Add(connWriteTimeout))
	_, _ = conn.Write(append(buf, '\n'))
}
