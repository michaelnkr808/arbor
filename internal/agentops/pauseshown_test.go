package agentops

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

// A pane shown beside Arbor is in Arbor's session, so a pause puts it back
// first and only then stops it.
func TestPauseShownPutsTheAgentBackBeforeTheStop(t *testing.T) {
	r := newFoldRig(t, true)
	r.h.shownPane = "%5"
	r.pause(t)
	r.press(t, "y")
	if want := []string{"hide", "stop"}; !reflect.DeepEqual(r.h.calls, want) {
		t.Errorf("calls = %v, want %v", r.h.calls, want)
	}
	if n := r.h.tree.Get(r.child.ID); !n.Paused {
		t.Errorf("not paused: notice %q", r.h.notice)
	}
}

// If the put-back fails the stop is skipped and the user is told why.
func TestPauseShownStopsNothingWhenThePutBackFails(t *testing.T) {
	r := newFoldRig(t, true)
	r.h.shownPane = "%5"
	r.h.hideErr = errors.New("tmux said no")
	r.pause(t)
	r.press(t, "y")
	if want := []string{"hide"}; !reflect.DeepEqual(r.h.calls, want) {
		t.Errorf("calls = %v, want %v", r.h.calls, want)
	}
	if len(r.h.stopCalls) != 0 {
		t.Errorf("stopped anyway: %v", r.h.stopCalls)
	}
	if n := r.h.tree.Get(r.child.ID); n.Paused {
		t.Error("paused despite the failed put-back")
	}
	for _, want := range []string{"Not paused", "could not put the agent back", "tmux said no", "nothing was stopped"} {
		if !strings.Contains(r.h.notice, want) {
			t.Errorf("notice lacks %q: %q", want, r.h.notice)
		}
	}
}

// An agent that is not shown is just stopped; nothing is put back.
func TestPauseShownNotShownIsNotPutBack(t *testing.T) {
	r := newFoldRig(t, true)
	r.h.shownPane = "%99" // another pane is shown
	r.pause(t)
	r.press(t, "y")
	if want := []string{"stop"}; !reflect.DeepEqual(r.h.calls, want) {
		t.Errorf("calls = %v, want %v", r.h.calls, want)
	}
}
