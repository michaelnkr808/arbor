package agentops

import (
	"context"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

type checkingHost struct {
	*quittingHost
	blocked string
	checks  int
}

func (h *checkingHost) QuitBlocked(_ context.Context, session, pane string, pid int, q programs.Quit) string {
	h.checks++
	return h.blocked
}

func ocChecking(r *foldRig, blocked string) *checkingHost {
	q := ocChild(r)
	c := &checkingHost{quittingHost: q, blocked: blocked}
	r.st.host = c
	return c
}

func TestRestartSkipsAnOpenCodeAgentWithWhatIsInTheWayInPlainWords(t *testing.T) {
	for _, tc := range []struct{ state, notIdle, want string }{
		{"idle", "it has a draft in its box", "it has a draft in its box"},
		{"needs-you", "OpenCode is asking a question", "OpenCode is asking a question"},
		{"", "Arbor can't read OpenCode's screen as idle at an empty box", "Arbor can't read OpenCode's screen as idle at an empty box"},
	} {
		r := newFoldRig(t, true)
		ocChecking(r, "")
		row := ocRestartRow(r)
		row.State, row.NotIdle = tc.state, tc.notIdle
		run := r.st.planRestart([]RestartRow{row})
		if len(run.Items) != 0 || len(run.Skipped) != 1 || run.Skipped[0].Why != tc.want {
			t.Errorf("%q %q: items %v skipped %+v", tc.state, tc.notIdle, run.Items, run.Skipped)
		}
	}
}

func TestRestartTakesAnOpenCodeAgentIdleAtAnEmptyBoxWithNoUsageInItsFooter(t *testing.T) {
	r := newFoldRig(t, true)
	ocChecking(r, "")
	row := ocRestartRow(r)
	row.State = ""
	run := r.st.planRestart([]RestartRow{row})
	if len(run.Items) != 1 || len(run.Skipped) != 0 {
		t.Errorf("items %v skipped %+v", run.Items, run.Skipped)
	}
}

func TestRestartLeavesAnOpenCodeAgentAsItWasWhenItsScreenIsNotIdleAtTheStop(t *testing.T) {
	r := newFoldRig(t, true)
	c := ocChecking(r, "it has a draft in its box")
	r.h.restartRows = []RestartRow{ocRestartRow(r)}
	r.beginRestart(t)
	if len(r.st.fold.Restart.Items) != 1 {
		t.Fatalf("items %v skipped %v", r.st.fold.Restart.Items, r.st.fold.Restart.Skipped)
	}
	r.press(t, "y")
	if c.checks != 1 || len(c.quits) != 0 || len(r.h.stopCalls) != 0 || len(r.h.resumes) != 0 {
		t.Errorf("checks %d quits %v stops %v resumes %v", c.checks, c.quits, r.h.stopCalls, r.h.resumes)
	}
	if !strings.Contains(r.h.notice, "it has a draft in its box; Arbor left it as it was") {
		t.Errorf("notice %q", r.h.notice)
	}
	if n := r.h.tree.Get(r.child.ID); n.Paused || n.StoppedByRestart {
		t.Errorf("record %+v", n)
	}
}

func TestWOnABusyOpenCodeAgentStopsItAfterYAsForClaudeCodeAndCodex(t *testing.T) {
	r := newFoldRig(t, true)
	c := ocChecking(r, "it is working")
	r.paused(t)
	if c.checks != 0 || len(c.quits) != 1 {
		t.Errorf("checks %d quits %v", c.checks, c.quits)
	}
}
