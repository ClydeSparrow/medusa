package process

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Skowt/medusa/internal/data"
)

func writeProfileConfig(t *testing.T, profilesRoot, profile, content string) {
	t.Helper()
	dir := filepath.Join(profilesRoot, profile)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatalf("mkdir profile: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, ProfileConfigFilename), []byte(content), 0644); err != nil {
		t.Fatalf("write %s: %v", ProfileConfigFilename, err)
	}
}

func TestLoadProfileConfig(t *testing.T) {
	tests := []struct {
		name    string
		content string // "" = no file written
		profile string
		want    ProfileConfig
		wantErr bool
	}{
		{name: "missing file is empty", profile: "work"},
		{name: "empty profile name is empty", profile: "", content: `{"setup":["x"]}`},
		{
			name:    "valid",
			profile: "work",
			content: `{"setup":["podman run db"],"teardown":["podman rm -f db"],"env":{"POSTGRES_PORT":"$WORKSPACE_PORT"}}`,
			want: ProfileConfig{
				Setup:    []string{"podman run db"},
				Teardown: []string{"podman rm -f db"},
				Env:      map[string]string{"POSTGRES_PORT": "$WORKSPACE_PORT"},
			},
		},
		{name: "malformed", profile: "work", content: `{not json`, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			if tt.content != "" {
				writeProfileConfig(t, root, "work", tt.content)
			}
			got, err := LoadProfileConfig(root, tt.profile)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("LoadProfileConfig() error = nil, want error")
				}
				return
			}
			if err != nil {
				t.Fatalf("LoadProfileConfig() error = %v", err)
			}
			if !reflect.DeepEqual(*got, tt.want) {
				t.Errorf("LoadProfileConfig() = %+v, want %+v", *got, tt.want)
			}
		})
	}
}

func TestProfileConfigExpandEnv(t *testing.T) {
	t.Setenv("MEDUSA_TEST_FROM_PROCESS", "proc")
	base := map[string]string{"WORKSPACE_PORT": "6210", "MEDUSA_WORKSPACE_NAME": "feat"}
	tests := []struct {
		name string
		env  map[string]string
		want []string
	}{
		{name: "no env", env: nil, want: nil},
		{name: "workspace var", env: map[string]string{"POSTGRES_PORT": "$WORKSPACE_PORT"}, want: []string{"POSTGRES_PORT=6210"}},
		{name: "braced and literal", env: map[string]string{"DB": "db_${MEDUSA_WORKSPACE_NAME}"}, want: []string{"DB=db_feat"}},
		{name: "process env fallback", env: map[string]string{"X": "$MEDUSA_TEST_FROM_PROCESS"}, want: []string{"X=proc"}},
		{name: "unknown expands empty", env: map[string]string{"X": "a${MEDUSA_TEST_UNSET_VAR}b"}, want: []string{"X=ab"}},
		{name: "sorted by key", env: map[string]string{"B": "2", "A": "1"}, want: []string{"A=1", "B=2"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := &ProfileConfig{Env: tt.env}
			if got := cfg.ExpandEnv(base); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ExpandEnv() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestEnvBuilder_BuildEnvMapIncludesProfileEnv(t *testing.T) {
	root := t.TempDir()
	writeProfileConfig(t, root, "work", `{"env":{"POSTGRES_PORT":"$WORKSPACE_PORT","SHARED":"profile","NAME":"$MEDUSA_WORKSPACE_NAME"}}`)
	builder := NewEnvBuilder(NewPortAllocator(6200, 10))
	builder.SetProfilesRoot(root)

	ws := data.NewWorkspace("feature-1", "feature-1", "main", "/repo", "/ws/feature-1")
	ws.Profile = "work"
	ws.Env = map[string]string{"SHARED": "workspace"}

	envMap := builder.BuildEnvMap(ws)
	want := map[string]string{"POSTGRES_PORT": "6200", "NAME": "feature-1", "SHARED": "workspace"}
	for k, v := range want {
		if envMap[k] != v {
			t.Errorf("%s = %q, want %q", k, envMap[k], v)
		}
	}
}

func TestEnvBuilder_MalformedProfileContributesNothing(t *testing.T) {
	root := t.TempDir()
	writeProfileConfig(t, root, "work", `{broken`)
	builder := NewEnvBuilder(nil)
	builder.SetProfilesRoot(root)

	ws := data.NewWorkspace("feature-1", "", "", "/repo", "/ws/feature-1")
	ws.Profile = "work"

	if env := builder.ProfileEnv(ws); env != nil {
		t.Errorf("ProfileEnv() = %v, want nil for malformed config", env)
	}
}
