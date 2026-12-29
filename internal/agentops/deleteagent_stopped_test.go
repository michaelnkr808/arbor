package agentops

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestDSaysAStoppedAgentMustBeContinuedFirst(t *testing.T) {
	for _, k := range programsFoundByPane(t) {
		t.Run(k.Runtime, func(t *testing.T) {
			st, h, _ := foundRig(t, k)
			h.found, h.cant = tmuxdesk.FoundAgent{Stopped: true}, "its process is stopped"
			drain(t, st, st.BeginDeleteAgent())
			if st.StopPending() || len(h.ended) != 0 || !strings.Contains(h.notice, "is stopped") || !strings.Contains(h.notice, "continue it first") {
				t.Errorf("asks %v, ended %+v, notice %q", st.StopPending(), h.ended, h.notice)
			}
		})
	}
}
