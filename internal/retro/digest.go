package retro

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// digestByteLimit caps one session digest. A long session's digest would
// otherwise crowd the rest of the bundle out of the reading agent's context.
const digestByteLimit = 64 << 10

// writtenDigest records one digest file the bundle holds.
type writtenDigest struct {
	Workspace string
	Path      string // relative to the bundle
	First     time.Time
	Last      time.Time
	Truncated bool
}

// writeDigests writes sessions/<workspace>/<session-id>.md for every session.
func writeDigests(bundleDir string, sessions []session) ([]writtenDigest, error) {
	digests := make([]writtenDigest, 0, len(sessions))
	for _, current := range sessions {
		relative := filepath.Join(sessionsDir, safeFileName(current.workspace), safeFileName(current.id)+".md")
		absolute := filepath.Join(bundleDir, relative)
		if err := os.MkdirAll(filepath.Dir(absolute), 0o755); err != nil {
			return nil, fmt.Errorf("retro: create %s: %w", filepath.Dir(absolute), err)
		}

		content, truncated := renderDigest(current, digestByteLimit)
		if err := os.WriteFile(absolute, []byte(content), 0o644); err != nil {
			return nil, fmt.Errorf("retro: write %s: %w", relative, err)
		}

		digests = append(digests, writtenDigest{
			Workspace: current.workspace,
			Path:      relative,
			First:     current.messages[0].at,
			Last:      current.messages[len(current.messages)-1].at,
			Truncated: truncated,
		})
	}
	return digests, nil
}

// renderDigest renders a session's messages until the next one would push the
// digest past limit, then ends with a note naming how many were left out and
// where the full transcript is.
func renderDigest(current session, limit int) (string, bool) {
	var b strings.Builder
	fmt.Fprintf(&b, "# Session %s\n\n", current.id)
	fmt.Fprintf(&b, "- Workspace: %s\n- Profile: %s\n- Transcript: %s\n", current.workspace, current.profile, current.path)
	fmt.Fprintf(&b, "- Messages: %d, %s to %s\n\n", len(current.messages),
		formatTime(current.messages[0].at), formatTime(current.messages[len(current.messages)-1].at))

	for i, message := range current.messages {
		chunk := fmt.Sprintf("## %s · %s\n\n%s\n\n", formatTime(message.at), message.role, message.text)
		if b.Len()+len(chunk) > limit {
			fmt.Fprintf(&b, "_Digest truncated at %d KiB: the last %d of %d messages are not shown. Read the transcript named above for the rest._\n",
				limit>>10, len(current.messages)-i, len(current.messages))
			return b.String(), true
		}
		b.WriteString(chunk)
	}

	return b.String(), false
}

// safeFileName keeps a workspace name or session id to one path component.
func safeFileName(name string) string {
	cleaned := strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == os.PathSeparator {
			return '_'
		}
		return r
	}, name)
	if cleaned == "" || cleaned == "." || cleaned == ".." {
		return "_"
	}
	return cleaned
}

func formatTime(at time.Time) string {
	if at.IsZero() {
		return "—"
	}
	return at.UTC().Format(entryTimeLayout)
}

func formatDay(at time.Time) string {
	if at.IsZero() {
		return "—"
	}
	return at.UTC().Format(dayLayout)
}
