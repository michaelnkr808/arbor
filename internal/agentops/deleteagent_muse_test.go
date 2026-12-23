package agentops

import (
	"reflect"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestDQuitsAMuseCodeAgentWithItsOwnExitAndForgetsIt(t *testing.T) {
	st, h, n := quitRig(t, "muse")
	drain(t, st, st.BeginDeleteAgent())
	if !st.StopPending() {
		t.Fatalf("d did not ask; notice %q", h.notice)
	}
	if q := st.StopPrompt(); !strings.Contains(q, "Delete keen? y/n (types /exit, its own quit, and ends its pane only if it does not quit)") {
		t.Errorf("prompt %q", q)
	}
	drain(t, st, st.StopKey(keyOf("y")))
	want := []quitCall{{"keen", "%1", 100, programs.Quit{ID: programs.IDMuse, Typed: "/exit", Shows: "Quit when idle", PickedByColour: true, OnlyIdle: true}}}
	if !reflect.DeepEqual(h.quits, want) || len(h.stopCalls) != 0 {
		t.Fatalf("quits %v, stops %v", h.quits, h.stopCalls)
	}
	if !n.EndedByYou || n.Status != tree.StatusKilled || h.notice != "Deleted keen." {
		t.Errorf("node %+v, notice %q", n, h.notice)
	}
}

func TestDOnAMuseCodeAgentArborDidNotStartIsRefused(t *testing.T) {
	st, h, n := quitRig(t, "muse")
	n.Process = tree.Process{}
	drain(t, st, st.BeginDeleteAgent())
	if st.StopPending() || len(h.quits) != 0 || !strings.HasPrefix(h.notice, "Arbor has no record of starting this agent") {
		t.Errorf("pending %v, quits %v, notice %q", st.StopPending(), h.quits, h.notice)
	}
}
