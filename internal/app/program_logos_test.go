package app

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/ui"
)

type logoTerm struct {
	buf    bytes.Buffer
	writes int
}

func (w *logoTerm) Write(b []byte) (int, error) {
	w.writes++
	return w.buf.Write(b)
}

func ensureLogos(t *testing.T) {
	t.Helper()
	if !ui.HasProgramLogos() {
		for _, k := range programs.All() {
			ui.AddProgramLogo(k.ID, []byte(k.ID+" picture"))
		}
	}
	t.Cleanup(func() {
		ui.SetLogosReady(false)
		ui.SetProgramLogos(false)
		ui.SetLogoNote("")
	})
}

func fakeTmuxSays(t *testing.T, say *string) {
	t.Helper()
	was := logoTmux
	logoTmux = func(context.Context, ...string) (string, error) { return *say, nil }
	t.Cleanup(func() { logoTmux = was })
}

func logoRound(t *testing.T, m *Model) {
	t.Helper()
	msg := logoLookCmd(m.theme.logos.pane, 0, m.theme.logos.lookGen)()
	look, ok := msg.(logoLookMsg)
	if !ok {
		t.Fatalf("the look gave %T", msg)
	}
	if cmd := m.logoApply(look); cmd != nil {
		sent, ok := cmd().(logoSentMsg)
		if !ok {
			t.Fatal("the send gave no logoSentMsg")
		}
		m.logoSentDone(sent)
	}
	m.themeSync()
}

const (
	kittyHere   = "own\t@1\nclient\t4242\txterm-kitty\t@1\non\n"
	kittyAway   = "own\t@1\nclient\t4242\txterm-kitty\t@7\non\n"
	twoKitties  = "own\t@1\nclient\t4242\txterm-kitty\t@1\nclient\t5151\txterm-kitty\t@1\non\n"
	plainHere   = "own\t@1\nclient\t4242\txterm-256color\t@1\non\n"
	mixedHere   = "own\t@1\nclient\t4242\txterm-kitty\t@1\nclient\t5151\ttmux-256color\t@1\non\n"
	kittyNoPass = "own\t@1\nclient\t4242\txterm-kitty\t@1\noff\n"
)

func TestTheTmuxLookIsRead(t *testing.T) {
	look, ok := parseLogoLook("own\t@3\nclient\t11\txterm-kitty\t@3\nclient\t12\tscreen\t@9\non*\n")
	if !ok || look.passthrough != "on" || len(look.viewers) != 1 || look.viewers[0] != (logoClient{id: "11", kitty: true}) {
		t.Errorf("%+v %v", look, ok)
	}
	if _, ok := parseLogoLook("client\t11\txterm-kitty\t@3\n"); ok {
		t.Error("a look without Arbor's own window counts")
	}
	if look, _ := parseLogoLook("own\t@3\n"); look.passthrough != "" || len(look.viewers) != 0 {
		t.Errorf("%+v", look)
	}
}

func TestLogosArePlannedOnlyForKittyWithPassthrough(t *testing.T) {
	kitty := logoClient{id: "1", kitty: true}
	other := logoClient{id: "2"}
	for _, c := range []struct {
		name string
		look logoLook
		sent map[string]bool
		want logoPlan
	}{
		{"nobody looks", logoLook{passthrough: "on"}, nil, logoPlan{}},
		{"not kitty", logoLook{passthrough: "on", viewers: []logoClient{other}}, nil, logoPlan{}},
		{"kitty and another", logoLook{passthrough: "all", viewers: []logoClient{kitty, other}}, nil, logoPlan{}},
		{"passthrough off", logoLook{passthrough: "off", viewers: []logoClient{kitty}}, nil, logoPlan{note: true}},
		{"passthrough unread", logoLook{viewers: []logoClient{kitty}}, nil, logoPlan{note: true}},
		{"kitty, new", logoLook{passthrough: "on", viewers: []logoClient{kitty}}, map[string]bool{}, logoPlan{show: true, send: []string{"1"}}},
		{"kitty, sent", logoLook{passthrough: "all", viewers: []logoClient{kitty}}, map[string]bool{"1": true}, logoPlan{show: true}},
	} {
		got := planLogos(c.look, c.sent)
		if got.show != c.want.show || got.note != c.want.note || strings.Join(got.send, ",") != strings.Join(c.want.send, ",") {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestLogosAreChosenOnlyInKittyAndSentOncePerClient(t *testing.T) {
	ensureLogos(t)
	sc := oneScene(t, 120, 30)
	m := sc.m
	term := &logoTerm{}
	say := kittyHere
	fakeTmuxSays(t, &say)
	m.showLogos(term, true, "%1", "tmux-256color")
	if cmd := m.logoStart(); cmd == nil {
		t.Fatal("no first look inside tmux")
	}
	logoRound(t, m)
	if !ui.ProgramLogosOn() || !ui.LogosReady() || term.writes != 1 {
		t.Fatalf("one kitty looking: on %v ready %v writes %d", ui.ProgramLogosOn(), ui.LogosReady(), term.writes)
	}
	if !strings.Contains(term.buf.String(), "\x1bPtmux;\x1b\x1b_Ga=T,U=1,f=100,") {
		t.Error("the pictures were not passed through tmux")
	}
	logoRound(t, m)
	logoRound(t, m)
	if term.writes != 1 {
		t.Errorf("the same client got the pictures %d times", term.writes)
	}
	if !m.logoQuiet(logoLookCmd("%1", 0, m.theme.logos.lookGen)().(logoLookMsg)) {
		t.Error("a look that changes nothing redraws")
	}
	say = twoKitties
	logoRound(t, m)
	if term.writes != 2 {
		t.Errorf("a second kitty attached: %d writes, want 2", term.writes)
	}
	say = mixedHere
	logoRound(t, m)
	if ui.ProgramLogosOn() || term.writes != 2 {
		t.Errorf("a terminal that is not kitty looks too: on %v, writes %d", ui.ProgramLogosOn(), term.writes)
	}
	if b := oneProgramOf(marksRow(programs.ClaudeKey("s1"), "p", "idle", "claude", "")); b.Sign() != "✻" {
		t.Errorf("the marks did not come back: %q", b.Sign())
	}
	say = kittyHere
	logoRound(t, m)
	if !ui.ProgramLogosOn() || term.writes != 2 {
		t.Errorf("back to kitty alone: on %v, writes %d (it had them already)", ui.ProgramLogosOn(), term.writes)
	}
	say = kittyAway
	logoRound(t, m)
	if ui.ProgramLogosOn() || term.writes != 2 {
		t.Errorf("nobody looking: on %v, writes %d", ui.ProgramLogosOn(), term.writes)
	}
	say = kittyHere
	logoRound(t, m)
	if !ui.ProgramLogosOn() || term.writes != 2 {
		t.Errorf("the kitty came back: on %v, writes %d", ui.ProgramLogosOn(), term.writes)
	}
	m.keys.Settings.ProgramMarks = keys.ProgramMarksSymbols
	m.themeSync()
	if ui.ProgramLogosOn() {
		t.Error("the setting says symbols, but logos are on")
	}
	m.keys.Settings.ProgramMarks = keys.ProgramMarksLogos
	m.themeSync()
	if !ui.ProgramLogosOn() {
		t.Error("the setting says logos, but they are off")
	}
}

func TestNoGraphicsOutsideKitty(t *testing.T) {
	ensureLogos(t)
	for _, c := range []struct {
		name, say, term string
		inTmux          bool
	}{
		{"tmux, another terminal", plainHere, "tmux-256color", true},
		{"tmux, kitty without passthrough", kittyNoPass, "tmux-256color", true},
		{"no tmux, another terminal", "", "xterm-256color", false},
	} {
		sc := oneScene(t, 120, 30)
		m := sc.m
		term := &logoTerm{}
		say := c.say
		fakeTmuxSays(t, &say)
		m.showLogos(term, c.inTmux, "%1", c.term)
		if cmd := m.logoStart(); cmd != nil {
			logoRound(t, m)
			logoRound(t, m)
		}
		frame := m.View()
		if term.writes != 0 || ui.ProgramLogosOn() || strings.Contains(frame, "\x1b_G") || strings.ContainsRune(frame, rune(0x10EEEE)) {
			t.Errorf("%s: writes %d, on %v, graphics in the frame %v", c.name, term.writes, ui.ProgramLogosOn(), strings.Contains(frame, "\x1b_G"))
		}
	}
}

func TestKittyWithoutTmuxGetsThePicturesPlain(t *testing.T) {
	ensureLogos(t)
	sc := oneScene(t, 120, 30)
	m := sc.m
	term := &logoTerm{}
	m.showLogos(term, false, "", "xterm-kitty")
	cmd := m.logoStart()
	if cmd == nil {
		t.Fatal("kitty outside tmux sends nothing")
	}
	m.logoSentDone(cmd().(logoSentMsg))
	m.themeSync()
	if !ui.ProgramLogosOn() || term.writes != 1 || strings.Contains(term.buf.String(), "\x1bPtmux") || !strings.HasPrefix(term.buf.String(), "\x1b_Ga=T,") {
		t.Errorf("on %v writes %d", ui.ProgramLogosOn(), term.writes)
	}
}

func TestPassthroughOffIsSaidOnce(t *testing.T) {
	ensureLogos(t)
	sc := oneScene(t, 120, 30)
	m := sc.m
	term := &logoTerm{}
	say := kittyNoPass
	fakeTmuxSays(t, &say)
	m.showLogos(term, true, "%1", "tmux-256color")
	logoRound(t, m)
	if !strings.Contains(m.startNotice, "set -g allow-passthrough on") || ui.LogoNote() == "" {
		t.Fatalf("notice %q, settings note %q", m.startNotice, ui.LogoNote())
	}
	if !strings.Contains(ansi.Strip(m.View()), "allow-passthrough") {
		t.Error("the bottom line does not say it")
	}
	m.startNotice = ""
	logoRound(t, m)
	logoRound(t, m)
	if m.startNotice != "" {
		t.Errorf("said again: %q", m.startNotice)
	}
	if term.writes != 0 || ui.ProgramLogosOn() {
		t.Error("pictures sent while tmux passes none")
	}
	say = kittyHere
	logoRound(t, m)
	if ui.LogoNote() != "" || !ui.ProgramLogosOn() || term.writes != 1 {
		t.Errorf("after passthrough was turned on: note %q, on %v, writes %d", ui.LogoNote(), ui.ProgramLogosOn(), term.writes)
	}
}

func TestATestOrABuildWithoutShowLogosNeverLooks(t *testing.T) {
	sc := oneScene(t, 120, 30)
	if sc.m.logoStart() != nil || sc.m.theme.logos.out != nil {
		t.Error("logos start without ShowLogos")
	}
}
