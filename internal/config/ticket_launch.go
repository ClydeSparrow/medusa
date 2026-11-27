package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// TicketKeyPlaceholder is replaced by the ticket key in link_template.
const TicketKeyPlaceholder = "{key}"

var ticketPrefixPattern = regexp.MustCompile(`^[A-Z][A-Z0-9]+$`)

// TicketPrefix maps a Jira project prefix ("PE") to the skill its first
// prompt starts with ("/cargo-ai-utils:implement").
type TicketPrefix struct {
	Prefix string
	Skill  string
}

// TicketLaunch is the top-level "ticket_launch" object in
// ~/.medusa/config.json. Prefixes keep the order they have in the file, since
// the first one is the fallback skill and Tab cycles in that order.
type TicketLaunch struct {
	RepoRoots    []string
	LinkTemplate string
	Prefixes     []TicketPrefix
}

// Skills returns each configured skill once, in config order.
func (t *TicketLaunch) Skills() []string {
	var skills []string
	seen := map[string]bool{}
	for _, p := range t.Prefixes {
		if !seen[p.Skill] {
			seen[p.Skill] = true
			skills = append(skills, p.Skill)
		}
	}
	return skills
}

// SkillIndex returns the index in Skills() of the skill mapped to prefix, or
// 0 (the first configured skill) for a prefix with no mapping.
func (t *TicketLaunch) SkillIndex(prefix string) int {
	skill := ""
	for _, p := range t.Prefixes {
		if p.Prefix == prefix {
			skill = p.Skill
			break
		}
	}
	for i, s := range t.Skills() {
		if s == skill {
			return i
		}
	}
	return 0
}

// Link fills the link template with a ticket key.
func (t *TicketLaunch) Link(key string) string {
	return strings.ReplaceAll(t.LinkTemplate, TicketKeyPlaceholder, key)
}

type rawTicketLaunch struct {
	RepoRoots    []string        `json:"repo_roots"`
	LinkTemplate string          `json:"link_template"`
	Prefixes     json.RawMessage `json:"prefixes"`
}

// loadTicketLaunch reads "ticket_launch" from the config file. It returns nil
// with no warning when the key is absent, and nil with a warning when the
// object cannot work at all (no link template with {key}, or no usable
// prefix). Single bad parts — a missing repo root, a malformed prefix — are
// dropped with a warning and the rest is kept.
func loadTicketLaunch(path string) (*TicketLaunch, []string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil
	}
	var file struct {
		TicketLaunch *rawTicketLaunch `json:"ticket_launch"`
	}
	if err := json.Unmarshal(data, &file); err != nil || file.TicketLaunch == nil {
		return nil, nil
	}
	raw := file.TicketLaunch
	if !strings.Contains(raw.LinkTemplate, TicketKeyPlaceholder) {
		return nil, []string{"ticket_launch ignored: link_template must contain " + TicketKeyPlaceholder}
	}
	prefixes, warnings := parseTicketPrefixes(raw.Prefixes)
	if len(prefixes) == 0 {
		return nil, append(warnings, "ticket_launch ignored: no usable prefixes")
	}
	roots, rootWarnings := usableRepoRoots(raw.RepoRoots)
	return &TicketLaunch{RepoRoots: roots, LinkTemplate: raw.LinkTemplate, Prefixes: prefixes}, append(warnings, rootWarnings...)
}

// parseTicketPrefixes decodes the prefixes object token by token, because a
// Go map would lose the order the user wrote them in.
func parseTicketPrefixes(raw json.RawMessage) ([]TicketPrefix, []string) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, []string{"ticket_launch.prefixes must be an object"}
	}
	var prefixes []TicketPrefix
	var warnings []string
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return prefixes, append(warnings, fmt.Sprintf("ticket_launch.prefixes: %v", err))
		}
		var skill string
		if err := dec.Decode(&skill); err != nil {
			return prefixes, append(warnings, fmt.Sprintf("ticket_launch.prefixes: %v", err))
		}
		prefix, _ := keyTok.(string)
		skill = strings.TrimSpace(skill)
		switch {
		case !ticketPrefixPattern.MatchString(prefix):
			warnings = append(warnings, fmt.Sprintf("ticket prefix %q skipped: want capitals like PE", prefix))
		case skill == "":
			warnings = append(warnings, fmt.Sprintf("ticket prefix %q skipped: no skill", prefix))
		default:
			prefixes = append(prefixes, TicketPrefix{Prefix: prefix, Skill: skill})
		}
	}
	return prefixes, warnings
}

// usableRepoRoots expands ~ and keeps the roots that are directories.
func usableRepoRoots(roots []string) ([]string, []string) {
	var usable, warnings []string
	for _, root := range roots {
		expanded := ExpandHome(strings.TrimSpace(root))
		if info, err := os.Stat(expanded); err != nil || !info.IsDir() {
			warnings = append(warnings, fmt.Sprintf("repo root %q skipped: not a directory", root))
			continue
		}
		usable = append(usable, filepath.Clean(expanded))
	}
	return usable, warnings
}

// ExpandHome replaces a leading ~ with the user's home directory.
func ExpandHome(path string) string {
	if path != "~" && !strings.HasPrefix(path, "~/") {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	return filepath.Join(home, strings.TrimPrefix(path, "~"))
}
