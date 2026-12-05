package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/settingsview"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// tableViews are the views whose keys are live: the one screen's Agents keys, the
// node view (Tree). The one screen's own keys are
// tried in onescreen_everykey_test.go.
var tableViews = []string{ui.KeyAgents}

// chordWords are the words of a row's label that are chords ("za zo zc"): the
// row's key followed by one more key.
func chordWords(k ui.KeyDef) []string {
	if len(k.Keys) != 1 {
		return nil
	}
	var out []string
	for _, w := range strings.Fields(k.Label) {
		if r := []rune(w); len(r) == 2 && string(r[0]) == k.Keys[0] {
			out = append(out, w)
		}
	}
	return out
}

// firstWorking makes a scene of the view with make and presses seq on it,
// trying the scenes in turn; it returns the first scene that did something.
func anySceneDoes(t *testing.T, scenes []viewScene, seq ...string) (string, bool) {
	t.Helper()
	for _, sc := range scenes {
		if pressChanges(sc.make(t), seq...) {
			return sc.name, true
		}
	}
	return "", false
}

// Every key in the table, pressed in its view, does something.
func TestEveryKeyInTheKeyTableDoesSomethingInItsView(t *testing.T) {
	for _, view := range tableViews {
		scenes := scenesOf(view)
		for _, k := range ui.KeysOf(view) {
			if chords := chordWords(k); len(chords) > 0 {
				continue // the chord test below drives them as chords
			}
			for _, key := range k.Keys {
				if ui.IsLabelKey(key) && key != "F" {
					continue // a letter nobody holds is not taken on purpose; F is held by the scene's tmux agent
				}
				if _, ok := anySceneDoes(t, scenes, key); !ok {
					t.Errorf("%s view: key %q (listed as %q: %s) does nothing: no change to the screen and no notice on any scene", view, key, k.Label, k.Does)
				}
			}
		}
	}
}

// The keys that work in every view do something in every view.
func TestEveryKeyForAllViewsDoesSomethingInEveryView(t *testing.T) {
	for _, view := range tableViews {
		for _, k := range ui.KeysOf(ui.KeyAll) {
			for _, key := range k.Keys {
				if !pressChanges(scenesOf(view)[0].make(t), key) {
					t.Errorf("%s view: the global key %q (%s) does nothing", view, key, k.Does)
				}
			}
		}
	}
}

// Chords are labelled as chords and every chord works, with vim mode on and
// off.
func TestEveryChordInTheKeyTableWorksWithVimOnAndOff(t *testing.T) {
	prelude := map[string][]string{"zo": {"z", "c"}} // zo opens what zc closed
	found := 0
	for _, view := range tableViews {
		for _, k := range ui.KeysOf(view) {
			for _, chord := range chordWords(k) {
				found++
				for _, vim := range []bool{true, false} {
					m := scenesOf(view)[1].make(t) // the project heading
					set := keys.DefaultSettings()
					set.Vim = vim
					m.keys = newKeySetup(&settingsview.State{Settings: set})
					for _, pre := range [][]string{prelude[chord]} {
						for _, p := range pre {
							press(m, p)
						}
					}
					if !pressChanges(m, strings.Split(chord, "")...) {
						t.Errorf("%s view: the chord %q does nothing (vim %v)", view, chord, vim)
					}
				}
			}
		}
	}
	if found == 0 {
		t.Fatal("the key table has no chord row; the fold chord must be labelled as one")
	}
	// A chord's first key is never listed alone in a hint: pressing it alone
	// only waits for the second key.
	for _, k := range ui.KeyTable {
		if len(chordWords(k)) == 0 {
			continue
		}
		for ctx, frag := range k.Hints {
			if first, _, _ := strings.Cut(frag, " "); first == k.Keys[0] {
				t.Errorf("hint %q for %s names %q alone, but it is a chord", frag, ctx, first)
			}
		}
	}
}
