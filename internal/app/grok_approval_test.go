package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/programs"
)

const grokApprovalFile = "approval-command-composed-from-source"

func TestAGrokApprovalPromptShowsInTheInboxAndThePipeline(t *testing.T) {
	e, name := askScene(t, programs.ByID(programs.IDGrok), gkScreen(t, grokApprovalFile))
	e.pollAndSettle(t)
	rows := e.m.agents.InboxRows()
	at := slices.IndexFunc(rows, func(r agentsview.Row) bool { return r.TmuxName == name })
	if at < 0 || !rows[at].NeedsYou() || !strings.Contains(rows[at].Asks, "rm -r hello-arbor") {
		t.Fatalf("inbox rows %+v", rows)
	}
	panel := strings.Join(strings.Fields(pagePanel(e.m)), " ")
	for _, want := range []string{name + " · ", "asks you", "rm -r hello-arbor", "2. Yes, proceed", "3. No, reject"} {
		if !strings.Contains(panel, want) {
			t.Errorf("no %q in the panel: %s", want, panel)
		}
	}
}

func TestALeadAtItsGrokApprovalPromptGetsNoNudge(t *testing.T) {
	r := newNudgeRig(t, programs.IDGrok)
	line, typed := r.read(t, 0, gkScreen(t, grokApprovalFile))
	if len(typed) != 0 || line != "not nudged yet: it waits for your answer, the nudge comes after it" {
		t.Errorf("typed %q, the flag says %q", typed, line)
	}
}
