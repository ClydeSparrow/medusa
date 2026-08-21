package config

import (
	"os"
	"path/filepath"
)

// statusLineScript is a self-contained status line for medusa sessions: model,
// context-window usage, and the 5-hour / 7-day rate-limit windows, all read
// from the JSON Claude Code pipes to a status-line command on stdin. It shells
// out to nothing but python3, so — unlike an npx-based line — it cannot fail
// when the network or PATH is unavailable in the session's environment.
const statusLineScript = `#!/bin/sh
# Managed by medusa (internal/config/statusline.go). Regenerated on startup.
exec python3 -c '
import sys, json, time
try:
    d = json.load(sys.stdin)
except Exception:
    sys.exit(0)
RED = "\033[31m"; YEL = "\033[33m"; RST = "\033[0m"
def k(n):
    n = n or 0
    if n >= 1_000_000:
        return f"{n/1_000_000:.1f}M"
    return f"{n/1000:.0f}k" if n >= 1000 else str(n)
def color(pct):
    if pct >= 90: return RED
    if pct >= 75: return YEL
    return ""
def dur(secs):
    secs = int(secs)
    if secs <= 0: return "now"
    m = secs // 60; h = m // 60; dd = h // 24
    if dd > 0: return f"{dd}d{h%24}h"
    if h > 0: return f"{h}h{m%60}m"
    return f"{m}m"
m = (d.get("model") or {}).get("display_name", "?")
cw = d.get("context_window") or {}
used = (cw.get("total_input_tokens") or 0) + (cw.get("total_output_tokens") or 0)
size = cw.get("context_window_size") or 200000
cpct = cw.get("used_percentage")
cpct = round(used * 100 / size) if cpct is None else round(cpct)
ctx = f"Context: {k(used)}/{k(size)} ({cpct}%)"
cc = color(cpct)
if cc: ctx = cc + ctx + RST
head = [f"Model: {m}", ctx]
rl = d.get("rate_limits") or {}
now = time.time()
def seg(label, win):
    w = rl.get(win) or {}
    p = w.get("used_percentage")
    if p is None: return None
    p = round(p)
    s = f"{label}: {p:.0f}%"
    c = color(p)
    if c:
        r = w.get("resets_at")
        if r: s += f" (resets in {dur(r - now)})"
        s = c + s + RST
    return s
tail = [x for x in (seg("5h", "five_hour"), seg("Weekly", "seven_day")) if x]
line = " | ".join(head)
if tail: line += "   " + " | ".join(tail)
print(line)
'
`

// WriteStatusLineScript writes the managed status-line script to path (mode
// 0755), rewriting it unconditionally so an updated medusa ships an updated
// line. Best-effort: a write failure just means sessions show no status line.
func WriteStatusLineScript(path string) error {
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(statusLineScript), 0o755)
}

// SyncWorkspaceStatusLine points the workspace's project-scoped settings at the
// managed status-line script. It must live in the worktree, not the profile:
// Claude does NOT apply statusLine from the CLAUDE_CONFIG_DIR profile
// settings.json (it reads statusLine only from project settings in the working
// directory or the real ~/.claude), while it does honor hooks/plugins/outputStyle
// from there. settings.local.json is Claude-gitignored, so this leaves the
// user's tracked files untouched.
func SyncWorkspaceStatusLine(workspaceRoot, scriptPath string) error {
	if scriptPath == "" {
		return nil
	}
	return readModifyWriteJSON(filepath.Join(workspaceRoot, ".claude", "settings.local.json"), func(settings map[string]any) {
		settings["statusLine"] = map[string]any{
			"type":    "command",
			"command": "sh " + scriptPath,
			"padding": 0,
		}
	})
}
