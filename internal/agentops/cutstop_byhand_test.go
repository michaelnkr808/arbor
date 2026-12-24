package agentops

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestACloseOfAHandStartedAgentCutOffBeforeItsNewStartSaysSo(t *testing.T) {
	r := newHandRig(t)
	drain(t, r.st, r.st.StopToStartAgain(r.row.Key))
	if !r.n.Paused || r.writers(t, 0, "") != 1 {
		t.Fatalf("paused %v, notice %q", r.n.Paused, r.h.notice)
	}
	delete(r.h.running, 4242)
	r.lists()
	r.openAgain(t)
	syncTimes(r.st, 3)
	if all := r.records(); len(all) != 1 || !all[0].Paused || !strings.Contains(r.h.notice, "was stopped by :close, and Arbor was cut off before it started it again; w brings it back") || r.writers(t, 0, "") != 0 {
		t.Errorf("records %+v, notice %q", all, r.h.notice)
	}
}

func TestADeletedHandStartedAgentStaysDeletedWhenItsStopStillWaited(t *testing.T) {
	r := newHandRig(t)
	r.st.fold = &agentFold{Mode: modeRestartAll, Restart: &restartRun{Items: []restartItem{{NodeID: r.n.ID, Dir: "/work/repo", Name: "proj", ProjectID: "p1", Row: r.row}}}}
	_ = r.st.restartStep(0)
	start := workspace.StartNote{Token: "abc123", Project: "p1", Node: r.n.ID, Program: "claude", Name: "proj", Session: "proj", Conv: "sid-1", Writer: 1, At: time.Now()}
	if err := r.h.ws.PutStartNote(start); err != nil {
		t.Fatal(err)
	}
	delete(r.h.running, 4242)
	r.lists()
	r.openAgain(t)
	syncTimes(r.st, 2)
	all := r.records()
	if len(all) != 1 || r.writers(t, 0, "") != 1 {
		t.Fatalf("records %+v, %d notes", all, r.writers(t, 0, ""))
	}
	r.st.finishDelete(all[0], "")
	if left := r.writers(t, 0, ""); left != 0 {
		t.Errorf("%d notes are left", left)
	}
	if err := r.h.ws.DropStartNote(start.Token); err != nil {
		t.Fatal(err)
	}
	syncTimes(r.st, 3)
	if all := r.records(); len(all) != 0 {
		t.Errorf("it is back: %+v, notice %q", all, r.h.notice)
	}
}
