package agentops

import (
	"reflect"
	"strings"
	"testing"
)

// RestartKeysNow and PlanRestartKeys (restart_keys.go): the MCP tab's
// restart of the agents that keep an old list. The question names what
// :restart's plan would do; y restarts only the agents it named for a
// restart, and can only drop one.

func keysRig(t *testing.T) (*foldRig, RestartRow, RestartRow) {
	t.Helper()
	r := newFoldRigMode(t, rigProjectParent)
	row := folderRestartRow(t, r)
	busy := restartRow("busy", 101)
	busy.State = "working"
	r.h.restartRows = []RestartRow{row, busy, restartRow("other", 102)}
	r.h.polled = true
	return r, row, busy
}

func TestPlanRestartKeysNamesWhoGoesAndWhoIsLeftWithWhy(t *testing.T) {
	r, row, busy := keysRig(t)
	restart, left, refuse := r.st.PlanRestartKeys([]string{row.Key, busy.Key})
	if want := []RestartPick{{Key: row.Key, Name: "parent"}}; !reflect.DeepEqual(restart, want) || refuse != "" {
		t.Errorf("restart %v refuse %q", restart, refuse)
	}
	if len(left) != 1 || left[0].Name != "busy" || !strings.Contains(left[0].Why, "working") {
		t.Errorf("left %+v", left)
	}
	if r.st.AgentFoldOpen() || len(r.h.stopCalls) != 0 {
		t.Error("a plan changed something")
	}
}

// Another pane open, or no poll yet: the plan says so, so the tab asks
// nothing (the owner must not find out after y).
func TestPlanRestartKeysRefusesWhileAPaneIsOpen(t *testing.T) {
	r, row, _ := keysRig(t)
	r.st.fold = &agentFold{Phase: foldReady, Mode: modeRestartAll}
	if restart, _, refuse := r.st.PlanRestartKeys([]string{row.Key}); len(restart) != 0 || !strings.Contains(refuse, "already open") {
		t.Errorf("restart %v refuse %q", restart, refuse)
	}
	r.st.fold = nil
	r.h.polled = false
	if restart, _, refuse := r.st.PlanRestartKeys([]string{row.Key}); len(restart) != 0 || refuse == "" {
		t.Errorf("before the first poll: %v %q", restart, refuse)
	}
}

// The tester's steps: the question named parent for a restart and left busy
// alone while it worked; busy finishes before y. y restarts parent only.
func TestRestartKeysNowNeverAddsTheOneTheQuestionLeftAlone(t *testing.T) {
	r, row, busy := keysRig(t)
	restart, left, _ := r.st.PlanRestartKeys([]string{row.Key, busy.Key})
	if len(restart) != 1 || len(left) != 1 {
		t.Fatalf("the question: %v %v", restart, left)
	}
	r.h.restartRows[1].State = "idle" // busy is free now
	cmd, started := r.st.RestartKeysNow(restart, nil)
	if !started || !r.st.AgentFoldOpen() || r.st.fold.Mode != modeRestartAll || r.st.fold.Phase != foldWorking {
		t.Fatal("the :restart pane does not follow the run")
	}
	drain(t, r.st, cmd)
	if want := []string{"par %3 300"}; !reflect.DeepEqual(r.h.stopCalls, want) {
		t.Errorf("stops = %v, want %v (only the one the question named)", r.h.stopCalls, want)
	}
	if len(r.h.resumes) != 1 || r.h.resumes[0].ID != "sess-P1" {
		t.Errorf("resumes = %v", r.h.resumes)
	}
}

// One the question named that can't be restarted any more at y (it started
// working) is dropped, and the run's last line names it with why; so is one
// the caller dropped (gone) and one that left the list.
func TestRestartKeysNowNamesTheOnesItDropped(t *testing.T) {
	r, row, _ := keysRig(t)
	other := restartRow("other2", 103)
	other.State = "working"
	r.h.restartRows = append(r.h.restartRows, other)
	picks := []RestartPick{{Key: row.Key, Name: "parent"}, {Key: other.Key, Name: "other2"}, {Key: "claude:nobody", Name: "nobody"}}
	cmd, started := r.st.RestartKeysNow(picks, []RestartLeft{{Name: "gone", Why: "it no longer keeps an old list"}})
	if !started {
		t.Fatalf("not started: %q", r.h.notice)
	}
	drain(t, r.st, cmd)
	if want := []string{"par %3 300"}; !reflect.DeepEqual(r.h.stopCalls, want) {
		t.Errorf("stops = %v", r.h.stopCalls)
	}
	for _, want := range []string{"Restarted 1 of 4 agents", "other2 (", "working", "nobody (it is not on the agent list any more)", "gone (it no longer keeps an old list)"} {
		if !strings.Contains(r.h.notice, want) {
			t.Errorf("the last line %q does not say %q", r.h.notice, want)
		}
	}
}

func TestRestartKeysNowRefusals(t *testing.T) {
	t.Run("a pane is open", func(t *testing.T) {
		r, row, _ := keysRig(t)
		r.st.fold = &agentFold{Phase: foldWorking, Mode: modeRestartAll}
		cmd, started := r.st.RestartKeysNow([]RestartPick{{Key: row.Key, Name: "parent"}}, nil)
		drain(t, r.st, cmd)
		if started || len(r.h.stopCalls) != 0 || !strings.Contains(r.h.notice, "already open") {
			t.Errorf("stops %v notice %q", r.h.stopCalls, r.h.notice)
		}
	})
	t.Run("not polled", func(t *testing.T) {
		r, row, _ := keysRig(t)
		r.h.polled = false
		cmd, started := r.st.RestartKeysNow([]RestartPick{{Key: row.Key, Name: "parent"}}, nil)
		drain(t, r.st, cmd)
		if started || len(r.h.stopCalls) != 0 || r.st.AgentFoldOpen() {
			t.Errorf("stops %v", r.h.stopCalls)
		}
	})
	t.Run("only busy ones", func(t *testing.T) {
		r, _, busy := keysRig(t)
		cmd, started := r.st.RestartKeysNow([]RestartPick{{Key: busy.Key, Name: "busy"}}, nil)
		drain(t, r.st, cmd)
		if started || len(r.h.stopCalls) != 0 || r.st.AgentFoldOpen() || !strings.HasPrefix(r.h.notice, "Nothing was restarted: busy (") {
			t.Errorf("stops %v notice %q", r.h.stopCalls, r.h.notice)
		}
	})
}
