package app

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

type startedProgram struct {
	runtime, name, paneCommand string
}

var startedPrograms = []startedProgram{
	{"opencode", "OpenCode", "opencode"},
	{"grok", "Grok Build", "grok"},
}

func startedProgramEnv(t *testing.T, p startedProgram) *deskEnv {
	e := newDeskEnv(t)
	e.setSessions("pg")
	e.setPanes("pg\t%5\t" + p.paneCommand + "\t" + e.a.Path + "\t1700000000\t/usr/bin/env -u A /opt/bin/" + p.paneCommand)
	e.listing()
	n, err := e.m.tree.AddAgentNode(tree.RootID, "pg", tree.NodeAgent, "tmux:pg")
	if err != nil {
		t.Fatal(err)
	}
	n.Kept, n.AgentRuntime, n.ClaudeID = true, p.runtime, "pg"
	tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Session: "pg", ID: "%5", First: tracking.Proc{PID: 4242, Start: "x"}}, At: time.Now()})
	e.set("agents.json", "not json")
	for i := 0; i < 6; i++ {
		e.poll(t)
	}
	if e.m.agents.Polled() {
		t.Fatal("the agent list was read")
	}
	goView(e.m, common.ViewAgents)
	e.m.agents.PointAgentsAt(p.runtime + ":pg")
	e.m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	_ = oneScreenText(e.m)
	return e
}

func TestKeysOnARowOfAProgramWithoutThemGiveThatProgramsReasonBeforeTheListIsRead(t *testing.T) {
	for _, p := range startedPrograms {
		wants := map[string]string{
			"w": "Arbor can't pause " + p.name + " agents yet",
			"P": "Arbor can't pause " + p.name + " agents yet",
			"d": "Arbor didn't start this agent and can't tell which process it is, so it can't end it. Show it with Enter and quit it there",
			"b": "Arbor can't branch " + p.name + " agents yet",
			"u": "Arbor can't fold " + p.name + " agents yet",
		}
		if p.runtime == "grok" {
			wants["w"] = "Arbor doesn't know which Grok Build session it is in: it was started without a session id of Arbor's (an older Arbor started it), so Arbor will not guess one"
			wants["P"] = "Only an agent with its own worktree can do that"
		}
		if p.runtime == "opencode" {
			wants["w"] = "Arbor doesn't know which OpenCode session it is in: it was started without a session id of Arbor's (an older Arbor started it), so Arbor will not guess one"
			wants["P"] = "Only an agent with its own worktree can do that"
			wants["b"] = "Arbor doesn't know which OpenCode session it is in: it was started without a session id of Arbor's (an older Arbor started it), so Arbor will not guess one"
			wants["u"] = "Only an agent with its own worktree can be folded"
		}
		for key, want := range wants {
			e := startedProgramEnv(t, p)
			press(e.m, key)
			if e.m.notice != want {
				t.Errorf("%s %s: %q, want %q", p.name, key, e.m.notice, want)
			}
		}
	}
}

func TestRestartOnARowOfAProgramWithoutItGivesThatProgramsReasonBeforeTheListIsRead(t *testing.T) {
	for _, p := range startedPrograms {
		for _, c := range []string{"restart", "restart pg"} {
			e := startedProgramEnv(t, p)
			command(e.m, c)
			want := "Arbor doesn't restart " + p.name + " agents yet"
			if p.runtime == "grok" {
				want = "Arbor doesn't know which Grok Build session it is in: it was started without a session id of Arbor's (an older Arbor started it), so Arbor will not guess one"
			}
			if p.runtime == "opencode" {
				want = "Arbor doesn't know which OpenCode session it is in: it was started without a session id of Arbor's (an older Arbor started it), so Arbor will not guess one"
			}
			if !strings.Contains(e.m.notice, want) {
				t.Errorf("%s %s: %q", p.name, c, e.m.notice)
			}
		}
	}
}
