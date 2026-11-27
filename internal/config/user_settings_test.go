package config

import (
	"path/filepath"
	"testing"
)

func TestDefaultUISettingsTmuxPersistence(t *testing.T) {
	settings := defaultUISettings()
	if !settings.TmuxPersistence {
		t.Fatal("TmuxPersistence should default to true")
	}
}

func TestLoadUISettingsDefaultsTmuxPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	settings := loadUISettings(path)
	if !settings.TmuxPersistence {
		t.Fatal("TmuxPersistence should default to true when missing from config")
	}
}

func TestSaveLoadUISettingsTmuxPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	settings := defaultUISettings()
	settings.TmuxPersistence = false

	if err := saveUISettings(path, settings); err != nil {
		t.Fatalf("saveUISettings failed: %v", err)
	}

	loaded := loadUISettings(path)
	if loaded.TmuxPersistence {
		t.Fatal("TmuxPersistence should persist false value")
	}
}

func TestSaveLoadUISettingsCollapsedGroups(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")

	settings := defaultUISettings()
	settings.CollapsedGroups = map[string]bool{
		"shipping-q2": true,
		"":            true, // Ungrouped
	}
	if err := saveUISettings(path, settings); err != nil {
		t.Fatalf("saveUISettings: %v", err)
	}

	loaded := loadUISettings(path)
	if !loaded.CollapsedGroups["shipping-q2"] {
		t.Errorf("expected shipping-q2 collapsed after reload")
	}
	if !loaded.CollapsedGroups[""] {
		t.Errorf("expected ungrouped (empty key) collapsed after reload")
	}
}

func TestSaveLoadUISettingsGroupOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")

	settings := defaultUISettings()
	settings.GroupOrder = []string{"shipping-q2", "", "backlog"} // "" = Ungrouped
	if err := saveUISettings(path, settings); err != nil {
		t.Fatalf("saveUISettings: %v", err)
	}

	loaded := loadUISettings(path).GroupOrder
	if len(loaded) != 3 {
		t.Fatalf("group order = %v, want 3 entries", loaded)
	}
	for i, want := range settings.GroupOrder {
		if loaded[i] != want {
			t.Fatalf("group order = %v, want %v", loaded, settings.GroupOrder)
		}
	}
}

func TestUISettingsFullscreenDefaultsOn(t *testing.T) {
	if !defaultUISettings().LastFullscreen {
		t.Error("LastFullscreen should default to on")
	}
	path := filepath.Join(t.TempDir(), "config.json")
	if !loadUISettings(path).LastFullscreen {
		t.Error("LastFullscreen should default to on when missing from config")
	}
}

// Unticking the box must stick: a stored false is a user decision, not the
// absence of one.
func TestUISettingsFullscreenRespectsStoredFalse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")

	in := defaultUISettings()
	in.LastFullscreen = false // user unticks the box; the dialog saves immediately
	if err := saveUISettings(path, in); err != nil {
		t.Fatalf("save: %v", err)
	}

	if loadUISettings(path).LastFullscreen {
		t.Error("a stored false must survive a reload")
	}
}

func TestUISettingsFullscreenRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")

	in := defaultUISettings()
	in.LastFullscreen = true
	if err := saveUISettings(path, in); err != nil {
		t.Fatalf("save: %v", err)
	}

	if !loadUISettings(path).LastFullscreen {
		t.Error("LastFullscreen should persist true value")
	}
}

func TestUISettingsIDERoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")

	in := defaultUISettings()
	in.IDE = "/Applications/Cursor.app"
	if err := saveUISettings(path, in); err != nil {
		t.Fatalf("save: %v", err)
	}

	got := loadUISettings(path)
	if got.IDE != "/Applications/Cursor.app" {
		t.Errorf("IDE = %q, want %q", got.IDE, "/Applications/Cursor.app")
	}
}

// Chrome integration is opt-in: it costs context in every session, so an
// absent last_chrome must read as off, unlike Fullscreen.
func TestUISettingsChromeDefaultsOff(t *testing.T) {
	if defaultUISettings().LastChrome {
		t.Error("LastChrome should default to off")
	}
	path := filepath.Join(t.TempDir(), "config.json")
	if loadUISettings(path).LastChrome {
		t.Error("LastChrome should default to off when missing from config")
	}
}

func TestUISettingsChromeIsSticky(t *testing.T) {
	for _, stored := range []bool{true, false} {
		path := filepath.Join(t.TempDir(), "config.json")
		in := defaultUISettings()
		in.LastChrome = stored
		if err := saveUISettings(path, in); err != nil {
			t.Fatalf("save: %v", err)
		}
		if got := loadUISettings(path).LastChrome; got != stored {
			t.Errorf("LastChrome after reload = %v, want stored %v", got, stored)
		}
	}
}
