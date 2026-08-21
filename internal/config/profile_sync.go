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

// syncProfileSettingsFile propagates the enabledPlugins map (from the shared
// installed_plugins.json) into the profile's settings.json, since Claude tracks
// plugin enablement there but medusa owns the source of truth.
//
// It writes through readModifyWriteJSON — one atomic temp+rename pass that
// preserves every key it does not touch. The previous plain os.WriteFile was
// non-atomic and, running on every agent launch alongside medusa's other
// settings writers and Claude Code itself, could persist a torn read that
// dropped the injected hooks.
func syncProfileSettingsFile(sharedRoot, profileDir string) {
	enabled, hasPlugins := installedPluginKeys(sharedRoot)
	if !hasPlugins {
		return // Nothing to propagate; leave the file untouched.
	}

	_ = readModifyWriteJSON(filepath.Join(profileDir, "settings.json"), func(settings map[string]any) {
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
