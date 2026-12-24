package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

const screenAgent = `#!/bin/sh
stty -echo
[ -e "$0.inline" ] || printf '\033[?1049h'
while true; do
  if [ -e "$0.next" ]; then
    mv "$0.next" "$0.shown"
    printf '\033[2J\033[H'
    cat "$0.shown"
  fi
  sleep 0.05
done
`

func resizeScreen(t *testing.T, k programs.Kind) string {
	t.Helper()
	switch k.ID {
	case programs.IDGrok:
		return grokRealScreen(t, "turn-thinking")
	case programs.IDMuse:
		return museScreen(t, "working-120")
	case programs.IDOpenCode:
		b, err := os.ReadFile("testdata/opencode/working2-120.txt")
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	case programs.IDAntigravity:
		return agyWorkingScreen
	case programs.IDCodex:
		return "• Working (12s • esc to interrupt)\n\n› Ask Codex to do anything\n"
	}
	return "✻ Thinking… (12s · esc to interrupt)\n"
}

func narrowed(screen string, width int) string {
	lines := strings.Split(screen, "\n")
	for i, l := range lines {
		for ansi.StringWidth(l) > width {
			r := []rune(l)
			at, longest := -1, 1
			for a := 0; a < len(r); {
				b := a
				for b < len(r) && r[b] == r[a] {
					b++
				}
				if b-a > longest {
					at, longest = a, b-a
				}
				a = b
			}
			if at < 0 {
				at = len(r) - 1
			}
			l = string(append(r[:at:at], r[at+1:]...))
		}
		lines[i] = l
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

type agentScreen struct {
	m     *State
	desk  *tmuxdesk.Desk
	name  string
	pane  string
	draw  func(screen, mark string)
	poll  func(after time.Duration) string
	still func(when string)
	heard func() int
}

func privateTmux(t *testing.T) (socket string, run func(...string) string) {
	t.Helper()
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_PANE", "")
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "grok"), []byte("#!/bin/sh\nexit 3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	_, socket, run = wTmux(t)
	return socket, run
}

func quietAgentOnScreen(t *testing.T, k programs.Kind, name string, first int, socket string, run func(...string) string) *agentScreen {
	t.Helper()
	m, _, alpha, _ := newState(t)
	c := claudecode.New()
	c.Bin = filepath.Join(t.TempDir(), "no-claude")
	m.EnableClaude(c)
	desk := tmuxdesk.New()
	desk.Socket, desk.ClaudeBin = socket, c.Bin
	m.EnableDesk(desk)
	m.SetOutsideOps(t.TempDir(), nil, nil)
	events := 0
	m.AddListener(func(evs []common.AgentEvent) {
		for _, e := range evs {
			if e.Kind == common.EventQuiet {
				events++
			} else {
				t.Errorf("an event no one should hear: %+v", e)
			}
		}
	})
	a := &agentScreen{m: m, desk: desk, name: name, heard: func() int { return events }}

	script := filepath.Join(t.TempDir(), k.Program)
	if err := os.WriteFile(script, []byte(screenAgent), 0o755); err != nil {
		t.Fatal(err)
	}
	if k.IsMuse() || k.ID == programs.IDCodex || k.IsClaudeCode() {
		if err := os.WriteFile(script+".inline", nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	a.draw = func(screen, mark string) {
		t.Helper()
		next := script + ".next"
		if err := os.WriteFile(next+".new", []byte(screen), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(next+".new", next); err != nil {
			t.Fatal(err)
		}
		if a.pane == "" {
			run("new-session", "-d", "-s", name, "-c", alpha.Path, "-x", "120", "-y", "48", script)
			t.Cleanup(func() { run("kill-session", "-t", "="+name) })
			a.pane = run("list-panes", "-t", "="+name+":", "-F", "#{pane_id}")
		}
		for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if _, err := os.Stat(next); err != nil && strings.Contains(run("capture-pane", "-p", "-t", a.pane), mark) {
				return
			}
		}
		t.Fatalf("the pane never showed %q:\n%s", mark, run("capture-pane", "-p", "-t", a.pane))
	}
	a.draw("wide view\n"+strings.TrimRight(resizeScreen(t, k), "\n"), "wide view")
	if k.IsClaudeCode() {
		pid, err := strconv.Atoi(run("list-panes", "-t", "="+name+":", "-F", "#{pane_pid}"))
		if err != nil {
			t.Fatal(err)
		}
		m.agents.Sessions = []claudecode.Session{{ID: "s1", Name: name, Kind: "interactive", PID: pid, State: claudecode.StateWorking, Cwd: alpha.Path, Started: time.Now()}}
	}
	start := time.Now()
	now := start
	m.agents.QuietAfter, m.agents.Now = 20*time.Minute, func() time.Time { return now }
	m.agents.PollCount = first
	a.poll = func(after time.Duration) string {
		t.Helper()
		now = now.Add(after)
		m.agents.Polling = false
		msg, ok := pollMsgOf(m.pollNow())
		if !ok {
			t.Fatal("no poll")
		}
		m.handlePoll(msg)
		for _, r := range m.AgentRows() {
			if r.TmuxName == name {
				return r.State
			}
		}
		t.Fatalf("%s is not on the list: %+v", name, m.AgentRows())
		return ""
	}
	a.still = func(when string) {
		t.Helper()
		s := a.poll(time.Second)
		tr := m.agents.Quiet[name]
		if s != "quiet 23m" || events != 1 || tr == nil || !tr.Changed.Equal(start) {
			t.Errorf("%s: %q, %d events, %+v; want quiet 23m from one spell and one event", when, s, events, tr)
		}
	}
	a.poll(0)
	a.poll(0)
	a.poll(23 * time.Minute)
	if s := a.poll(0); s != "quiet 23m" || events != 1 {
		t.Fatalf("before the resize: %q, %d events", s, events)
	}
	return a
}

func (a *agentScreen) newOutputEndsIt(t *testing.T, screen string) {
	t.Helper()
	a.draw("new output\n"+screen, "new output")
	a.poll(time.Second)
	if s := a.poll(time.Second); s != "working" || a.heard() != 1 {
		t.Errorf("new output left the row at %q, %d events", s, a.heard())
	}
}

func TestAQuietSpellOutlivesAScreenCutByAShrinkThroughThePoll(t *testing.T) {
	socket, run := privateTmux(t)
	cutReads := map[string]CodexState{}
	for _, k := range programs.All() {
		for _, first := range []int{0, 1} {
			t.Run(k.ID+"/"+strconv.Itoa(first), func(t *testing.T) {
				name := k.ID + "-" + strconv.Itoa(first)
				a := quietAgentOnScreen(t, k, name, first, socket, run)
				run("resize-window", "-t", "="+name+":", "-x", "60", "-y", "24")
				codex, openCode, basic := askAllPanes(context.Background(), a.desk, a.m.host.Workspace())
				for _, p := range append(append(codex.Panes, openCode.Panes...), basic.Panes...) {
					if p.Name == name {
						cutReads[k.ID] = p.State
					}
				}
				a.still("the cut screen")
				small := strings.Join(lastLines(strings.Split(narrowed(resizeScreen(t, k), 60), "\n"), 20), "\n")
				a.draw("small view\n"+small, "small view")
				for range 5 {
					a.still("the screen drawn again")
				}
				a.newOutputEndsIt(t, small)
			})
		}
	}
	t.Logf("the cut screens read %v", cutReads)
	for _, id := range []string{programs.IDGrok, programs.IDMuse} {
		if s := cutReads[id]; s == CodexWorking || s == "" {
			t.Errorf("%s's cut screen reads %q: this test proves nothing", id, s)
		}
	}
}

type movingSidebar struct {
	liveSidebar
	shown string
	moved []string
}

func (s *movingSidebar) Origins() map[string]string {
	if s.shown == "" {
		return nil
	}
	return map[string]string{s.shown: "beside"}
}

func (s *movingSidebar) TakeMoved() []string {
	moved := s.moved
	s.moved = nil
	return moved
}

func TestAQuietSpellOutlivesAResizeThereAndBackBetweenTwoPolls(t *testing.T) {
	socket, run := privateTmux(t)
	for _, k := range programs.All() {
		for _, first := range []int{0, 1} {
			for _, how := range []string{"window", "enter"} {
				name := k.ID + "-" + how + "-" + strconv.Itoa(first)
				t.Run(name, func(t *testing.T) {
					a := quietAgentOnScreen(t, k, name, first, socket, run)
					side := &movingSidebar{}
					a.m.UseLiveSidebar(side)
					size := func() string { return run("display-message", "-p", "-t", a.pane, "#{pane_width}x#{pane_height}") }
					before := size()
					run("resize-window", "-t", "="+name+":", "-x", "60", "-y", "24")
					if size() == before {
						t.Fatal("the pane never had another size")
					}
					run("resize-window", "-t", "="+name+":", "-x", "120", "-y", "48")
					if now := size(); now != before {
						t.Fatalf("the pane is %s, was %s", now, before)
					}
					if how == "window" {
						side.shown = a.pane
						a.m.ShownPaneResized()
						side.shown = ""
					} else {
						side.moved = []string{a.pane, a.pane}
					}
					a.draw("half drawn", "half drawn")
					a.still("the screen half drawn at the old size")
					wide := strings.TrimRight(resizeScreen(t, k), "\n")
					a.draw("drawn again\n"+wide, "drawn again")
					for range 5 {
						a.still("the screen drawn again")
					}
					a.newOutputEndsIt(t, wide)
				})
			}
		}
	}
}

func TestAChangedPictureWithNoResizeEndsTheQuietSpellAtOnce(t *testing.T) {
	socket, run := privateTmux(t)
	for _, k := range programs.All() {
		t.Run(k.ID, func(t *testing.T) {
			a := quietAgentOnScreen(t, k, k.ID+"-plain", 0, socket, run)
			a.m.UseLiveSidebar(&movingSidebar{})
			a.m.ShownPaneResized()
			a.newOutputEndsIt(t, strings.TrimRight(resizeScreen(t, k), "\n"))
		})
	}
}
