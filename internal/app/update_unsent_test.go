package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestAReopenFilesWhatIsNotSentAndSaysWhereAsQDoes(t *testing.T) {
	eachProgram(t, func(t *testing.T, k programs.Kind) {
		s := newQuitScene(t, k, "half a tho")
		inPlace(s.m)
		if cmd := s.m.updateAnswer(true); cmd != nil || s.m.Reopen() || !s.m.home.update.asks {
			t.Fatalf("reopened %v with text not sent: %q", s.m.Reopen(), s.m.home.update.why)
		}
		if got := undelivered(t, s.m); len(got) != 1 || !strings.Contains(got[0], "half a tho") {
			t.Fatalf("files %q", got)
		}
		path := ""
		for _, p := range s.m.quitFiled {
			path = p
		}
		if want := "Your message to " + s.name + " is not sent; its text is in " + path + "."; s.m.home.update.why != want {
			t.Errorf("said %q, want %q", s.m.home.update.why, want)
		}
		if v := strings.Join(strings.Fields(s.m.View()), ""); !strings.Contains(v, filepath.Base(path)) || !strings.Contains(v, "yreopensArborwithit") {
			t.Errorf("Home does not say where, or what y does:\n%s", s.m.View())
		}
		if cmd := s.m.updateAnswer(true); cmd == nil || !s.m.Reopen() {
			t.Fatalf("the second y did not reopen: %q", s.m.home.update.why)
		}
		s.m.Shutdown()
		if got := undelivered(t, s.m); len(got) != 1 {
			t.Errorf("after the reopen: files %q", got)
		}
		if next := nextStart(t, s.m); next.startNotice != "Text you hadn't sent (to "+s.name+") is in "+next.wholePath(path) {
			t.Errorf("the reopened Arbor says %q", next.startNotice)
		}
	})
}

func TestAReopenFilesDiffNotesToo(t *testing.T) {
	eachProgram(t, func(t *testing.T, k programs.Kind) {
		e := newDiffEnv(t)
		notesOnTwoPlaces(t, e)
		e.node.AgentRuntime = k.Runtime
		inPlace(e.m)
		if cmd := e.m.updateAnswer(true); cmd != nil || e.m.Reopen() || !strings.HasPrefix(e.m.home.update.why, "Your 2 diff notes for arbor-live-one are not sent; their text is in ") {
			t.Fatalf("reopened %v: %q", e.m.Reopen(), e.m.home.update.why)
		}
		if cmd := e.m.updateAnswer(true); cmd == nil || !e.m.Reopen() {
			t.Fatalf("the second y did not reopen: %q", e.m.home.update.why)
		}
		e.m.Shutdown()
		if got := undelivered(t, e.m); len(got) != 1 || !strings.Contains(got[0], "say why this file is new") || !strings.Contains(got[0], "keep it lowercase") {
			t.Errorf("files %q", got)
		}
	})
}

func TestLeavingTheReopenKeepsTheTextWhereItWas(t *testing.T) {
	for what, leave := range map[string]func(m *Model){
		"n":              func(m *Model) { m.updateAnswer(false) },
		"away from Home": func(m *Model) { m.closeOverlay(); m.updateWait(false) },
	} {
		t.Run(what, func(t *testing.T) {
			g := newGuardScene(t, false)
			stubAct(t, refusedThere("the screen changed"))
			g.replyTo(t, alphaRow, "for alpha")
			inPlace(g.m)
			g.m.updateAnswer(true)
			if got := undelivered(t, g.m); len(got) != 1 {
				t.Fatalf("files %q", got)
			}
			leave(g.m)
			if got := undelivered(t, g.m); len(got) != 0 || len(g.m.remote.drafts) != 1 || g.m.home.update.waits || g.m.Reopen() {
				t.Errorf("files %q, %d drafts, waits %v", got, len(g.m.remote.drafts), g.m.home.update.waits)
			}
		})
	}
}

func TestAYTypedBeforeWhatIsNotSentIsReadDoesNotCount(t *testing.T) {
	e := newUpdateEnv(t, 80)
	e.tick()
	e.wait()
	e.m.agents.Inner().Answer.Busy = true
	feed(e.m, e.key("y"))
	e.m.agents.Inner().Answer.Busy = false
	e.m.remote.drafts = []remoteDraft{{who: alphaThere, name: "alpha", text: "go on"}}
	e.hold("")
	e.shows("Your message to alpha on studio is not sent")
	if e.key("y"); e.m.Reopen() {
		t.Fatal("a y at once reopened")
	}
	assertFits(t, e.m.View(), 80, 40)
	e.wait()
	if cmd := e.key("y"); !e.m.Reopen() || !isQuit(cmd) {
		t.Errorf("y did not reopen: %q, notice %q", e.m.home.update.why, e.m.notice)
	}
	if left, _ := os.ReadDir(filepath.Join(e.m.ws.Home(), "undelivered")); len(left) != 1 {
		t.Errorf("files %v", left)
	}
}

func TestTheReopenedArborShowsTheWholePathBesideItsUpdateLine(t *testing.T) {
	for _, width := range []int{60, 80, 120} {
		g := newGuardScene(t, false)
		stubAct(t, refusedThere("the screen changed"))
		g.replyTo(t, alphaRow, "for alpha")
		inPlace(g.m)
		g.m.updateAnswer(true)
		g.m.updateAnswer(true)
		g.m.Shutdown()
		next := newTestModel(t)
		next.ws, next.userHome = g.m.ws, filepath.Dir(g.m.ws.Home())
		next.AddNotice("Updated to Arbor 0.2.0. Quit and reopen other Arbor windows to bring them along; on another computer, update Arbor there too")
		next.unsentStart()
		next.openOverlay(ovHome)
		next.Update(windowSize(width, 30))
		s := strings.Join(strings.Fields(ansi.Strip(next.View())), "")
		for _, path := range g.m.quitFiled {
			if !strings.Contains(s, strings.Join(strings.Fields(next.wholePath(path)), "")) || !strings.Contains(s, "UpdatedtoArbor0.2.0") {
				t.Errorf("width %d: no whole path, or no update:\n%s", width, ansi.Strip(next.View()))
			}
		}
	}
}
