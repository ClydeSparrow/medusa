#!/usr/bin/env bash
# Sandboxed medusa for driving the real TUI headlessly. See SKILL.md.
#
#   sandbox.sh up [extra-config.json]   build, seed, start; prints `export MTD=...`
#   sandbox.sh workspace                create a workspace from the throwaway repo (run right after up)
#   sandbox.sh keys <tmux send-keys args...>
#   sandbox.sh wait [!]<regex> [secs]   poll the screen until regex matches (! = until gone)
#   sandbox.sh screen [-e]              capture the pane (-e keeps colors)
#   sandbox.sh log [regex]              tail, or grep, today's sandbox log
#   sandbox.sh down                     kill the sandbox tmux servers, remove $MTD
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
SESSION=mtd

die() { echo "sandbox.sh: $*" >&2; exit 1; }

need_mtd() {
  [[ -n "${MTD:-}" && -d "$MTD" ]] || die "MTD is unset or missing; run 'eval \"\$(sandbox.sh up)\"' first"
  [[ "$MTD" == /tmp/mtd.* ]] || die "MTD=$MTD is not a sandbox dir (/tmp/mtd.*)"
  DRV="mtd-$(basename "$MTD" | cut -d. -f2)"   # driver server: runs medusa itself
  AGENTS="$DRV-agents"                          # medusa's own server (ui.tmux_server)
}

drv() { tmux -L "$DRV" -f /dev/null "$@"; }

cmd_up() {
  local src="${MTD_SRC:-$(git -C "$SCRIPT_DIR" rev-parse --show-toplevel)}"
  # Short /tmp path: the hooks socket lives under it and macOS caps socket paths at 104 bytes.
  MTD="$(mktemp -d /tmp/mtd.XXXXXX)"
  need_mtd
  (cd "$src" && go build -o "$MTD/bin/" ./cmd/...) >&2 \
    || { rm -rf "$MTD"; die "build failed in $src (set MTD_SRC to a clean worktree)"; }

  mkdir -p "$MTD/home/.medusa"
  local repo="$MTD/repo"
  git init -q -b main "$repo"
  echo ok > "$repo/README.md"
  git -C "$repo" add README.md
  git -C "$repo" -c core.hooksPath=/dev/null -c user.name=sandbox -c user.email=sandbox@example.invalid commit -qm init

  local cfg="$MTD/home/.medusa/config.json"
  jq -n --arg srv "$AGENTS" '{ui: {tmux_server: $srv, tmux_config: "/dev/null", auto_start_agent: false}}' > "$cfg"
  if [[ -n "${1:-}" ]]; then
    # Merge the caller's settings, then re-pin the tmux server so it can never point at the live one.
    jq -s --arg srv "$AGENTS" '.[0] * .[1] | .ui.tmux_server = $srv' "$cfg" "$1" > "$cfg.new" && mv "$cfg.new" "$cfg"
  fi

  # env -i: nothing from the calling shell (CLAUDE_CONFIG_DIR, MEDUSA_SESSION_NAME, TMUX, GIT_*) leaks in.
  drv new-session -d -s "$SESSION" -x 200 -y 50 -c "$repo" \
    env -i PATH="$MTD/bin:$PATH" HOME="$MTD/home" MEDUSA_HOME="$MTD/home/.medusa" \
      MEDUSA_TMUX_SERVER="$AGENTS" MEDUSA_TMUX_CONFIG=/dev/null \
      TERM=xterm-256color LANG="${LANG:-en_US.UTF-8}" SHELL=/bin/sh USER="$USER" \
      "$MTD/bin/medusa"
  echo "export MTD=$MTD"
  echo "# repo: $repo   driver: tmux -L $DRV   medusa tmux: tmux -L $AGENTS" >&2
}

# Walks the New Workspace flow: repo picker -> name -> profile -> group -> base branch.
cmd_workspace() {
  need_mtd
  cmd_keys Enter;                     cmd_wait 'Select Repos'
  cmd_keys C-u; cmd_keys -l "$MTD/repo"; cmd_keys Enter Tab Enter; cmd_wait 'Done \(1\)'
  cmd_keys BTab Right Enter;          cmd_wait 'Name Your Workspace'
  cmd_keys Enter;                     cmd_wait 'Set Profile'
  cmd_keys Enter;                     cmd_wait 'Set Group'
  cmd_keys Enter;                     cmd_wait 'Base Branch'
  cmd_keys Right Enter;               cmd_wait 'main \(local\) ←' 20
}

cmd_keys() { need_mtd; drv send-keys -t "$SESSION" "$@"; }

cmd_screen() { need_mtd; drv capture-pane -p ${1:+"$1"} -t "$SESSION"; }

cmd_wait() {
  need_mtd
  # A leading '!' waits for the text to disappear (an overlay closing).
  local pattern="$1" want=0 deadline=$(( $(date +%s) + ${2:-10} ))
  [[ "$pattern" == '!'* ]] && { pattern="${pattern#!}"; want=1; }
  until drv capture-pane -p -t "$SESSION" | grep -Eq -- "$pattern"; (( $? == want )); do
    (( $(date +%s) < deadline )) || { drv capture-pane -p -t "$SESSION"; die "timed out waiting for /$pattern/"; }
    sleep 0.2
  done
}

cmd_log() {
  need_mtd
  local file
  file="$(ls -t "$MTD"/home/.medusa/logs/medusa-*.log 2>/dev/null | head -1)"
  [[ -n "$file" ]] || die "no log yet under $MTD/home/.medusa/logs"
  if [[ -n "${1:-}" ]]; then grep -E -- "$1" "$file"; else tail -n 40 "$file"; fi
}

cmd_down() {
  need_mtd
  tmux -L "$AGENTS" kill-server 2>/dev/null || true
  tmux -L "$DRV" kill-server 2>/dev/null || true
  rm -rf "$MTD"
  echo "removed $MTD; killed tmux -L $DRV and -L $AGENTS" >&2
}

case "${1:-}" in
  up) shift; cmd_up "$@" ;;
  workspace) cmd_workspace ;;
  keys) shift; cmd_keys "$@" ;;
  screen) shift; cmd_screen "$@" ;;
  wait) shift; cmd_wait "$@" ;;
  log) shift; cmd_log "$@" ;;
  down) cmd_down ;;
  *) sed -n '2,10p' "$0"; exit 2 ;;
esac
