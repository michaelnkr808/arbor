package agentsview

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
)

const skipStart = "Tue Dec 1 10:00:00 2026"

type skipRun struct {
	r         *startRig
	k         programs.Kind
	pane, pid int
	start     string
	conv      string
	line      []string
	n         *tree.Node
}

func newSkipRun(t *testing.T, k programs.Kind) *skipRun {
	t.Helper()
	r := newStartRig(t)
	r.s.agents.restore.server = "srv"
	return &skipRun{r: r, k: k, pane: 4343, pid: 4343, start: skipStart, conv: "conv-1"}
}

func (c *skipRun) started(skip bool) {
	c.r.s.agents.Started["keen"] = StartedAgent{Skip: skip, Program: c.k.Program, Pane: "%8", PID: 4343, Start: skipStart, Server: "srv"}
}

func (c *skipRun) recorded(t *testing.T, skip bool) {
	t.Helper()
	n, err := c.r.h.tree.AddAgentNode(tree.RootID, "keen", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.Kept, n.AgentRuntime, n.SkipPermissions, n.ResumeID, n.ClaudeID = true, c.k.Runtime, skip, "conv-1", "keen"
	p := &n.Process
	p.TmuxSession, p.TmuxPane, p.TmuxPID, p.ClaudeStart, p.PaneStart = "keen", "%8", 4343, skipStart, skipStart
	p.ProcServer, p.AgentPID, p.AgentStart = "srv", 4343, skipStart
	c.n = n
}

func (c *skipRun) row() Row {
	s := c.r.s
	p := CodexPane{Name: "keen", PaneID: "%8", Runtime: c.k.Runtime, PanePID: c.pane, line: c.line}
	switch {
	case c.k.IsClaudeCode():
		session := claudecode.Session{ID: "skipper", PID: c.pid, SessionID: c.conv, State: claudecode.StateIdle}
		a := &s.agents
		a.Sessions = []claudecode.Session{session}
		a.TmuxNames, a.TmuxPanes = map[string]string{"skipper": "keen"}, map[string]string{"skipper": "%8"}
		a.PanePIDs, a.PaneStarts = map[string]int{"skipper": c.pane}, map[int]string{c.pane: skipStart}
		a.restore.starts = map[string]string{"skipper": c.start}
		a.restore.asked = map[int]bool{4343: true, 5000: true}
		a.restore.pidStarts = map[int]string{c.pid: c.start}
		return s.sessionRow(s.readWhoFacts(), session)
	case c.k.IsCodex():
		p.PaneStart = c.start
		return s.codexRow(p)
	case c.k.IsOpenCode():
		return s.openCodeRow(p)
	}
	return s.basicRow(p)
}

func eachSkipping(t *testing.T, f func(t *testing.T, k programs.Kind)) {
	t.Helper()
	ran := 0
	for _, k := range programs.All() {
		if k.Launch().SkipFlag == "" {
			continue
		}
		ran++
		t.Run(k.Name, func(t *testing.T) { f(t, k) })
	}
	if ran < 5 {
		t.Fatalf("%d programs have a skip flag", ran)
	}
}

func TestEveryProgramWithASkipFlagTagsItsRowFromTheStartOrTheRecord(t *testing.T) {
	for _, k := range programs.All() {
		for _, skip := range []bool{true, false} {
			want := ""
			if skip && k.Launch().SkipFlag != "" {
				want = "skip"
			}
			c := newSkipRun(t, k)
			c.started(skip)
			if got := c.row().Tag; got != want {
				t.Errorf("%s started skip %v: tag %q, want %q", k.Name, skip, got, want)
			}
			c.recorded(t, skip)
			if got := c.row().Tag; got != want {
				t.Errorf("%s started and recorded skip %v: tag %q, want %q", k.Name, skip, got, want)
			}
			if skip {
				c.line = []string{k.Program, k.Launch().SkipFlag}
			}
			delete(c.r.s.agents.Started, "keen")
			if got := c.row().Tag; got != want {
				t.Errorf("%s after Arbor opened again, skip %v: tag %q, want %q", k.Name, skip, got, want)
			}
			c.n.SkipPermissions = false
			if got := c.row().Tag; got != "" {
				t.Errorf("%s started again without its skip: tag %q", k.Name, got)
			}
		}
	}
}

func TestAnAgentContinuedByHandNeverSaysSkip(t *testing.T) {
	eachSkipping(t, func(t *testing.T, k programs.Kind) {
		c := newSkipRun(t, k)
		c.recorded(t, true)
		if err := json.Unmarshal([]byte(`{"proc_by_hand":true}`), c.n); err != nil {
			t.Fatal(err)
		}
		if got := c.row().Tag; got != "" {
			t.Errorf("its record follows a process the person started: tag %q", got)
		}
		c = newSkipRun(t, k)
		c.recorded(t, true)
		c.n.Outside, c.n.Process.ClaudePID = true, 4343
		row := c.row()
		if row.Tag != "" {
			t.Errorf("adopted: tag %q", row.Tag)
		}
		if row.Session != nil {
			if d := c.r.s.tmuxDetail(ui.ClaudeDetail{}, *row.Session, "keen"); strings.Contains(d.State, "skipped") {
				t.Errorf("adopted: the right pane says %q", d.State)
			}
		}
	})
}

func TestAnotherAgentInTheSamePaneNeverInheritsSkip(t *testing.T) {
	eachSkipping(t, func(t *testing.T, k programs.Kind) {
		for name, change := range map[string]func(c *skipRun){
			"the pane's process is another": func(c *skipRun) { c.pane, c.pid, c.start, c.conv = 9999, 9999, "Tue Dec 1 12:00:00 2026", "conv-2" },
			"another program runs there": func(c *skipRun) {
				other := programs.ByID(programs.IDCodex)
				if c.k.IsCodex() {
					other = programs.ByID(programs.IDClaudeCode)
				}
				if c.n != nil {
					c.n.AgentRuntime = other.Runtime
				}
				if st, ok := c.r.s.agents.Started["keen"]; ok {
					st.Program = other.Program
					c.r.s.agents.Started["keen"] = st
				}
			},
			"another agent below its shell": func(c *skipRun) {
				if !c.k.IsClaudeCode() {
					c.line = []string{c.k.Program}
					return
				}
				c.pid, c.start, c.conv = 6000, "Tue Dec 1 12:00:00 2026", "conv-2"
				if c.n != nil {
					c.n.Process.AgentPID = 5000
				}
			},
		} {
			if k.IsClaudeCode() && name == "another program runs there" {
				continue
			}
			c := newSkipRun(t, k)
			c.recorded(t, true)
			change(c)
			if got := c.row().Tag; got != "" {
				t.Errorf("%s, by the record: tag %q", name, got)
			}
			c = newSkipRun(t, k)
			c.started(true)
			change(c)
			if got := c.row().Tag; got != "" {
				t.Errorf("%s, by the start: tag %q", name, got)
			}
		}
	})
}
