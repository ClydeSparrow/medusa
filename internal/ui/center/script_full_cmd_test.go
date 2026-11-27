package center

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Skowt/medusa/internal/messages"
	"github.com/Skowt/medusa/internal/shellutil"
)

// Breaks caught: a repo dir that is not quoted (spaces, quotes) or that the
// outer single-quoting tmux applies mangles, and a failed cd that still runs
// the command in the workspace root.
func TestShouldRunScriptCommandInLaunchDir(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "it's a repo")
	if err := os.Mkdir(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name            string
		dir             string
		expected_output string
	}{
		{name: "existing dir", dir: repo, expected_output: resolved + "|offer"},
		{name: "missing dir", dir: filepath.Join(repo, "gone"), expected_output: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			launch := messages.LaunchScript{
				Command: `echo "$(pwd -P)|$MEDUSA_REPO_NAME"`,
				Env:     map[string]string{"MEDUSA_REPO_NAME": "offer"},
				Dir:     tt.dir,
			}
			// tmux runs the command as `sh -lc <quoted>` (tmux.clientCommand).
			out, _ := exec.Command("sh", "-c", "sh -c "+shellutil.Quote(scriptFullCmd(launch))).Output()
			if got := strings.TrimSpace(string(out)); got != tt.expected_output {
				t.Fatalf("output = %q, want %q", got, tt.expected_output)
			}
		})
	}
}
