package app

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// With a kitty theme file the look must stay exactly as it was before Arbor
// learned to ask the terminal for its colours: the one screen, drawn in true
// colour with each theme file below, is kept byte for byte in testdata (the
// files were written on main before that change). KITTYLOOK_GOLDEN=1
// rewrites them, which only a deliberate change to the kitty look should do.
func TestKittyFileLookIsByteIdentical(t *testing.T) {
	setClaudeAvailable(t, false) // the files were written with claude missing: the status bar's reminder is in them
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(old) })
	for _, theme := range []string{"kitty-ayu.conf", "kitty-gruvbox-light.conf", "kitty-solarized-light.conf"} {
		t.Run(theme, func(t *testing.T) {
			restoreTheme(t)
			path, err := filepath.Abs(filepath.Join("..", "ui", "testdata", theme))
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv(ui.KittyThemeEnv, path)
			golden := filepath.Join("testdata", "kittylook_"+theme+".bytes")
			// Whatever the terminal said when Arbor asked at startup (nothing, a
			// dark answer, a light one), a theme file decides the look alone.
			// Each in a subtest of its own, so the scene's temp folder names
			// (which the screen shows) number the same way every time.
			for i, said := range []ui.TermColours{{}, {FG: "#ddccbb", BG: "#201c18"}, {FG: "#3c3836", BG: "#fbf1c7"}} {
				t.Run(fmt.Sprint("said", i), func(t *testing.T) {
					restoreTheme(t)
					ui.SetTerminalColours(said)
					sc := oneScene(t, 120, 30)
					s := keys.DefaultSettings()
					s.Theme = keys.ThemeKitty
					sc.m.openSettings(s, filepath.Join(t.TempDir(), "settings.json"))
					sc.m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
					got := fmt.Sprintf("%+v\n%s", ui.CurrentPalette(), sc.m.View())
					if os.Getenv("KITTYLOOK_GOLDEN") != "" && said == (ui.TermColours{}) {
						if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
							t.Fatal(err)
						}
					}
					want, err := os.ReadFile(golden)
					if err != nil {
						t.Fatal(err)
					}
					if string(want) != got {
						t.Errorf("the kitty look with %s changed when the terminal said %+v (want %d bytes, got %d)", theme, said, len(want), len(got))
					}
				})
			}
		})
	}
}

// With no theme file and no answer from the terminal, the whole one screen is
// drawn without a single background colour: the terminal's own shows through.
// With an answer, the screen is on the terminal's background.
func TestNoThemeFileListBackground(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(old) })
	restoreTheme(t)
	t.Setenv(ui.KittyThemeEnv, filepath.Join(t.TempDir(), "gone.conf"))
	for _, tc := range []struct {
		said ui.TermColours
		want string // the background SGR every line must carry, "" for none at all
	}{
		{ui.TermColours{}, ""},
		{ui.TermColours{FG: "#ddccbb", BG: "#201c18"}, "48;2;32;28;24"},
	} {
		ui.SetTerminalColours(tc.said)
		sc := oneScene(t, 120, 30)
		s := keys.DefaultSettings()
		s.Theme = keys.ThemeKitty
		sc.m.openSettings(s, filepath.Join(t.TempDir(), "settings.json"))
		sc.m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		view := sc.m.View()
		if tc.want == "" {
			if bg := backgroundSGR(view); bg != "" {
				t.Errorf("no answer: a background was painted (%q)", bg)
			}
			// The selected row is plain to see without a background colour:
			// it is drawn in reverse video.
			if !strings.Contains(view, "\x1b[7m") {
				t.Error("no answer: the selected row is not in reverse video")
			}
			continue
		}
		for i, line := range strings.Split(view, "\n") {
			if !strings.Contains(line, tc.want) {
				t.Errorf("line %d is not on the terminal's background: %q", i, line)
				break
			}
		}
	}
}

// backgroundSGR returns the first SGR sequence in s that sets a background
// colour (40-47, 48;..., 100-107), "" when none does.
func backgroundSGR(s string) string {
	for _, m := range sgrPattern.FindAllStringSubmatch(s, -1) {
		ps := strings.Split(m[1], ";")
		for i := 0; i < len(ps); i++ {
			n, _ := strconv.Atoi(ps[i])
			switch {
			case n == 38: // a foreground colour: skip its arguments
				if i+1 < len(ps) && ps[i+1] == "5" {
					i += 2
				} else if i+1 < len(ps) && ps[i+1] == "2" {
					i += 4
				}
			case n >= 40 && n <= 48, n >= 100 && n <= 107:
				return m[0]
			}
		}
	}
	return ""
}

var sgrPattern = regexp.MustCompile("\x1b\\[([0-9;]*)m")
