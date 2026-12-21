package keys

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCodexAutoReviewIsOffInAFreshHome(t *testing.T) {
	s, err := LoadSettings(filepath.Join(t.TempDir(), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if s.CodexAutoReview() {
		t.Error("a fresh home has the automatic review on")
	}
}

func TestCodexAutoReviewStaysOnInAHomeWithDataButNoSettingsFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "projects.json"), []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := LoadSettings(filepath.Join(dir, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !s.CodexAutoReview() {
		t.Error("an existing home that never saved settings was switched to off")
	}
}

func TestSeedSettingsRemembersANewInstallsOffAfterTheHomeFills(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if err := SeedSettings(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "projects.json"), []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := LoadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.CodexAutoReview() {
		t.Error("a new install turned on once its home held data")
	}
}

func TestSeedSettingsKeepsAFileThatExists(t *testing.T) {
	path := writeFile(t, `{"theme": "dark"}`)
	if err := SeedSettings(path); err != nil {
		t.Fatal(err)
	}
	s, _ := LoadSettings(path)
	if !s.CodexAutoReview() || s.Theme != "dark" {
		t.Errorf("seeding changed an existing file: %+v", s)
	}
}

func TestCodexAutoReviewStaysOnInAFileWithoutTheKey(t *testing.T) {
	s, err := LoadSettings(writeFile(t, `{"theme": "dark"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !s.CodexAutoReview() {
		t.Error("an existing file without the key lost its automatic review")
	}
}

func TestCodexAutoReviewFollowsTheKeyWhenTheFileHasIt(t *testing.T) {
	off, err := LoadSettings(writeFile(t, `{"codex_auto_review_off": true}`))
	if err != nil {
		t.Fatal(err)
	}
	if off.CodexAutoReview() {
		t.Error("codex_auto_review_off true left it on")
	}
	on, err := LoadSettings(writeFile(t, `{"codex_auto_review_off": false}`))
	if err != nil {
		t.Fatal(err)
	}
	if !on.CodexAutoReview() {
		t.Error("codex_auto_review_off false left it off")
	}
}

func TestCodexAutoReviewSurvivesSaveAndLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s, err := LoadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Theme = "dark"
	if err := SaveSettings(path, s); err != nil {
		t.Fatal(err)
	}
	again, _ := LoadSettings(path)
	if again.CodexAutoReview() {
		t.Error("saving a fresh install's settings turned the review on")
	}
	again.CodexAutoReviewOff = false
	if err := SaveSettings(path, again); err != nil {
		t.Fatal(err)
	}
	third, _ := LoadSettings(path)
	if !third.CodexAutoReview() {
		t.Error("turning the review on was not kept")
	}
}
