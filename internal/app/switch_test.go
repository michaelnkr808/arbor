package app

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/keys"
)

// These tests use the fake claude script and a temporary Arbor home. Nothing
// talks to the real claude program or a model.

// homeEnv is a Claude environment with the settings switched on.
type homeEnv struct {
	*claudeEnv
	settingsPath string
}

// newHomeEnv builds the environment. claudeOnPath says whether the pretend
// machine has claude installed.
func newHomeEnv(t *testing.T, claudeOnPath bool, settings keys.Settings) *homeEnv {
	t.Helper()
	setClaudeAvailable(t, claudeOnPath)
	e := &homeEnv{claudeEnv: newClaudeEnv(t)}
	e.settingsPath = filepath.Join(t.TempDir(), "settings.json")
	e.m.openSettings(settings, e.settingsPath)
	return e
}

// settingsOnDisk reads the saved settings file.
func settingsOnDisk(t *testing.T, path string) keys.Settings {
	t.Helper()
	s, err := keys.LoadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// assertFits fails if the screen has more than height lines or any line is
// wider than width.
func assertFits(t *testing.T, view string, width, height int) {
	t.Helper()
	lines := strings.Split(ansi.Strip(view), "\n")
	if len(lines) > height {
		t.Errorf("%d lines, want at most %d:\n%s", len(lines), height, strings.Join(lines, "\n"))
	}
	for _, l := range lines {
		if ansi.StringWidth(l) > width {
			t.Errorf("line wider than %d: %q", width, l)
		}
	}
}
