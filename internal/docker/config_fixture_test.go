package docker

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// isolateUserConfig must not be used by parallel tests: t.Setenv restores the
// process-wide environment when the test (including its subtests) finishes.
func isolateUserConfig(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("USERPROFILE", filepath.Join(root, "home"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "xdg"))
	t.Setenv("APPDATA", filepath.Join(root, "roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(root, "local"))
	return root
}

func TestUserConfigFixtureIsolatesNativePathsAndRestoresEnvironment(t *testing.T) {
	// Model an inherited runner environment using disposable paths, never the
	// real user's directories, even if the helper regresses to XDG-only setup.
	inherited := t.TempDir()
	keys := []string{"HOME", "USERPROFILE", "XDG_CONFIG_HOME", "APPDATA", "LOCALAPPDATA"}
	for _, key := range keys {
		t.Setenv(key, filepath.Join(inherited, key))
	}
	t.Run("isolated", func(t *testing.T) {
		root := isolateUserConfig(t)
		for key, suffix := range map[string]string{
			"HOME": "home", "USERPROFILE": "home", "XDG_CONFIG_HOME": "xdg",
			"APPDATA": "roaming", "LOCALAPPDATA": "local",
		} {
			if got, want := os.Getenv(key), filepath.Join(root, suffix); got != want {
				t.Errorf("%s escapes isolated fixture: got %q, want %q", key, got, want)
			}
		}
		if t.Failed() {
			return // Do not resolve or touch a possibly unisolated registry path.
		}
		home, err := os.UserHomeDir()
		if want := filepath.Join(root, "home"); err != nil || home != want {
			t.Fatalf("native home = %q, %v; want %q", home, err, want)
		}
		config, err := os.UserConfigDir()
		want := filepath.Join(root, "xdg")
		switch runtime.GOOS {
		case "darwin", "ios":
			want = filepath.Join(root, "home", "Library", "Application Support")
		case "windows":
			want = filepath.Join(root, "roaming")
		}
		if err != nil || config != want {
			t.Fatalf("native config = %q, %v; want %q", config, err, want)
		}
		if _, err := os.Stat(config); !os.IsNotExist(err) {
			t.Fatalf("fixture created config directory: %v", err)
		}
	})
	for _, key := range keys {
		if got, want := os.Getenv(key), filepath.Join(inherited, key); got != want {
			t.Errorf("%s not restored: got %q, want %q", key, got, want)
		}
	}
}
