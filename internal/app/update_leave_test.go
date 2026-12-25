package app

import (
	"strings"
	"testing"
)

func askedToReopen(t *testing.T) *guardScene {
	t.Helper()
	g := newGuardScene(t, false)
	stubAct(t, refusedThere("the screen changed"))
	g.replyTo(t, alphaRow, "for alpha")
	inPlace(g.m)
	g.m.updateAnswer(true)
	if got := undelivered(t, g.m); len(got) != 1 {
		t.Fatalf("files %q", got)
	}
	return g
}

func TestLeavingAReopenThatWaitsAgainTakesItsFileAway(t *testing.T) {
	for what, leave := range map[string]func(m *Model){
		"n":              func(m *Model) { m.updateAnswer(false) },
		"away from Home": func(m *Model) { m.closeOverlay(); m.updateWait(false) },
	} {
		t.Run(what, func(t *testing.T) {
			g := askedToReopen(t)
			g.m.agents.Inner().Answer.Busy = true
			if g.m.updateWait(false); g.m.home.update.why != "a message is being typed into an agent" {
				t.Fatalf("it does not wait: %q", g.m.home.update.why)
			}
			leave(g.m)
			if got := undelivered(t, g.m); len(got) != 0 || len(g.m.remote.drafts) != 1 || g.m.home.update.waits || g.m.Reopen() {
				t.Errorf("files %q, %d drafts, waits %v", got, len(g.m.remote.drafts), g.m.home.update.waits)
			}
			if n := nextStart(t, g.m).startNotice; n != "" {
				t.Errorf("the next start says %q", n)
			}
		})
	}
}

func TestTheFileStaysWhileQNamesItAndOnceArborHasQuit(t *testing.T) {
	g := askedToReopen(t)
	if g.m.quitOrAsk(); !g.m.quitAsk {
		t.Fatal("q does not ask")
	}
	g.m.updateWait(false)
	filedOnce(t, g.m, "for alpha")
	g.m.quitAnswer(keyMsg("n"))
	if got := undelivered(t, g.m); len(got) != 0 {
		t.Errorf("n to q left %q", got)
	}
	g = askedToReopen(t)
	g.m.updateWait(false)
	pressCmd(g.m, "ctrl+c")
	g.m.closeOverlay()
	g.m.updateWait(false)
	if got := undelivered(t, g.m); len(got) != 1 {
		t.Errorf("a look after the quit took the file away: %q", got)
	}
}

func TestTheStartAfterAKillBeforeTheReopenSaysOnceWhereTheTextIs(t *testing.T) {
	g := askedToReopen(t)
	if n := nextStart(t, g.m).startNotice; !strings.HasPrefix(n, "Text you hadn't sent (to alpha on studio) is in ") {
		t.Errorf("the next start says %q", n)
	}
	if n := nextStart(t, g.m).startNotice; n != "" {
		t.Errorf("said twice: %q", n)
	}
}
