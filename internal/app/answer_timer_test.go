package app

import (
	"os"
	"strings"
	"testing"
)

// realTimerScreen is a capture of a real Claude Code 2.1.333 permission prompt
// in an 80-column pane with a long sandbox path (tmuxdesk/testdata): the tool's
// line above the prompt box counts the seconds while it waits.
func realTimerScreen(t *testing.T, secs string) string {
	t.Helper()
	b, err := os.ReadFile("../tmuxdesk/testdata/claude-2.1.333-permission-timer-" + secs + ".txt")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Regression: an agent waits on a permission prompt about a long
// path; the right pane shows the question (not the welcome); A, the screen is
// read again by the poll (its timer has ticked), then 1 presses 1 in the
// agent's pane. Before the fix the right pane said "Nothing open yet", the
// poll silently ended answer mode, and an answer that got through said "The
// screen changed; look again".
func TestATickingRealPromptIsShownAndAnsweredFromTheList(t *testing.T) {
	e := newPreviewEnv(t)
	e.answerable(t)
	e.setScreen(realTimerScreen(t, "12s"))
	oneOnAt(e.m, 160, 40)
	e.pick(t, "arbor-live-one")
	s := screenOf(e.m)
	for _, want := range []string{"asks", "Do you want to proceed?", "1  Yes", "4  No", "mkdir -p /tmp/arbor-proj/"} {
		if !strings.Contains(s, want) {
			t.Errorf("the right pane lacks %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "Nothing open yet") {
		t.Errorf("the right pane shows the welcome, not the waiting question:\n%s", s)
	}
	// The inbox line says what it asks, not its message from before.
	if row, ok := e.m.agents.CursorRow(); !ok || !strings.Contains(e.m.inboxQuestion(row), "Bash command: mkdir -p /tmp/arbor-proj/") {
		t.Errorf("the inbox line is not the question: %q", e.m.inboxQuestion(row))
	}
	if strings.Contains(s, "below") {
		t.Errorf("the right pane keeps the tip's wrapped tail:\n%s", s)
	}
	e.key("A")
	if !strings.Contains(e.m.notice, "Press 1-4 to answer, Esc to cancel") {
		t.Errorf("after A the notice is %q", e.m.notice)
	}
	if !e.m.agents.AnswerModeOn() {
		t.Fatalf("A did not start answer mode; notice %q", e.m.notice)
	}
	e.m.View()
	e.setScreen(realTimerScreen(t, "17s")) // five seconds later
	e.pollAndSettle(t)
	if !e.m.agents.AnswerModeOn() {
		t.Fatalf("the ticking timer ended answer mode; notice %q", e.m.notice)
	}
	e.m.View()
	e.key("1")
	if got := e.sent(t); len(got) != 1 || !strings.HasSuffix(got[0], "-t %400 -l -- 1") {
		t.Errorf("typed %q, want option 1; notice %q", got, e.m.notice)
	}
	if strings.Contains(e.m.notice, "changed") || !strings.Contains(e.m.notice, "Answered") {
		t.Errorf("notice %q, want the answer", e.m.notice)
	}
}
