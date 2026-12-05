package app

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

// Next up: one key, W, jumps to the agent that
// needs you; pressing it again goes to the next one.

func idleSession(id, name, cwd string) fakeSession {
	return fakeSession{ID: id, Name: name, Cwd: cwd, State: "working", Status: "idle", Age: time.Hour}
}

// markAsked says, as the transcript tail would, that these agents' last
// message ended in a question.
func markAsked(t *testing.T, e *claudeEnv, names ...string) {
	t.Helper()
	in := e.m.agents.Inner()
	if in.Tokens == nil {
		in.Tokens = map[string]tokens.Figure{}
	}
	for _, r := range e.m.agents.AgentRows() {
		for _, n := range names {
			if r.Session != nil && r.Name == n {
				in.Tokens[r.Key] = tokens.Figure{Tokens: 1000, Asked: true}
			}
		}
	}
}

func cursorName(t *testing.T, m *Model) string {
	t.Helper()
	row, ok := m.agents.CursorRow()
	if !ok {
		t.Fatal("the Agents cursor is on nothing")
	}
	return row.Name
}

func TestNextUpGoesBackToQuestionAfterTheApprovalIsAnswered(t *testing.T) {
	e := newDeskEnv(t)
	e.listing(blocked("aaaa0001", "a-approval", e.a.Path), idleSession("aaaa0002", "a-question", e.a.Path), blocked("bbbb0001", "b-approval", e.b.Path))
	e.poll(t)
	markAsked(t, e.claudeEnv, "a-question")
	press(e.m, "W")
	if got := cursorName(t, e.m); got != "a-approval" {
		t.Fatalf("first = %q", got)
	}
	// The approval is answered: it is no longer listed, and the next press goes
	// on to the question, not back to the start.
	e.listing(idleSession("aaaa0002", "a-question", e.a.Path), blocked("bbbb0001", "b-approval", e.b.Path))
	e.poll(t)
	markAsked(t, e.claudeEnv, "a-question")
	press(e.m, "W")
	if got := cursorName(t, e.m); got != "a-question" {
		t.Errorf("second = %q, want a-question", got)
	}
}

func TestNextUpCyclesApprovalsThenQuestionsOpenProjectFirst(t *testing.T) {
	e := newDeskEnv(t)
	// Listed in the "wrong" order on purpose: the jump order must not depend
	// on it.
	e.listing(
		idleSession("bbbb0002", "b-question", e.b.Path),
		blocked("bbbb0001", "b-approval", e.b.Path),
		idleSession("aaaa0002", "a-question", e.a.Path),
		blocked("aaaa0001", "a-approval", e.a.Path),
		idleSession("aaaa0003", "a-statement", e.a.Path), // idle, last message was not a question
		working("aaaa0004", "a-busy", e.a.Path),
	)
	e.poll(t)
	markAsked(t, e.claudeEnv, "a-question", "b-question", "a-busy") // a busy agent is not idle: not asked?
	showHome := func() { goView(e.m, common.ViewAgents) }

	want := []string{"a-approval", "a-question", "b-approval", "b-question", "a-approval"} // wraps
	showHome()
	for i, w := range want {
		press(e.m, "W")
		if e.m.view != common.ViewAgents {
			t.Fatalf("press %d: view = %v, want the Agents view", i, e.m.view)
		}
		if got := cursorName(t, e.m); got != w {
			t.Fatalf("press %d: on %q, want %q", i, got, w)
		}
	}
	if !strings.Contains(e.m.notice, "1 of 4 waiting") {
		t.Errorf("notice after wrapping = %q", e.m.notice)
	}
	press(e.m, "W")
	press(e.m, "W")
	press(e.m, "W")
	if !strings.Contains(e.m.notice, "asked?") {
		t.Errorf("a question is shown as asked?, got %q", e.m.notice)
	}
	// The row itself says asked?, and the statement and busy rows do not.
	rows := strings.Join(rowNames(e.m), "\n")
	for _, w := range []string{"a-question | asked?", "b-question | asked?", "a-statement | idle", "a-busy | working"} {
		if !strings.Contains(rows, w) {
			t.Errorf("rows lack %q:\n%s", w, rows)
		}
	}
}

func TestNextUpSaysWhenNothingIsWaiting(t *testing.T) {
	e := newDeskEnv(t)
	e.listing(working("aaaa0001", "busy", e.a.Path), idleSession("aaaa0002", "plain", e.a.Path))
	e.poll(t)
	goView(e.m, common.ViewAgents)
	press(e.m, "W")
	if e.m.notice != "Nothing is waiting for you" {
		t.Errorf("notice = %q", e.m.notice)
	}
	if e.m.view != common.ViewAgents {
		t.Errorf("view = %v: with nothing waiting the view must not change", e.m.view)
	}
}
