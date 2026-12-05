package app

import (
	"strconv"
	"strings"
	"testing"
)

// These are the tests of Home as a screen of its own and of the places it
// opens as full-window pages (page.go, home.go): Home takes the whole
// screen and each place picked from it is its own page.

// listDrawn reports whether the list is on screen: its box title, or a row
// of the scene's agents.
func listDrawn(screen string) bool {
	return strings.Contains(screen, "╭ arbor ·") || strings.Contains(screen, "bg-one")
}

// Home draws over the whole window: the logo, the line on what needs you,
// the menu, and no row of the list.
func TestHomeDrawsOverTheWholeWindow(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {160, 45}} {
		sc := oneScene(t, size[0], size[1])
		m := sc.m
		m.View()
		if !listDrawn(oneScreenText(m)) {
			t.Fatalf("%v: the scene does not draw its list:\n%s", size, oneScreenText(m))
		}
		pressDrawn(m, "~")
		screen := oneScreenText(m)
		if m.one.overlay != ovHome {
			t.Fatalf("%v: ~ opened %q", size, m.one.overlay.name())
		}
		if listDrawn(screen) {
			t.Errorf("%v: the list shows behind Home:\n%s", size, screen)
		}
		for _, want := range []string{"▄▀█ █▀█ █▄▄ █▀█ █▀█", "agents", "all sessions by project", "inbox", "projects", "guide", "settings", "usage", "Esc to the list", "Tab inbox"} {
			if want == "▄▀█ █▀█ █▄▄ █▀█ █▀█" && strings.Contains(screen, "██▀▀██") {
				continue // the big pixel letters (wide enough and tall enough) instead of the two-row ones
			}
			if !strings.Contains(screen, want) {
				t.Errorf("%v: Home has no %q:\n%s", size, want, screen)
			}
		}
		checkFits(t, m, size[0], size[1], "Home")
	}
}

// A page opened from Home takes the whole window under its title line, and
// Esc goes back to Home; Esc on Home (or Enter on Agents) goes to the list.
func TestPageFromHomeIsFullWindowAndEscGoesBackToHome(t *testing.T) {
	for _, place := range []string{"Settings", "Guide", "Usage"} {
		sc := oneScene(t, 120, 30)
		m := sc.m
		m.View()
		homeTo(t, m, place)
		screen := oneScreenText(m)
		if !strings.Contains(screen, "arbor › "+place) || listDrawn(screen) {
			t.Errorf("%s from Home is not a full page:\n%s", place, screen)
		}
		if !strings.Contains(screen, "Esc back") {
			t.Errorf("%s from Home does not say Esc goes back:\n%s", place, screen)
		}
		pressDrawn(m, "esc")
		if m.one.overlay != ovHome || m.helpOpen {
			t.Errorf("Esc in %s from Home: overlay %q, key list %v; want Home", place, m.one.overlay.name(), m.helpOpen)
		}
		homeCursorTo(t, m, homeAgents)
		pressDrawn(m, "enter")
		if m.oneOverlayOpen() || !listDrawn(oneScreenText(m)) {
			t.Errorf("Enter on Agents: overlay %q, list drawn %v", m.one.overlay.name(), listDrawn(oneScreenText(m)))
		}
	}
}

// The same page opened by its own key from the list is the same full page,
// and Esc closes it to the list.
func TestPageByItsOwnKeyGoesBackToTheList(t *testing.T) {
	for _, c := range []struct{ key, name string }{{",", "Settings"}, {"?", "Keys"}, {":guide", "Guide"}, {":usage", "Usage"}} {
		sc := oneScene(t, 120, 30)
		m := sc.m
		m.View()
		if word, ok := strings.CutPrefix(c.key, ":"); ok {
			runPaletteWord(m, word)
		} else {
			pressDrawn(m, c.key)
		}
		screen := oneScreenText(m)
		if !strings.Contains(screen, "arbor › "+c.name) || listDrawn(screen) {
			t.Errorf("%s by %s is not a full page:\n%s", c.name, c.key, screen)
		}
		pressDrawn(m, "esc")
		if m.homePlaceOpen() || !listDrawn(oneScreenText(m)) {
			t.Errorf("Esc in %s opened by %s: overlay %q, key list %v; want the list", c.name, c.key, m.one.overlay.name(), m.helpOpen)
		}
	}
}

// An agent shown beside Arbor: Esc only puts it back (Home stays shut), and
// ~ or ? put it back first and then open their page over the whole window,
// saying so.
func TestGoingToAPageWhileAnAgentIsShownPutsItBackFirst(t *testing.T) {
	for _, key := range []string{"~", "?", ",", ":project"} {
		sc := oneScene(t, 120, 30)
		m := sc.m
		sc.shownBesideArbor()
		m.View()
		pressDrawn(m, "esc")
		if m.agents.IsShown() || m.oneOverlayOpen() {
			t.Fatalf("Esc with an agent shown: shown %v, overlay %q; want it put back only", m.agents.IsShown(), m.one.overlay.name())
		}
		sc.shownBesideArbor()
		m.View()
		if word, ok := strings.CutPrefix(key, ":"); ok {
			runPaletteWord(m, word)
		} else {
			pressDrawn(m, key)
		}
		screen := oneScreenText(m)
		if !strings.Contains(screen, "can take the whole window") {
			t.Errorf("%s with an agent shown: the page does not say why the agent went back:\n%s", key, screen)
		}
		if m.agents.IsShown() {
			t.Errorf("%s with an agent shown: the agent is still beside Arbor", key)
		}
		if !m.pageOpen() || listDrawn(screen) {
			t.Errorf("%s with an agent shown: no full page (overlay %q, key list %v):\n%s", key, m.one.overlay.name(), m.helpOpen, screen)
		}
	}
}

// W on Home jumps to the next agent that needs you and closes Home, also
// while another Arbor window holds the project (it only moves).
func TestWFromHomeJumpsToTheNextAgentThatNeedsYou(t *testing.T) {
	sc := oneScene(t, 120, 30)
	m := sc.m
	m.View()
	pressDrawn(m, "~")
	if !strings.Contains(oneScreenText(m), "1 agent needs you: ") {
		t.Errorf("Home does not say who needs you:\n%s", oneScreenText(m))
	}
	pressDrawn(m, "W")
	row, ok := m.agents.CursorRow()
	if m.oneOverlayOpen() || !ok || !oneNeedsYou(row) {
		t.Errorf("W on Home: overlay %q, cursor on %q (needs you %v)", m.one.overlay.name(), row.Name, ok && oneNeedsYou(row))
	}

	shortWaits(t)
	e := newProjectEnv(t)
	autoClock(e.m)
	e.m.Update(windowSize(120, 30))
	e.m.View()
	holdProject(t, e, e.a)
	pressDrawn(e.m, "~")
	pressDrawn(e.m, "W")
	if e.m.oneOverlayOpen() || strings.Contains(e.m.notice, "Another Arbor window is changing") {
		t.Errorf("W on Home while held elsewhere: overlay %q, notice %q", e.m.one.overlay.name(), e.m.notice)
	}
	pressDrawn(e.m, "~")
	pressDrawn(e.m, flipKey) // the flip only shows an agent, so it works too
	if e.m.oneOverlayOpen() || strings.Contains(e.m.notice, "Another Arbor window is changing") {
		t.Errorf("the flip on Home while held elsewhere: overlay %q, notice %q", e.m.one.overlay.name(), e.m.notice)
	}
}

// Two Arbor windows: Home is a full screen while another window holds the
// project, and Settings picked there is refused with the reason in sight.
func TestHomeScreenWhileTheProjectIsHeldElsewhere(t *testing.T) {
	shortWaits(t)
	e := newProjectEnv(t)
	m := e.m
	autoClock(m)
	m.Update(windowSize(120, 30))
	m.View()
	holdProject(t, e, e.a)
	pressDrawn(m, "~")
	homeCursorTo(t, m, "Settings")
	pressDrawn(m, "enter")
	screen := oneScreenText(m)
	if m.one.overlay != ovHome || strings.Contains(screen, "╭ arbor ·") {
		t.Errorf("Settings from Home while held: overlay %q; want the Home screen:\n%s", m.one.overlay.name(), screen)
	}
	if !strings.Contains(screen, "Another Arbor window is changing") {
		t.Errorf("the refusal is not on screen:\n%s", screen)
	}
}

// A place opened while Home shows, by its own key or a palette word typed
// there, goes back to Home on Esc, as one picked from the menu does (a review found ","
// and :usage from Home leaving to the list).
func TestPlaceOpenedByItsKeyOnHomeGoesBackToHome(t *testing.T) {
	for _, c := range []struct{ key, name string }{{",", "Settings"}, {":usage", "Usage"}, {":guide", "Guide"}, {":project", "Projects"}} {
		sc := oneScene(t, 120, 30)
		m := sc.m
		m.View()
		pressDrawn(m, "~")
		if word, ok := strings.CutPrefix(c.key, ":"); ok {
			runPaletteWord(m, word)
		} else {
			pressDrawn(m, c.key)
		}
		screen := oneScreenText(m)
		if !strings.Contains(screen, "arbor › "+c.name) || !strings.Contains(screen, "Esc back") {
			t.Errorf("%s on Home: not the %s page saying Esc back:\n%s", c.key, c.name, screen)
		}
		pressDrawn(m, "esc")
		if m.one.overlay != ovHome || m.switcherOpen() {
			t.Errorf("%s on Home, then Esc: overlay %q, projects %v; want Home", c.key, m.one.overlay.name(), m.switcherOpen())
		}
	}
}

// Palette words that act on the agent under the list's cursor do nothing on
// Home, where that row is hidden, and say so.
func TestHomeKeepsRowWordsOffTheHiddenRow(t *testing.T) {
	sc := oneScene(t, 120, 30)
	m := sc.m
	m.View()
	pressDrawn(m, "~")
	runPaletteWord(m, "mute")
	if screen := oneScreenText(m); m.one.overlay != ovHome || !strings.Contains(screen, "which this page hides") {
		t.Errorf(":mute on Home: overlay %q:\n%s", m.one.overlay.name(), screen)
	}
}

// W works on every page: the page closes and the cursor goes to the next
// agent that needs you (W did nothing on Settings, Usage, the
// brief and the key list).
func TestWWorksOnEveryPage(t *testing.T) {
	for _, open := range []string{",", "?", ":usage", ":brief", ":team", ":machines", ":project", ":identities", "~"} {
		sc := oneScene(t, 120, 30)
		m := sc.m
		m.View()
		if word, ok := strings.CutPrefix(open, ":"); ok {
			runPaletteWord(m, word)
		} else {
			pressDrawn(m, open)
		}
		if !m.pageOpen() {
			if open == ":machines" {
				continue // no fleet in this scene: no page
			}
			t.Fatalf("%s opened no page (notice %q)", open, m.notice)
		}
		pressDrawn(m, "W")
		row, ok := m.agents.CursorRow()
		if m.pageOpen() || !ok || !oneNeedsYou(row) {
			t.Errorf("W on the page of %s: page open %v (overlay %q), cursor on %q", open, m.pageOpen(), m.one.overlay.name(), row.Name)
		}
	}
}

// An agent put back so a page could take the window comes back beside Arbor
// on Esc to the list: looking up a key mid-conversation costs no Enter.
func TestEscFromAPageShowsThePutBackAgentAgain(t *testing.T) {
	for _, keys := range [][]string{{"?", "esc"}, {",", "esc"}, {"~", "esc"}, {"~", ",", "esc", "esc"}} {
		s := newAgentScene(t, 3, 120, 30)
		s.inTmux(t, "arbor-main")
		s.m.agents.UseLiveSidebar(s.side)
		m := s.m
		m.View()
		drawnKeys(m, m.agents.LabelOf(keyOfName(t, m, "agent-00")))
		if !m.agents.IsShown() || len(s.side.toggled) != 1 {
			t.Fatalf("agent-00 is not shown: %v", s.side.toggled)
		}
		drawnKeys(m, keys[0])
		if m.agents.IsShown() || !m.pageOpen() {
			t.Fatalf("%v: shown %v, page %v", keys, m.agents.IsShown(), m.pageOpen())
		}
		drawnKeys(m, keys[1:]...)
		if !m.agents.IsShown() || len(s.side.toggled) != 2 || s.side.toggled[1] != "%"+strconv.Itoa(scenePane(0)) {
			t.Errorf("%v: agent-00 is not back beside Arbor: shown %v, toggled %v", keys, m.agents.IsShown(), s.side.toggled)
		}
	}
	// W leaves the page for another agent: the one put back stays put back.
	s := newAgentScene(t, 3, 120, 30)
	s.inTmux(t, "arbor-main")
	s.m.agents.UseLiveSidebar(s.side)
	m := s.m
	m.View()
	drawnKeys(m, m.agents.LabelOf(keyOfName(t, m, "agent-00")), "?", "W", "esc")
	if len(s.side.toggled) != 1 {
		t.Errorf("after W from the key list, Esc showed an agent: %v", s.side.toggled)
	}
}

// Home's keys line, under its rule, names the keys that work on it, once.
func TestHomeBottomLineNamesItsKeysOnce(t *testing.T) {
	sc := oneScene(t, 160, 45)
	m := sc.m
	m.View()
	pressDrawn(m, "~")
	line := oneScreenText(m)
	for _, want := range []string{"↑↓ move", "Enter open", "Tab inbox", "Esc to the list"} {
		if strings.Count(line, want) != 1 {
			t.Errorf("Home's bottom line names %q %d times: %q", want, strings.Count(line, want), line)
		}
	}
}

// :close typed on a page is refused with the reason: the row it would act on
// is hidden.
func TestRowWordsOnAPageAreRefused(t *testing.T) {
	for _, open := range []string{",", ":usage"} {
		sc := oneScene(t, 120, 30)
		m := sc.m
		m.View()
		if word, ok := strings.CutPrefix(open, ":"); ok {
			runPaletteWord(m, word)
		} else {
			pressDrawn(m, open)
		}
		runPaletteWord(m, "close")
		if screen := oneScreenText(m); !strings.Contains(screen, "which this page hides") || m.closing.phase != closeNone {
			t.Errorf(":close on the page of %s: phase %v:\n%s", open, m.closing.phase, screen)
		}
	}
}
