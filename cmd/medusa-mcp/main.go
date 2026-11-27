// medusa-mcp is a stdio MCP server giving an agent two tools over its
// workspace group's shared journal: `post` files an entry, `search` reads them.
//
// It is a bridge, not a store: every call becomes one journal_post or
// journal_search request on the Medusa hooks socket, and Medusa derives the
// workspace, group and ticket from the working directory the bridge was
// spawned in. Claude Code starts one per session via `--mcp-config` and spawns
// it in the project directory, which is what makes that cwd the workspace
// identity — see postToolArguments.
//
// The protocol is newline-delimited JSON-RPC 2.0 (no Content-Length framing).
// Nothing but protocol may reach stdout: a stray line there desynchronizes the
// client's parser for the rest of the session.
package main

import (
	"flag"
	"fmt"
	"os"
)

func main() {
	socket := flag.String("socket", "", "path to the Medusa hooks Unix socket")
	flag.Parse()
	if *socket == "" {
		fmt.Fprintln(os.Stderr, "medusa-mcp: -socket is required")
		os.Exit(2)
	}
	serve(os.Stdin, os.Stdout, *socket)
}
