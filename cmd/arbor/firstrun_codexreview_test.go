package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/setupscan"
)

func TestOfferSaysTheCodexReviewIsOff(t *testing.T) {
	r := setupscan.Report{Folders: []setupscan.Folder{{Path: "/Users/someone/a"}}}
	var b bytes.Buffer
	writeOffer(&b, r, "/Users/someone")
	if !strings.Contains(b.String(), "Codex auto review is off: when you turn it on in Settings (Autopilot, Review autopilot PRs, Space)") {
		t.Errorf("the offer does not say the Codex review is off:\n%s", b.String())
	}
}

func TestAnyStartInANewHomeEndsWithTheCodexReviewOff(t *testing.T) {
	for _, command := range []string{"", "desk", "help", "stray"} {
		dir := t.TempDir()
		seed := seedIfNewInstall(dir)
		if err := os.WriteFile(filepath.Join(dir, "projects.json"), []byte("[]"), 0o600); err != nil {
			t.Fatal(err)
		}
		seed()
		s, err := keys.LoadSettings(filepath.Join(dir, "settings.json"))
		if err != nil || s.CodexAutoReview() || !s.FromFile {
			t.Errorf("%q: after a restart %+v, %v", command, s, err)
		}
	}
}

func TestAStartInAnExistingHomeSeedsNothing(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "projects.json"), []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	seedIfNewInstall(dir)()
	if _, err := os.Stat(filepath.Join(dir, "settings.json")); err == nil {
		t.Error("an existing home got a settings file")
	}
}

func TestSetupReadsTheSavedStateOfTheCodexReview(t *testing.T) {
	fresh := t.TempDir()
	if codexReviewOn(fresh) {
		t.Error("a fresh home reads as on")
	}
	used := t.TempDir()
	if err := os.WriteFile(filepath.Join(used, "projects.json"), []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !codexReviewOn(used) {
		t.Error("an existing home with no settings file reads as off")
	}
	saved := t.TempDir()
	s := keys.DefaultSettings()
	s.CodexAutoReviewOff = false
	if err := keys.SaveSettings(filepath.Join(saved, "settings.json"), s); err != nil {
		t.Fatal(err)
	}
	if !codexReviewOn(saved) {
		t.Error("a saved on reads as off")
	}
}
