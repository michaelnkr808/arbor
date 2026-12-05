package app

import (
	"path/filepath"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/settingsview"
)

// While an agent is shown Arbor's tmux pane is sized to the list's share of the
// window (once for each shown agent, before any panel widens it); < and > move
// the share, resize the pane at once and save it as list_width; and with
// nothing shown the welcome layout uses the same share.
func TestOneScreenListShareSizesTheShownPaneAndSavesIt(t *testing.T) {
	e := newDiffEnv(t)
	oneOnAt(e.m, 160, 45)
	path := filepath.Join(t.TempDir(), "settings.json")
	e.m.keys = newKeySetup(&settingsview.State{Settings: keys.DefaultSettings(), SettingsPath: path})
	e.m.one.pct = e.m.keys.Settings.ListWidthPercent()
	if got := e.m.oneListOuter(); got != 160*35/100 {
		t.Fatalf("welcome list is %d wide, want 35%% of 160", got)
	}
	shown := &fakeShown{origins: map[string]string{"%400": "arbor-live-one"}}
	e.m.agents.UseLiveSidebar(shown)
	e.pick(t, "arbor-live-one")
	e.m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")}) // any update: oneSync runs
	if len(shown.sizes) != 1 || shown.sizes[0] != 35 {
		t.Fatalf("Arbor's pane was sized %v, want once to 35", shown.sizes)
	}
	e.m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	if len(shown.sizes) != 1 {
		t.Errorf("the pane is sized again on every key: %v", shown.sizes)
	}
	e.key(">")
	if len(shown.sizes) != 2 || shown.sizes[1] != 37 {
		t.Errorf("> did not resize the shown pane to 37: %v", shown.sizes)
	}
	loaded, err := keys.LoadSettings(path)
	if err != nil || loaded.ListWidth != 37 {
		t.Errorf("the share was not saved as list_width: %+v, %v", loaded.ListWidth, err)
	}
	for i := 0; i < 30; i++ {
		e.key(">")
	}
	if e.m.oneShare() != keys.MaxListWidth {
		t.Errorf("> went past the limit: %d", e.m.oneShare())
	}
	before := len(shown.sizes)
	e.m.Update(tea.WindowSizeMsg{Width: 120, Height: 40}) // tmux gave the shrink to Arbor's pane: ask for the share again
	if len(shown.sizes) != before+1 {
		t.Errorf("a terminal resize did not ask for the list's share again: %v", shown.sizes)
	}
	shown.origins = nil // hidden: the welcome uses the saved share
	e.m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	if got := e.m.oneListOuter(); got != 120*keys.MaxListWidth/100 {
		t.Errorf("after hiding, the welcome list is %d wide, want the saved %d%%", got, keys.MaxListWidth)
	}
}

// An agent's letter moves the cursor onto its row as it shows the agent, so b,
// u, P and w then act on the agent in view and not on the row the cursor was
// left on.
func TestOneScreenLetterMovesTheCursorToItsAgent(t *testing.T) {
	sc := oneScene(t, 120, 40)
	m := sc.m
	want := m.agents.KeyOfLabel("F")
	if want == "" {
		t.Fatal("the scene has no agent with the letter F")
	}
	for i := 0; i < 6; i++ {
		press(m, "j")
	}
	if row, _ := m.agents.CursorRow(); row.Key == want {
		t.Fatal("the cursor is already on F; the test would prove nothing")
	}
	press(m, "F")
	if row, ok := m.agents.CursorRow(); !ok || row.Key != want {
		t.Errorf("after F the cursor is on %q, want %q", row.Key, want)
	}
}
