package app

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/settingsview"
)

func farClose(t *testing.T, r *closeEnv, name string) (key string, typing tea.Cmd) {
	t.Helper()
	key, pane := closeTarget(t, r.m, name)
	if err := RequestRemoteClose(r.m.ws.Home(), pane, key, "t", time.Now()); err != nil {
		t.Fatal(err)
	}
	typing = tea.Batch(feed(r.m, r.m.remoteCloseLook(time.Now()))...)
	if said, done, ok := RemoteCloseAnswer(r.m.ws.Home(), pane, "t"); !ok || !done || r.m.closing.phase != closeTyping {
		t.Fatalf("the answer: %q, done %v, answered %v, phase %v", said, done, ok, r.m.closing.phase)
	}
	return key, typing
}

func overPipeline(name string, h keyHolder, is func(m *Model) bool, keys ...string) readPage {
	return readPage{name, h, func(t *testing.T, m *Model) {
		feed(m, m.openOverlay(ovPipeline))
		m.View()
		diaChoose(t, m, "spec")
		for _, k := range keys {
			feed(m, pressCmd(m, k))
			m.View()
		}
		if !is(m) {
			t.Fatalf("%s is not open: %v, notice %q", name, holdersOf(m), m.notice)
		}
	}}
}

func pagesWithKeys() []readPage {
	return append([]readPage{
		overPipeline("one box of the pipeline", holdPipeline, func(m *Model) bool { return m.pipe.whole.id != "" }, " "),
		overPipeline("the key list over the pipeline", holdHelp, func(m *Model) bool { return m.helpOpen }, "?"),
		overPipeline("the : line over the pipeline", holdLine, func(m *Model) bool { return m.line.open() }, ":"),
	}, readPages...)
}

func TestThePageKeepsItsKeysWhileAnotherComputersCloseRunsBehindIt(t *testing.T) {
	for _, p := range pagesWithKeys() {
		t.Run(p.name, func(t *testing.T) {
			r := newCloseEnv(t)
			m := r.m
			selectAgent(t, m, "solo")
			pageOf(ovHome, holdHome).opened(t, m)
			key, typing := farClose(t, r, "spec")
			keysOnThePage := func(phase closePhase) {
				t.Helper()
				m.closeOverlay()
				p.open(t, m)
				m.View()
				if !m.holds(p.holds) {
					t.Fatalf("phase %v: %v open, notice %q", phase, holdersOf(m), m.notice)
				}
				m.closing.phase = phase
				going := func(after string) {
					t.Helper()
					if m.closing.phase != phase || m.closing.key != key || strings.Contains(m.notice, "cancelled") {
						t.Fatalf("phase %v, after %q: phase %v, key %q, notice %q", phase, after, m.closing.phase, m.closing.key, m.notice)
					}
				}
				for _, k := range []string{"j", "k", "G", "g", "down", "up"} {
					feed(m, pressCmd(m, k))
					m.View()
					going(k)
				}
				for i := 0; i < 4 && (m.one.overlay != ovNone || m.helpOpen || m.line.open()); i++ {
					feed(m, pressCmd(m, "esc"))
					m.View()
					going("esc")
				}
				if m.one.overlay != ovNone || m.helpOpen || m.line.open() {
					t.Fatalf("phase %v: Esc did not leave: %v", phase, holdersOf(m))
				}
			}
			keysOnThePage(closeTyping)
			closeStep(m, typing)
			if m.closing.phase != closeWaiting {
				t.Fatalf("the typing was stopped: phase %v, notice %q", m.closing.phase, m.notice)
			}
			r.set(t, "spec", "working")
			if !m.closing.seen {
				t.Fatal("the agent was not seen working")
			}
			for _, phase := range []closePhase{closeStopping, closeStarting, closeGreeting, closeWaiting} {
				keysOnThePage(phase)
			}
			r.finish(t, "spec")
			if len(r.starts) != 1 || !strings.HasSuffix(r.starts[0], " spec") || m.closing.phase != closeNone {
				t.Fatalf("starts %q, phase %v, notice %q", r.starts, m.closing.phase, m.notice)
			}
		})
	}
}

func TestAnotherComputersCloseSaysHowToCancelItAndThatWorks(t *testing.T) {
	for _, onPage := range []bool{true, false} {
		r := newCloseEnv(t)
		m := r.m
		if onPage {
			pageOf(ovPipeline, holdPipeline).opened(t, m)
		}
		_, typing := farClose(t, r, "spec")
		closeStep(m, typing)
		if !strings.Contains(m.notice, ":close off cancels") || strings.Contains(m.notice, "Esc") == onPage {
			t.Errorf("on a page %v: notice %q", onPage, m.notice)
		}
		if onPage {
			closeStep(m, command(m, "close off"))
		} else {
			closeStep(m, pressCmd(m, "esc"))
		}
		if m.closing.phase != closeNone || m.notice != "Close of spec cancelled; nothing was restarted" {
			t.Errorf("on a page %v: phase %v, notice %q", onPage, m.closing.phase, m.notice)
		}
	}
}

func TestACloseBegunHereBeforeThePageKeepsItsEsc(t *testing.T) {
	for _, p := range readPages {
		t.Run(p.name, func(t *testing.T) {
			r := newCloseEnv(t)
			m := r.m
			r.ask(t, "spec")
			if m.closing.phase != closeWaiting {
				t.Fatalf("no close waits: phase %v, notice %q", m.closing.phase, m.notice)
			}
			p.opened(t, m)
			closeStep(m, pressCmd(m, "esc"))
			if cancels := p.holds == holdPipeline; cancels != (m.closing.phase == closeNone) || cancels != m.holds(p.holds) {
				t.Errorf("after Esc: phase %v, still open %v, notice %q", m.closing.phase, m.holds(p.holds), m.notice)
			}
		})
	}
}

func TestAListOrFormOfSettingsStopsAnotherComputersStart(t *testing.T) {
	for _, c := range []struct {
		name, want string
		open       func(t *testing.T) *Model
	}{
		{"where a server goes", "a list or form of Settings", func(t *testing.T) *Model {
			m, _ := mcpQuestion("Remove gh", "d")(t)
			feed(m, pressCmd(m, "esc"))
			m.View()
			if m.keys.CapturesKeys() || m.remoteHeldWhy() != "" {
				t.Fatalf("the list of servers stops it: %q", m.remoteHeldWhy())
			}
			feed(m, pressCmd(m, "w"))
			return m
		}},
		{"an identity's form", "a list or form of Identities", func(t *testing.T) *Model {
			m := rolesEnv(t).m
			pressAll(m, "n", "1")
			typeText(m, "Fresh")
			pressCmd(m, "enter")
			if m.keys.RoleMode() != settingsview.RoleForm {
				t.Fatalf("mode %v", m.keys.RoleMode())
			}
			return m
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := c.open(t)
			m.View()
			if !m.keys.CapturesKeys() || m.keys.QuestionOpen() || m.keys.TypesText() {
				t.Fatalf("no list or form is open: notice %q\n%s", m.notice, pageText(m))
			}
			want := "Arbor there has " + c.want + " open; try again once it is closed"
			_, answer := farStart(t, m, machines.ActRequest{Act: machines.ActStart, ID: "head:x"})
			if res, final, ok := answer(); !ok || !final || res.Done || res.Said != want {
				t.Errorf("a start: %+v, final %v, answered %v", res, final, ok)
			}
			m.remoteCloseRun(remoteCloseMsg{home: m.ws.Home(), req: remoteCloseRequest{At: time.Now(), Pane: "%9", ID: "x", Token: "t"}})
			if said, done, ok := RemoteCloseAnswer(m.ws.Home(), "%9", "t"); !ok || done || said != want {
				t.Errorf("a close: %q, done %v, answered %v", said, done, ok)
			}
		})
	}
}
