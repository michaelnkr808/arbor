package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func otherProgramOnPath(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "grok"), []byte("#!/bin/sh\nexit 3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func hideClaude(t *testing.T, bin string) func() {
	t.Helper()
	if err := os.Rename(bin, bin+".away"); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := os.Rename(bin+".away", bin); err != nil {
			t.Fatal(err)
		}
	}
}

type rowLook struct {
	Name, State, Tmux string
	Rank              int
}

func claudeRows(m *Model) map[string]rowLook {
	out := map[string]rowLook{}
	for _, r := range m.agents.AgentRows() {
		if r.Header || r.Session == nil {
			continue
		}
		out[r.Key] = rowLook{r.Name, r.State, r.TmuxName, int(r.Rank)}
	}
	return out
}

func agentRowCount(m *Model, name string) int {
	n := 0
	for _, r := range m.agents.AgentRows() {
		if !r.Header && r.Name == name {
			n++
		}
	}
	return n
}

func TestWithoutClaudeCodeTheClaudeRowsStayAsLastSeenQuietMarksIncluded(t *testing.T) {
	d := newQuietDesk(t)
	otherProgramOnPath(t)
	d.quietPoll(t, 0)
	d.quietPoll(t, quietThreshold)
	before := claudeRows(d.m)
	if len(before) != 2 || d.state(t, "arbor-live-one") != "quiet 20m" {
		t.Fatalf("rows %+v, state %q", before, d.state(t, "arbor-live-one"))
	}
	back := hideClaude(t, d.bin)
	notice := d.m.notice
	for i := 0; i < agentsview.MissesToRemove+3; i++ {
		d.quietPoll(t, 0)
	}
	if got := claudeRows(d.m); len(got) != len(before) {
		t.Errorf("rows %+v, were %+v", got, before)
	} else {
		for k, r := range before {
			if got[k] != r {
				t.Errorf("row %s is %+v, was %+v", k, got[k], r)
			}
		}
	}
	if d.m.notice != notice {
		t.Errorf("notice %q", d.m.notice)
	}
	if recs := todaysRecords(t, d.deskEnv); len(recs) != 0 {
		t.Errorf("history %+v", recs)
	}
	back()
	d.quietPoll(t, 0)
	for _, name := range []string{"arbor-live-one", "arbor-live-two"} {
		if n := agentRowCount(d.m, name); n != 1 {
			t.Errorf("%s has %d rows after claude is back", name, n)
		}
	}
	if recs := todaysRecords(t, d.deskEnv); len(recs) != 0 {
		t.Errorf("history after claude is back %+v", recs)
	}
}

func TestWithoutClaudeCodeOtherProgramsEndAndStartAsInANormalPoll(t *testing.T) {
	e := newDeskEnv(t)
	otherProgramOnPath(t)
	e.setSessions("oc", "codex-one")
	e.setPanes(openCodePaneLine("oc", e.a.Path), codexPaneLine("codex-one", e.a.Path))
	setCapture(t, workingScreen)
	e.listing()
	for i := 0; i < 3; i++ {
		settle(e.m, e.poll(t))
	}
	if got := rowNames(e.m); !contains(got, "oc | unknown") || !contains(got, "codex-one | working") {
		t.Fatalf("rows %v", got)
	}
	if recs := openCodeRecords(e.m); len(recs) != 1 || recs[0].Status == tree.StatusKilled {
		t.Fatalf("records %+v", recs)
	}
	defer hideClaude(t, e.bin)()
	e.setPanes()
	e.setSessions()
	for i := 0; i < 8; i++ {
		settle(e.m, e.poll(t))
	}
	for _, n := range openCodeRecords(e.m) {
		if n.Status != tree.StatusKilled {
			t.Errorf("a record whose pane is gone still runs: %+v", n)
		}
	}
	if got := rowNames(e.m); contains(got, "oc | unknown") || contains(got, "codex-one | working") {
		t.Errorf("rows %v", got)
	}
	ended := map[string]string{}
	for _, r := range todaysRecords(t, e) {
		ended[r.Name] = r.HowItEnded
	}
	if len(ended) != 2 || ended["codex-one"] != workspace.EndedVanished || ended["oc"] != workspace.EndedVanished {
		t.Errorf("history %v, want codex-one and oc vanished", ended)
	}
	e.setSessions("codex-two")
	e.setPanes(codexPaneLine("codex-two", e.a.Path))
	setCapture(t, idleScreen)
	e.poll(t)
	if !contains(rowNames(e.m), "codex-two | idle") {
		t.Errorf("a new Codex agent is not listed: %v", rowNames(e.m))
	}
}

func TestArborStartedWithoutClaudeCodeJudgesNoSavedClaudeRecord(t *testing.T) {
	e := newDeskEnv(t)
	otherProgramOnPath(t)
	e.hostInTmux("alpha", 1000, 1001)
	running := recordedAgent(e.m.tree, "alpha", "conv-alpha", e.a.Path, 1000)
	running.Process.AgentPID = 1001
	paused := recordedAgent(e.m.tree, "bravo", "conv-bravo", e.a.Path, 2000)
	paused.Paused = true
	back := hideClaude(t, e.bin)
	for i := 0; i < agentsview.MissesToRemove+5; i++ {
		e.poll(t)
	}
	for _, n := range []*tree.Node{running, paused} {
		got := e.m.tree.Get(n.ID)
		if got == nil || got.Status == tree.StatusKilled || got.StoppedByRestart || got.EndedByYou {
			t.Errorf("record %s was judged: %+v", n.Title, got)
		}
	}
	if !e.m.tree.Get(paused.ID).Paused {
		t.Error("the paused record is no longer paused")
	}
	if recs := todaysRecords(t, e); len(recs) != 0 {
		t.Errorf("history %+v", recs)
	}
	if strings.Contains(e.m.notice, "stopped by a restart") || strings.Contains(e.m.notice, "vanished") {
		t.Errorf("notice %q", e.m.notice)
	}
	back()
	e.listing(interactive("conv-alpha", "alpha", e.a.Path, 1001, "working", "busy"))
	for i := 0; i < 3; i++ {
		e.poll(t)
	}
	var claude []*tree.Node
	for _, n := range e.m.tree.State().Nodes {
		if n.Type == tree.NodeAgent && n.AgentRuntime == tree.RuntimeClaude {
			claude = append(claude, n)
		}
	}
	if len(claude) != 2 {
		t.Errorf("%d Claude records after claude is back, want 2", len(claude))
	}
	if got := e.m.tree.Get(running.ID); got == nil || got.Status == tree.StatusKilled || got.StoppedByRestart {
		t.Errorf("the running record did not carry on: %+v", got)
	}
	if n := agentRowCount(e.m, "alpha"); n != 1 {
		t.Errorf("alpha has %d rows: %v", n, rowNames(e.m))
	}
	if recs := todaysRecords(t, e); len(recs) != 0 {
		t.Errorf("history after claude is back %+v", recs)
	}
}

func TestWithoutClaudeCodeAnAgentStartedThisRunKeepsOneRow(t *testing.T) {
	e := newDeskEnv(t)
	otherProgramOnPath(t)
	e.agentRoles(t)
	e.listing(working("a0000001", "first-one", e.a.Path))
	e.setSessions("first-one")
	e.poll(t)
	pickAgent(t, e.m, "Claude Code (plain)")
	started := only[agentsview.AgentStartedMsg](t, nameAndStart(t, e.m, "second-one"))
	_, next := e.m.Update(started)
	e.setSessions("first-one", "second-one")
	e.listing(working("a0000001", "first-one", e.a.Path), working("a0000002", "second-one", e.a.Path))
	feed(e.m, next)
	for i := 0; i < 2; i++ {
		e.poll(t)
	}
	before := claudeRows(e.m)
	defer hideClaude(t, e.bin)()
	for i := 0; i < agentsview.MissesToRemove+3; i++ {
		settle(e.m, e.poll(t))
	}
	for _, name := range []string{"first-one", "second-one"} {
		if n := agentRowCount(e.m, name); n != 1 {
			t.Errorf("%s has %d rows: %v", name, n, rowNames(e.m))
		}
	}
	for k, r := range claudeRows(e.m) {
		if before[k] != r {
			t.Errorf("row %s is %+v, was %+v", k, r, before[k])
		}
	}
	for _, r := range rowNames(e.m) {
		if strings.Contains(r, "needs you") || strings.Contains(r, "term") {
			t.Errorf("rows %v", rowNames(e.m))
			break
		}
	}
}
