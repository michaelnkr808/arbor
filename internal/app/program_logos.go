package app

import (
	"context"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/ui"
)

const (
	logoLookEvery   = 4 * time.Second
	logoLookShowing = 2 * time.Second
)

const logoPassthroughNote = "set -g allow-passthrough on in tmux shows each program's logo as its mark (Arbor changes no setting of tmux)"

type logoClient struct {
	id    string
	kitty bool
}

type logoLook struct {
	passthrough string
	hidden      bool
	viewers     []logoClient
	reach       []logoClient
}

type logoPlan struct {
	show bool
	send []string
	note bool
}

type logoLookMsg struct {
	look logoLook
	ok   bool
	gen  int
}

type logoSentMsg struct {
	ids []string
	err error
	gen int
}

type logoState struct {
	out     io.Writer
	inTmux  bool
	pane    string
	term    string
	sent    map[string]bool
	ready   bool
	noted   bool
	sending bool
	looking bool
	lookGen int
	sendGen int
}

var logoTmux = func(ctx context.Context, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, "tmux", args...).Output()
	return string(out), err
}

func (m *Model) ShowLogos(out io.Writer) {
	m.showLogos(out, os.Getenv("TMUX") != "", os.Getenv("TMUX_PANE"), os.Getenv("TERM"))
}

func (m *Model) showLogos(out io.Writer, inTmux bool, pane, term string) {
	if inTmux {
		m.pipe.lights.pane = pane
	}
	if out == nil || !ui.HasProgramLogos() {
		return
	}
	m.theme.logos = logoState{out: out, inTmux: inTmux, pane: pane, term: term, sent: map[string]bool{}}
}

func (m *Model) logoStart() tea.Cmd {
	l := &m.theme.logos
	if l.out == nil {
		return nil
	}
	if !l.inTmux {
		if !strings.Contains(l.term, "kitty") {
			return nil
		}
		l.sending = true
		return m.logoSend([]string{"terminal"})
	}
	return m.logoResume()
}

func (m *Model) logoWatching() bool {
	l := &m.theme.logos
	return l.out != nil && l.inTmux && l.pane != "" && m.keys.Settings.ProgramLogos()
}

func (m *Model) logoKick() tea.Cmd {
	l := &m.theme.logos
	if !m.logoWatching() {
		return nil
	}
	l.lookGen++
	l.looking = true
	return logoLookCmd(l.pane, 0, l.lookGen)
}

func (m *Model) logoResume() tea.Cmd {
	if m.theme.logos.looking {
		return nil
	}
	return m.logoKick()
}

func (m *Model) logoNext() tea.Cmd {
	l := &m.theme.logos
	if !m.logoWatching() {
		l.looking = false
		return nil
	}
	every := logoLookEvery
	if l.ready {
		every = logoLookShowing
	}
	return logoLookCmd(l.pane, every, l.lookGen)
}

func (m *Model) logoSizeKick(msg tea.Msg) tea.Cmd {
	if _, ok := msg.(tea.WindowSizeMsg); !ok {
		return nil
	}
	return m.logoKick()
}

func logoLookCmd(pane string, after time.Duration, gen int) tea.Cmd {
	look := func() tea.Msg {
		lk, ok := readLogoLook(pane)
		return logoLookMsg{look: lk, ok: ok, gen: gen}
	}
	if after == 0 {
		return look
	}
	return tea.Tick(after, func(time.Time) tea.Msg { return look() })
}

func readLogoLook(pane string) (logoLook, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := logoTmux(ctx,
		"display-message", "-p", "-t", pane, "own\t#{window_id}\t#{window_zoomed_flag}\t#{pane_active}", ";",
		"list-windows", "-a", "-F", "link\t#{session_id}\t#{window_id}", ";",
		"list-clients", "-F", "client\t#{client_pid}\t#{client_termname}\t#{window_id}\t#{session_id}", ";",
		"show-options", "-pqvA", "-t", pane, "allow-passthrough")
	if err != nil {
		return logoLook{}, false
	}
	return parseLogoLook(out)
}

func parseLogoLook(out string) (logoLook, bool) {
	var own, pass string
	hidden := false
	holders := map[string]bool{}
	var clients [][]string
	var links [][]string
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "\t")
		for i := range f {
			f[i] = strings.TrimSpace(f[i])
		}
		switch {
		case f[0] == "own" && (len(f) == 2 || len(f) == 4):
			own = f[1]
			hidden = len(f) == 4 && f[2] == "1" && f[3] != "1"
		case f[0] == "link" && len(f) == 3:
			links = append(links, f[1:])
		case f[0] == "client" && (len(f) == 4 || len(f) == 5):
			clients = append(clients, f[1:])
		case pass == "" && strings.TrimSpace(line) != "":
			pass = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(line), "*"))
		}
	}
	if own == "" {
		return logoLook{}, false
	}
	for _, l := range links {
		if l[1] == own {
			holders[l[0]] = true
		}
	}
	look := logoLook{passthrough: pass, hidden: hidden}
	for _, c := range clients {
		cl := logoClient{id: c[0], kitty: strings.Contains(c[1], "kitty")}
		if c[2] == own {
			look.viewers = append(look.viewers, cl)
		}
		if c[2] == own || len(c) == 4 && holders[c[3]] {
			look.reach = append(look.reach, cl)
		}
	}
	return look, true
}

func allKitty(cs []logoClient) bool {
	for _, c := range cs {
		if !c.kitty {
			return false
		}
	}
	return true
}

func planLogos(look logoLook, sent map[string]bool) logoPlan {
	if look.passthrough != "on" && look.passthrough != "all" {
		return logoPlan{note: len(look.viewers) > 0 && allKitty(look.viewers)}
	}
	receivers := look.viewers
	if look.passthrough == "all" {
		receivers = look.reach
	}
	if len(look.viewers) == 0 || look.hidden || !allKitty(receivers) || !allKitty(look.viewers) {
		return logoPlan{}
	}
	p := logoPlan{show: true}
	for _, r := range receivers {
		if !sent[r.id] {
			p.send = append(p.send, r.id)
		}
	}
	return p
}

func (m *Model) logoQuiet(msg logoLookMsg) bool {
	l := &m.theme.logos
	if msg.gen != l.lookGen || !msg.ok {
		return true
	}
	p := planLogos(msg.look, l.sent)
	return p.show == l.ready && len(p.send) == 0 && p.note == (ui.LogoNote() != "") && (!p.note || l.noted)
}

func (m *Model) logoQuietNext(msg logoLookMsg) tea.Cmd {
	if msg.gen != m.theme.logos.lookGen {
		return nil
	}
	return m.logoNext()
}

func (m *Model) logoLooked(msg logoLookMsg) tea.Cmd {
	if msg.gen != m.theme.logos.lookGen {
		return nil
	}
	send := m.logoApply(msg)
	return tea.Batch(m.logoNext(), send)
}

func (m *Model) logoApply(msg logoLookMsg) tea.Cmd {
	l := &m.theme.logos
	if !msg.ok {
		return nil
	}
	p := planLogos(msg.look, l.sent)
	if p.note {
		ui.SetLogoNote(logoPassthroughNote)
		if !l.noted && m.keys.Settings.ProgramLogos() {
			l.noted = true
			m.AddNotice(logoPassthroughNote)
		}
	} else {
		ui.SetLogoNote("")
	}
	if !p.show {
		l.sendGen++
		m.setLogosReady(false)
		return nil
	}
	if len(p.send) == 0 {
		m.setLogosReady(true)
		return nil
	}
	if l.sending {
		return nil
	}
	l.sending = true
	return m.logoSend(p.send)
}

func (m *Model) logoSend(ids []string) tea.Cmd {
	out, inTmux, gen := m.theme.logos.out, m.theme.logos.inTmux, m.theme.logos.sendGen
	return func() tea.Msg {
		_, err := out.Write(ui.LogoTransmit(inTmux))
		return logoSentMsg{ids: ids, err: err, gen: gen}
	}
}

func (m *Model) logoSentDone(msg logoSentMsg) {
	l := &m.theme.logos
	l.sending = false
	if msg.err != nil || msg.gen != l.sendGen {
		return
	}
	for _, id := range msg.ids {
		l.sent[id] = true
	}
	m.setLogosReady(true)
}

func (m *Model) setLogosReady(on bool) {
	m.theme.logos.ready = on
	ui.SetLogosReady(on)
}
