package app

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

const openIt = "press Enter on it, open the conversation there, then :close again"

func showsTheList(m *Model, name string, err error) {
	m.agents.SetElsewhere(agentsview.LookedElsewhere{closeIDs[name]: err})
}

func TestCloseSaysAtOnceThatAPaneShowsTheListOfAgents(t *testing.T) {
	r := newCloseEnv(t)
	selectAgent(t, r.m, "spec")
	for _, err := range []error{tmuxdesk.ErrAgentView, tmuxdesk.ErrOtherOnPane} {
		showsTheList(r.m, "spec", err)
		r.m.closeCommand("")
		if want := "Not closed: spec: " + agentsview.ElsewhereWhy(err); r.m.closing.phase != closeNone || r.m.notice != want {
			t.Errorf("phase %v, notice %q, want %q", r.m.closing.phase, r.m.notice, want)
		}
	}
	showsTheList(r.m, "spec", nil)
	if r.m.closeCommand(""); r.m.closing.phase != closeConfirm {
		t.Errorf("open in its pane again: %q", r.m.notice)
	}
}

func TestAProjectCloseSkipsAnAgentWhosePaneShowsTheListOfAgents(t *testing.T) {
	r := newCloseEnv(t)
	m := r.m
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	showsTheList(m, "spec", tmuxdesk.ErrAgentView)
	m.agents.PointAgentsAt("head:" + r.a.ID)
	row, ok := m.headingUnderCursor()
	if !ok {
		t.Fatal("no heading")
	}
	m.closeProjectCommand(row)
	if m.closeAll == nil {
		t.Fatalf("no pane: %q", m.notice)
	}
	for _, it := range m.closeAll.items {
		if it.name == "spec" {
			t.Error("spec is under Will close")
		}
	}
	text := strings.Join(strings.Fields(ansi.Strip(m.closeAllText(76, 20))), " ")
	if _, skipped, _ := strings.Cut(text, "Skipped:"); !strings.Contains(skipped, "list of agents, not its conversation; "+openIt) {
		t.Errorf("the pane:\n%s", text)
	}
	if l := closeLeftOf("spec", agentsview.ElsewhereWhy(tmuxdesk.ErrAgentView), false); !strings.HasSuffix(l.words([]string{"spec"}), openIt) {
		t.Errorf("afterwards: %q", l.words([]string{"spec"}))
	}
}

func TestAPaneThatWentToTheListBeforeTheTypingSaysWhatToDo(t *testing.T) {
	r := newCloseEnv(t)
	r.send.fail = tmuxdesk.ErrAgentView
	selectAgent(t, r.m, "spec")
	colon(r.m, "close")
	closeStep(r.m, pressCmd(r.m, "y"))
	if want := "Not closed: spec: " + agentsview.ElsewhereWhy(tmuxdesk.ErrAgentView); r.m.notice != want {
		t.Errorf("notice %q, want %q", r.m.notice, want)
	}
	if r.m.ws.ClosingAgent("spec", "", time.Now()) {
		t.Error("the claim was kept")
	}
}

func TestTheLookBeforeACloseCountsNotTheLastPoll(t *testing.T) {
	r := newCloseEnv(t)
	selectAgent(t, r.m, "spec")
	row, _ := r.m.agents.CursorRow()
	showsTheList(r.m, "spec", tmuxdesk.ErrAgentView)
	asked := r.m.one.keySeq
	r.m.Update(closeLookedMsg{at: row.Key, looked: agentsview.LookedElsewhere{closeIDs["spec"]: nil}, keySeq: asked})
	if r.m.closing.phase != closeConfirm {
		t.Fatalf("opened since the poll: %q", r.m.notice)
	}
	r.m.View()
	r.m.letterHold = true
	r.m.gate.lastKey = time.Time{}
	held := r.m.questionOpen() && r.m.answerRefused(keyMsg("y"))
	if r.m.letterHold = false; held {
		t.Fatalf("y as the question came was not taken: %q", r.m.notice)
	}
	if pressCmd(r.m, "n"); r.m.closing.phase != closeNone || r.m.notice == oneHoldNotice {
		t.Fatalf("the answer typed as the question came was not taken: %q", r.m.notice)
	}
	r.m.Update(closeLookedMsg{at: row.Key, keySeq: asked})
	if r.m.closing.phase != closeNone || !strings.HasPrefix(r.m.notice, "Nothing was closed: you went on") {
		t.Errorf("the cursor moved: phase %v, %q", r.m.closing.phase, r.m.notice)
	}
}
