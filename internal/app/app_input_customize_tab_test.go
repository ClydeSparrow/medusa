package app

import (
	"path/filepath"
	"testing"

	"github.com/Skowt/medusa/internal/config"
	"github.com/Skowt/medusa/internal/data"
	"github.com/Skowt/medusa/internal/messages"
	"github.com/Skowt/medusa/internal/ui/common"
)

// TestCustomizeTabLaunchCarriesChromeAndSticks verifies the Chrome checkbox
// reaches LaunchAgent and becomes the dialog's next default, in both
// directions.
func TestCustomizeTabLaunchCarriesChromeAndSticks(t *testing.T) {
	for _, chrome := range []bool{true, false} {
		cfg := &config.Config{
			Paths: &config.Paths{ConfigPath: filepath.Join(t.TempDir(), "config.json")},
			UI:    config.UISettings{LastChrome: !chrome},
		}
		app := &App{config: cfg, activeWorkspace: &data.Workspace{Name: "ws"}}

		cmd := app.handleDialogResult(common.DialogResult{
			ID:             DialogCustomizeTab,
			Confirmed:      true,
			Checkbox3Value: true,
			Checkbox4Value: chrome,
		})
		if cmd == nil {
			t.Fatal("expected a launch command")
		}
		launch, ok := cmd().(messages.LaunchAgent)
		if !ok {
			t.Fatalf("expected LaunchAgent, got %T", cmd())
		}
		if launch.Chrome != chrome || !launch.Fullscreen {
			t.Errorf("launch = %+v, want Chrome=%v Fullscreen=true", launch, chrome)
		}
		if app.config.UI.LastChrome != chrome {
			t.Errorf("LastChrome = %v, want %v", app.config.UI.LastChrome, chrome)
		}
	}
}
