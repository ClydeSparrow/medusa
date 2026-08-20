package hooks

import (
	"encoding/json"
	"net"
	"time"
)

// RequestJournalPull is the "type" discriminator of a journal-pull request.
// Event lines carry no "type" field at all, so the two shapes cannot collide
// and a line without a recognized type is read as a legacy event.
const RequestJournalPull = "journal_pull"

// Journal pull modes. Start is sent when a session begins and asks for a
// digest of recent activity; Delta asks only for what arrived since the
// session's cursor. An unrecognized mode is treated as Delta.
const (
	JournalModeStart = "start"
	JournalModeDelta = "delta"
)

// JournalPullRequest is one journal-pull line read off the socket.
type JournalPullRequest struct {
	SessionID string `json:"session_id"`
	Cwd       string `json:"cwd"`
	Mode      string `json:"mode"`
}

// journalPullResponse is the single line written back on the same connection.
// An empty context means "nothing to inject"; the hook side treats it as a
// no-op rather than an error.
type journalPullResponse struct {
	Context string `json:"context"`
}

// connWriteTimeout bounds how long the response write may block on a reader
// that connected and then stopped reading.
const connWriteTimeout = 5 * time.Second

// SetJournalPuller registers the callback answering journal-pull requests. It
// must be called before Run: after that the server reads it from connection
// goroutines. The callback itself is invoked from those goroutines, possibly
// several at once, so it must be safe for concurrent use.
func (s *Server) SetJournalPuller(puller func(JournalPullRequest) string) {
	s.journalPuller = puller
}

// handleJournalPull answers one journal-pull line. A nil puller, an
// unparseable request, or a puller that has nothing to say all produce an
// empty context — the caller injects nothing.
func (s *Server) handleJournalPull(conn net.Conn, line []byte) {
	var req JournalPullRequest
	if err := json.Unmarshal(line, &req); err != nil {
		return
	}
	text := ""
	if s.journalPuller != nil {
		text = s.journalPuller(req)
	}
	buf, err := json.Marshal(journalPullResponse{Context: text})
	if err != nil {
		return
	}
	_ = conn.SetWriteDeadline(time.Now().Add(connWriteTimeout))
	_, _ = conn.Write(append(buf, '\n'))
}
