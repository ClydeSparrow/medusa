package git

import (
	"regexp"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// traceTimestampPattern matches the prefix GitLab puts on each line of a
// timestamped job log: "2026-11-13T15:58:14.083984Z 01O " (stream + an
// optional "+" for a continued line).
var traceTimestampPattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?Z \d{2}[OE]\+? ?`)

// traceSectionPrefixes start GitLab's collapsible-section marker lines.
var traceSectionPrefixes = []string{"section_start:", "section_end:"}

// TraceTail strips escapes, carriage-return overwrites, timestamps and
// section markers from a job log and keeps its last maxLines lines.
func TraceTail(raw string, maxLines int) string {
	var lines []string
	for _, line := range strings.Split(ansi.Strip(raw), "\n") {
		if cleaned, keep := cleanTraceLine(line); keep {
			lines = append(lines, cleaned)
		}
	}
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return strings.Join(lines, "\n")
}

// cleanTraceLine keeps what a terminal would show for one line: the text after
// its last carriage return. It reports false for section marker lines.
func cleanTraceLine(line string) (string, bool) {
	line = strings.TrimRight(line, "\r")
	if i := strings.LastIndexByte(line, '\r'); i >= 0 {
		line = line[i+1:]
	}
	line = traceTimestampPattern.ReplaceAllString(line, "")
	for _, prefix := range traceSectionPrefixes {
		if strings.HasPrefix(line, prefix) {
			return "", false
		}
	}
	return line, true
}
