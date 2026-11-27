package main

import (
	"encoding/json"
	"os"

	"github.com/Skowt/medusa/internal/hooks"
)

// searchToolName names the read tool; the agent sees it as mcp__medusa__search.
const searchToolName = "search"

// searchToolDescription is agent-facing prompt text. It says when to search,
// since the hook push delivers only recent entries and agents otherwise fall
// back to grepping the journal files directly.
const searchToolDescription = "Search this workspace group's shared journal, newest first. " +
	"Search before settling a design decision a sibling workspace may already have made, " +
	"and to look up a contract or decision by ticket (e.g. PE-1234), symbol or path. " +
	"Keywords are case-insensitive and every one must appear in the entry's text, ticket or workspace name. " +
	"Results include Medusa's system entries (created, merged, archived)."

// maxSearchLimit mirrors the cap Medusa applies (internal/app/app_journal_search.go),
// duplicated for the reason given above maxTextLength.
const maxSearchLimit = 30

// searchToolArguments is the caller-supplied half of a search. As with a post,
// the group searched is derived from the working directory, never named here.
type searchToolArguments struct {
	Query string `json:"query"`
	Kind  string `json:"kind"`
	Since string `json:"since"`
	Limit int    `json:"limit"`
}

func searchInputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"query": map[string]any{
				"type":        "string",
				"description": "Space-separated keywords; all must match. May be empty if kind or since is given.",
			},
			"kind": map[string]any{
				"type":        "string",
				"enum":        []string{"decision", "contract", "heads-up", "system", "user"},
				"description": "Only entries of this kind.",
			},
			"since": map[string]any{
				"type":        "string",
				"description": "Only entries on or after this date (YYYY-MM-DD) or RFC3339 timestamp.",
			},
			"limit": map[string]any{
				"type":        "integer",
				"minimum":     1,
				"maximum":     maxSearchLimit,
				"description": "Most entries to return (default 10).",
			},
		},
	}
}

// callSearch runs one journal search and returns the rendered matches.
func callSearch(arguments json.RawMessage, socket string) map[string]any {
	var args searchToolArguments
	if err := decodeArguments(arguments, &args); err != nil {
		return toolError("malformed tool call")
	}
	cwd, err := os.Getwd()
	if err != nil {
		return toolError("cannot determine the working directory")
	}
	req := hooks.JournalSearchRequest{Cwd: cwd, Query: args.Query, Kind: args.Kind, Since: args.Since, Limit: args.Limit}
	if oversizedRequest(req) {
		return toolError("query too large — shorten it")
	}

	resp, reachable := hooks.SearchJournal(socket, req)
	if !reachable {
		return toolError("medusa is not running — search not run")
	}
	if resp.Error != "" {
		return toolError(resp.Error)
	}
	return toolResult(resp.Text, false)
}
