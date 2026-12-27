package agentops

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestYAfterDEndsTheAgentAndItsRecordOnEveryProgram(t *testing.T) {
	for _, k := range programs.All() {
		t.Run(k.ID, func(t *testing.T) {
			st, h, n := quitRig(t, k.Runtime)
			drain(t, st, st.BeginDeleteAgent())
			if q := st.StopPrompt(); !strings.HasPrefix(q, "Delete keen? y/n") {
				t.Fatalf("asked %q, notice %q", q, h.notice)
			}
			drain(t, st, st.StopKey(keyOf("y")))
			if ended := len(h.quits) + len(h.stopCalls); ended != 1 {
				t.Errorf("ended %d times: quits %v, stops %v", ended, h.quits, h.stopCalls)
			}
			if !n.EndedByYou || n.Status != tree.StatusKilled || !strings.HasPrefix(h.notice, "Deleted keen.") {
				t.Errorf("record %+v, notice %q", n, h.notice)
			}
		})
	}
}
