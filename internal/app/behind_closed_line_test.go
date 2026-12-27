package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

func workersBehindLine(t *testing.T, width int) (*deskEnv, []string) {
	t.Helper()
	e := specialistScene(t, true)
	in := e.m.agents.Inner()
	var names []string
	for _, k := range programs.All() {
		if k.IsClaudeCode() {
			continue
		}
		p := agentsview.CodexPane{Name: "x-" + k.ID, State: agentsview.CodexIdle, PaneID: "%9" + k.ID, Path: e.a.Path, Runtime: k.Runtime, ProjectID: e.a.ID, ProjectName: e.a.Name, Found: true}
		switch {
		case k.IsOpenCode():
			in.OpenCodePanes = append(in.OpenCodePanes, p)
		case k.Limited():
			in.BasicPanes = append(in.BasicPanes, p)
		default:
			in.CodexPanes = append(in.CodexPanes, p)
		}
		names = append(names, p.Name)
	}
	names = append(names, "solo")
	for _, n := range names {
		if err := e.m.ws.AddWorker(e.a.ID, n, "boss"); err != nil {
			t.Fatal(err)
		}
	}
	p, _, err := e.m.ws.ProjectByID(e.a.ID)
	if err != nil {
		t.Fatal(err)
	}
	in.Projects[e.a.ID] = p
	e.m.Update(windowSize(width, 40))
	e.m.View()
	for _, n := range names {
		if listed(e.m, n) {
			t.Fatalf("%s is not behind the line", n)
		}
	}
	return e, names
}

func listed(m *Model, name string) bool {
	for _, r := range m.agents.AgentRows() {
		if r.Name == name {
			return true
		}
	}
	return false
}

func rowBehind(t *testing.T, m *Model, name string) agentsview.Row {
	t.Helper()
	for _, r := range m.agents.InboxRows() {
		if r.Name == name {
			return r
		}
	}
	t.Fatalf("no row of %s", name)
	return agentsview.Row{}
}

func TestEveryJumpReachesAWorkerBehindAClosedLine(t *testing.T) {
	jumps := map[string]func(*testing.T, *Model, agentsview.Row){
		"its letter": func(t *testing.T, m *Model, r agentsview.Row) {
			label := m.agents.LabelOf(r.Key)
			if label == "" {
				t.Fatalf("%s has no letter", r.Name)
			}
			for _, c := range label {
				press(m, string(c))
			}
		},
		":close NAME": func(_ *testing.T, m *Model, r agentsview.Row) { command(m, "close "+r.Name) },
		"the inbox":   func(_ *testing.T, m *Model, r agentsview.Row) { m.inboxPoint(r.Key) },
		"the Pipeline page and Search": func(_ *testing.T, m *Model, r agentsview.Row) {
			m.agents.PointAtPipelineAgent(r.Key, "")
		},
		"W": func(_ *testing.T, m *Model, r agentsview.Row) {
			m.agents.Inner().Tokens = map[string]tokens.Figure{r.Key: {Tokens: 1000, Asked: true}}
			for _, k := range programs.All() {
				if pane := (stateRig{m: m}).pane("x-" + k.ID); pane != nil {
					pane.State = agentsview.CodexIdle
					if pane.Name == r.Name {
						pane.State = agentsview.CodexNeedsYou
					}
				}
			}
			press(m, "W")
		},
	}
	for word, jump := range jumps {
		for _, width := range []int{60, 140} {
			for _, folded := range []bool{false, true} {
				e, names := workersBehindLine(t, width)
				m := e.m
				for _, name := range names {
					if word == "W" && name == "solo" {
						e.listing(idleSession("ag000013", "solo", e.a.Path), working("ag000010", "boss", e.a.Path))
						e.poll(t)
					}
					m.agents.Inner().CrewOpen, m.agents.Inner().Folded = nil, map[string]bool{e.a.ID: folded}
					m.agents.PointAgentsAt("head:" + e.a.ID)
					m.View()
					if listed(m, name) {
						t.Fatalf("%s is not hidden", name)
					}
					r := rowBehind(t, m, name)
					jump(t, m, r)
					if word == ":close NAME" && folded {
						if on, _ := m.agents.CursorRow(); on.Key != "head:"+e.a.ID || m.closing.phase != closeNone || listed(m, name) || !strings.Contains(m.notice, "its project is folded") {
							t.Errorf("%s to %s, %d wide, in a folded project: on %q, phase %v, notice %q", word, name, width, on.Key, m.closing.phase, m.notice)
						}
						continue
					}
					if on, ok := m.agents.CursorRow(); !ok || on.Key != r.Key {
						t.Errorf("%s to %s, %d wide, folded %v: the cursor is on %q (%v), notice %q", word, name, width, folded, on.Key, ok, m.notice)
						continue
					}
					m.View()
					if !drawnRow(t, m, name).Selected {
						t.Errorf("%s to %s, %d wide: its row is not marked", word, name, width)
					}
					if word == ":close NAME" {
						press(m, "n")
					}
				}
			}
		}
	}
}
