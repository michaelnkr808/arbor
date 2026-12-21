package agentops

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestDOnAGrokBuildAgentTypesItsOwnExitAndSaysDeleted(t *testing.T) {
	st, h, n := quitRig(t, "grok")
	drain(t, st, st.BeginDeleteAgent())
	if q := st.StopPrompt(); !strings.Contains(q, "Delete keen? y/n (types /exit, its own quit, and ends its pane only if it does not quit)") {
		t.Errorf("grok: prompt %q", q)
	}
	drain(t, st, st.StopKey(keyOf("y")))
	if len(h.quits) != 1 || h.quits[0].quit.Typed != "/exit" || len(h.stopCalls) != 0 || !n.EndedByYou || n.Status != tree.StatusKilled {
		t.Fatalf("grok: quits %v, stops %v, node %+v", h.quits, h.stopCalls, n)
	}
	if h.notice != "Deleted keen." {
		t.Errorf("grok: notice %q", h.notice)
	}
}

func TestDSaysWhyItTypedNoQuitIntoAnAntigravityAgent(t *testing.T) {
	for _, why := range []string{
		"Arbor did not type /exit: it is asking a question",
		"Arbor did not type /exit: its pane is shown outside its own session",
		"Arbor took back the /exit it typed, as its list of commands did not have it picked",
	} {
		st, h, n := quitRig(t, "agy")
		h.why = why
		drain(t, st, st.BeginDeleteAgent())
		drain(t, st, st.StopKey(keyOf("y")))
		if !n.EndedByYou {
			t.Fatalf("node %+v", n)
		}
		if want := "Deleted keen. " + why + ", so it ended its pane."; h.notice != want {
			t.Errorf("notice %q, want %q", h.notice, want)
		}
		if strings.Contains(h.notice, "did not quit with its own") {
			t.Errorf("a quit that was never run is said to have failed: %q", h.notice)
		}
	}
}
