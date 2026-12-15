package ide

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func mkBundle(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, name), 0o755); err != nil {
		t.Fatal(err)
	}
}

// stubLookPath makes CLI resolution deterministic: only cmds resolve, to
// "/stub/<cmd>".
func stubLookPath(t *testing.T, cmds ...string) {
	t.Helper()
	prev := lookPath
	t.Cleanup(func() { lookPath = prev })
	lookPath = func(file string) (string, error) {
		for _, c := range cmds {
			if c == file {
				return filepath.Join("/stub", file), nil
			}
		}
		return "", exec.ErrNotFound
	}
}

func TestDetectMacGroupsByIDESystemBeforeUser(t *testing.T) {
	stubLookPath(t)
	sys := t.TempDir()
	usr := t.TempDir()
	mkBundle(t, sys, "Cursor.app")
	mkBundle(t, usr, "Cursor.app")
	mkBundle(t, sys, "Zed.app")

	got := detectMac([]scanDir{{sys, "System"}, {usr, "User"}})

	if len(got) != 3 {
		t.Fatalf("want 3 installs, got %d: %+v", len(got), got)
	}
	if got[0].Name != "Cursor" || got[0].Location != "System" {
		t.Errorf("got[0] = %+v, want Cursor/System", got[0])
	}
	if got[1].Name != "Cursor" || got[1].Location != "User" {
		t.Errorf("got[1] = %+v, want Cursor/User", got[1])
	}
	if got[2].Name != "Zed" || got[2].Location != "System" {
		t.Errorf("got[2] = %+v, want Zed/System", got[2])
	}
	if got[0].LaunchPath != filepath.Join(sys, "Cursor.app") {
		t.Errorf("LaunchPath = %q, want bundle path", got[0].LaunchPath)
	}
}

func TestDetectMacFindsToolboxNestedBundles(t *testing.T) {
	stubLookPath(t, "pycharm")
	usr := t.TempDir()
	toolbox := filepath.Join(usr, "JetBrains Toolbox")
	mkBundle(t, toolbox, "PyCharm.app")

	got := detectMac([]scanDir{{usr, "User"}, {toolbox, "Toolbox"}})

	if len(got) != 1 {
		t.Fatalf("want 1 install, got %d: %+v", len(got), got)
	}
	if got[0].Name != "PyCharm" || got[0].Location != "Toolbox" {
		t.Errorf("got[0] = %+v, want PyCharm/Toolbox", got[0])
	}
	if got[0].LaunchPath != filepath.Join(toolbox, "PyCharm.app") {
		t.Errorf("LaunchPath = %q, want nested bundle path", got[0].LaunchPath)
	}
	// The Toolbox bundle is a stub that drops the folder, so the CLI launcher
	// must win.
	if got[0].CLIPath != "/stub/pycharm" {
		t.Errorf("CLIPath = %q, want the $PATH launcher", got[0].CLIPath)
	}
}

func TestOpenArgsPreferCLILauncher(t *testing.T) {
	withCLI := Install{Name: "PyCharm", LaunchPath: "/Applications/PyCharm.app", CLIPath: "/usr/local/bin/pycharm"}
	cmd := openCommand(withCLI, "/repo")
	if cmd.Path != "/usr/local/bin/pycharm" || len(cmd.Args) != 2 || cmd.Args[1] != "/repo" {
		t.Errorf("cmd = %q %q, want the launcher with the folder", cmd.Path, cmd.Args)
	}

	noCLI := Install{Name: "Zed", LaunchPath: "/Applications/Zed.app"}
	cmd = openCommand(noCLI, "/repo")
	if filepath.Base(cmd.Path) == "pycharm" {
		t.Fatalf("unexpected launcher %q", cmd.Path)
	}
	if last := cmd.Args[len(cmd.Args)-1]; last != "/repo" {
		t.Errorf("last arg = %q, want the folder", last)
	}
}

func TestDisplayLabelBracketsOnlyOnCollision(t *testing.T) {
	installs := []Install{
		{Name: "Cursor", Location: "System"},
		{Name: "Cursor", Location: "User"},
		{Name: "Zed", Location: "System"},
	}
	if got := DisplayLabel(installs, 0); got != "Cursor (System)" {
		t.Errorf("got %q, want %q", got, "Cursor (System)")
	}
	if got := DisplayLabel(installs, 1); got != "Cursor (User)" {
		t.Errorf("got %q, want %q", got, "Cursor (User)")
	}
	if got := DisplayLabel(installs, 2); got != "Zed" {
		t.Errorf("got %q, want %q (no bracket when unique)", got, "Zed")
	}
}

func TestDetectPathGroupsByCommand(t *testing.T) {
	a := t.TempDir()
	b := t.TempDir()
	writeExec(t, filepath.Join(a, "cursor"))
	writeExec(t, filepath.Join(b, "cursor"))
	writeExec(t, filepath.Join(a, "code"))
	// A non-executable file named like an IDE command must be ignored.
	if err := os.WriteFile(filepath.Join(b, "code"), []byte("not exec\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := detectPath([]string{a, b})

	if len(got) != 3 {
		t.Fatalf("want 3 installs, got %d: %+v", len(got), got)
	}
	if got[0].Name != "cursor" || got[0].Location != a {
		t.Errorf("got[0] = %+v, want cursor in %q", got[0], a)
	}
	if got[1].Name != "cursor" || got[1].Location != b {
		t.Errorf("got[1] = %+v, want cursor in %q", got[1], b)
	}
	if got[2].Name != "code" || got[2].Location != a {
		t.Errorf("got[2] = %+v, want code in %q", got[2], a)
	}
	if got[2].LaunchPath != filepath.Join(a, "code") {
		t.Errorf("got[2].LaunchPath = %q, want %q", got[2].LaunchPath, filepath.Join(a, "code"))
	}
}

func writeExec(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// TestFindMatchesRememberedLaunchPath covers the lookup that decides whether
// the picker can be skipped: the remembered path must resolve to the install
// that still exists, and an uninstalled IDE must report missing rather than
// matching something nearby.
func TestFindMatchesRememberedLaunchPath(t *testing.T) {
	installs := []Install{
		{Name: "Cursor", Location: "System", LaunchPath: "/Applications/Cursor.app"},
		{Name: "Zed", Location: "System", LaunchPath: "/Applications/Zed.app"},
	}

	got, ok := Find(installs, "/Applications/Zed.app")
	if !ok || got.Name != "Zed" {
		t.Errorf("Find(Zed) = %+v, %v; want the Zed install", got, ok)
	}
	if _, ok := Find(installs, "/Applications/Gone.app"); ok {
		t.Error("Find matched an install that is no longer present")
	}
	if _, ok := Find(installs, ""); ok {
		t.Error("Find matched on an empty remembered path")
	}
}

func TestNameForPath(t *testing.T) {
	cases := map[string]string{
		"/Applications/Cursor.app":                   "Cursor",
		"/Users/x/Applications/IntelliJ IDEA CE.app": "IntelliJ IDEA CE",
		"/usr/local/bin/code":                        "code",
		"":                                           "",
	}
	for in, want := range cases {
		if got := NameForPath(in); got != want {
			t.Errorf("NameForPath(%q) = %q, want %q", in, got, want)
		}
	}
}
