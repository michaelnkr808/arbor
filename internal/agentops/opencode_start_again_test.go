package agentops

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestAnOpenCodeAgentWhoseStartAgainWouldBeRefusedIsNeverStopped(t *testing.T) {
	const why = "your tmux environment sets both OPENCODE_CONFIG and OPENCODE_CONFIG_CONTENT"
	setup := func() (*foldRig, *quittingHost) {
		r := newFoldRig(t, true)
		q := ocChild(r)
		r.child.AgentModel = "opencode/big-pickle"
		r.st.StartAgainRefusal = func(n *tree.Node) string {
			if n != nil && n.ID == r.child.ID {
				return why
			}
			return ""
		}
		r.h.restartRows = []RestartRow{ocRestartRow(r)}
		r.h.polled = true
		return r, q
	}
	untouched := func(path string, r *foldRig, q *quittingHost) {
		t.Helper()
		if len(q.quits) != 0 || len(r.h.stopCalls) != 0 || len(r.h.resumes) != 0 {
			t.Errorf("%s: quits %v stops %v resumes %v", path, q.quits, r.h.stopCalls, r.h.resumes)
		}
		if n := r.h.tree.Get(r.child.ID); n.Paused || n.StoppedByRestart {
			t.Errorf("%s: record %+v", path, n)
		}
	}

	r, q := setup()
	run := r.st.planRestart([]RestartRow{ocRestartRow(r)})
	if len(run.Items) != 0 || len(run.Skipped) != 1 || !strings.Contains(run.Skipped[0].Why, why) {
		t.Errorf(":restart: items %v skipped %v", run.Items, run.Skipped)
	}
	untouched(":restart", r, q)

	r, q = setup()
	if cmd := r.st.StopLikeRestart("opencode:add-b"); cmd != nil || !strings.Contains(r.h.notice, why) {
		t.Errorf(":close's stop: cmd %v notice %q", cmd != nil, r.h.notice)
	}
	untouched(":close's stop", r, q)

	r, q = setup()
	r.pause(t)
	if r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "Not paused, as it could not be resumed later: "+why) {
		t.Errorf("w: notice %q", r.h.notice)
	}
	untouched("w", r, q)

	r, _ = setup()
	n := r.h.tree.Get(r.child.ID)
	n.StoppedByRestart = true
	if _, got := r.st.restoreItemFor(n); !strings.Contains(got, why) {
		t.Errorf("R: %q", got)
	}

	r, q = setup()
	r.child.AgentModel = ""
	r.st.StartAgainRefusal = nil
	if run := r.st.planRestart([]RestartRow{ocRestartRow(r)}); len(run.Items) != 1 {
		t.Errorf("with no check: items %v skipped %v", run.Items, run.Skipped)
	}
}
