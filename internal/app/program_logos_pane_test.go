package app

import (
	"context"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/ui"
)

const (
	logoSetCall  = "set-option -p -o -t %7 allow-passthrough on ; set-option -p -t %7 @arbor-passthrough 1"
	logoBackCall = "if-shell -F -t %7 #{&&:#{@arbor-passthrough},#{==:#{allow-passthrough},on}} set-option -p -u -t %7 allow-passthrough ; set-option -p -q -u -t %7 @arbor-passthrough"
)

type logoPane struct {
	global  string
	own     string
	mark    bool
	refuse  bool
	late    int
	unknown bool
	zoomed  bool
	clients []string
	calls   []string
}

func tmuxSaid(words string) error {
	err := exec.Command("sh", "-c", "exit 1").Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		exit.Stderr = []byte(words)
	}
	return err
}

func (p *logoPane) run(ctx context.Context, args ...string) (string, error) {
	line := strings.Join(args, " ")
	switch args[0] {
	case "display-message":
		if !strings.Contains(line, "-t %7") {
			return "", errors.New("another pane")
		}
		active, zoomed := "1", "0"
		if p.zoomed {
			active, zoomed = "0", "1"
		}
		out := "own\t@1\t" + zoomed + "\t" + active + "\nlink\t$1\t@1\n"
		for _, c := range p.clients {
			out += "client\t" + c + "\n"
		}
		if p.own == "off" || p.own == "" && p.global == "off" {
			p.mark = false
		}
		switch {
		case p.unknown:
		case p.own != "":
			out += "allow-passthrough " + p.own + "\n"
		default:
			out += "allow-passthrough* " + p.global + "\n"
		}
		return out, nil
	case "set-option":
		set, look, _ := strings.Cut(line, " ; display-message ")
		p.calls = append(p.calls, set)
		if p.late > 0 {
			p.late--
			return "", context.DeadlineExceeded
		}
		if p.refuse || p.own != "" {
			return "", tmuxSaid("invalid option: allow-passthrough")
		}
		p.own, p.mark = "on", true
		return p.run(ctx, "display-message", look)
	case "if-shell":
		p.calls = append(p.calls, line)
		if p.mark && p.own == "on" {
			p.own = ""
		}
		p.mark = false
	}
	return "", nil
}

func logoPaneTmux(t *testing.T, p *logoPane) {
	t.Helper()
	ensureLogos(t)
	was := logoTmux
	logoTmux = p.run
	t.Cleanup(func() { logoTmux = was })
}

func logoPaneModel(t *testing.T, p *logoPane) (*Model, *logoTerm) {
	t.Helper()
	logoPaneTmux(t, p)
	m := oneScene(t, 120, 30).m
	return m, logoPaneShown(m)
}

func logoPaneShown(m *Model) *logoTerm {
	term := &logoTerm{}
	m.showLogos(term, true, "%7", "tmux-256color")
	m.themeSync()
	return term
}

func logoLookOnce(t *testing.T, m *Model) (tea.Cmd, logoLookMsg) {
	t.Helper()
	msg := logoLookCmd("%7", 0, m.theme.logos.lookGen)().(logoLookMsg)
	return m.logoLooked(msg), msg
}

func logoOpens(t *testing.T, m *Model) logoLookMsg {
	t.Helper()
	cmd, _ := logoLookOnce(t, m)
	msg, ok := cmd().(logoLookMsg)
	if !ok || !msg.asked {
		t.Fatal("Arbor did not turn passthrough on for its pane")
	}
	return msg
}

func logoShows(t *testing.T, m *Model, msg logoLookMsg) {
	t.Helper()
	if send := m.logoApply(msg); send != nil {
		m.logoSentDone(send().(logoSentMsg))
	}
	m.themeSync()
}

func TestWhatIsPlannedForThePane(t *testing.T) {
	kitty := []logoClient{{id: "1", kitty: true}}
	mixed := []logoClient{{id: "1", kitty: true}, {id: "2"}}
	for _, c := range []struct {
		name       string
		look       logoLook
		open, note bool
	}{
		{"off, kitty looks", logoLook{passthrough: "off", inherited: true, viewers: kitty}, true, false},
		{"off, refused before", logoLook{passthrough: "off", inherited: true, refused: true, viewers: kitty}, false, true},
		{"off on the pane itself", logoLook{passthrough: "off", own: true, viewers: kitty}, false, true},
		{"not known to tmux", logoLook{viewers: kitty}, false, true},
		{"nobody looks", logoLook{passthrough: "off", inherited: true}, false, false},
		{"another terminal looks too", logoLook{passthrough: "off", inherited: true, viewers: mixed}, false, false},
		{"hidden", logoLook{passthrough: "off", inherited: true, hidden: true, viewers: kitty}, false, false},
		{"on already", logoLook{passthrough: "on", inherited: true, viewers: kitty}, false, false},
	} {
		if got := planLogos(c.look, map[string]bool{"1": true}); got.open != c.open || got.note != c.note {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

func TestArborTurnsPassthroughOnForItsOwnPaneAndTakesItBackAtTheEnd(t *testing.T) {
	p := &logoPane{global: "off", clients: []string{kittyOnArbor}}
	m, term := logoPaneModel(t, p)
	msg := logoOpens(t, m)
	logoShows(t, m, msg)
	if !slices.Equal(p.calls, []string{logoSetCall}) {
		t.Fatalf("calls %q", p.calls)
	}
	if !ui.ProgramLogosOn() || term.writes != 1 || ui.LogoNote() != "" || strings.Contains(m.startNotice, "passthrough") {
		t.Errorf("on %v, writes %d, note %q, notice %q", ui.ProgramLogosOn(), term.writes, ui.LogoNote(), m.startNotice)
	}
	m.StopLogos()
	m.StopLogos()
	if !slices.Equal(p.calls, []string{logoSetCall, logoBackCall}) || p.own != "" || p.mark {
		t.Errorf("after the end: calls %q, pane %+v", p.calls, p)
	}
	if late := logoOpenCmd(m.theme.logos.door, 0)().(logoLookMsg); late.refused || p.own != "" || len(p.calls) != 2 {
		t.Errorf("set again after the end: %q", p.calls)
	}
}

func TestPassthroughIsTakenBackWhenTheMarksAreNoLongerLogos(t *testing.T) {
	for _, marks := range []string{keys.ProgramMarksSymbols, keys.ProgramMarksLetters} {
		p := &logoPane{global: "off", clients: []string{kittyOnArbor}}
		m, _ := logoPaneModel(t, p)
		logoShows(t, m, logoOpens(t, m))
		m.keys.Settings.ProgramMarks = marks
		back := m.logoResume()
		if back == nil {
			t.Fatalf("%s: nothing is taken back", marks)
		}
		if len(p.calls) != 1 {
			t.Errorf("%s: tmux was called on the update loop: %q", marks, p.calls)
		}
		back()
		if p.own != "" || p.mark || p.calls[1] != logoBackCall {
			t.Errorf("%s: %+v", marks, p)
		}
		if m.logoResume() != nil {
			t.Errorf("%s: taken back twice", marks)
		}
		logoLookOnce(t, m)
		if !ui.LogosCanShow() || len(p.calls) != 2 {
			t.Errorf("%s: a late look took the logos choice away (offered %v) or set the pane again: %q", marks, ui.LogosCanShow(), p.calls)
		}
		m.keys.Settings.ProgramMarks = keys.ProgramMarksLogos
		m.themeSync()
		logoOpens(t, m)
		if p.own != "on" {
			t.Errorf("%s: back to logos, but the pane has %q", marks, p.own)
		}
	}
}

func TestAPersonsOwnValueStays(t *testing.T) {
	for _, own := range []string{"off", "on", "all"} {
		p := &logoPane{global: "off", own: own, clients: []string{kittyOnArbor}}
		m, _ := logoPaneModel(t, p)
		_, msg := logoLookOnce(t, m)
		if planned, _ := m.logoPlanned(msg.look); planned.open || len(p.calls) != 0 {
			t.Errorf("%s: %+v %q", own, planned, p.calls)
		}
		if note := ui.LogoNote(); (own == "off") != (note == logoOwnOffNote) || own != "off" && note != "" {
			t.Errorf("%s: note %q", own, note)
		}
		m.StopLogos()
		if p.own != own {
			t.Errorf("%s became %q", own, p.own)
		}
	}
	p := &logoPane{global: "off", clients: []string{kittyOnArbor}}
	m, _ := logoPaneModel(t, p)
	logoOpens(t, m)
	p.own = "all"
	m.StopLogos()
	if p.own != "all" {
		t.Errorf("a value set after Arbor's became %q", p.own)
	}
}

func TestARefusalIsTriedOnceAndSaid(t *testing.T) {
	p := &logoPane{global: "off", refuse: true, clients: []string{kittyOnArbor}}
	m, term := logoPaneModel(t, p)
	msg := logoOpens(t, m)
	if m.logoQuiet(msg) {
		t.Fatal("the refusal is passed over")
	}
	m.logoLooked(msg)
	if ui.LogoNote() != logoPassthroughNote || !strings.Contains(m.startNotice, "set -g allow-passthrough on") {
		t.Errorf("note %q, notice %q", ui.LogoNote(), m.startNotice)
	}
	m.startNotice = ""
	for range 3 {
		_, again := logoLookOnce(t, m)
		if !m.logoQuiet(again) {
			t.Error("a look after the refusal is not quiet")
		}
	}
	if len(p.calls) != 1 || m.startNotice != "" || term.writes != 0 || ui.ProgramLogosOn() {
		t.Errorf("calls %q, notice %q, writes %d", p.calls, m.startNotice, term.writes)
	}
	p.global = "on"
	logoRound(t, m)
	if ui.LogoNote() != "" || !ui.ProgramLogosOn() {
		t.Errorf("turned on by hand: note %q, on %v", ui.LogoNote(), ui.ProgramLogosOn())
	}
}

func TestATimeoutIsNoRefusal(t *testing.T) {
	p := &logoPane{global: "off", late: 2, clients: []string{kittyOnArbor}}
	m, _ := logoPaneModel(t, p)
	for try := 1; try <= 2; try++ {
		msg := logoOpens(t, m)
		if msg.ok || msg.refused || !m.logoQuiet(msg) {
			t.Fatalf("try %d: %+v", try, msg)
		}
		m.logoQuietNext(msg)
		if !m.theme.logos.missed || len(p.calls) != try || ui.LogoNote() != "" || strings.Contains(m.startNotice, "passthrough") {
			t.Errorf("try %d: calls %q, note %q, notice %q", try, p.calls, ui.LogoNote(), m.startNotice)
		}
	}
	msg := logoOpens(t, m)
	logoShows(t, m, msg)
	if !ui.ProgramLogosOn() || ui.LogoNote() != "" || strings.Contains(m.startNotice, "passthrough") {
		t.Errorf("on %v, note %q, notice %q", ui.ProgramLogosOn(), ui.LogoNote(), m.startNotice)
	}
}

func TestOnlyAnAnswerOfTmuxIsARefusal(t *testing.T) {
	for _, c := range []struct {
		err  error
		want bool
	}{
		{tmuxSaid("invalid option: allow-passthrough"), true},
		{tmuxSaid("no server running on /tmp/x"), false},
		{tmuxSaid("error connecting to /tmp/x (Permission denied)"), false},
		{context.DeadlineExceeded, false},
		{exec.Command("sh", "-c", "kill -9 $$").Run(), false},
	} {
		if got := tmuxAnswered(c.err); got != c.want {
			t.Errorf("%v: %v", c.err, got)
		}
	}
}

func TestOnByHandAfterOffByHandStays(t *testing.T) {
	p := &logoPane{global: "off", clients: []string{kittyOnArbor}}
	m, _ := logoPaneModel(t, p)
	logoShows(t, m, logoOpens(t, m))
	p.own = "off"
	logoLookOnce(t, m)
	if ui.LogoNote() != logoOwnOffNote {
		t.Errorf("note %q", ui.LogoNote())
	}
	p.own = "on"
	logoRound(t, m)
	m.StopLogos()
	if p.own != "on" {
		t.Errorf("the person's on became %q", p.own)
	}
}

func TestATmuxWithoutTheOptionIsNeverAsked(t *testing.T) {
	p := &logoPane{unknown: true, clients: []string{kittyOnArbor}}
	m, _ := logoPaneModel(t, p)
	logoLookOnce(t, m)
	if len(p.calls) != 0 || ui.LogoNote() != logoPassthroughNote {
		t.Errorf("calls %q, note %q", p.calls, ui.LogoNote())
	}
}

func TestNothingIsSetForOtherTerminalsOrAHiddenPane(t *testing.T) {
	for name, p := range map[string]*logoPane{
		"not kitty": {global: "off", clients: []string{plainOnArbor}},
		"both":      {global: "off", clients: []string{kittyOnArbor, plainOnArbor}},
		"nobody":    {global: "off"},
		"hidden":    {global: "off", zoomed: true, clients: []string{kittyOnArbor}},
	} {
		m, _ := logoPaneModel(t, p)
		_, msg := logoLookOnce(t, m)
		if planned, note := m.logoPlanned(msg.look); planned.open || note != "" || len(p.calls) != 0 || ui.LogoNote() != "" {
			t.Errorf("%s: %+v, note %q, calls %q", name, planned, note, p.calls)
		}
	}
}

func TestWhatACrashLeftIsUsedAndThenTakenBack(t *testing.T) {
	p := &logoPane{global: "off", own: "on", mark: true, clients: []string{kittyOnArbor}}
	m, _ := logoPaneModel(t, p)
	logoRound(t, m)
	if !ui.ProgramLogosOn() || len(p.calls) != 0 {
		t.Errorf("on %v, calls %q", ui.ProgramLogosOn(), p.calls)
	}
	m.StopLogos()
	if p.own != "" || p.mark {
		t.Errorf("left on the pane: %+v", p)
	}
	p = &logoPane{global: "off", own: "on", mark: true, clients: []string{kittyOnArbor}}
	m, _ = logoPaneModel(t, p)
	m.keys.Settings.ProgramMarks = keys.ProgramMarksSymbols
	if back := m.logoResume(); back == nil {
		t.Error("a start with symbols leaves what the crash left")
	} else if back(); p.own != "" {
		t.Errorf("left on the pane: %+v", p)
	}
}

func TestTheUpdateLoopNeverWaitsForTmux(t *testing.T) {
	p := &logoPane{global: "off", clients: []string{kittyOnArbor}}
	m, _ := logoPaneModel(t, p)
	msg := logoLookCmd("%7", 0, m.theme.logos.lookGen)().(logoLookMsg)
	held := make(chan struct{})
	logoTmux = func(context.Context, ...string) (string, error) { <-held; return "", errors.New("stuck") }
	open := m.logoLooked(msg)
	done := make(chan struct{})
	go func() { open(); close(done) }()
	m.keys.Settings.ProgramMarks = keys.ProgramMarksSymbols
	looped := make(chan struct{})
	go func() { m.logoResume(); m.logoLooked(msg); close(looped) }()
	select {
	case <-looped:
	case <-time.After(20 * time.Second):
		t.Error("the update loop waits for a stuck tmux")
	}
	close(held)
	<-done
	<-looped
}
