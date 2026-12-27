package app

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/ui"
)

func TestTheCodexLogoFollowsTheThemeWhileArborRuns(t *testing.T) {
	restoreTheme(t)
	path := filepath.Join(t.TempDir(), "kitty.conf")
	themeFile(t, path, "#101010", 1)
	t.Setenv(ui.KittyThemeEnv, path)
	p := &logoPane{global: "on", clients: []string{kittyOnArbor}}
	m, term := logoPaneModel(t, p)
	logoRound(t, m)
	m.keys.Settings.Theme = keys.ThemeKitty
	m.themeSync()
	if !ui.ProgramLogosOn() {
		t.Fatal("logos are not on")
	}
	for i, c := range []struct{ bg, ink string }{
		{"#101010", "38;2;162;177;2m"},
		{"#fafafa", "38;2;162;177;18m"},
		{"#101010", "38;2;162;177;2m"},
	} {
		themeFile(t, path, c.bg, i+2)
		m.Update(themeTickMsg{})
		if got := ui.DrawLogos(ui.ProgramLogo(programs.IDCodex)); !strings.Contains(got, c.ink) {
			t.Errorf("on %s: %q, want %s", c.bg, got, c.ink)
		}
	}
	if term.writes != 1 {
		t.Errorf("a change of theme sent the pictures again: %d writes", term.writes)
	}
}
