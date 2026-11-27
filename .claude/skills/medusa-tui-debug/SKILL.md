---
name: medusa-tui-debug
description: Use when verifying a UI change in the real medusa TUI before calling it done, or reproducing a "nothing happens" bug (a key, dialog or picker result that does nothing). Runs a sandboxed medusa in a detached tmux session, drives it with send-keys, reads the screen and the log, without touching the user's live medusa.
---

# Debugging the real TUI in a sandbox

Unit tests call handlers directly, so they pass while the routing in front of the handler drops the message. The real case: the run-command picker's `DialogResult` never reached `handleDialogResult` because `DialogRunCommand` was missing from the whitelist at the top of `App.update` (`internal/app/app_input.go`). Only the running TUI shows that. This skill runs one and drives it like a user.

## The user's live medusa

The user runs `./medusa` from the repo root against `~/.medusa`, with every agent in tmux server `medusa`. The sandbox shares none of it:

| Shared thing | Where it comes from | How `sandbox.sh` isolates it |
|---|---|---|
| medusa home (registry, config, logs, journal, profiles) | `MEDUSA_HOME`, `config.MedusaHome()` in `internal/config/paths.go` | `MEDUSA_HOME=$MTD/home/.medusa` |
| hooks socket | `hooks.SocketPath(Paths.HooksDir)` = `$MEDUSA_HOME/hooks/medusa.sock` | follows `MEDUSA_HOME`; `$MTD` sits in `/tmp` so the path stays under macOS's 104-byte socket limit |
| `mcp/medusa.json` (rewritten at every start by `config.WriteMCPConfig` in `app.New`) | `Paths.MCPConfigPath`, under `MEDUSA_HOME` | follows `MEDUSA_HOME` |
| tmux server for agent tabs | `ui.tmux_server` → `MEDUSA_TMUX_SERVER` (`applyTmuxEnvFromConfig`) → `tmux -L` (`tmux.DefaultOptions`, `tmuxArgs`); default `medusa` | both set to `mtd-<id>-agents`; medusa itself runs on a second server `mtd-<id>` |
| profiles / `CLAUDE_CONFIG_DIR` | `$MEDUSA_HOME/profiles/<name>`; a workspace with no profile writes `~/.claude.json` (`config.InjectTrustedDirectory`) and runs Claude on `~/.claude` | `HOME=$MTD/home` and `env -i`, so no `~` path and no inherited `CLAUDE_CONFIG_DIR` / `MEDUSA_SESSION_NAME` / `TMUX` reaches the real ones |
| update check | `update.Updater.Check` skips dev builds (`IsDevBuild`) | the `go build` binary reports version `dev`, so no network call |

Commands that kill anything always carry `-L <sandbox server>`. Kill only servers `sandbox.sh` printed; never a bare `tmux kill-server`.

What `HOME` cannot isolate: a real Claude agent bills the user's account. Keep `ui.auto_start_agent` false (the default here) and stay off `C-a a` unless the task needs an agent; if it does, say so to the user first. With `HOME` redirected Claude may also ask to log in.

## Steps

`S=.claude/skills/medusa-tui-debug/sandbox.sh` (run with `bash $S`).

1. **Up.** `bash $S up [extra.json]` builds `./cmd/...` into `$MTD/bin`, writes `config.json` (sandbox tmux server, `auto_start_agent: false`), makes a throwaway git repo at `$MTD/repo`, and starts medusa 200x50 in a detached session. `extra.json` is merged into `config.json` — put the settings and `commands` under test there; `tmux_server` is re-pinned after the merge. It prints `export MTD=...`: export it for every later call. Done when `bash $S wait 'New Workspace'` returns.
   - Build into `$MTD` only. `make build` writes the repo-root binaries the live medusa runs from.
   - If the tree does not compile because someone is mid-edit, wait and retry, or `git worktree add /tmp/mtd-src HEAD` and pass `MTD_SRC=/tmp/mtd-src`; remove the worktree afterwards.
2. **Workspace** (when the change needs one): `bash $S workspace` walks New Workspace on `$MTD/repo` with the checked-out branch. Done when it returns; it fails loudly with the screen if a dialog never appears.
3. **Drive.** `bash $S keys <send-keys args>`. Keys are tmux names: `C-a` is the prefix (most actions are `C-a` then a key: `C-a ?` help, `C-a c` run command, `C-a C` checks; the full map is in `C-a ?`), `Enter`, `Escape`, `Tab`, `BTab` (shift+tab), `Up`/`Down`/`Left`/`Right`. Send text with `keys -l 'literal text'`. After each action `bash $S wait '<regex>' [secs]` for the text the change should show, or `wait '!<regex>'` for text to go away (an overlay closing). It polls, so there is no fixed sleep to tune.
4. **Read.** `bash $S screen` for plain text, `screen -e` when colour or focus highlight is what you are checking. `bash $S log '<regex>'` greps `$MTD/home/.medusa/logs/medusa-<date>.log`; with no regex it tails 40 lines. Name the log line that proves the path ran before you start. Example, picking a user command: `Received DialogResult: id=run_command` then `Creating script tab`. A `Received DialogResult` with no handler line after it is the routing bug above.
5. **Down.** `bash $S down` kills `-L mtd-<id>-agents` and `-L mtd-<id>`, then removes `$MTD`. Done when it prints `removed`.

Report the screen excerpt and log lines as the evidence; "it renders" with no capture is not evidence.

## Pitfalls

- **Prefix.** `?`, `c`, `C` on their own do nothing on the dashboard; they are prefix commands. If a key "does nothing", check whether it needs `C-a` first.
- **Escape then a key.** `Escape` followed at once by another key arrives as one alt-chord, so the overlay stays open and the next keys go into it. After `Escape`, `wait '!<overlay text>'` before sending more.
- **Forwarded keys.** While a center tab is focused, keys go to the PTY through `common.KeyToBytes`, not to medusa. Focus the dashboard (`C-a h`) before sending dashboard keys.
- **Picker input.** In the repo picker, `Tab` autocompletes and `BTab` moves to the buttons; `Enter` on a typed directory enters it.
- **Leftover sockets.** Test runs leave many `medusa-*` names in `/tmp/tmux-$UID/`. They are not yours; leave them.
