package app

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/settingsview"
)

// leftList is the list's half of the screen, so the right pane's repeats of a
// recap do not count.
func leftList(screen string) string {
	var left []string
	for _, l := range strings.Split(screen, "\n") {
		if i := strings.Index(l, "││"); i >= 0 {
			l = l[:i]
		}
		left = append(left, l)
	}
	return strings.Join(left, "\n")
}

// s hides every dim line under the agents and shows them again, says so, saves
// the choice so a fresh load sees it, and the right pane's catch-up keeps the
// full recap while the lines are hidden.
func TestOneScreenSTogglesSummariesAndSavesIt(t *testing.T) {
	sc := catchScene(t, 160, 45)
	m := sc.m
	path := filepath.Join(t.TempDir(), "settings.json")
	m.keys = newKeySetup(&settingsview.State{Settings: keys.DefaultSettings(), SettingsPath: path})
	if got := leftList(oneScreenText(m)); !strings.Contains(got, "recap: Waiting") {
		t.Fatalf("summaries are not shown by default:\n%s", got)
	}
	press(m, "s")
	if m.notice != "Summaries hidden (s shows them)" || !m.keys.Settings.HideSummaries {
		t.Errorf("after s: notice %q, hidden %v", m.notice, m.keys.Settings.HideSummaries)
	}
	if loaded, err := keys.LoadSettings(path); err != nil || !loaded.HideSummaries {
		t.Errorf("the choice did not survive a save and load: %+v, %v", loaded.HideSummaries, err)
	}
	for i := 0; i < 12; i++ {
		if row, ok := m.agents.CursorRow(); ok && row.Name == "needy" && !m.one.onPinned {
			break
		}
		press(m, "j")
	}
	screen := oneScreenText(m)
	list := leftList(screen)
	for _, bad := range []string{"recap:", "→ to", "← from", "“"} {
		if strings.Contains(list, bad) {
			t.Errorf("hidden, but %q is drawn in the list:\n%s", bad, list)
		}
	}
	if !strings.Contains(screen, "Latest recap") || !strings.Contains(screen, "Waiting on your OK") {
		t.Errorf("the right pane lost the recap while summaries are hidden:\n%s", screen)
	}
	press(m, "s")
	if m.notice != "Summaries shown" || m.keys.Settings.HideSummaries {
		t.Errorf("after the second s: notice %q, hidden %v", m.notice, m.keys.Settings.HideSummaries)
	}
	if loaded, err := keys.LoadSettings(path); err != nil || loaded.HideSummaries {
		t.Errorf("shown was not saved: %+v, %v", loaded.HideSummaries, err)
	}
}
