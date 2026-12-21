package app

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func endAgents(t *testing.T, r *closeEnv, gone map[string]bool) {
	t.Helper()
	m := r.m
	panes := map[string]agentsview.RestartRow{}
	for _, x := range m.agents.RestartRows() {
		panes[x.Name] = x
	}
	states := map[string]string{}
	for name := range gone {
		states[name] = "gone"
	}
	r.list(states)
	r.poll(t)
	for name, g := range gone {
		x := panes[name]
		m.agents.Inner().Started[name] = agentsview.StartedAgent{At: time.Now().Add(-time.Hour), ProjectID: r.a.ID, Pane: x.Pane, PID: x.PID, Program: tmuxdesk.ProgramClaude, Ended: true, PaneDead: !g, PaneGone: g}
	}
}

func dOnHeading(t *testing.T, r *closeEnv) {
	t.Helper()
	selectAgent(t, r.m, "boss")
	r.m.agents.PointAgentsAt("head:" + r.a.ID)
	if row, ok := r.m.agents.CursorRow(); !ok || !row.Head || row.ProjectID != r.a.ID {
		t.Fatalf("the cursor is not on the heading: %+v", row)
	}
	r.m.notice = ""
	pressCmd(r.m, "d")
}

func forgotten(r *closeEnv, name string) bool {
	n := r.m.tree.Get(r.nodes[name])
	return n != nil && n.EndedByYou
}

func TestDOnAProjectHeadingRemovesEveryEndedAgentUnderIt(t *testing.T) {
	r := newCloseEnv(t)
	endAgents(t, r, map[string]bool{"solo": true, "spec": false})
	dOnHeading(t, r)
	q := r.m.tv.StopPrompt()
	if !strings.HasPrefix(q, "Remove 2 ended agents under "+r.a.Name+"?") || !strings.HasSuffix(q, "y/n") {
		t.Fatalf("d on the heading asks %q (notice %q)", q, r.m.notice)
	}
	if first, _ := r.m.nodePrompt(); !strings.Contains(first, "Remove 2 ended agents") {
		t.Fatalf("bottom line %q", first)
	}
	answer(r.m, "y")
	if r.m.notice != "Removed 2 ended agents under "+r.a.Name {
		t.Fatalf("y says %q", r.m.notice)
	}
	if !forgotten(r, "solo") || !forgotten(r, "spec") {
		t.Fatalf("not both forgotten: solo %v spec %v", forgotten(r, "solo"), forgotten(r, "spec"))
	}
	if forgotten(r, "boss") {
		t.Fatal("the running boss was removed")
	}
	r.poll(t)
	for _, line := range rowNames(r.m) {
		if strings.HasPrefix(line, "solo |") || strings.HasPrefix(line, "spec |") {
			t.Fatalf("an ended row is still listed: %v", rowNames(r.m))
		}
	}
	if r.m.tv.StopPending() {
		t.Fatal("the question is still open")
	}
}

func TestDOnAProjectHeadingThenNOrEscRemovesNothing(t *testing.T) {
	for _, key := range []string{"n", "esc"} {
		r := newCloseEnv(t)
		endAgents(t, r, map[string]bool{"solo": true, "spec": false})
		dOnHeading(t, r)
		if !r.m.tv.StopPending() {
			t.Fatalf("no question: %q", r.m.notice)
		}
		answer(r.m, key)
		if r.m.notice != "Nothing was removed" {
			t.Fatalf("%s says %q", key, r.m.notice)
		}
		if forgotten(r, "solo") || forgotten(r, "spec") {
			t.Fatalf("%s removed an agent", key)
		}
		if bad := tmuxAsked(t, "kill-pane", "kill-session"); len(bad) > 0 {
			t.Fatalf("%s touched tmux: %q", key, bad)
		}
	}
}

func TestDOnAProjectHeadingLeavesAnAgentThatEndedAfterTheQuestion(t *testing.T) {
	r := newCloseEnv(t)
	endAgents(t, r, map[string]bool{"solo": true})
	dOnHeading(t, r)
	if q := r.m.tv.StopPrompt(); !strings.HasPrefix(q, "Remove 1 ended agent under ") {
		t.Fatalf("d on the heading asks %q (notice %q)", q, r.m.notice)
	}
	endAgents(t, r, map[string]bool{"solo": true, "spec": true})
	answer(r.m, "y")
	if r.m.notice != "Removed 1 ended agent under "+r.a.Name {
		t.Fatalf("y says %q", r.m.notice)
	}
	if !forgotten(r, "solo") || forgotten(r, "spec") {
		t.Fatalf("solo %v spec %v", forgotten(r, "solo"), forgotten(r, "spec"))
	}
}

func TestDOnAProjectHeadingLeavesOneThatChangedAndSaysWhy(t *testing.T) {
	r := newCloseEnv(t)
	endAgents(t, r, map[string]bool{"solo": true, "spec": true})
	dOnHeading(t, r)
	if !r.m.tv.StopPending() {
		t.Fatalf("no question: %q", r.m.notice)
	}
	r.m.tree.Get(r.nodes["spec"]).Process.TmuxPID += 7
	answer(r.m, "y")
	want := "Removed 1 of 2 ended agents under " + r.a.Name + "; left: spec (that agent changed while Arbor asked; nothing was touched)"
	if r.m.notice != want {
		t.Fatalf("y says %q, want %q", r.m.notice, want)
	}
	if !forgotten(r, "solo") || forgotten(r, "spec") {
		t.Fatalf("solo %v spec %v", forgotten(r, "solo"), forgotten(r, "spec"))
	}
}

func TestDOnAProjectHeadingWithNothingEndedSaysSo(t *testing.T) {
	r := newCloseEnv(t)
	dOnHeading(t, r)
	if want := "Move onto an agent first; no agent under " + r.a.Name + " has ended, so d has nothing to remove"; r.m.notice != want {
		t.Fatalf("d says %q, want %q", r.m.notice, want)
	}
	if r.m.tv.StopPending() {
		t.Fatal("a question opened")
	}
}

func TestDOnAFoldedProjectHeadingCountsWhatItHolds(t *testing.T) {
	r := newCloseEnv(t)
	endAgents(t, r, map[string]bool{"solo": true, "spec": true})
	selectAgent(t, r.m, "boss")
	r.m.agents.PointAgentsAt("head:" + r.a.ID)
	press(r.m, " ")
	for _, line := range rowNames(r.m) {
		if strings.HasPrefix(line, "solo |") {
			t.Fatalf("the heading is not folded: %v", rowNames(r.m))
		}
	}
	r.m.notice = ""
	pressCmd(r.m, "d")
	if q := r.m.tv.StopPrompt(); !strings.HasPrefix(q, "Remove 2 ended agents under ") {
		t.Fatalf("d on the folded heading asks %q (notice %q)", q, r.m.notice)
	}
	answer(r.m, "y")
	if !forgotten(r, "solo") || !forgotten(r, "spec") {
		t.Fatalf("solo %v spec %v", forgotten(r, "solo"), forgotten(r, "spec"))
	}
}

func TestDOnAProjectHeadingAnotherWindowHoldsRemovesNothing(t *testing.T) {
	r := newCloseEnv(t)
	endAgents(t, r, map[string]bool{"solo": true, "spec": true})
	release := holdProject(t, r.projectEnv, r.a)
	dOnHeading(t, r)
	if r.m.tv.StopPending() || !strings.Contains(r.m.notice, "d did nothing") {
		t.Fatalf("d on a held heading: question %v, notice %q", r.m.tv.StopPending(), r.m.notice)
	}
	release()
	dOnHeading(t, r)
	if !r.m.tv.StopPending() {
		t.Fatalf("no question once free: %q", r.m.notice)
	}
	holdProject(t, r.projectEnv, r.a)
	answer(r.m, "y")
	if !r.m.tv.StopPending() || !strings.Contains(r.m.notice, "y did nothing") {
		t.Fatalf("y on a held project: question %v, notice %q", r.m.tv.StopPending(), r.m.notice)
	}
	if forgotten(r, "solo") || forgotten(r, "spec") {
		t.Fatal("an agent of a held project was removed")
	}
}

func TestABurstOrAPasteWithYAnswersNothingOnTheHeadingQuestion(t *testing.T) {
	for _, read := range []tea.KeyMsg{
		{Type: tea.KeyRunes, Runes: []rune("y"), Paste: true},
		{Type: tea.KeyRunes, Runes: []rune("jy")},
		{Type: tea.KeyRunes, Runes: []rune("yy")},
	} {
		r := newCloseEnv(t)
		endAgents(t, r, map[string]bool{"solo": true, "spec": true})
		dOnHeading(t, r)
		if !r.m.tv.StopPending() {
			t.Fatalf("no question: %q", r.m.notice)
		}
		runReads(r.m, [][]tea.KeyMsg{{read}})
		if !r.m.tv.StopPending() {
			t.Fatalf("%q closed the question: %q", string(read.Runes), r.m.notice)
		}
		if forgotten(r, "solo") || forgotten(r, "spec") {
			t.Fatalf("%q removed an agent", string(read.Runes))
		}
	}
}

func TestDOnAProjectHeadingCountsTheOnesTheQuestionLeftOutAndLogsWhy(t *testing.T) {
	r := newCloseEnv(t)
	endAgents(t, r, map[string]bool{"solo": true, "spec": true})
	r.m.tree.Get(r.nodes["spec"]).Process.TmuxPane = ""
	dOnHeading(t, r)
	q := r.m.tv.StopPrompt()
	if !strings.HasPrefix(q, "Remove 1 ended agent under ") || !strings.Contains(q, "Left as they are: spec (") {
		t.Fatalf("d on the heading asks %q (notice %q)", q, r.m.notice)
	}
	answer(r.m, "y")
	want := "Removed 1 of 2 ended agents under " + r.a.Name + "; left: spec ("
	if !strings.HasPrefix(r.m.notice, want) {
		t.Fatalf("y says %q, want it to start %q", r.m.notice, want)
	}
	if lines := logLines(t, r.m.ws, want); len(lines) != 1 {
		t.Fatalf("daily log lines with the reasons: %q", lines)
	}
	if !forgotten(r, "solo") || forgotten(r, "spec") {
		t.Fatalf("solo %v spec %v", forgotten(r, "solo"), forgotten(r, "spec"))
	}
}

func TestTheHeadingQuestionSaysAPaneIsClosedOnlyIfStillOpen(t *testing.T) {
	r := newCloseEnv(t)
	endAgents(t, r, map[string]bool{"solo": true, "spec": false})
	dOnHeading(t, r)
	q := r.m.tv.StopPrompt()
	if !strings.Contains(q, "Each is forgotten as d on its row does, its ended pane closed if still open") {
		t.Fatalf("d on the heading asks %q", q)
	}
	answer(r.m, "y")
	if lines := logLines(t, r.m.ws, "Removed 2 ended agents"); len(lines) != 0 {
		t.Fatalf("a run with nothing left wrote %q", lines)
	}
}
