package agentops

import (
	"strings"
	"testing"
)

func TestNothingIsStoppedToStartAgainWhileAnotherAgentStarts(t *testing.T) {
	for name, run := range map[string]func(t *testing.T, r *foldRig, row RestartRow, busy *bool){
		":restart": func(t *testing.T, r *foldRig, _ RestartRow, busy *bool) {
			*busy = true
			r.h.polled = true
			drain(t, r.st, r.st.BeginRestartAll())
			if r.st.AgentFoldOpen() {
				t.Error("it asked")
			}
		},
		":restart of a project": func(t *testing.T, r *foldRig, row RestartRow, busy *bool) {
			*busy = true
			r.h.polled = true
			drain(t, r.st, r.st.BeginRestartProject(row.ProjectID, "Proj"))
			if r.st.AgentFoldOpen() {
				t.Error("it asked")
			}
		},
		"its y": func(t *testing.T, r *foldRig, _ RestartRow, busy *bool) {
			r.beginRestart(t)
			*busy = true
			r.press(t, "y")
			if !r.st.AgentFoldOpen() {
				t.Error("the question is gone")
			}
		},
		"its next agent": func(t *testing.T, r *foldRig, _ RestartRow, busy *bool) {
			r.beginRestart(t)
			*busy = true
			drain(t, r.st, r.st.restartFrom(0))
		},
		"picked agents": func(t *testing.T, r *foldRig, row RestartRow, busy *bool) {
			*busy = true
			r.h.polled = true
			_, _, why := r.st.PlanRestartKeys([]string{row.Key})
			r.h.notice = why
		},
		":close": func(t *testing.T, r *foldRig, row RestartRow, busy *bool) {
			*busy = true
			r.h.polled = true
			drain(t, r.st, r.st.StopToStartAgain(row.Key))
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newFoldRigMode(t, rigProjectParent)
			row, busy := folderRestartRow(t, r), false
			r.h.restartRows = []RestartRow{row}
			r.st.StartUnderWay = func() bool { return busy }
			run(t, r, row, &busy)
			if len(r.h.stopCalls) != 0 || len(r.h.resumes) != 0 || r.parent.Paused || r.parent.StoppedByRestart {
				t.Errorf("stops %v resumes %v paused %v", r.h.stopCalls, r.h.resumes, r.parent.Paused)
			}
			if !strings.Contains(r.h.notice, "an agent is still starting") {
				t.Errorf("notice %q", r.h.notice)
			}
		})
	}
}

func TestAPlainStopDoesNotWaitForAStart(t *testing.T) {
	r := newFoldRigMode(t, rigProjectParent)
	row := folderRestartRow(t, r)
	r.h.restartRows, r.h.polled = []RestartRow{row}, true
	r.st.StartUnderWay = func() bool { return true }
	drain(t, r.st, r.st.StopLikeRestart(row.Key))
	if len(r.h.stopCalls) != 1 {
		t.Errorf("stops %v, notice %q", r.h.stopCalls, r.h.notice)
	}
}
