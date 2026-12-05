package agentsview

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// trustOnNo is Claude Code's real folder trust question (internal/app/
// testdata/claude-trust-pane.txt) with the cursor on "No, exit", as the
// a user met it on a new agent's first start: Enter there ends the agent.
const trustOnNo = ` Accessing workspace:

 /tmp/arbor-proj/worktrees/a1

 Quick safety check: Is this a project you created or one you trust? (Like your
 own code, a well-known open source project, or work from your team). If not,
 take a moment to review what's in this folder first.

 Claude Code'll be able to read, edit, and execute files here.

 Security guide

   1. Yes, I trust this folder
 ❯ 2. No, exit

 Enter to confirm · Esc to cancel
`

var trustOnYes = strings.Replace(trustOnNo, "   1. Yes, I trust this folder\n ❯ 2. No, exit", " ❯ 1. Yes, I trust this folder\n   2. No, exit", 1)

// Regression: the row says it asks, but A said "No numbered options to
// answer here" and the right pane showed nothing of the question. Now the
// right pane shows it with its options, and A then 1 trusts the folder: the
// cursor goes up to "Yes", the screen is read again, then Enter.
func TestTrustQuestionOfAListedAgentIsAnsweredWithA(t *testing.T) {
	r := newAnswerRig(t, trustOnNo)
	r.seePrompt(trustOnNo)
	pane := r.s.agentsDetail(100, 40)
	for _, want := range []string{"trust this folder", "Options (A answers)", "1  Yes, I trust this folder", "2  No, exit", "A then 1-2"} {
		if !strings.Contains(pane, want) {
			t.Errorf("right pane lacks %q:\n%s", want, pane)
		}
	}
	if w := strings.Join(r.s.WaitingPrompt(80, 20), "\n"); !strings.Contains(w, "Yes, I trust this folder") {
		t.Errorf("the one screen's right side would not show the question:\n%s", w)
	}
	r.setScreens(t, "_7", trustOnNo, trustOnYes) // the look before, the look after Up
	cmd, used := r.choose("1")
	if !used || strings.Contains(r.h.notice, "No numbered options") {
		t.Fatalf("A then 1 was not taken: notice %q", r.h.notice)
	}
	r.run(t, cmd)
	got := r.typed()
	if len(got) != 2 || got[0] != "send-keys -t %7 Up" || got[1] != "send-keys -t %7 Enter" {
		t.Errorf("typed %q", got)
	}
}

// An agent Arbor started that is not listed yet, on the trust question: its
// recorded pane is the one A answers in, and the detail says how.
func TestTrustQuestionOfAnUnlistedAgentCanBeAnswered(t *testing.T) {
	s, _, _, _ := newState(t)
	d := tmuxdesk.New()
	d.TmuxBin = "/usr/bin/true"
	s.EnableDesk(d)
	s.agents.Started = map[string]StartedAgent{"ag1": {At: time.Now().Add(-time.Minute), Pane: "%7", PID: 4242, Program: tmuxdesk.ProgramClaude, ProjectID: s.host.Project().ID}}
	s.handleTrustProbe(TrustProbeMsg{Name: "ag1", Trust: true})
	row := s.unlistedRows()[s.host.Project().ID][0]
	tgt, why := s.answerTargetFor(row)
	if why != "" || tgt.Pane.PaneID != "%7" || tgt.Pane.PID != 4242 {
		t.Errorf("target = %+v, %q", tgt, why)
	}
	det := s.UnlistedDetail(row)
	if !strings.Contains(det.Hint, "A, then 1") {
		t.Errorf("the detail does not say how to answer: %+v", det)
	}
}
