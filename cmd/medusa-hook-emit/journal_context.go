package main

import (
	"flag"
	"io"
	"os"

	"github.com/Skowt/medusa/internal/hooks"
)

// journalContextArgs decides which of the binary's two invocation shapes argv
// selects. It takes the whole os.Args so the decision — not just the flag
// parsing — is testable while main stays a two-line dispatch. rest is what
// runJournalContext should parse; ok=false means the legacy event path.
func journalContextArgs(argv []string) (rest []string, ok bool) {
	if len(argv) > 1 && argv[1] == "journal-context" {
		return argv[2:], true
	}
	return nil, false
}

// runJournalContext implements the `journal-context` subcommand: it reads a
// SessionStart/UserPromptSubmit hook payload from stdin, asks Medusa's hooks
// socket for journal context, and prints the hookSpecificOutput JSON Claude
// Code expects when there is something to inject. All failure modes (bad
// flags, unreadable stdin, no socket, timeout, empty context) print nothing
// and return — see hooks.BuildJournalContextOutput for why.
func runJournalContext(args []string) {
	fs := flag.NewFlagSet("journal-context", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	socket := fs.String("socket", "", "path to the Medusa hooks Unix socket")
	if err := fs.Parse(args); err != nil || *socket == "" {
		return
	}

	stdin, err := io.ReadAll(io.LimitReader(os.Stdin, maxStdin))
	if err != nil {
		return
	}

	if out := hooks.BuildJournalContextOutput(stdin, *socket); out != nil {
		_, _ = os.Stdout.Write(out)
	}
}
