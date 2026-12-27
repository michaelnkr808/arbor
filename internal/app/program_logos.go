package app

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/ui"
)

const (
	logoLookEvery   = 4 * time.Second
	logoLookShowing = 2 * time.Second
)

const (
	logoPassthroughNote = "set -g allow-passthrough on in tmux shows each program's logo as its mark (Arbor could not turn it on for its own pane)"
	logoOwnOffNote      = "set -p allow-passthrough on in Arbor's tmux pane shows each program's logo as its mark (it is off on that pane, and Arbor leaves your choice alone)"
	logoOldTmuxNote     = "logos in tmux need 3.3 or later"
)

const (
	logoOption  = "allow-passthrough"
	logoMark    = "@arbor-passthrough"
	logoTimeout = 2 * time.Second
)

type logoClient struct {
	id    string
	kitty bool
}

type logoLook struct {
	passthrough string
	inherited   bool
	own         bool
	refused     bool
	hidden      bool
	viewers     []logoClient
	reach       []logoClient
}

type logoPlan struct {
	show bool
	send []string
	note bool
	open bool
}

type logoLookMsg struct {
	look    logoLook
	ok      bool
	gen     int
	asked   bool
	refused bool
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
	door    *logoDoor
	refused bool
	back    bool
	page    bool
	missed  bool
}

type logoDoor struct {
	pane   string
	wanted atomic.Bool
	mu     sync.Mutex
	shut   bool
}

func (d *logoDoor) open() (logoLook, bool, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.shut || !d.wanted.Load() {
		return logoLook{}, false, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), logoTimeout)
	defer cancel()
	out, err := logoTmux(ctx, append([]string{
		"set-option", "-p", "-o", "-t", d.pane, logoOption, "on", ";",
		"set-option", "-p", "-t", d.pane, logoMark, "1", ";",
	}, logoLookArgs(d.pane)...)...)
	switch {
	case err == nil:
		look, ok := parseLogoLook(out)
		return look, ok, ok && !look.passes()
	case tmuxAnswered(err):
		look, ok := readLogoLook(d.pane)
		return look, ok, ok && !look.passes()
	}
	return logoLook{}, false, false
}

func tmuxAnswered(err error) bool {
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() <= 0 {
		return false
	}
	said := string(exit.Stderr)
	return !strings.Contains(said, "no server running") && !strings.Contains(said, "error connecting to")
}

func (d *logoDoor) giveBack() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.takeBack()
}

func (d *logoDoor) end() {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.shut {
		return
	}
	d.shut = true
	d.takeBack()
}

func (d *logoDoor) takeBack() {
	ctx, cancel := context.WithTimeout(context.Background(), logoTimeout)
	defer cancel()
	_, _ = logoTmux(ctx,
		"if-shell", "-F", "-t", d.pane, "#{&&:#{"+logoMark+"},#{==:#{"+logoOption+"},on}}",
		"set-option -p -u -t "+d.pane+" "+logoOption, ";",
		"set-option", "-p", "-q", "-u", "-t", d.pane, logoMark)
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
	if inTmux && pane != "" {
		m.theme.logos.door = &logoDoor{pane: pane}
	}
}

func (m *Model) StopLogos() { m.theme.logos.door.end() }

func (m *Model) logoGiveBack() tea.Cmd {
	l := &m.theme.logos
	if l.door == nil {
		return nil
	}
	want := m.keys.Settings.ProgramLogos()
	l.door.wanted.Store(want)
	if want || l.back {
		l.back = !want
		return nil
	}
	l.back = true
	door := l.door
	return func() tea.Msg {
		door.giveBack()
		return nil
	}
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
	return tea.Batch(m.logoResume(), m.logoPeek())
}

func (m *Model) logoInTmux() bool {
	l := &m.theme.logos
	return l.out != nil && l.inTmux && l.pane != ""
}

func (m *Model) logoWatching() bool {
	return m.logoInTmux() && m.keys.Settings.ProgramLogos()
}

func (m *Model) logoPeek() tea.Cmd {
	l := &m.theme.logos
	if !m.logoInTmux() || m.logoWatching() {
		return nil
	}
	l.lookGen++
	return logoLookCmd(l.pane, 0, l.lookGen)
}

func (m *Model) logoPage() tea.Cmd {
	l := &m.theme.logos
	if !l.page {
		return nil
	}
	l.page = false
	return m.logoPeek()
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
	first := tea.Batch(m.logoGiveBack(), m.logoPage())
	if first != nil || m.theme.logos.looking {
		return first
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
	switch {
	case l.missed:
		every = 2 * logoLookEvery
	case l.ready:
		every = logoLookShowing
	}
	return logoLookCmd(l.pane, every, l.lookGen)
}

func (m *Model) logoSizeKick(msg tea.Msg) tea.Cmd {
	if _, ok := msg.(tea.WindowSizeMsg); !ok {
		return nil
	}
	return tea.Batch(m.logoKick(), m.logoPeek())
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
	ctx, cancel := context.WithTimeout(context.Background(), logoTimeout)
	defer cancel()
	out, err := logoTmux(ctx, logoLookArgs(pane)...)
	if err != nil {
		return logoLook{}, false
	}
	return parseLogoLook(out)
}

func logoLookArgs(pane string) []string {
	return []string{
		"display-message", "-p", "-t", pane, "own\t#{window_id}\t#{window_zoomed_flag}\t#{pane_active}", ";",
		"list-windows", "-a", "-F", "link\t#{session_id}\t#{window_id}", ";",
		"list-clients", "-F", "client\t#{client_pid}\t#{client_termname}\t#{window_id}\t#{session_id}", ";",
		"show-options", "-pqA", "-t", pane, logoOption, ";",
		"if-shell", "-F", "-t", pane, "#{&&:#{" + logoMark + "},#{==:#{" + logoOption + "},off}}",
		"set-option -p -q -u -t " + pane + " " + logoMark,
	}
}

func parseLogoLook(out string) (logoLook, bool) {
	var own string
	var pass logoLook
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
		case pass.passthrough == "" && strings.TrimSpace(line) != "":
			w := strings.Fields(line)
			pass.passthrough = strings.TrimSuffix(w[len(w)-1], "*")
			pass.inherited = w[0] == logoOption+"*"
			pass.own = w[0] == logoOption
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
	look := pass
	look.hidden = hidden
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

func (k logoLook) passes() bool { return k.passthrough == "on" || k.passthrough == "all" }

func planLogos(look logoLook, sent map[string]bool) logoPlan {
	if !look.passes() {
		kitty := len(look.viewers) > 0 && allKitty(look.viewers)
		if look.inherited && !look.refused {
			return logoPlan{open: kitty && !look.hidden}
		}
		return logoPlan{note: kitty}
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

func (m *Model) logoPlanned(look logoLook) (logoPlan, string) {
	l := &m.theme.logos
	look.refused = l.refused
	p := planLogos(look, l.sent)
	switch {
	case !p.note:
		return p, ""
	case look.passthrough == "":
		return p, logoOldTmuxNote
	case look.own:
		return p, logoOwnOffNote
	}
	return p, logoPassthroughNote
}

func (m *Model) logoQuiet(msg logoLookMsg) bool {
	l := &m.theme.logos
	if msg.refused && !l.refused {
		return false
	}
	if msg.gen != l.lookGen || !msg.ok {
		return true
	}
	if !m.logoWatching() {
		return false
	}
	p, note := m.logoPlanned(msg.look)
	return !p.open && p.show == l.ready && len(p.send) == 0 && note == ui.LogoNote() && (!p.note || l.noted)
}

func (m *Model) logoQuietNext(msg logoLookMsg) tea.Cmd {
	if msg.gen != m.theme.logos.lookGen {
		return nil
	}
	m.theme.logos.missed = msg.asked && !msg.ok
	return m.logoNext()
}

func (m *Model) logoLooked(msg logoLookMsg) tea.Cmd {
	l := &m.theme.logos
	l.refused = l.refused || msg.refused
	if msg.gen != l.lookGen {
		return nil
	}
	l.missed = msg.asked && !msg.ok
	if !m.logoWatching() {
		m.logoOffer(msg)
		return m.logoNext()
	}
	if p, _ := m.logoPlanned(msg.look); msg.ok && p.open && !msg.asked {
		return logoOpenCmd(l.door, msg.gen)
	}
	send := m.logoApply(msg)
	return tea.Batch(m.logoNext(), send)
}

func (m *Model) logoOffer(msg logoLookMsg) {
	if !msg.ok {
		return
	}
	p, note := m.logoPlanned(msg.look)
	ui.SetLogoNote(note)
	m.setLogosReady(false)
	if p.show || p.open {
		ui.OfferLogos()
	}
}

func logoOpenCmd(door *logoDoor, gen int) tea.Cmd {
	return func() tea.Msg {
		look, ok, refused := door.open()
		return logoLookMsg{look: look, ok: ok, gen: gen, asked: true, refused: refused}
	}
}

func (m *Model) logoApply(msg logoLookMsg) tea.Cmd {
	l := &m.theme.logos
	if !msg.ok {
		return nil
	}
	p, note := m.logoPlanned(msg.look)
	ui.SetLogoNote(note)
	if p.note && !l.noted && m.keys.Settings.ProgramLogos() {
		l.noted = true
		m.AddNotice(note)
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
