package retro

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/skillstats"
)

// subagentDir is the directory Claude Code nests a session's subagent
// transcripts under. Their work reaches the parent session as its report, so
// a digest of them would repeat it.
const subagentDir = "subagents"

// cwdMarker prefilters lines while looking for a session's cwd, so the probe
// parses only the lines that can carry one.
var cwdMarker = []byte(`"cwd":"`)

// commandWrapperPrefixes mark user turns the harness wrote (slash-command
// plumbing and background-task notices), not something the person typed.
var commandWrapperPrefixes = []string{
	"<command-name>",
	"<command-message>",
	"<command-args>",
	"<local-command-stdout>",
	"<local-command-stderr>",
	"<local-command-caveat>",
	"<task-notification>",
}

// sessionTarget is one directory whose sessions belong to a workspace.
type sessionTarget struct {
	workspace string
	root      string // normalized
}

// session is one top-level Claude session matched to a workspace.
type session struct {
	id        string
	workspace string
	profile   string
	path      string
	messages  []digestMessage
}

// digestMessage is one user prompt or one assistant text reply.
type digestMessage struct {
	at   time.Time
	role string
	text string
}

// transcriptLine is the subset of a transcript entry a digest reads.
type transcriptLine struct {
	Type             string `json:"type"`
	Timestamp        string `json:"timestamp"`
	CWD              string `json:"cwd"`
	IsMeta           bool   `json:"isMeta"`
	IsSidechain      bool   `json:"isSidechain"`
	IsCompactSummary bool   `json:"isCompactSummary"`
	Message          struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

// messageBlock is one entry of a message's content array.
type messageBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// sessionTargets lists the directories to match session cwds against: every
// root of a registry workspace, and the default directory of each workspace
// known only from the journal.
func sessionTargets(workspaces []Workspace, journalOnly []journalOnlyWorkspace, workspacesRoot string) []sessionTarget {
	var targets []sessionTarget
	for _, ws := range workspaces {
		for _, root := range ws.Roots {
			if root != "" {
				targets = append(targets, sessionTarget{workspace: ws.Name, root: data.NormalizePath(root)})
			}
		}
	}

	if workspacesRoot == "" {
		return targets
	}
	for _, ws := range journalOnly {
		root := data.NormalizePath(filepath.Join(workspacesRoot, ws.Name))
		targets = append(targets, sessionTarget{workspace: ws.Name, root: root})
	}

	return targets
}

// matchWorkspace returns the workspace whose directory holds cwd. Nested
// roots resolve to the innermost one.
func matchWorkspace(cwd string, targets []sessionTarget) (string, bool) {
	normalized := data.NormalizePath(cwd)
	match, matchLength := "", -1
	for _, target := range targets {
		if isWithin(normalized, target.root) && len(target.root) > matchLength {
			match, matchLength = target.workspace, len(target.root)
		}
	}
	return match, matchLength >= 0
}

// isWithin reports whether path is root or below it. Comparing on a whole
// path component keeps PE-1 from claiming PE-12's sessions.
func isWithin(path, root string) bool {
	return path == root || strings.HasPrefix(path, root+string(filepath.Separator))
}

// collectSessions digests every top-level transcript whose cwd falls inside a
// target, ordered by workspace and then start time. An unreadable transcript
// is skipped: one bad file must not cost the whole bundle.
func collectSessions(transcripts []skillstats.Transcript, targets []sessionTarget) []session {
	var sessions []session
	for _, transcript := range transcripts {
		if isSubagentTranscript(transcript.Path) {
			continue
		}
		cwd, err := sessionCWD(transcript.Path)
		if err != nil || cwd == "" {
			continue
		}
		workspace, ok := matchWorkspace(cwd, targets)
		if !ok {
			continue
		}
		messages, err := readDigestMessages(transcript.Path)
		if err != nil || len(messages) == 0 {
			continue
		}
		sessions = append(sessions, session{
			id:        strings.TrimSuffix(filepath.Base(transcript.Path), filepath.Ext(transcript.Path)),
			workspace: workspace,
			profile:   transcript.Profile,
			path:      transcript.Path,
			messages:  messages,
		})
	}

	sort.SliceStable(sessions, func(i, j int) bool {
		if sessions[i].workspace != sessions[j].workspace {
			return sessions[i].workspace < sessions[j].workspace
		}
		return sessions[i].messages[0].at.Before(sessions[j].messages[0].at)
	})
	return sessions
}

func isSubagentTranscript(path string) bool {
	for _, part := range strings.Split(filepath.Dir(path), string(filepath.Separator)) {
		if part == subagentDir {
			return true
		}
	}
	return false
}

// sessionCWD returns the cwd of the first transcript entry that records one.
func sessionCWD(path string) (string, error) {
	var cwd string
	err := eachLine(path, func(line []byte) bool {
		if !bytes.Contains(line, cwdMarker) {
			return true
		}
		var entry transcriptLine
		if json.Unmarshal(line, &entry) == nil && entry.CWD != "" {
			cwd = entry.CWD
			return false
		}
		return true
	})
	return cwd, err
}

// readDigestMessages returns a transcript's user prompts and assistant text
// replies in file order.
func readDigestMessages(path string) ([]digestMessage, error) {
	var messages []digestMessage
	err := eachLine(path, func(line []byte) bool {
		if message, ok := parseDigestLine(line); ok {
			messages = append(messages, message)
		}
		return true
	})
	return messages, err
}

// parseDigestLine keeps what a person said and what the assistant answered.
// Tool calls, tool results, thinking, harness-injected meta turns, compaction
// summaries and subagent turns are all dropped.
func parseDigestLine(line []byte) (digestMessage, bool) {
	var entry transcriptLine
	if err := json.Unmarshal(line, &entry); err != nil {
		return digestMessage{}, false
	}
	if entry.Type != "user" && entry.Type != "assistant" {
		return digestMessage{}, false
	}
	if entry.IsMeta || entry.IsSidechain || entry.IsCompactSummary {
		return digestMessage{}, false
	}
	at, err := time.Parse(time.RFC3339, entry.Timestamp)
	if err != nil {
		return digestMessage{}, false
	}

	var texts []string
	for _, text := range contentTexts(entry.Message.Content) {
		if entry.Type == "user" && isCommandWrapper(text) {
			continue
		}
		texts = append(texts, text)
	}
	if len(texts) == 0 {
		return digestMessage{}, false
	}

	return digestMessage{at: at, role: entry.Type, text: strings.Join(texts, "\n\n")}, true
}

// contentTexts returns the non-empty text of a message's content, which is
// either a plain string or an array of blocks of which only text blocks count.
func contentTexts(content json.RawMessage) []string {
	var plain string
	if json.Unmarshal(content, &plain) == nil {
		return nonEmpty([]string{plain})
	}

	var blocks []messageBlock
	if json.Unmarshal(content, &blocks) != nil {
		return nil
	}
	texts := make([]string, 0, len(blocks))
	for _, block := range blocks {
		if block.Type == "text" {
			texts = append(texts, block.Text)
		}
	}
	return nonEmpty(texts)
}

func nonEmpty(texts []string) []string {
	kept := texts[:0]
	for _, text := range texts {
		if trimmed := strings.TrimSpace(text); trimmed != "" {
			kept = append(kept, trimmed)
		}
	}
	return kept
}

func isCommandWrapper(text string) bool {
	for _, prefix := range commandWrapperPrefixes {
		if strings.HasPrefix(text, prefix) {
			return true
		}
	}
	return false
}

// eachLine calls visit with every newline-terminated or final line of path
// until visit returns false. ReadBytes rather than Scanner: transcript lines
// embed whole tool responses and exceed any fixed token limit.
func eachLine(path string, visit func(line []byte) bool) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()

	reader := bufio.NewReaderSize(file, 256<<10)
	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 && !visit(line) {
			return nil
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
