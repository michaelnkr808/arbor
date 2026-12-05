package agentops

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

// StopLikeRestart (restartall.go): the inbox's p on an idle specialist stops
// that one agent the way :restart stops it, after the same checks, and does
// not start it again; the node is then one a restart stopped, which w restores.

func TestStopLikeRestartStopsOneAgentAndLeavesItForW(t *testing.T) {
	r := newFoldRigMode(t, rigProjectParent)
	row := folderRestartRow(t, r)
	r.h.restartRows = []RestartRow{row, restartRow("other", 101)}
	r.h.polled = true
	drain(t, r.st, r.st.StopLikeRestart(row.Key))
	if want := []string{"par %3 300"}; !reflect.DeepEqual(r.h.stopCalls, want) {
		t.Errorf("stops = %v, want %v", r.h.stopCalls, want)
	}
	if len(r.h.resumes) != 0 {
		t.Errorf("it was started again: %v", r.h.resumes)
	}
	n := r.h.tree.Get(r.parent.ID)
	if !n.StoppedByRestart || n.Paused || n.ResumeID != "sess-P1" || n.Process.TmuxSession != "par" {
		t.Errorf("node after the stop: %+v", n)
	}
	if !strings.Contains(r.h.notice, "conversation is kept") {
		t.Errorf("notice %q", r.h.notice)
	}
	found := false
	for _, rn := range r.st.RestoreNodes() {
		found = found || rn.ID == n.ID
	}
	if !found {
		t.Error("w and R do not see it as an agent to restore")
	}
	if _, why := r.st.restoreItemFor(n); why != "" {
		t.Errorf("it can't be restored: %s", why)
	}
}

func TestStopLikeRestartRefusesWhatRestartSkips(t *testing.T) {
	for name, change := range map[string]func(row *RestartRow){
		"working":      func(row *RestartRow) { row.State = "working" },
		"needs you":    func(row *RestartRow) { row.State = "needs-you" },
		"workers":      func(row *RestartRow) { row.LiveWorkers = 1 },
		"other pane":   func(row *RestartRow) { row.Pane = "%77" },
		"no session":   func(row *RestartRow) { row.SessionID = "" },
		"own session":  func(row *RestartRow) { row.OwnHost = true },
		"a crew agent": func(row *RestartRow) { row.Worker = true },
	} {
		t.Run(name, func(t *testing.T) {
			r := newFoldRigMode(t, rigProjectParent)
			row := folderRestartRow(t, r)
			change(&row)
			r.h.restartRows = []RestartRow{row}
			r.h.polled = true
			drain(t, r.st, r.st.StopLikeRestart(row.Key))
			if len(r.h.stopCalls) != 0 {
				t.Errorf("stopped: %v", r.h.stopCalls)
			}
			if !strings.HasPrefix(r.h.notice, "Not paused") {
				t.Errorf("notice %q", r.h.notice)
			}
			if n := r.h.tree.Get(r.parent.ID); n.Paused || n.StoppedByRestart {
				t.Errorf("a refusal changed the node: %+v", n)
			}
		})
	}
}

func TestStopLikeRestartBackgroundCommandRefusal(t *testing.T) {
	r := newFoldRigMode(t, rigProjectParent)
	row := folderRestartRow(t, r)
	r.h.restartRows = []RestartRow{row}
	r.h.bgCommands = map[int][]string{300: {"npm"}}
	r.h.polled = true
	drain(t, r.st, r.st.StopLikeRestart(row.Key))
	if len(r.h.stopCalls) != 0 || !strings.Contains(r.h.notice, "background command") {
		t.Errorf("stops %v, notice %q", r.h.stopCalls, r.h.notice)
	}
}

func TestStopLikeRestartAFailedStopLeavesTheAgentAsItWas(t *testing.T) {
	r := newFoldRigMode(t, rigProjectParent)
	row := folderRestartRow(t, r)
	r.h.restartRows = []RestartRow{row}
	r.h.polled = true
	r.h.stopText = "is not running"
	drain(t, r.st, r.st.StopLikeRestart(row.Key))
	n := r.h.tree.Get(r.parent.ID)
	if n.Paused || n.StoppedByRestart || n.ClaudeState == "paused" {
		t.Errorf("node after a failed stop: %+v", n)
	}
	if !strings.HasPrefix(r.h.notice, "Not paused") {
		t.Errorf("notice %q", r.h.notice)
	}
}

// A second p, or :restart, while one stop is on its way leaves the agent
// alone, and a stop's answer never lands over another's.
func TestStopLikeRestartGuardsAStopInFlight(t *testing.T) {
	r := newFoldRigMode(t, rigProjectParent)
	row := folderRestartRow(t, r)
	r.h.restartRows = []RestartRow{row}
	r.h.polled = true
	first := r.st.StopLikeRestart(row.Key)
	if first == nil {
		t.Fatalf("no stop: %q", r.h.notice)
	}
	// The node is held as paused while it stops; a list that still shows it
	// running asks again.
	if second := r.st.StopLikeRestart(row.Key); second != nil || !strings.Contains(r.h.notice, "being paused right now") {
		t.Errorf("second p: cmd %v, notice %q", second != nil, r.h.notice)
	}
	if run := r.st.planRestart([]RestartRow{row}); len(run.Items) != 0 {
		t.Errorf(":restart would restart an agent being paused: %+v", run.Items)
	}
	// An answer for a node no stop is waiting on changes nothing.
	r.st.handleStopOne(stopOneMsg{NodeID: "elsewhere", Name: "x", Err: errors.New("boom")})
	drain(t, r.st, first)
	n := r.h.tree.Get(r.parent.ID)
	if !n.StoppedByRestart || len(r.h.stopCalls) != 1 {
		t.Fatalf("after the first stop: %+v, stops %v", n, r.h.stopCalls)
	}
	// A late failure for the same node (a second stop's) can't undo it.
	r.st.handleStopOne(stopOneMsg{NodeID: n.ID, Name: "parent", Err: errors.New("late")})
	if n := r.h.tree.Get(r.parent.ID); !n.StoppedByRestart || n.Paused {
		t.Errorf("a late answer overwrote the stop: %+v", n)
	}
}
