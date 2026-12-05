package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/settingsview"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// Esc on the bare list, with nothing to close, clear, cancel or put back,
// opens Home; Esc on Home closes it.
func TestEscOnTheBareListOpensHomeAndEscClosesIt(t *testing.T) {
	sc := oneScene(t, 120, 30)
	m := sc.m
	m.View()
	if m.agents.IsShown() || m.oneOverlayOpen() {
		t.Fatalf("the scene starts with something open: shown %v, overlay %q", m.agents.IsShown(), m.one.overlay.name())
	}
	pressDrawn(m, "esc")
	if m.one.overlay != ovHome {
		t.Fatalf("Esc on the bare list: overlay %q, notice %q, want Home", m.one.overlay.name(), m.notice)
	}
	pressDrawn(m, "esc")
	if m.oneOverlayOpen() {
		t.Errorf("Esc on Home left %q open", m.one.overlay.name())
	}
	pressDrawn(m, "esc")
	if m.one.overlay != ovHome {
		t.Errorf("Esc after closing Home: overlay %q, want Home again", m.one.overlay.name())
	}
}

// Esc with an agent shown beside Arbor only puts it back; Home stays shut.
func TestEscWithAnAgentShownOnlyPutsItBack(t *testing.T) {
	sc := oneScene(t, 120, 30)
	m := sc.m
	sc.shownBesideArbor()
	m.View()
	if !m.agents.IsShown() {
		t.Fatal("no agent is shown")
	}
	pressDrawn(m, "esc")
	if m.agents.IsShown() {
		t.Error("Esc did not put the shown agent back")
	}
	if m.oneOverlayOpen() {
		t.Errorf("Esc put the agent back and also opened %q", m.one.overlay.name())
	}
}

// Esc that clears a search (or a half-typed g) does only that; the next Esc
// opens Home.
func TestEscClearingASearchOrAPendingGDoesNotOpenHome(t *testing.T) {
	sc := oneScene(t, 120, 30)
	m := sc.m
	m.View()
	if !m.Vim() {
		t.Fatal("the scene has vim mode off")
	}
	pressK(m, "/")
	for _, ch := range "agent" {
		pressK(m, string(ch))
	}
	pressK(m, "enter")
	m.View()
	if !m.motion.searching(m.view) {
		t.Fatalf("no search is active (query %q)", m.motion.query)
	}
	pressDrawn(m, "esc")
	if m.motion.searching(m.view) {
		t.Error("Esc did not end the search")
	}
	if m.oneOverlayOpen() {
		t.Fatalf("Esc ended the search and also opened %q", m.one.overlay.name())
	}
	pressDrawn(m, "g")
	pressDrawn(m, "esc")
	if m.motion.prefix != "" || m.oneOverlayOpen() {
		t.Fatalf("Esc after g: prefix %q, overlay %q", m.motion.prefix, m.one.overlay.name())
	}
	pressDrawn(m, "esc")
	if m.one.overlay != ovHome {
		t.Errorf("Esc with nothing left to clear: overlay %q, want Home", m.one.overlay.name())
	}
}

// homePlaceShut reports whether every place Home opens is shut.
func homePlaceShut(m *Model) bool { return !m.homePlaceOpen() }

// Every place opened from Home goes back to Home on Esc.
func TestEscInAPlaceOpenedFromHomeGoesBackToHome(t *testing.T) {
	s := keys.DefaultSettings()
	for i, p := range homePlaces() {
		if p.name == homeAgents || p.name == "Machines" {
			continue // Agents is the list itself; Machines needs a fleet (TestHomeEveryPlaceOpens)
		}
		e := homeEnvAt(t, s, 160, 45)
		pressDrawn(e.m, "~")
		for range i {
			pressDrawn(e.m, "j")
		}
		pressDrawn(e.m, "enter")
		if e.m.one.overlay == ovHome || !e.m.homePlaceOpen() {
			t.Errorf("%s: Enter opened nothing (overlay %q)", p.name, e.m.one.overlay.name())
			continue
		}
		pressDrawn(e.m, "esc")
		if e.m.one.overlay != ovHome || e.m.helpOpen || e.m.switcherOpen() || e.m.inbox.Open {
			t.Errorf("%s from Home, then Esc: overlay %q, key list %v, projects %v, inbox %v; want Home only",
				p.name, e.m.one.overlay.name(), e.m.helpOpen, e.m.switcherOpen(), e.m.inbox.Open)
		}
		pressDrawn(e.m, "esc")
		if !homePlaceShut(e.m) {
			t.Errorf("%s: Esc on Home after coming back left %q open", p.name, e.m.one.overlay.name())
		}
	}
}

// The same places opened by their own key close to the list as before.
func TestEscInAPlaceOpenedDirectlyClosesToTheList(t *testing.T) {
	s := keys.DefaultSettings()
	e := homeEnvAt(t, s, 160, 45)
	m := e.m
	pressDrawn(m, ",")
	if m.one.overlay != ovSettings {
		t.Fatalf(", opened %q", m.one.overlay.name())
	}
	pressDrawn(m, "esc")
	if m.oneOverlayOpen() {
		t.Errorf("Esc in Settings opened with ,: overlay %q, want the list", m.one.overlay.name())
	}
	pressDrawn(m, "?")
	pressDrawn(m, "esc")
	if m.helpOpen || m.oneOverlayOpen() {
		t.Errorf("Esc in the key list opened with ?: key list %v, overlay %q", m.helpOpen, m.one.overlay.name())
	}
	runPaletteWord(m, "usage")
	pressDrawn(m, "esc")
	if m.oneOverlayOpen() {
		t.Errorf("Esc in :usage: overlay %q, want the list", m.one.overlay.name())
	}
	pressDrawn(m, "tab")
	pressDrawn(m, "esc")
	if !m.inbox.Open || m.oneOverlayOpen() {
		t.Errorf("Esc in the inbox opened with Tab (no agent shown): inbox %v, overlay %q; want it unchanged", m.inbox.Open, m.one.overlay.name())
	}
	// From Home and back, then the same place by its key: Home is forgotten.
	pressDrawn(m, "tab", "~", "j", "enter") // Settings from Home
	pressDrawn(m, "esc")                    // back to Home
	pressDrawn(m, "esc")                    // the list
	pressDrawn(m, ",")
	pressDrawn(m, "esc")
	if m.oneOverlayOpen() {
		t.Errorf("Settings by , after a trip through Home: Esc left %q open", m.one.overlay.name())
	}
}

// A place's own inner step keeps Esc: the Projects page's add box cancels
// first, and only the next Esc goes back to Home.
func TestEscInnerStepFirstInAPlaceFromHome(t *testing.T) {
	s := keys.DefaultSettings()
	e := homeEnvAt(t, s, 160, 45)
	m := e.m
	pressDrawn(m, "~")
	runPaletteWord(m, "project") // no longer on Home's menu: its word, typed on Home
	if m.switcher == nil {
		t.Fatalf("Projects from Home did not open (notice %q)", m.notice)
	}
	pressDrawn(m, "a")
	if m.switcher == nil || m.switcher.mode != ui.SwitchAdd {
		t.Fatalf("a on the Projects page did not open the add box")
	}
	pressDrawn(m, "esc")
	if m.switcher == nil || m.switcher.mode == ui.SwitchAdd {
		t.Errorf("Esc in the add box: switcher %+v; want the page, box cancelled", m.switcher)
	}
	pressDrawn(m, "esc")
	if m.one.overlay != ovHome {
		t.Errorf("Esc in the Projects page from Home: overlay %q, want Home", m.one.overlay.name())
	}
}

// Two Arbor windows: while another window holds the project, Esc still opens
// Home, a place that would change something is still refused there, and a
// place that only reads goes back to Home on Esc.
func TestEscHomeWhileTheProjectIsHeldElsewhere(t *testing.T) {
	shortWaits(t)
	e := newProjectEnv(t)
	m := e.m
	autoClock(m)
	m.Update(windowSize(160, 45))
	m.View()
	holdProject(t, e, e.a)
	pressDrawn(m, "d") // finds the project held
	pressDrawn(m, "esc")
	if m.one.overlay != ovHome {
		t.Fatalf("Esc while held elsewhere: overlay %q, notice %q", m.one.overlay.name(), m.notice)
	}
	homeCursorTo(t, m, "Settings")
	press(m, "enter")
	if m.one.overlay != ovHome || !strings.Contains(m.notice, "Another Arbor window is changing") {
		t.Errorf("Settings from Home while held: overlay %q, notice %q", m.one.overlay.name(), m.notice)
	}
	m.View()
	pressDrawn(m, "?")
	if !m.helpOpen {
		t.Fatalf("? on Home while held did not open the key list (notice %q)", m.notice)
	}
	pressDrawn(m, "esc")
	if m.helpOpen || m.one.overlay != ovHome {
		t.Errorf("Esc in the key list from Home while held: key list %v, overlay %q", m.helpOpen, m.one.overlay.name())
	}
}

// homeTo opens Home and Enter on the named place.
func homeTo(t *testing.T, m *Model, name string) {
	t.Helper()
	pressDrawn(m, "~")
	homeCursorTo(t, m, name)
	pressDrawn(m, "enter")
}

// homeCursorTo moves Home's cursor onto the named place with j and k.
func homeCursorTo(t *testing.T, m *Model, name string) {
	t.Helper()
	for i, p := range homePlaces() {
		if p.name != name {
			continue
		}
		for m.home.cursor < i {
			pressDrawn(m, "j")
		}
		for m.home.cursor > i {
			pressDrawn(m, "k")
		}
		return
	}
	t.Fatalf("Home has no place %q", name)
}

// A place opened from Home and then replaced by another place opened by its
// own key or word: Esc in the new place closes to the list.
func TestEscInAPlaceThatReplacedTheOneFromHomeClosesToTheList(t *testing.T) {
	s := keys.DefaultSettings()
	for _, how := range []string{",", ":guide"} {
		e := homeEnvAt(t, s, 160, 45)
		m := e.m
		homeTo(t, m, "Usage")
		if m.one.overlay != ovUsage {
			t.Fatalf("Usage from Home opened %q", m.one.overlay.name())
		}
		if how == "," {
			pressDrawn(m, ",")
		} else {
			runPaletteWord(m, "guide")
		}
		if m.one.overlay == ovUsage || !m.oneOverlayOpen() {
			t.Fatalf("%s from Usage: overlay %q", how, m.one.overlay.name())
		}
		pressDrawn(m, "esc")
		if m.oneOverlayOpen() {
			t.Errorf("Usage from Home, then %s, then Esc: overlay %q, want the list", how, m.one.overlay.name())
		}
	}
}

// Identities from Home: Esc in its new-identity question cancels the
// question first; only the next Esc goes back to Home.
func TestEscInIdentitiesQuestionFromHomeCancelsFirst(t *testing.T) {
	s := keys.DefaultSettings()
	e := homeEnvAt(t, s, 160, 45)
	m := e.m
	pressDrawn(m, "~")
	runPaletteWord(m, "identities")
	if m.one.overlay != ovIdentities {
		t.Fatalf("Identities from Home opened %q (notice %q)", m.one.overlay.name(), m.notice)
	}
	pressDrawn(m, "n")
	if m.keys.RoleMode() == settingsview.RoleList {
		t.Fatalf("n on Identities asked nothing")
	}
	pressDrawn(m, "esc")
	if m.one.overlay != ovIdentities || m.keys.RoleMode() != settingsview.RoleList {
		t.Errorf("Esc in the question: overlay %q, mode %v; want Identities, the question cancelled", m.one.overlay.name(), m.keys.RoleMode())
	}
	pressDrawn(m, "esc")
	if m.one.overlay != ovHome {
		t.Errorf("Esc in Identities from Home: overlay %q, want Home", m.one.overlay.name())
	}
}

// Projects and the inbox opened from Home say "Esc back"; opened by
// their own key they keep what they said before.
func TestEscBackHintInPlacesFromHome(t *testing.T) {
	s := keys.DefaultSettings()
	for _, c := range []struct{ place, key string }{{"Projects", ":project"}, {"Inbox", "tab"}} {
		e := homeEnvAt(t, s, 160, 45)
		m := e.m
		homeTo(t, m, c.place)
		if screen := screenText(m); !strings.Contains(screen, "Esc back") {
			t.Errorf("%s from Home: no \"Esc back\" on screen:\n%s", c.place, screen)
		}
		pressDrawn(m, "esc", "esc") // back to Home, then the list
		if strings.HasPrefix(c.key, ":") {
			runPaletteWord(m, c.key[1:])
		} else {
			pressDrawn(m, c.key)
		}
		if screen := screenText(m); strings.Contains(screen, "Esc back") {
			t.Errorf("%s opened by %s: says \"Esc back\":\n%s", c.place, c.key, screen)
		}
	}
}
