package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/selfupdate"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func inPlace(m *Model) {
	m.home.update = updateState{src: &selfupdate.Updater{}, ready: "0.2.0"}
	m.openOverlay(ovHome)
	m.autopilot.busy, m.leadKeep.busy = false, false
}

func TestAReplyKeptForAnotherComputerHoldsTheReopenUntilItGoesThrough(t *testing.T) {
	g := newGuardScene(t, false)
	answer := refusedThere("the screen changed")
	stubAct(t, func(r machines.ActRequest) (machines.ActResult, error) { return answer(r) })
	g.replyTo(t, alphaRow, "for alpha")
	inPlace(g.m)
	const why = "Your message to alpha on studio is not sent; its text is in "
	if cmd := g.m.updateAnswer(true); cmd != nil || g.m.Reopen() || !strings.HasPrefix(g.m.home.update.why, why) {
		t.Fatalf("reopened %v with the reply kept: %q", g.m.Reopen(), g.m.home.update.why)
	}
	g.m.closeOverlay()
	answer = func(machines.ActRequest) (machines.ActResult, error) {
		return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "sent to alpha"}, nil
	}
	g.pressOn(t, alphaRow, "r", "enter")
	inPlace(g.m)
	if cmd := g.m.updateAnswer(true); cmd == nil || !g.m.Reopen() {
		t.Errorf("still held once it went through: %q", g.m.home.update.why)
	}
}

func TestAReplyKeptForAnAgentThatIsGoneIsFiledAndYThenReopens(t *testing.T) {
	for what, sts := range map[string][]machines.Status{
		"closed there":         {connectedTo("studio", studioRows("another project")[:2]...)},
		"the computer removed": nil,
	} {
		t.Run(what, func(t *testing.T) {
			g := newGuardScene(t, false)
			stubAct(t, refusedThere("the screen changed"))
			g.replyTo(t, alphaRow, "for alpha")
			withStatuses(g.m, sts...)
			inPlace(g.m)
			if cmd := g.m.updateAnswer(true); cmd != nil || g.m.Reopen() || !g.m.home.update.asks {
				t.Fatalf("reopened %v without a word, or waits for ever: %q", g.m.Reopen(), g.m.home.update.why)
			}
			_, path, _ := strings.Cut(g.m.home.update.why, "its text is in ")
			if data, err := os.ReadFile(strings.TrimSuffix(path, ".")); err != nil || !strings.Contains(string(data), "for alpha") {
				t.Errorf("file %q: %v", data, err)
			}
			if cmd := g.m.updateAnswer(true); cmd == nil || !g.m.Reopen() {
				t.Errorf("the second y did not reopen: %q", g.m.home.update.why)
			}
		})
	}
}

func TestAReplyThatCannotBeFiledSaysSoAndYStillReopens(t *testing.T) {
	g := newGuardScene(t, false)
	stubAct(t, refusedThere("the screen changed"))
	g.replyTo(t, alphaRow, "for alpha")
	withStatuses(g.m)
	if err := os.WriteFile(filepath.Join(g.m.ws.Home(), workspace.UndeliveredDir), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	inPlace(g.m)
	if cmd := g.m.updateAnswer(true); cmd != nil || g.m.Reopen() || g.m.home.update.why != "Your message to alpha on studio is not sent and its text is lost if Arbor reopens." {
		t.Fatalf("reopened %v: %q", g.m.Reopen(), g.m.home.update.why)
	}
	if cmd := g.m.updateAnswer(true); cmd == nil || !g.m.Reopen() {
		t.Error("it never reopens")
	}
}

func TestWhatACloseLeftOutIsReadBeforeTheReopen(t *testing.T) {
	e := newUpdateEnv(t, 100)
	e.tick()
	e.wait()
	e.m.closeSay("Closed 1 of 2 agents of p", "Not closed in p: lead (still working)")
	e.m.agents.Inner().Answer.Busy = true
	feed(e.m, e.key("y"))
	e.m.agents.Inner().Answer.Busy = false
	e.hold("what a close left out is still to be read (y takes it away)")
	e.shows("Closed 1 of 2 agents of p")
	e.now = e.now.Add(30 * time.Second)
	e.wait()
	if cmd := e.key("y"); !e.m.Reopen() || !isQuit(cmd) {
		t.Errorf("y did not take it away: %q", e.m.home.update.why)
	}
}
