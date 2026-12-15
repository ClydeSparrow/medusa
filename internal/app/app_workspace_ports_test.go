package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/messages"
	"github.com/Skowt/medusa/internal/process"
)

type portTestEnv struct {
	registry *data.Registry
	store    *data.WorkspaceStore
}

func newPortTestEnv(t *testing.T) portTestEnv {
	t.Helper()
	tmp := t.TempDir()
	return portTestEnv{
		registry: data.NewRegistry(filepath.Join(tmp, "workspaces.json")),
		store:    data.NewWorkspaceStore(filepath.Join(tmp, "workspaces-metadata")),
	}
}

// newApp models one medusa process: a fresh allocator over the same store.
func (e portTestEnv) newApp() *App {
	return &App{registry: e.registry, workspaces: e.store, scripts: process.NewScriptRunner(6200, 10)}
}

func (e portTestEnv) addWorkspace(t *testing.T, name string, port int) *data.Workspace {
	t.Helper()
	root := t.TempDir()
	ws := data.NewWorkspace(name, name, "main", "/tmp/repo-"+name, root)
	ws.Port = port
	if err := e.store.Save(ws); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := e.registry.AddWorkspace(ws.Name, string(ws.ID()), ""); err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	return ws
}

func loadPorts(t *testing.T, a *App) map[string]int {
	t.Helper()
	loaded, ok := a.loadWorkspaces()().(messages.WorkspacesLoaded)
	if !ok {
		t.Fatal("expected WorkspacesLoaded")
	}
	ports := make(map[string]int)
	for _, ws := range loaded.Workspaces {
		ports[ws.Name] = ws.Port
	}
	return ports
}

func TestLoadWorkspaces_PersistsAllocatedPortsAndKeepsThemAcrossRestart(t *testing.T) {
	env := newPortTestEnv(t)
	alpha := env.addWorkspace(t, "alpha", 0)
	beta := env.addWorkspace(t, "beta", 0)

	first := loadPorts(t, env.newApp())
	if first["alpha"] == 0 || first["beta"] == 0 || first["alpha"] == first["beta"] {
		t.Fatalf("first load ports = %v, want two distinct non-zero ports", first)
	}
	for _, ws := range []*data.Workspace{alpha, beta} {
		stored, err := env.store.Load(ws.ID())
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if stored.Port != first[ws.Name] {
			t.Errorf("%s persisted port = %d, want %d", ws.Name, stored.Port, first[ws.Name])
		}
	}

	restarted := env.newApp()
	restarted.scripts.Ports().AllocatePort("/somewhere/else") // touched before the load
	second := loadPorts(t, restarted)
	for _, ws := range []*data.Workspace{alpha, beta} {
		want := first[ws.Name]
		if second[ws.Name] != want {
			t.Errorf("%s record port after restart = %d, want %d", ws.Name, second[ws.Name], want)
		}
		if got, _ := restarted.scripts.Ports().GetPort(process.PortKey(ws)); got != want {
			t.Errorf("%s allocator port after restart = %d, want %d", ws.Name, got, want)
		}
	}
}

func TestLoadWorkspaces_NewWorkspaceSkipsPersistedPorts(t *testing.T) {
	env := newPortTestEnv(t)
	env.addWorkspace(t, "alpha", 6200)
	env.addWorkspace(t, "beta", 0)

	ports := loadPorts(t, env.newApp())
	if ports["alpha"] != 6200 || ports["beta"] != 6210 {
		t.Errorf("ports = %v, want alpha=6200 beta=6210", ports)
	}
}

func TestDeleteWorkspace_RunsTeardownBeforeRemovalAndReleasesPort(t *testing.T) {
	skipIfNoGit(t)
	env := newPortTestEnv(t)
	repo := t.TempDir()
	runGit(t, repo, "init", "-b", "main")
	runGit(t, repo, "commit", "--no-verify", "--allow-empty", "-m", "init")
	worktree := filepath.Join(normalizePath(t.TempDir()), "feat")
	runGit(t, repo, "worktree", "add", "-b", "feat", worktree, "main")

	marker := filepath.Join(t.TempDir(), "teardown-saw-worktree")
	profilesRoot := t.TempDir()
	writeTestProfile(t, profilesRoot, `{"teardown": ["exit 1", "test -d \"$MEDUSA_WORKSPACE_ROOT\" && echo $WORKSPACE_PORT > `+marker+`"]}`)

	a := env.newApp()
	a.scripts.SetProfilesRoot(profilesRoot)
	ws := data.NewWorkspace("feat", "feat", "main", repo, worktree)
	ws.Profile = "work"
	a.assignNewWorkspacePort(ws)
	if err := env.store.Save(ws); err != nil {
		t.Fatalf("Save: %v", err)
	}

	msg := a.deleteWorkspace(ws)()
	if _, ok := msg.(messages.WorkspaceDeleted); !ok {
		t.Fatalf("deleteWorkspace() = %T, want WorkspaceDeleted despite failing teardown", msg)
	}
	got, err := os.ReadFile(marker)
	if err != nil {
		t.Fatalf("teardown did not run while the worktree existed: %v", err)
	}
	if string(got) != "6200\n" {
		t.Errorf("teardown saw WORKSPACE_PORT %q, want 6200", got)
	}
	if _, err := os.Stat(worktree); !os.IsNotExist(err) {
		t.Errorf("worktree still present after delete: %v", err)
	}
	if _, ok := a.scripts.Ports().GetPort(process.PortKey(ws)); ok {
		t.Error("port not released after delete")
	}
}

func writeTestProfile(t *testing.T, profilesRoot, content string) {
	t.Helper()
	dir := filepath.Join(profilesRoot, "work")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, process.ProfileConfigFilename), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}
