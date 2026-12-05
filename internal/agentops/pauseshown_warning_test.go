package agentops

import (
	"reflect"
	"strings"
	"testing"
)

// layoutWarning stands in for tmuxdesk.LayoutError: the agent was put back, but
// tmux would not restore the window's layout. The agent actions only know the
// IsWarning method.
type layoutWarning struct{}

func (layoutWarning) Error() string {
	return "tmux would not restore the window's layout (no such window)"
}
func (layoutWarning) IsWarning() bool { return true }

// A put-back that only failed to restore the layout is a put-back: the pause
// goes on and the agent is stopped, and the notice passes the warning on.
func TestPauseShownGoesOnWhenOnlyTheLayoutRestoreFailed(t *testing.T) {
	r := newFoldRig(t, true)
	r.h.shownPane = "%5"
	r.h.hideErr = layoutWarning{}
	r.pause(t)
	r.press(t, "y")
	if want := []string{"hide", "stop"}; !reflect.DeepEqual(r.h.calls, want) {
		t.Errorf("calls = %v, want %v", r.h.calls, want)
	}
	if n := r.h.tree.Get(r.child.ID); !n.Paused {
		t.Errorf("not paused: notice %q", r.h.notice)
	}
	for _, want := range []string{"Paused", "put back from beside Arbor", "layout"} {
		if !strings.Contains(r.h.notice, want) {
			t.Errorf("notice lacks %q: %q", want, r.h.notice)
		}
	}
}
