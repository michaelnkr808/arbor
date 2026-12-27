package app

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

type gkBranch struct {
	name, pane string
	pid        int
}

var gkBranches = []gkBranch{{"left-way", "%21", 73101}, {"right-way", "%22", 73102}}

func newGKBranches(t *testing.T) *gkCloseEnv {
	t.Helper()
	c := newGKCloseEnv(t)
	k := programs.ByID(programs.IDGrok)
	parent := agentNamed(c.m.tree, c.name)
	lines := []string{c.name + "\t%1\tgrok\t" + c.wt + "\t1700000000\t/opt/bin/grok --session-id " + gkOldID}
	pids := []string{"%1 130x42 " + strconv.Itoa(parent.Process.TmuxPID)}
	names := []string{c.name}
	for _, b := range gkBranches {
		wt := filepath.Join(c.ws.Home(), "worktrees", c.a.ID, b.name)
		if err := os.MkdirAll(wt, 0o755); err != nil {
			t.Fatal(err)
		}
		c.m.Update(agentsview.AgentStartedMsg{Name: b.name, Requested: b.name, Runtime: k.Runtime, Program: k.Program, ProjectID: c.a.ID,
			Wt: &agentsview.WorktreeMade{Path: wt, Branch: "arbor/" + b.name, Base: "main", Title: "branch: " + b.name, Kind: tree.BranchAgent, ParentNodeID: parent.ID,
				Pane: b.pane, PID: b.pid, Start: listedStart, Server: c.name}})
		c.m.agents.Inner().Polling = false
		names = append(names, b.name)
		lines = append(lines, b.name+"\t"+b.pane+"\tgrok\t"+wt+"\t1700000000\t/opt/bin/grok --resume "+gkOldID+" --fork-session -- go")
		pids = append(pids, b.pane+" 130x42 "+strconv.Itoa(b.pid))
	}
	c.setSessions(names...)
	c.setPanes(strings.Join(append(lines, pids...), "\n"))
	return c
}

func (c *gkCloseEnv) grokLists(t *testing.T, open map[string]int) {
	t.Helper()
	var rows []string
	for id, pid := range open {
		rows = append(rows, `{"session_id":"`+id+`","pid":`+strconv.Itoa(pid)+`}`)
	}
	path := tokens.GrokOpenFile(c.m.userHome)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("["+strings.Join(rows, ",")+"]"), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		c.poll(t)
	}
}

func TestAGrokBuildBranchTakesOnlyTheSessionItsOwnProcessHasOpen(t *testing.T) {
	c := newGKBranches(t)
	const left, right = "019b1a2c-0000-7000-8000-00000000000a", "019b1a2c-0000-7000-8000-00000000000b"
	parent := agentNamed(c.m.tree, c.name)
	a, b := agentNamed(c.m.tree, gkBranches[0].name), agentNamed(c.m.tree, gkBranches[1].name)
	for name, open := range map[string]map[string]int{
		"nothing listed":               {gkOldID: parent.Process.TmuxPID},
		"the session it was copied of": {gkOldID: gkBranches[0].pid},
		"a stranger's session":         {left: 99999},
	} {
		c.grokLists(t, open)
		if a.ResumeID != "" || b.ResumeID != "" || parent.ResumeID != gkOldID {
			t.Fatalf("%s: %q, %q, the old agent %q", name, a.ResumeID, b.ResumeID, parent.ResumeID)
		}
	}
	c.grokLists(t, map[string]int{gkOldID: parent.Process.TmuxPID, right: gkBranches[1].pid})
	if a.ResumeID != "" || b.ResumeID != right {
		t.Fatalf("with one listed: %q, %q", a.ResumeID, b.ResumeID)
	}
	c.grokLists(t, map[string]int{gkOldID: parent.Process.TmuxPID, right: gkBranches[1].pid, left: gkBranches[0].pid})
	if a.ResumeID != left || b.ResumeID != right || parent.ResumeID != gkOldID || len(a.PrevResumeIDs) != 0 {
		t.Errorf("left %q (earlier %v), right %q, the old agent %q", a.ResumeID, a.PrevResumeIDs, b.ResumeID, parent.ResumeID)
	}
	for _, r := range c.m.agents.AgentRows() {
		if r.CopyDue() {
			t.Errorf("the row of %s still says its session is not known", r.Name)
		}
	}
}

func TestAnOldSessionOfTheParentIsNeverTakenForTheCopy(t *testing.T) {
	c := newGKBranches(t)
	parent, a := agentNamed(c.m.tree, c.name), agentNamed(c.m.tree, gkBranches[0].name)
	const next = "019b1a2c-0000-7000-8000-00000000000c"
	c.grokLists(t, map[string]int{next: parent.Process.TmuxPID})
	if parent.ResumeID != next {
		t.Fatalf("the old agent is in %q", parent.ResumeID)
	}
	c.grokLists(t, map[string]int{next: parent.Process.TmuxPID, gkOldID: gkBranches[0].pid})
	if a.ResumeID != "" {
		t.Errorf("the branch took %q", a.ResumeID)
	}
}

func TestUntilItsSessionIsKnownAGrokBuildBranchSaysSoAndNothingGuesses(t *testing.T) {
	c := newGKBranches(t)
	c.grokLists(t, map[string]int{gkOldID: agentNamed(c.m.tree, c.name).Process.TmuxPID})
	name := gkBranches[0].name
	why := tracking.CopyUnprovenReason(programs.ByID(programs.IDGrok))
	selectAgent(t, c.m, name)
	if screen := oneScreenText(c.m); strings.Count(screen, "no session yet") != len(gkBranches) || !strings.Contains(screen, "Arbor doesn't know yet which Grok Build session") {
		t.Errorf("the rows do not say it:\n%s", screen)
	}
	for what, do := range map[string]func(){
		"w":        func() { drain(c.m, pressCmd(c.m, "w")) },
		"b":        func() { drain(c.m, pressCmd(c.m, "b")) },
		":restart": func() { colon(c.m, "restart "+name) },
		":close":   func() { colon(c.m, "close "+name) },
	} {
		c.m.notice = ""
		do()
		n := agentNamed(c.m.tree, name)
		if !strings.Contains(c.m.notice, why) || n.ResumeID != "" || n.Paused || n.StoppedByRestart || c.stops != 0 || len(c.starts) != 0 {
			t.Errorf("%s: notice %q, record %+v", what, c.m.notice, n)
		}
	}
}

func TestAGrokBuildBranchThatEndsBeforeItsSessionIsKnownIsTold(t *testing.T) {
	c := newGKBranches(t)
	parent := agentNamed(c.m.tree, c.name)
	pid := strconv.Itoa(parent.Process.TmuxPID)
	c.grokLists(t, map[string]int{gkOldID: parent.Process.TmuxPID})
	c.setSessions(c.name)
	c.setPanes(c.name + "\t%1\tgrok\t" + c.wt + "\t1700000000\t/opt/bin/grok --session-id " + gkOldID + "\n%1 130x42 " + pid)
	c.poll(t)
	for _, b := range gkBranches {
		if !strings.Contains(c.m.notice, b.name+" ended before Grok Build named its copy of the session, so Grok Build may have refused to copy it") {
			t.Errorf("notice %q", c.m.notice)
		}
		if n := agentNamed(c.m.tree, b.name); n == nil || n.ResumeID != "" || n.WorktreePath == "" {
			t.Errorf("record %+v", n)
		}
	}
	if parent.ResumeID != gkOldID {
		t.Errorf("the old agent is in %q", parent.ResumeID)
	}
	c.m.notice = ""
	c.poll(t)
	if c.m.notice != "" {
		t.Errorf("told again: %q", c.m.notice)
	}
}
