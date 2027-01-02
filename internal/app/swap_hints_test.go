package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
)

func TestTheRightPaneOffersOnlyTheSwapWhileARowIsPickedUp(t *testing.T) {
	for what, stand := range map[string]func(*keyScene){
		"an agent":           func(sc *keyScene) { sc.onRow(t, "term") },
		"an agent that asks": func(sc *keyScene) { sc.onRow(t, "needy") },
		"a worker":           func(sc *keyScene) { sc.openCrews(t); sc.onWorker(t, "ag000001", "second") },
		"a project": func(sc *keyScene) {
			sc.pointAgents(t, "heading", func(r agentsview.Row) bool { return r.Head && r.ProjectID == sc.b.ID })
			sc.m.View()
		},
	} {
		sc := listScene(t)
		m := sc.m
		stand(sc)
		press(m, "s")
		if !m.listPicked() {
			t.Fatalf("%s: not picked up: %q", what, m.notice)
		}
		screen := oneScreenText(m)
		for _, untrue := range []string{"↵ open it", "open the agent under the cursor", "jump to the next agent", "start a new agent", "opens Home", "Press e"} {
			if strings.Contains(screen, untrue) {
				t.Errorf("%s picked up, and the screen says %q:\n%s", what, untrue, screen)
			}
		}
		if strings.Count(screen, "↵ swap") != 2 {
			t.Errorf("%s: the right pane does not say what Enter does:\n%s", what, screen)
		}
		press(m, "esc")
		if strings.Contains(oneScreenText(m), "↵ swap") {
			t.Errorf("%s: the swap is still offered after Esc", what)
		}
	}
}

func TestTheSwapIsNoLongerOfferedOnceThePickedUpRowIsGone(t *testing.T) {
	sc := listScene(t)
	m := sc.m
	sc.poll(t)
	sc.onRow(t, "needy")
	press(m, "s")
	sc.listing(working("ag000001", "bg-one", sc.a.Path), interactive("i0000001", "one", sc.a.Path, 500, "working", "busy"), interactive("i0000008", "term", sc.a.Path, 900, "working", "busy"))
	for range 4 {
		sc.poll(t)
	}
	m.notice = ""
	screen := oneScreenText(m)
	if strings.Contains(screen, "↵ swap") || strings.Contains(screen, "Esc put it back") || strings.Contains(screen, "↵ open it") {
		t.Errorf("needy is gone, and the swap is still offered:\n%s", screen)
	}
	if b := bottomLine(m); !strings.Contains(b, "The row you picked up is not in the list any more") {
		t.Errorf("the bottom line says %q", b)
	}
	before, pick := listNames(m, sc.a.ID), m.one.pick
	for _, k := range []string{"x", "esc", ":", "?"} {
		m.one.pick = pick
		press(m, k)
		if m.listPicked() || m.oneOverlayOpen() || m.line.open() || !strings.Contains(m.notice, listPickGone) {
			t.Errorf("%q after needy went: picked %v, notice %q", k, m.listPicked(), m.notice)
		}
	}
	m.one.pick = pick
	press(m, "enter")
	if m.listPicked() || m.agents.IsShown() || !slices.Equal(listNames(m, sc.a.ID), before) {
		t.Errorf("Enter after needy went: picked %v, shown %v, notice %q", m.listPicked(), m.agents.IsShown(), m.notice)
	}
}

func TestTheSwapIsNoLongerOfferedOnceThePickedUpProjectIsGone(t *testing.T) {
	sc := listScene(t)
	m := sc.m
	sc.pointAgents(t, "heading", func(r agentsview.Row) bool { return r.Head && r.ProjectID == sc.b.ID })
	m.View()
	press(m, "s")
	if !m.listPicked() {
		t.Fatalf("not picked up: %q", m.notice)
	}
	m.one.pick.key, m.one.pick.names = "head:gone", []string{"gone"}
	if b := bottomLine(m); strings.Contains(b, "swap") || !strings.Contains(b, "is not in the list any more") {
		t.Errorf("the bottom line says %q", b)
	}
}

func TestTheSwapIsNoLongerOfferedOnceThePickedUpBoxIsGone(t *testing.T) {
	sc := listScene(t)
	m := sc.m
	openPipelinePage(t, m)
	flowTeamBox(t, m, "needy")
	press(m, "s")
	if m.pipe.pick == "" {
		t.Fatalf("no box picked up: %q", m.notice)
	}
	m.pipe.pick = "claude:gone"
	screen := oneScreenText(m)
	if strings.Contains(screen, "↵ swap") || strings.Contains(screen, "Esc put it back") {
		t.Errorf("the box is gone, and the swap is still offered:\n%s", screen)
	}
	if b := bottomLine(m); !strings.Contains(b, "The box you picked up is not on the diagram any more") {
		t.Errorf("the bottom line says %q", b)
	}
}
