package scenario

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Identities is a page of its own, not a tab of Settings: :identities opens
// it, it reads well at 80x24 (names, models and the prompt are not cut), and
// Esc goes back to the list. Settings keeps four tabs and never names it.
func TestIdentitiesIsItsOwnPageAndFitsEightyColumns(t *testing.T) {
	d, pane := open(t)
	roles := filepath.Join(d.ArborHome, "roles")
	if err := os.MkdirAll(roles, 0o700); err != nil {
		t.Fatal(err)
	}
	role := "---\nname: app-marketing\nkind: agent\nbackend: claudecode\nmodel: fable\neffort: high\n---\nPlan the launch of every release, keep the store page fresh and send the weekly numbers to the owner every Monday morning.\n"
	if err := os.WriteFile(filepath.Join(roles, "app-marketing.md"), []byte(role), 0o600); err != nil {
		t.Fatal(err)
	}
	d.Tmux("resize-window", "-t", pane, "-x", "80", "-y", "24")

	command(d, pane, "identities")
	// Arbor draws a new page line by line, so a read can catch the top of the
	// page over the bottom of the list (with the palette still on its last
	// line). Wait for the whole page: every line it must show, and the
	// palette gone; a page that never shows one of them fails on the timeout.
	wants := []string{"arbor › Identities", "Agents", "app-marketing  fable", "Claude Code agent · fable · high effort", "Permissions: asks first", "Monday morning.", "e opens the full prompt", "↵ edit", "d delete"}
	s := d.WaitScreen(pane, fmt.Sprintf("the whole Identities page at 80x24 (%q)", wants), func(s string) bool {
		for _, want := range wants {
			if !strings.Contains(s, want) {
				return false
			}
		}
		return !paletteShows(s, "identities")
	})
	for _, not := range []string{"‹", "General", "Backends", "…", "prompt_file", ": -"} {
		if strings.Contains(s, not) {
			t.Errorf("the page shows %q (a Settings tab, a cut, or an empty field):\n%s", not, s)
		}
	}

	d.Keys(pane, "Escape")
	d.WaitScreen(pane, "the list", onList)
	d.Keys(pane, ",")
	s = d.WaitScreen(pane, "Settings", func(s string) bool { return strings.Contains(s, "‹ General ›") })
	if strings.Contains(s, "Identities") {
		t.Errorf("Settings still names Identities:\n%s", s)
	}
}
