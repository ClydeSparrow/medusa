package data

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// Breaks if pins do not survive a save and reload through the store, or if a
// record written before pins existed fails to load or cannot take a pin.
func TestShouldPersistMRPinsAndLoadLegacyRecordsWithout(t *testing.T) {
	store := NewWorkspaceStore(t.TempDir())
	ws := NewWorkspace("PE-1", "PE-1", "master", "/repos/offer", "/wt/PE-1")
	ws.PinMR("offer", 3629)
	ws.PinMR("offer", 3708)
	ws.UnpinMR("offer", 3629)
	if err := store.Save(ws); err != nil {
		t.Fatal(err)
	}

	loaded, err := store.Load(ws.ID())
	if err != nil || !reflect.DeepEqual(loaded.PinnedMRs, map[string][]int{"offer": {3708}}) {
		t.Fatalf("loaded pins = %v, err = %v", loaded.PinnedMRs, err)
	}

	legacyPath := store.workspacePath("legacy")
	if err := os.MkdirAll(filepath.Dir(legacyPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacyPath, []byte(`{"name":"old","repos":[{"path":"/r","name":"r"}],"worktrees":[{"branch":"b","root":"/wt/old"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	legacy, err := store.Load("legacy")
	if err != nil || legacy.PinnedMRs != nil || !legacy.PinMR("r", 1) {
		t.Fatalf("legacy = %+v, err = %v", legacy, err)
	}
}
