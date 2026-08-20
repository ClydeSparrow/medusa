package hooks

import (
	"bufio"
	"encoding/json"
	"io"
	"net"
	"time"
)

// journalPostWireRequest adds the "type" discriminator the server keys on to
// tell a post request apart from a pull request or an activity event line.
type journalPostWireRequest struct {
	Type string `json:"type"`
	JournalPostRequest
}

// PostJournalEntry sends one journal_post request over the hooks socket and
// returns the server's verdict. reachable=false means the round trip itself
// failed — no socket, a wedged Medusa, an unreadable reply — and the caller
// must report that differently from a rejection: a rejected entry is the
// agent's to correct, an absent Medusa is not.
//
// The timeouts are the ones journal_context.go already applies, for the same
// reason: this runs inside a live agent turn, so a hung listener must cost a
// second, not the tool call's whole budget.
func PostJournalEntry(socket string, req JournalPostRequest) (resp JournalPostResponse, reachable bool) {
	conn, err := net.DialTimeout("unix", socket, journalDialTimeout)
	if err != nil {
		return JournalPostResponse{}, false
	}
	defer func() { _ = conn.Close() }()

	line, err := json.Marshal(journalPostWireRequest{Type: RequestJournalPost, JournalPostRequest: req})
	if err != nil {
		return JournalPostResponse{}, false
	}
	_ = conn.SetWriteDeadline(time.Now().Add(journalWriteTimeout))
	if _, err := conn.Write(append(line, '\n')); err != nil {
		return JournalPostResponse{}, false
	}

	// Bounded by the same maxEventLine the server applies to what it reads: the
	// response is one JSON line either way, and an unbounded read would let a
	// wrong listener on the socket path grow this process without limit.
	_ = conn.SetReadDeadline(time.Now().Add(journalReadTimeout))
	reply, err := bufio.NewReader(io.LimitReader(conn, maxEventLine)).ReadString('\n')
	if reply == "" && err != nil {
		return JournalPostResponse{}, false
	}
	if err := json.Unmarshal([]byte(reply), &resp); err != nil {
		return JournalPostResponse{}, false
	}
	return resp, true
}
