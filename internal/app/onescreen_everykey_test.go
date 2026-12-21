package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/ui"
)

// On the one screen: every key the one screen names must work.
//
// The idea in plain words: everykey_test.go presses every key the old screens
// name, on a scene that gives the key something to act on. The one screen
// names keys in two places, the "?" list and the bottom line, and both are
// built from the same key table. So this file runs the same scenes with ui =
// one on and checks the same three things: every key of the table's Agents,
// one-screen and everywhere rows does something; every key the bottom line
// names works on the row it is named for; and the bottom line has the shape
// the one screen gives it.

// oneScenes are the Agents view's scenes with the one screen on.
func oneScenes() []viewScene {
	var out []viewScene
	for _, sc := range scenesOf(ui.KeyAgents) {
		sc := sc
		out = append(out, viewScene{name: sc.name, hint: sc.hint, make: func(t *testing.T) *Model {
			m := sc.make(t)
			autoClock(m)
			if !m.oneShowing() {
				t.Fatalf("scene %q: the one screen is not showing", sc.name)
			}
			return m
		}})
	}
	return out
}

func windowSize(w, h int) tea.WindowSizeMsg { return tea.WindowSizeMsg{Width: w, Height: h} }

// bottomLine is the last row of the screen.
func bottomLine(m *Model) string {
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	var parts []string
	for _, l := range lines[max(0, len(lines)-1-m.floatRows):] {
		parts = append(parts, strings.TrimSpace(l))
	}
	return strings.TrimRight(strings.Join(parts, " "), " ")
}

func TestOneScreenEveryKeyInTheTableDoesSomething(t *testing.T) {
	scenes := oneScenes()
	for _, view := range []string{ui.KeyAgents, ui.KeyOne} {
		for _, k := range ui.KeysOf(view) {
			if len(chordWords(k)) > 0 {
				continue // driven as a chord by the old screens' test, which shares the handler
			}
			for _, key := range k.Keys {
				if ui.IsLabelKey(key) && key != "F" {
					continue // a letter nobody holds is not taken on purpose
				}
				if _, ok := anySceneDoes(t, scenes, key); !ok {
					t.Errorf("one screen: key %q (listed as %q: %s) does nothing on any scene", key, k.Label, k.Does)
				}
			}
		}
	}
	for _, k := range ui.KeysOf(ui.KeyAll) {
		for _, key := range k.Keys {
			if key >= "1" && key <= "5" {
				continue // the one screen has no numbered views: the digits do nothing
			}
			if !pressChanges(scenes[0].make(t), key) {
				t.Errorf("one screen: the global key %q (%s) does nothing", key, k.Does)
			}
		}
	}
}

// The welcome names three keys; each does something.
func TestOneScreenWelcomeKeysWork(t *testing.T) {
	if len(ui.OneWelcome) != 3 {
		t.Fatalf("the welcome names %d keys, want the three that matter", len(ui.OneWelcome))
	}
	for _, k := range ui.OneWelcome {
		key, ok := firstKey(k.Keys)
		if !ok {
			t.Fatalf("the welcome names %q, which is not a key", k.Keys)
		}
		if _, ok := anySceneDoes(t, oneScenes(), key); !ok {
			t.Errorf("the welcome names %q and it does nothing", k.Keys)
		}
	}
}

// Every fragment of the bottom line is shown for one kind of row and must work
// on that kind of row.
func TestOneScreenEveryKeyInTheBottomLineWorksOnItsRow(t *testing.T) {
	checked := 0
	for _, k := range ui.KeyTable {
		for ctx, frag := range k.Bar {
			if ctx == "*" {
				continue
			}
			var scene *viewScene
			for _, sc := range oneScenes() {
				if sc.hint == ctx {
					sc := sc
					scene = &sc
					break
				}
			}
			if scene == nil {
				t.Logf("no scene for %s: %q is checked only by the table test", ctx, frag)
				continue
			}
			m := scene.make(t)
			if line := bottomLine(m); !strings.Contains(line, frag) {
				t.Errorf("scene %q is meant to show %q (%s) but the bottom line is %q", scene.name, frag, ctx, line)
				continue
			}
			key, ok := firstKey(frag)
			if !ok {
				t.Errorf("the bottom line names %q, which does not start with a key", frag)
				continue
			}
			checked++
			if !pressChanges(m, key) {
				t.Errorf("%s: the bottom line names %q and pressing it on %q does nothing", ctx, frag, scene.name)
			}
		}
	}
	if checked < 10 {
		t.Errorf("only %d bottom-line fragments were checked", checked)
	}
}

// W comes first while someone needs you, and works; Esc is named only while an
// agent is shown.
func TestOneScreenBottomLineNamesWAndEsc(t *testing.T) {
	var plain, shown *viewScene
	for _, sc := range oneScenes() {
		sc := sc
		switch sc.hint {
		case ui.HintAgentsSession:
			plain = &sc
		case ui.HintShown:
			shown = &sc
		}
	}
	m := plain.make(t)
	line := bottomLine(m)
	if !strings.Contains(line, "need") || !strings.Contains(line, "W next") {
		t.Errorf("someone needs you but the bottom line is %q", line)
	}
	if strings.Index(line, "need") > strings.Index(line, "W next") {
		t.Errorf("the count must come first: %q", line)
	}
	if !pressChanges(m, "W") {
		t.Error("W does nothing")
	}
	if strings.Contains(line, "Esc") {
		t.Errorf("the bottom line advertises Esc with nothing shown: %q", line)
	}
	sm := shown.make(t)
	line = bottomLine(sm) // drawing hands out the letters
	letter := sm.agents.LabelOf("claude:i0000001")
	if !strings.Contains(line, "Esc hides") || letter == "" || strings.Contains(line, "Esc hides "+letter) {
		t.Errorf("an agent is shown but the bottom line is %q (it must not name the letter %q)", line, letter)
	}
	if strings.Contains(line, "open "+letter) {
		t.Errorf("the open hint names the letter: %q", line)
	}
	press(sm, "esc")
	if sm.agents.IsShown() {
		t.Error("Esc did not put the agent back")
	}
}

// One bottom line: the count, three to five keys, "? keys" and "~ home" (so
// a newcomer always finds the key list and Home), ": more", and nothing else
// under the panes (no hint line, no status bar), at both sizes.
func TestOneScreenBottomLineShape(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {160, 45}} {
		for _, sc := range oneScenes() {
			m := sc.make(t)
			m.Update(windowSize(size[0], size[1]))
			screen := ansi.Strip(m.View())
			lines := strings.Split(screen, "\n")
			if len(lines) != size[1] {
				t.Errorf("%dx%d %q: %d rows", size[0], size[1], sc.name, len(lines))
				continue
			}
			if !strings.HasPrefix(lines[len(lines)-2], "╰") {
				t.Errorf("%dx%d %q: the row above the bottom line is not the panes' border: %q", size[0], size[1], sc.name, lines[len(lines)-2])
			}
			line := strings.TrimSpace(lines[len(lines)-1])
			if m.notice != "" || line == "" {
				continue // a notice has the line
			}
			if !strings.HasSuffix(line, ": more") {
				t.Errorf("%dx%d %q: the bottom line does not end with ': more': %q", size[0], size[1], sc.name, line)
			}
			if !strings.Contains(line, "need") {
				t.Errorf("%dx%d %q: the bottom line has no needs-you count: %q", size[0], size[1], sc.name, line)
			}
			if !strings.HasSuffix(line, "? keys   ~ home   : more") {
				t.Errorf("%dx%d %q: the bottom line does not end with '? keys   ~ home   : more': %q", size[0], size[1], sc.name, line)
			}
			parts := strings.Split(line, "   ")
			if keys := len(parts) - 4; keys > 5 {
				t.Errorf("%dx%d %q: %d keys named, at most five: %q", size[0], size[1], sc.name, keys, line)
			}
		}
	}
}
