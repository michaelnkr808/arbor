package app

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/ui"
)

func logoSays(pass, zoomed, active string, clients ...string) string {
	s := "own\t@1\t" + zoomed + "\t" + active + "\nlink\t$1\t@1\nlink\t$1\t@2\nlink\t$2\t@3\n"
	for _, c := range clients {
		s += "client\t" + c + "\n"
	}
	return s + pass + "\n"
}

const (
	kittyOnArbor   = "10\txterm-kitty\t@1\t$1"
	plainSameSess  = "20\txterm-256color\t@2\t$1"
	plainOtherSess = "30\txterm-256color\t@3\t$2"
	plainOnArbor   = "40\txterm-256color\t@1\t$1"
	kittyLater     = "50\txterm-kitty\t@1\t$1"
)

func logoModel(t *testing.T, say *string) (*Model, *logoTerm) {
	t.Helper()
	ensureLogos(t)
	sc := oneScene(t, 120, 30)
	fakeTmuxSays(t, say)
	term := &logoTerm{}
	sc.m.showLogos(term, true, "%1", "tmux-256color")
	return sc.m, term
}

func TestWithPassthroughAllEveryClientOfTheWindowsSessionsCounts(t *testing.T) {
	say := logoSays("all", "0", "1", kittyOnArbor, plainSameSess)
	m, term := logoModel(t, &say)
	logoRound(t, m)
	if term.writes != 0 || ui.ProgramLogosOn() {
		t.Errorf("a plain terminal on another window of the session would get the pictures: writes %d, on %v", term.writes, ui.ProgramLogosOn())
	}
	say = logoSays("all", "0", "1", kittyOnArbor, plainOtherSess)
	logoRound(t, m)
	if term.writes != 1 || !ui.ProgramLogosOn() {
		t.Errorf("a plain terminal on a session without the window: writes %d, on %v", term.writes, ui.ProgramLogosOn())
	}
	say = logoSays("on", "0", "1", kittyOnArbor, plainSameSess)
	logoRound(t, m)
	if !ui.ProgramLogosOn() || term.writes != 1 {
		t.Errorf("with on, a client elsewhere receives nothing and must not turn logos off: writes %d, on %v", term.writes, ui.ProgramLogosOn())
	}
}

func TestNothingIsSentWhileArborsPaneIsHiddenByAZoom(t *testing.T) {
	say := logoSays("on", "1", "0", kittyOnArbor)
	m, term := logoModel(t, &say)
	logoRound(t, m)
	if term.writes != 0 || ui.ProgramLogosOn() || len(m.theme.logos.sent) != 0 {
		t.Errorf("sent into a hidden pane: writes %d, on %v, sent %v", term.writes, ui.ProgramLogosOn(), m.theme.logos.sent)
	}
	say = logoSays("on", "1", "1", kittyOnArbor)
	logoRound(t, m)
	if term.writes != 1 || !ui.ProgramLogosOn() {
		t.Errorf("Arbor's own pane zoomed is visible: writes %d, on %v", term.writes, ui.ProgramLogosOn())
	}
	m.theme.logos.sent = map[string]bool{"10": true}
	say = logoSays("on", "1", "0", kittyOnArbor, kittyLater)
	logoRound(t, m)
	if term.writes != 1 {
		t.Error("a new kitty was sent the pictures while the pane was hidden")
	}
	say = logoSays("on", "0", "1", kittyOnArbor, kittyLater)
	logoRound(t, m)
	if term.writes != 2 || !m.theme.logos.sent["50"] || !ui.ProgramLogosOn() {
		t.Errorf("after the unzoom: writes %d, sent %v", term.writes, m.theme.logos.sent)
	}
}

func TestLogosAreOffWhileNobodyLooksAndALookFollowsANewSize(t *testing.T) {
	say := logoSays("on", "0", "1", kittyOnArbor)
	m, _ := logoModel(t, &say)
	logoRound(t, m)
	if !ui.ProgramLogosOn() {
		t.Fatal("logos are not on")
	}
	say = logoSays("on", "0", "1")
	logoRound(t, m)
	if ui.ProgramLogosOn() {
		t.Error("logos stay on with nobody attached, so the next terminal to attach gets placeholders")
	}
	gen := m.theme.logos.lookGen
	if cmd := m.logoSizeKick(tea.WindowSizeMsg{Width: 100, Height: 30}); cmd == nil || m.theme.logos.lookGen != gen+1 {
		t.Error("a new size, as when a terminal attaches, brings no look")
	}
	if m.logoSizeKick(tea.KeyMsg{}) != nil {
		t.Error("a key brings a look")
	}
	if m.logoQuiet(logoLookMsg{ok: true, gen: gen}) != true || m.logoLooked(logoLookMsg{ok: true, gen: gen}) != nil {
		t.Error("a look of an older round is still acted on")
	}
}

func TestALateSendDoesNotTurnLogosBackOn(t *testing.T) {
	say := logoSays("on", "0", "1", kittyOnArbor)
	m, _ := logoModel(t, &say)
	msg := logoLookCmd("%1", 0, m.theme.logos.lookGen)().(logoLookMsg)
	send := m.logoApply(msg)
	if send == nil {
		t.Fatal("nothing to send")
	}
	say = logoSays("on", "0", "1", kittyOnArbor, plainOnArbor)
	late := logoLookCmd("%1", 0, m.theme.logos.lookGen)().(logoLookMsg)
	m.logoApply(late)
	m.logoSentDone(send().(logoSentMsg))
	m.themeSync()
	if ui.ProgramLogosOn() || ui.LogosReady() {
		t.Error("a send that finished after a plain terminal joined turned logos on")
	}
	if m.theme.logos.sending {
		t.Error("the send is still counted as running")
	}
}

func TestTheLookStopsWhileTheSettingIsNotLogos(t *testing.T) {
	say := logoSays("on", "0", "1", kittyOnArbor)
	m, _ := logoModel(t, &say)
	if m.logoNext() == nil {
		t.Fatal("no next look while the setting wants logos")
	}
	for _, marks := range []string{keys.ProgramMarksSymbols, keys.ProgramMarksLetters} {
		m.keys.Settings.ProgramMarks = marks
		if m.logoNext() != nil || m.theme.logos.looking || m.logoKick() != nil {
			t.Errorf("%s: the look goes on", marks)
		}
		m.themeSync()
		if m.theme.logos.looking {
			t.Errorf("%s: themeSync restarted the look", marks)
		}
	}
	m.keys.Settings.ProgramMarks = keys.ProgramMarksLogos
	m.themeSync()
	if !m.theme.logos.looking {
		t.Error("back to logos, but no look started")
	}
	m.setLogosReady(true)
	if m.logoNext() == nil {
		t.Error("no next look while showing")
	}
}

func TestTheLookReadsZoomAndTheWindowsSessions(t *testing.T) {
	look, ok := parseLogoLook(logoSays("all", "1", "0", kittyOnArbor, plainSameSess, plainOtherSess))
	if !ok || !look.hidden || len(look.viewers) != 1 || len(look.reach) != 2 || look.reach[1].id != "20" {
		t.Errorf("%+v", look)
	}
}
