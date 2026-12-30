package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestBringBackGoesByTheAnswerNotByWhoHasTheNumber(t *testing.T) {
	for name, c := range map[string]struct {
		kind   agentops.OutcomeKind
		paused bool
		pane   bool
		want   string
	}{
		"failed, the newcomer runs":                  {agentops.NotBack, false, false, "Brought back 2 of 3 agents"},
		"failed, the newcomer runs, a pane":          {agentops.NotBack, false, true, "Brought back 2 of 3 agents"},
		"back, the newcomer is paused":               {agentops.CameBack, true, false, "Brought back 3 of 3 agents"},
		"back, the newcomer is paused, a pane":       {agentops.CameBack, true, true, "Brought back 3 of 3 agents"},
		"fresh, the newcomer is paused":              {agentops.CameBackFresh, true, false, "Brought back 3 of 3 agents"},
		"the pane closed before a failed answer":     {agentops.NotBack, false, true, "Brought back 2 of 3 agents"},
		"the pane closed before a successful answer": {agentops.CameBack, true, true, "Brought back 3 of 3 agents"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newResumeEnv(t)
			r.pauseOf(t, "boss", "spec", "solo")
			late := strings.HasPrefix(name, "the pane closed")
			var answer *agentops.Answer
			give := func() {
				o := agentops.Outcome{Kind: c.kind, Lead: "Resumed ", Name: "solo"}
				if c.kind == agentops.NotBack {
					o.Lead, o.Reason = "Not resumed: ", "tmux said no"
				}
				answer.Give(o)
			}
			resumeAllOne = func(m *Model, row agentsview.Row) (tea.Cmd, string) {
				answer = &agentops.Answer{}
				m.pauseAll.answer = answer
				if row.Name == "solo" {
					r.node(row.Name).Paused = c.paused
				} else {
					r.node(row.Name).Paused = false
					answer.Give(agentops.Outcome{Kind: agentops.CameBack, Name: row.Name})
				}
				return func() tea.Msg { return pauseTick{} }, ""
			}
			r.onHeading()
			pressCmd(r.m, "y")
			for i := 0; i < 10 && r.m.pauseAll != nil && (r.m.pauseAll.cur == nil || r.m.pauseAll.cur.name != "solo"); i++ {
				r.m.Update(pauseTick{})
			}
			if r.m.pauseAll == nil || r.m.pauseAll.cur == nil {
				t.Fatalf("solo never came under way: %q", r.m.notice)
			}
			r.m.pauseAll.cur.folded = c.pane
			if late {
				r.m.Update(pauseTick{})
				if r.m.pauseAll == nil || r.m.pauseAll.cur == nil || r.m.pauseAll.cur.name != "solo" {
					t.Fatalf("the run did not wait for the answer: %q", r.m.notice)
				}
			}
			give()
			for i := 0; i < 10 && r.m.pauseAll != nil; i++ {
				r.m.Update(pauseTick{})
			}
			if r.m.pauseAll != nil || !strings.HasPrefix(r.m.notice, c.want) {
				t.Errorf("notice %q, want %q", r.m.notice, c.want)
			}
		})
	}
}

func TestBringBackDoesNotCountTheNewcomerForAnUnconfirmedStart(t *testing.T) {
	r := newResumeEnv(t)
	r.pauseOf(t, "boss", "spec", "solo")
	resumeAllOne = func(m *Model, row agentsview.Row) (tea.Cmd, string) {
		answer := &agentops.Answer{}
		m.pauseAll.answer = answer
		r.node(row.Name).Paused = false
		o := agentops.Outcome{Kind: agentops.CameBack, Name: row.Name}
		if row.Name == "solo" {
			moved, err := m.tree.AddAgentNode(tree.RootID, "solo", tree.NodeAgent, "")
			if err != nil {
				t.Fatal(err)
			}
			moved.Paused = true
			o = agentops.Outcome{Kind: agentops.StartUnclear, Name: row.Name, Reason: "Arbor can't tell whether it started", Moved: moved.ID}
		}
		answer.Give(o)
		return func() tea.Msg { return pauseTick{} }, ""
	}
	r.onHeading()
	pressCmd(r.m, "y")
	for i := 0; i < 10 && r.m.pauseAll != nil; i++ {
		if it := r.m.pauseAll.cur; it != nil && it.name == "solo" {
			it.folded = true
		}
		r.m.Update(pauseTick{})
	}
	if r.m.pauseAll != nil || !strings.HasPrefix(r.m.notice, "Brought back 2 of 3 agents") {
		t.Errorf("notice %q", r.m.notice)
	}
}
