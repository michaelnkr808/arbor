package app

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type turnClose struct {
	*deskEnv
	name       string
	send       *fakeSend
	work, idle string
	show       func(t *testing.T, screen string)
}

func turnCloseOf(t *testing.T, id, position string) turnClose {
	t.Helper()
	var c turnClose
	switch id {
	case programs.IDClaudeCode:
		e := newCloseEnv(t)
		name := map[string]string{"lead": "boss", "specialist": "spec"}[position]
		return turnClose{deskEnv: e.deskEnv, name: name, send: e.send, work: "working", idle: "idle", show: func(t *testing.T, state string) {
			t.Helper()
			others := map[string]string{"boss": "gone", "spec": "gone", "solo": "gone"}
			others[name] = state
			e.list(others)
			if state == "working" {
				s := working(closeIDs[name], name, e.a.Path)
				s.SessionID = "sess-" + name
				e.listing(s)
			}
			e.poll(t)
			e.afterPoll()
		}}
	case programs.IDCodex:
		e := newCodexCloseEnv(t)
		c = turnClose{deskEnv: e.deskEnv, name: e.name, send: e.send, work: workingScreen, idle: idleScreen, show: e.show}
	case programs.IDOpenCode:
		e := newOCCloseEnv(t)
		c = turnClose{deskEnv: e.deskEnv, name: e.name, send: e.send, work: ocCloseScreen(ocWorkRow, "     Reading a note"), idle: ocCloseScreen(ocIdleRow, "     Noted."), show: e.show}
	case programs.IDGrok:
		e := newGKCloseEnv(t)
		c = turnClose{deskEnv: e.deskEnv, name: e.name, send: e.send, work: gkScreen(t, "turn-thinking"), idle: gkScreen(t, "turn-wrapup-answer"), show: e.show}
	case programs.IDAntigravity:
		e := newAgyCloseEnv(t)
		c = turnClose{deskEnv: e.deskEnv, name: e.name, send: e.send, work: agyWorking, idle: agyIdle, show: e.show}
	case programs.IDMuse:
		e := newMuseCloseEnv(t)
		c = turnClose{deskEnv: e.deskEnv, name: e.name, send: e.send, work: museWorking, idle: museIdle, show: e.show}
	default:
		t.Fatalf("no close of a %s agent in this test", id)
	}
	makePosition(t, c.deskEnv, c.name, position)
	return c
}

func (c turnClose) plan(t *testing.T) {
	t.Helper()
	c.m.agents.PointAgentsAt("head:" + c.a.ID)
	colon(c.m, "close")
	if c.m.closeAll == nil || len(c.m.closeAll.items) != 1 {
		t.Fatalf("no plan of one agent: %+v, notice %q", c.m.closeAll, c.m.notice)
	}
}

func TestABusyLeadIsWaitedFor(t *testing.T) {
	r := newCloseEnv(t)
	r.startProjectClose(t)
	m, bossPane := r.m, r.paneOf("boss")
	r.finishTeam(t, "working")
	if m.closeAll == nil || inList(r.closeTyped(), bossPane) {
		t.Fatalf("the lead reads a member's note: run over %v, typed %v, notice %q", m.closeAll == nil, r.closeTyped(), m.notice)
	}
	if !strings.Contains(m.notice, "waits for boss (working) until ") || !strings.Contains(m.notice, "Esc or :close off ends the wait") {
		t.Errorf("bottom line %q", m.notice)
	}
	if claims, _ := m.ws.CloseClaims(time.Now()); len(claims) != 1 {
		t.Errorf("claims while it waits: %+v", claims)
	}
	if colon(m, "close"); !strings.Contains(m.notice, "is under way") {
		t.Errorf("a second :close: %q", m.notice)
	}
	r.set(t, "boss", "idle")
	if typed := r.closeTyped(); len(typed) != 3 || typed[2] != bossPane {
		t.Fatalf("the lead is at rest: typed %v, notice %q", typed, m.notice)
	}
	r.set(t, "boss", "working")
	r.finish(t, "boss")
	r.list(nil, "boss")
	r.poll(t)
	r.afterPoll()
	if m.closeAll != nil || r.stops != 3 || len(r.starts) != 3 || !strings.HasPrefix(m.notice, "Closed 3 of 3 agents of") {
		t.Errorf("stops %d, starts %v, notice %q", r.stops, r.starts, m.notice)
	}
}

func TestABusyAgentIsWaitedForOnEveryProgram(t *testing.T) {
	for _, position := range []string{"lead", "specialist"} {
		t.Run(position, func(t *testing.T) {
			eachClosingProgram(t, func(t *testing.T, k programs.Kind) {
				for _, at := range []string{"turn", "plan"} {
					t.Run(at, func(t *testing.T) {
						c := turnCloseOf(t, k.ID, position)
						m := c.m
						c.show(t, c.idle)
						if at == "plan" {
							c.show(t, c.work)
						}
						c.plan(t)
						if at == "turn" {
							c.show(t, c.work)
						} else if text := m.closeAllText(100, 40); !strings.Contains(text, "working now, waited for up to 30 minutes") {
							t.Errorf("pane:\n%s", text)
						}
						closeStep(m, pressCmd(m, "y"))
						c.show(t, c.work)
						if m.closeAll == nil || len(c.send.all()) != 0 || !strings.Contains(m.notice, "waits for "+c.name+" (working) until ") {
							t.Fatalf("busy: over %v, typed %v, notice %q", m.closeAll == nil, c.send.all(), m.notice)
						}
						c.show(t, c.idle)
						if m.closeAll == nil || len(c.send.all()) != 1 {
							t.Fatalf("at rest: typed %v, notice %q", c.send.all(), m.notice)
						}
						c.show(t, c.idle)
						if len(c.send.all()) != 1 {
							t.Errorf("typed twice: %v", c.send.all())
						}
					})
				}
			})
		})
	}
}

func TestABusyLeadIsLeftOutInTheEnd(t *testing.T) {
	r := newCloseEnv(t)
	r.startProjectClose(t)
	m := r.m
	r.timers = nil
	r.finishTeam(t, "working")
	for range 3 {
		r.clock.jump(closeTurnWait / 4)
		r.set(t, "boss", "working")
	}
	if m.closeAll == nil {
		t.Fatalf("over before the limit: %q", m.notice)
	}
	r.clock.jump(closeTurnWait/4 + time.Second)
	for _, tm := range r.timers {
		_, cmd := m.Update(tm)
		closeStep(m, cmd)
	}
	if m.closeAll != nil || inList(r.closeTyped(), r.paneOf("boss")) {
		t.Fatalf("no poll came and it waits on: %q", m.notice)
	}
	for _, want := range []string{"Closed 2 of 3 agents of", "; started new: spec, solo", "; not closed: boss (still working 30 minutes after its turn came)"} {
		if !strings.Contains(m.notice, want) {
			t.Errorf("the last line lacks %q: %q", want, m.notice)
		}
	}
	if claims, _ := m.ws.CloseClaims(time.Now()); len(claims) != 0 {
		t.Errorf("claims left: %+v", claims)
	}

	said := m.notice
	pressCmd(m, "j")
	if m.statusMessage() != said {
		t.Errorf("a key right after it took the last line: %q", m.statusMessage())
	}
	r.clock.jump(closeSaidStays + time.Second)
	pressCmd(m, "j")
	if m.statusMessage() == said {
		t.Error("the last line never goes")
	}
	m.openOverlay(ovHome)
	left := "Not closed in " + r.a.Name + ": boss (still working 30 minutes after its turn came)"
	if v, _ := m.homePage(); !inList(v.Notes, left) {
		t.Errorf("Home's notes %q", v.Notes)
	}
	kept := m.home.closeSaid
	pressCmd(m, "j")
	if v, _ := m.homePage(); inList(v.Notes, left) {
		t.Errorf("Home's notes after a key %q", v.Notes)
	}
	m.home.closeSaid = kept
	m.closeMarkClosed(&closeState{})
	if v, _ := m.homePage(); inList(v.Notes, left) {
		t.Errorf("Home's notes after a close of that agent alone %q", v.Notes)
	}
}

func TestALeadDoesNotWaitForAnotherWindowForEver(t *testing.T) {
	r := newCloseEnv(t)
	r.startProjectClose(t)
	m := r.m
	key := workspace.CloseKey(r.a.ID, "other")
	if err := m.ws.ClaimClose(key, workspace.CloseClaim{Token: "1-other-1", Session: "other", Pane: "%999", Until: time.Now().Add(time.Hour)}, time.Now()); err != nil {
		t.Fatal(err)
	}
	r.finishTeam(t, "idle")
	if m.closeAll == nil || !strings.Contains(m.notice, "the lead waits until another window's close") {
		t.Fatalf("over %v, notice %q", m.closeAll == nil, m.notice)
	}
	r.clock.jump(closeTurnWait + time.Second)
	r.set(t, "boss", "idle")
	if m.closeAll != nil || inList(r.closeTyped(), r.paneOf("boss")) || !strings.Contains(m.notice, "not closed: boss") {
		t.Errorf("over %v, typed %v, notice %q", m.closeAll == nil, r.closeTyped(), m.notice)
	}
	if claims, _ := m.ws.CloseClaims(time.Now()); len(claims) != 1 || claims[key].Token == "" {
		t.Errorf("claims %+v", claims)
	}
}

func TestEscEndsTheWaitForABusyLead(t *testing.T) {
	for _, how := range []string{"esc", "off"} {
		r := newCloseEnv(t)
		r.startProjectClose(t)
		m := r.m
		r.finishTeam(t, "working")
		if how == "esc" {
			closeStep(m, pressCmd(m, "esc"))
		} else {
			colon(m, "close off")
		}
		if m.closeAll != nil || !strings.Contains(m.notice, "not started: boss (stopped)") {
			t.Errorf("%s: over %v, notice %q", how, m.closeAll == nil, m.notice)
		}
		r.set(t, "boss", "idle")
		if inList(r.closeTyped(), r.paneOf("boss")) {
			t.Errorf("%s: typed into the lead after it", how)
		}
	}
}

func TestTheLastLineNamesTheSkipped(t *testing.T) {
	r := newCloseEnv(t)
	m := r.m
	r.set(t, "solo", "needs-you")
	m.agents.PointAgentsAt("head:" + r.a.ID)
	colon(m, "close")
	if m.closeAll == nil {
		t.Fatalf("no pane: %q", m.notice)
	}
	closeStep(m, pressCmd(m, "y"))
	for _, it := range m.closeAll.items {
		it.run, it.closed, it.result = &closeState{}, true, ""
	}
	m.closeAllStep()
	if want := "Closed 2 of 3 agents of " + r.a.Name + "; not closed: solo (waiting for you); started new: spec, boss"; m.notice != want {
		t.Errorf("notice %q, want %q", m.notice, want)
	}
	r.clock.jump(closeSaidStays + time.Second)
	pressCmd(m, "j")
	m.openOverlay(ovHome)
	if v, _ := m.homePage(); !inList(v.Notes, "Not closed in "+r.a.Name+": solo (waiting for you)") {
		t.Errorf("Home's notes %q", v.Notes)
	}
}

func TestANarrowLastLineStartsWithWhoWasLeftOut(t *testing.T) {
	for _, skipped := range []bool{false, true} {
		for width := 36; width <= 40; width++ {
			m := newCloseEnv(t).m
			p := m.project.ID
			m.Update(tea.WindowSizeMsg{Width: width, Height: 40})
			var items []*closeItem
			for _, n := range []string{"demo-model", "demo-data", "demo-review"} {
				it := fakeItem(p, n, false, closeNone)
				it.run, it.done, it.closed = &closeState{}, true, true
				items = append(items, it)
			}
			b := &closeBatch{projectID: p, project: "hearing-research", items: items}
			why := "still working 30 minutes after its turn came"
			if skipped {
				b.skipped = []closeSkip{{"demo-planning", why}}
			} else {
				lead := fakeItem(p, "demo-planning", true, closeNone)
				lead.run, lead.done, lead.result = &closeState{}, true, "Not closed: demo-planning: "+why
				b.items = append(b.items, lead)
			}
			m.closeAll = b
			m.closeAllStep()
			if line := bottomLine(m); !strings.HasPrefix(line, "Not closed: demo-planning ("+why+")") {
				t.Errorf("%d columns, skipped %v: %q", width, skipped, line)
			}
		}
	}
}

func TestABusyAgentIsWaitedForWhileClaudesListFails(t *testing.T) {
	eachClosingProgram(t, func(t *testing.T, k programs.Kind) {
		for _, position := range []string{"lead", "specialist"} {
			t.Run(position, func(t *testing.T) {
				c := turnCloseOf(t, k.ID, position)
				m := c.m
				c.show(t, c.idle)
				c.plan(t)
				c.show(t, c.work)
				closeStep(m, pressCmd(m, "y"))
				if m.closeAll == nil || len(c.send.all()) != 0 {
					t.Fatalf("busy: typed %v, notice %q", c.send.all(), m.notice)
				}
				c.claudeEnv.set("agents.fail", "1000000")
				closeAuto = true
				if k.IsClaudeCode() {
					closeStep(m, c.poll(t))
					if len(c.send.all()) != 0 || !strings.Contains(m.notice, closeWaitsList) {
						t.Errorf("typed %v, notice %q", c.send.all(), m.notice)
					}
					return
				}
				setCapture(t, c.idle)
				closeStep(m, c.poll(t))
				closeStep(m, c.poll(t))
				if len(c.send.all()) != 1 {
					t.Errorf("at rest: typed %v, notice %q", c.send.all(), m.notice)
				}
			})
		}
	})
}

func TestTheWaitForABusyAgentLooksOnlyAtTheList(t *testing.T) {
	eachClosingProgram(t, func(t *testing.T, k programs.Kind) {
		for _, position := range []string{"lead", "specialist"} {
			t.Run(position, func(t *testing.T) {
				c := turnCloseOf(t, k.ID, position)
				m := c.m
				commands, files := 0, 0
				t.Cleanup(agentsview.SetBackgroundCommands(func(int) ([]string, error) { commands++; return []string{"go test"}, nil }))
				real := closeCodexFile
				closeCodexFile = func(userHome, id, dir string) string { files++; return real(userHome, id, dir) }
				t.Cleanup(func() { closeCodexFile = real })
				c.show(t, c.idle)
				c.show(t, c.work)
				commands = 0
				c.plan(t)
				closeStep(m, pressCmd(m, "y"))
				c.show(t, c.work)
				files = 0
				for range 5 {
					c.show(t, c.work)
				}
				if m.closeAll == nil || !strings.Contains(m.notice, "waits for "+c.name+" (working)") {
					t.Fatalf("no wait: %q", m.notice)
				}
				if commands != 0 || files != 0 {
					t.Errorf("the wait looked for running commands %d times and for its conversation file %d times", commands, files)
				}
				c.show(t, c.idle)
				if commands == 0 || m.closeAll != nil || len(c.send.all()) != 0 || !strings.Contains(m.notice, "go test") {
					t.Errorf("at rest with a command running: looks %d, typed %v, notice %q", commands, c.send.all(), m.notice)
				}
			})
		}
	})
}

func TestABusyAgentThatCanNeverBeClosedIsSkipped(t *testing.T) {
	r := newCloseEnv(t)
	m := r.m
	r.set(t, "solo", "working")
	m.agents.PointAgentsAt("head:" + r.a.ID)
	solo := 0
	for _, x := range m.agents.RestartRows() {
		if x.ListID == closeIDs["solo"] {
			solo = x.PID
		}
	}
	t.Cleanup(agentsview.SetBackgroundCommands(func(pid int) ([]string, error) {
		if pid == solo {
			return []string{"go test"}, nil
		}
		return nil, nil
	}))
	for i := range m.agents.Inner().Sessions {
		if s := &m.agents.Inner().Sessions[i]; s.ID == closeIDs["solo"] {
			s.SessionID = "sess-solo"
		}
	}
	if colon(m, "close"); m.closeAll == nil || !strings.Contains(m.closeAllText(100, 40), "solo (working now") {
		t.Fatalf("a command of its turn runs: %q", m.notice)
	}
	pressCmd(m, "n")
	t.Cleanup(agentsview.SetBackgroundCommands(func(int) ([]string, error) { return nil, nil }))
	if err := os.Remove(filepath.Join(filepath.Dir(r.transcript), "sess-solo.jsonl")); err != nil {
		t.Fatal(err)
	}
	if colon(m, "close"); m.closeAll == nil {
		t.Fatalf("no pane: %q", m.notice)
	}
	if text := m.closeAllText(100, 40); !strings.Contains(text, "solo: no saved transcript yet") || strings.Contains(text, "solo (working now") {
		t.Errorf("pane:\n%s", text)
	}
}

func TestHomeShowsWhyAnAgentWasLeftOutAt80Columns(t *testing.T) {
	r := newCloseEnv(t)
	r.startProjectClose(t)
	m := r.m
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	r.send.fail = errInputNotEmpty
	r.finishTeam(t, "idle")
	if m.closeAll != nil {
		t.Fatalf("not over: %q", m.notice)
	}
	m.home.closeSaid.leftOut = strings.ReplaceAll(m.home.closeSaid.leftOut, "boss (", "brisk-oak-the-planning-lead (")
	r.clock.jump(closeSaidStays + time.Second)
	pressCmd(m, "j")
	m.openOverlay(ovHome)
	shown := strings.Join(strings.Fields(ansi.Strip(m.View())), " ")
	if want := "Not closed in " + r.a.Name + ": brisk-oak-the-planning-lead (its input box has text in it)"; !strings.Contains(shown, want) {
		t.Errorf("Home lacks %q:\n%s", want, ansi.Strip(m.View()))
	}
}

func TestTheNextStartSaysWhoAKilledCloseLeftOpen(t *testing.T) {
	gone := exec.Command("true")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	for _, killed := range []bool{true, false} {
		r := newCloseEnv(t)
		r.startProjectClose(t)
		m := r.m
		r.finishTeam(t, "working")
		claims, err := m.ws.CloseClaims(time.Now())
		key := workspace.CloseKey(r.a.ID, "boss")
		c, held := claims[key]
		if err != nil || !held || len(claims) != 1 {
			t.Fatalf("claims %+v %v", claims, err)
		}
		m.keeper().shutdown()
		m.closeAll, m.claimKeeper, m.startNotice = nil, nil, ""
		if killed {
			if err := m.ws.ReleaseClose(key, c.Token, time.Now()); err != nil {
				t.Fatal(err)
			}
			c.Token = strconv.Itoa(gone.Process.Pid) + "-killed-1"
			if err := m.ws.ClaimClose(key, c, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
		feed(m, m.closeLeftLook())
		want := ""
		if killed {
			want = "Arbor was cut off during a close in " + r.a.Name + "; not closed: boss (:close again)"
		}
		if m.startNotice != want {
			t.Errorf("killed %v: %q, want %q", killed, m.startNotice, want)
		}
		if left, _ := m.ws.CloseClaims(time.Now()); len(left) == 0 != killed {
			t.Errorf("killed %v: claims %+v", killed, left)
		}
		m.startNotice, m.claimKeeper = "", nil
		if feed(m, m.closeLeftLook()); m.startNotice != "" {
			t.Errorf("told twice: %q", m.startNotice)
		}
	}
}

func TestTheJournalSpeaksFirstAboutAKilledClose(t *testing.T) {
	gone := exec.Command("true")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	was := closeCutEvery
	closeCutEvery = 0
	t.Cleanup(func() { closeCutEvery = was })
	for _, moved := range []bool{false, true} {
		r := newCloseEnv(t)
		m := r.m
		r.ask(t, "boss")
		r.set(t, "boss", "working")
		r.finish(t, "boss")
		if len(r.starts) != 1 || m.closing.phase != closeGreeting {
			t.Fatalf("starts %v, phase %v, notice %q", r.starts, m.closing.phase, m.notice)
		}
		r.list(nil, "boss")
		r.poll(t)
		m.keeper().shutdown()
		m.closing, m.claimKeeper, m.startNotice = closeState{}, nil, ""
		key, token := workspace.CloseKey(r.a.ID, "boss"), strconv.Itoa(gone.Process.Pid)+"-killed-1"
		claims, err := m.ws.CloseClaims(time.Now())
		c, held := claims[key]
		if err != nil || !held {
			t.Fatalf("claims %+v %v", claims, err)
		}
		if err := m.ws.ReleaseClose(key, c.Token, time.Now()); err != nil {
			t.Fatal(err)
		}
		c.Token, c.Pane, c.Until = token, r.paneOfNew("boss"), time.Now().Add(-time.Second)
		if err := m.ws.ClaimClose(key, c, time.Now()); err != nil {
			t.Fatal(err)
		}
		if err := m.ws.ChangeCloseJournal(func(all map[string]workspace.CloseJournalEntry) error {
			e := all[key]
			e.Token = token
			if moved {
				e.NewID = "sess-other"
			}
			all[key] = e
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			for _, next := range feed(m, m.closeCutLook()) {
				messages(next)
			}
			feed(m, m.closeLeftLook())
		}
		if said := strings.Contains(m.startNotice, "it runs as a new conversation now"); said == moved {
			t.Errorf("moved %v: the journal's line: %q", moved, m.startNotice)
		}
		if strings.Contains(m.startNotice, "not closed") {
			t.Errorf("moved %v: it was closed: %q", moved, m.startNotice)
		}
		if left, _ := m.ws.CloseClaims(time.Time{}); len(left) != 0 {
			t.Errorf("moved %v: claims %+v", moved, left)
		}
		if all, err := m.ws.CloseJournal(); err != nil || len(all) != 0 {
			t.Errorf("moved %v: journal %+v %v", moved, all, err)
		}
	}
}

func (r *closeEnv) paneOfNew(name string) string {
	for _, x := range r.m.agents.RestartRows() {
		if x.Name == name && !x.NodeRow {
			return x.Pane
		}
	}
	return ""
}

func TestALeadThatAsksIsNotWaitedFor(t *testing.T) {
	r := newCloseEnv(t)
	r.startProjectClose(t)
	r.finishTeam(t, "working")
	r.set(t, "boss", "needs-you")
	if r.m.closeAll != nil || !strings.Contains(r.m.notice, "not closed: boss (waiting for you)") {
		t.Errorf("over %v, notice %q", r.m.closeAll == nil, r.m.notice)
	}
}

func TestAnAgentThatStartsToWorkAtTheTyping(t *testing.T) {
	for _, why := range []string{tmuxdesk.WorkingWhy + tmuxdesk.WorkingAdvice, tmuxdesk.OpenCodeWorkingWhy, tmuxdesk.GrokWorkingWhy} {
		r := newCloseEnv(t)
		r.startProjectClose(t)
		m := r.m
		r.send.fail = errors.New(why)
		r.finishTeam(t, "idle")
		if m.closeAll == nil || !strings.Contains(m.notice, "waits for boss (working)") {
			t.Fatalf("%s: over %v, notice %q", why, m.closeAll == nil, m.notice)
		}
		if all, err := m.ws.CloseJournal(); err != nil || len(all) != 0 {
			t.Errorf("the journal says something was typed: %+v %v", all, err)
		}
		r.send.fail = nil
		r.set(t, "boss", "idle")
		if inList(r.closeTyped(), r.paneOf("boss")) {
			t.Error("tried again at once")
		}
		r.clock.jump(closeTypeRetry)
		r.set(t, "boss", "idle")
		if typed := r.closeTyped(); len(typed) != 3 || typed[2] != r.paneOf("boss") {
			t.Errorf("%s: typed %v, notice %q", why, typed, m.notice)
		}
	}
	for _, err := range []error{nil, errors.New("tmux is gone"), errors.Join(errors.New(tmuxdesk.WorkingWhy), tmuxdesk.ErrPasteTried)} {
		if closeAtWorkErr(err) {
			t.Errorf("%v counts as working", err)
		}
	}
}

func TestTheWaitsOfATurnDoNotStartOver(t *testing.T) {
	c := newCodexCloseEnv(t)
	m, clock := c.m, withClock(c.m)
	screen := newCaptures(t, c.desk)
	turn := turnClose{deskEnv: c.deskEnv, name: c.name, send: c.send}
	turn.plan(t)
	c.show(t, workingScreen)
	closeStep(m, pressCmd(m, "y"))
	for i := 0; m.closeAll != nil; i++ {
		if i > 200 {
			t.Fatalf("it waits for ever: %q", m.notice)
		}
		clock.jump(closeScreenWait / 2)
		screen.fail(i%2 == 0)
		c.show(t, workingScreen)
	}
	if len(c.send.all()) != 0 || !strings.Contains(m.notice, "not closed: "+c.name) {
		t.Errorf("typed %v, notice %q", c.send.all(), m.notice)
	}
}
