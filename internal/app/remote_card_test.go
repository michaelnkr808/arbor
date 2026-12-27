package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestARemoteCommandIsShownWholeOrTakesNoDigit(t *testing.T) {
	k := programs.ByID(programs.IDGrok)
	long := "make build && " + strings.Repeat("echo step && ", 20) + "rm -rf last-word"
	card := func(req machines.ActRequest) (machines.ActResult, error) {
		if req.Act != machines.ActPrompt {
			return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "answered ag: Yes"}, nil
		}
		return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "ag asks", Block: "b", Above: []string{"Run command", long}, Subject: 1,
			Options: []machines.ActOption{{Number: 1, Label: "Yes, proceed"}, {Number: 2, Label: "No, reject"}}}, nil
	}
	for _, c := range []struct {
		height int
		shown  bool
	}{{40, true}, {10, false}} {
		g, stub := farScene(t, k, "%412", card)
		g.m.Update(windowSize(100, c.height))
		g.pressOn(t, farKey(k), "A")
		if g.m.remote.mode != remoteAnswer {
			t.Fatalf("A: notice %q", g.m.notice)
		}
		if screen := ansi.Strip(g.m.View()); strings.Contains(screen, "last-word") != c.shown || strings.Contains(screen, "No room to show") == c.shown {
			t.Errorf("height %d:\n%s", c.height, screen)
		}
		g.pressOn(t, farKey(k), "1")
		if sent := stub.sent(); (len(sent) == 2) != c.shown {
			t.Errorf("height %d: sent %+v, notice %q", c.height, sent, g.m.notice)
		}
		for _, s := range stub.sent() {
			if !s.req.Subject {
				t.Errorf("the request does not say the card is shown whole: %+v", s.req)
			}
		}
	}
}

func TestANewReportsAgentWithNoPaneIsNotCalledOld(t *testing.T) {
	k := programs.ByID(programs.IDGrok)
	g, _ := farScene(t, k, "", nil)
	st := connectedTo("studio", farAgent(k, ""))
	st.Snap.AllPanes = true
	withStatuses(g.m, st)
	g.m.Update(windowSize(140, 40))
	g.pressOn(t, farKey(k), "enter")
	if g.m.notice != "That row has no tmux pane on studio to open" {
		t.Errorf("notice %q", g.m.notice)
	}
}
