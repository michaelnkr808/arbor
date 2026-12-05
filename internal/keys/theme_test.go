package keys

import (
	"os"
	"path/filepath"
	"testing"
)

// The Theme setting is saved as "kitty" (older files say it) and shown as
// "terminal"; a file that says "terminal" means the same thing.
func TestThemeTerminalAndKittyAreTheSameChoice(t *testing.T) {
	for _, tc := range []struct {
		file string
		want bool
	}{
		{`{"theme":"kitty"}`, true},
		{`{"theme":"terminal"}`, true},
		{`{"theme":"Arbor"}`, false},
		{`{}`, false},
		{`{"theme":"Terminal"}`, false},
	} {
		path := filepath.Join(t.TempDir(), "settings.json")
		if err := os.WriteFile(path, []byte(tc.file), 0o600); err != nil {
			t.Fatal(err)
		}
		s, err := LoadSettings(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := s.UsesKittyTheme(); got != tc.want {
			t.Errorf("%s: UsesKittyTheme = %v, want %v", tc.file, got, tc.want)
		}
	}
}
