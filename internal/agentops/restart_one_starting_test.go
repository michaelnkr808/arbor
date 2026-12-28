package agentops

import "testing"

func TestRestartByNameRefusesBeforeTheQuestionWhileAnAgentStarts(t *testing.T) {
	r := newFoldRigMode(t, rigProjectParent)
	row := folderRestartRow(t, r)
	r.h.restartRows, r.h.polled = []RestartRow{row}, true
	r.st.StartUnderWay = func() bool { return true }
	drain(t, r.st, r.st.BeginRestartOne(row.Key))
	if r.st.AgentFoldOpen() {
		t.Error("it asked")
	}
	if want := "Nothing was restarted: an agent is still starting; try again once that start is through"; r.h.notice != want {
		t.Errorf("notice %q", r.h.notice)
	}
	if len(r.h.stopCalls) != 0 || len(r.h.resumes) != 0 {
		t.Errorf("stops %v resumes %v", r.h.stopCalls, r.h.resumes)
	}
}
