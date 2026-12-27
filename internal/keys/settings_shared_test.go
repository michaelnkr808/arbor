package keys

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTheSettingsLockAloneDoesNotMakeAHomeLookUsed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path+".lock", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if s, err := LoadSettings(path); err != nil || s.CodexAutoReview() {
		t.Errorf("auto review %v, %v", s.CodexAutoReview(), err)
	}
}

func TestSeedingLeavesAFileThatIsThere(t *testing.T) {
	path := writeFile(t, `{"vim":false}`)
	if err := SeedSettings(path); err != nil {
		t.Fatal(err)
	}
	if s, err := LoadSettings(path); err != nil || s.Vim {
		t.Errorf("vim %v, %v", s.Vim, err)
	}
}
