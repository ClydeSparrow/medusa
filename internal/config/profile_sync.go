package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// sharedDirs are the subdirectory names synced between profiles.
var sharedDirs = []string{"skills", "plugins"}

// SyncProfileSharedDirs enables shared plugins/skills for a single profile.
// For each of skills and plugins:
//   - If already a correct symlink to the shared dir, skip.
//   - If a regular directory exists, rename it to {name}_backup.
//   - Create a relative symlink profileDir/{name} -> ../shared/{name}.
func SyncProfileSharedDirs(profilesRoot, profileName string) error {
	sharedRoot := filepath.Join(profilesRoot, "shared")
	profileDir := filepath.Join(profilesRoot, profileName)

	for _, name := range sharedDirs {
		sharedDir := filepath.Join(sharedRoot, name)
		if err := os.MkdirAll(sharedDir, 0755); err != nil {
			return err
		}

		target := filepath.Join(profileDir, name)
		relTarget := filepath.Join("..", "shared", name)

		fi, err := os.Lstat(target)
		if err == nil {
			if fi.Mode()&os.ModeSymlink != 0 {
				// Already a symlink — check if it points to the right place.
				dest, readErr := os.Readlink(target)
				if readErr == nil && dest == relTarget {
					continue // Already correct.
				}
				// Wrong symlink — remove it and recreate.
				_ = os.Remove(target)
			} else if fi.IsDir() {
				// Regular directory — rename to backup.
				backup := filepath.Join(profileDir, name+"_backup")
				if err := os.Rename(target, backup); err != nil {
					return err
				}
			}
		}

		if err := os.Symlink(relTarget, target); err != nil {
			return err
		}
	}

	// Propagate enabledPlugins (and the user's status line) into this
	// profile's settings.json so the agent activates them.
	syncProfileSettingsFile(sharedRoot, profileDir)

	return nil
}

// UnsyncProfileSharedDirs removes shared symlinks for a single profile
// and restores any _backup directories. The shared directory is left intact.
func UnsyncProfileSharedDirs(profilesRoot, profileName string) error {
	profileDir := filepath.Join(profilesRoot, profileName)

	for _, name := range sharedDirs {
		target := filepath.Join(profileDir, name)
		backup := filepath.Join(profileDir, name+"_backup")

		fi, err := os.Lstat(target)
		if err == nil && fi.Mode()&os.ModeSymlink != 0 {
			if err := os.Remove(target); err != nil {
				return err
			}
		}

		// Restore backup if it exists.
		if _, err := os.Stat(backup); err == nil {
			if err := os.Rename(backup, target); err != nil {
				return err
			}
		}
	}
	return nil
}

// SyncAllProfiles enables shared plugins/skills for every existing profile,
// skipping the "shared" directory itself.
func SyncAllProfiles(profilesRoot string) error {
	entries, err := os.ReadDir(profilesRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == "shared" {
			continue
		}
		if err := SyncProfileSharedDirs(profilesRoot, entry.Name()); err != nil {
			return err
		}
	}
	return nil
}

// UnsyncAllProfiles removes shared symlinks for every existing profile,
// skipping the "shared" directory itself.
func UnsyncAllProfiles(profilesRoot string) error {
	entries, err := os.ReadDir(profilesRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == "shared" {
			continue
		}
		if err := UnsyncProfileSharedDirs(profilesRoot, entry.Name()); err != nil {
			return err
		}
	}
	return nil
}

// syncProfileSettingsFile propagates two things Claude tracks in settings.json
// but medusa owns the source of truth for: the enabledPlugins map (from the
// shared installed_plugins.json) and the user's status line (from
// ~/.claude/settings.json, since medusa launches Claude with CLAUDE_CONFIG_DIR
// pointed at the profile, which otherwise never sees the global status line).
//
// It writes through readModifyWriteJSON — one atomic temp+rename pass that
// preserves every key it does not touch. The previous plain os.WriteFile was
// non-atomic and, running on every agent launch alongside medusa's other
// settings writers and Claude Code itself, could persist a torn read that
// dropped the injected hooks and the status line.
func syncProfileSettingsFile(sharedRoot, profileDir string) {
	enabled, hasPlugins := installedPluginKeys(sharedRoot)
	statusLine := userStatusLine()
	if !hasPlugins && statusLine == nil {
		return // Nothing to propagate; leave the file untouched.
	}

	_ = readModifyWriteJSON(filepath.Join(profileDir, "settings.json"), func(settings map[string]any) {
		if hasPlugins {
			existingEnabled, _ := settings["enabledPlugins"].(map[string]any)
			if existingEnabled == nil {
				existingEnabled = make(map[string]any)
			}
			// Add newly installed; drop entries for uninstalled plugins.
			for key := range enabled {
				if _, exists := existingEnabled[key]; !exists {
					existingEnabled[key] = true
				}
			}
			for key := range existingEnabled {
				if _, installed := enabled[key]; !installed {
					delete(existingEnabled, key)
				}
			}
			settings["enabledPlugins"] = existingEnabled
		}
		// Only assert the status line when the user has one globally; never
		// clear a profile's existing line just because ~/.claude lacks it.
		if statusLine != nil {
			settings["statusLine"] = statusLine
		}
	})
}

// installedPluginKeys reads the shared installed_plugins.json. The bool reports
// whether a usable registry was found — false means "don't touch enabledPlugins"
// (a read error or empty registry), distinct from an empty key set.
func installedPluginKeys(sharedRoot string) (map[string]bool, bool) {
	data, err := os.ReadFile(filepath.Join(sharedRoot, "plugins", "installed_plugins.json"))
	if err != nil {
		return nil, false
	}
	var registry struct {
		Plugins map[string]json.RawMessage `json:"plugins"`
	}
	if err := json.Unmarshal(data, &registry); err != nil || len(registry.Plugins) == 0 {
		return nil, false
	}
	enabled := make(map[string]bool, len(registry.Plugins))
	for key := range registry.Plugins {
		enabled[key] = true
	}
	return enabled, true
}

// userStatusLine returns the statusLine value from the user's global
// ~/.claude/settings.json, or nil when absent or unreadable. It is copied
// verbatim (a command/type object), so a ccstatusline-style pointer keeps
// working inside profile-scoped sessions.
func userStatusLine() any {
	path := userClaudeSettingsPath()
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var settings map[string]any
	if json.Unmarshal(data, &settings) != nil {
		return nil
	}
	return settings["statusLine"]
}

// userClaudeSettingsPath locates the user's global Claude settings. A variable
// so tests can point it at a temp file instead of the real ~/.claude.
var userClaudeSettingsPath = func() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude", "settings.json")
}
