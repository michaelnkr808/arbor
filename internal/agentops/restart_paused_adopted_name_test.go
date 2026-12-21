package agentops

import (
	"errors"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func pausedAdoptedRestartRig(t *testing.T) (*foldRig, RestartRow, *tree.Node) {
	t.Helper()
	r := newFoldRig(t, true)
	row := restartRow("alpha", 101)
	n := adoptedAgent(t, r.h, "alpha", 101)
	n.Title, n.Process.TmuxSession = "t-alpha", "t-alpha"
	r.h.restartRows = []RestartRow{row}
	r.h.polled = true
	return r, row, n
}

func checkPausedAdoptedKeepsItsName(t *testing.T, r *foldRig, n *tree.Node) {
	t.Helper()
	if !n.Paused || n.Outside {
		t.Fatalf("node after the restart = %+v", n)
	}
	if n.Process.TmuxSession != "t-alpha" || !tracking.HoldsName(n) {
		t.Errorf("the paused record holds tmux name %q (holds name %v), want t-alpha held", n.Process.TmuxSession, tracking.HoldsName(n))
	}
	if n.Process.TmuxPane != "" || n.Process.TmuxPID != 0 || n.Process.AgentPID != 0 {
		t.Errorf("the paused record still names a process: %+v", n.Process)
	}
	r.h.ws = newWorkspace(t)
	r.h.cursor = n.ID
	r.h.resumeErrByName = nil
	r.h.keeps, r.h.resumes = nil, nil
	drain(t, r.st, r.st.PauseOrResume())
	if len(r.h.resumes) != 1 || r.h.resumes[0].ID != "sid-alpha" || r.h.resumes[0].Name != "t-alpha" || r.h.resumes[0].Skip {
		t.Fatalf("resumes = %+v, keeps = %+v", r.h.resumes, r.h.keeps)
	}
	if n.Paused {
		t.Errorf("node after w = %+v", n)
	}
}

func TestAnAdoptedAgentLeftPausedByARestartThatCouldNotStartItKeepsItsTmuxName(t *testing.T) {
	r, _, n := pausedAdoptedRestartRig(t)
	r.h.resumeErrByName = map[string]error{"t-alpha": errors.New("the agent did not start: tmux is gone")}
	r.beginRestart(t)
	r.press(t, "y")
	checkPausedAdoptedKeepsItsName(t, r, n)
}

func TestAnAdoptedAgentPausedLikeARestartKeepsItsTmuxName(t *testing.T) {
	r, row, n := pausedAdoptedRestartRig(t)
	drain(t, r.st, r.st.StopLikeRestart(row.Key))
	checkPausedAdoptedKeepsItsName(t, r, n)
}
