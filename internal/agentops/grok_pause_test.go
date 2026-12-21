package agentops

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestOnlyAGrokBuildAgentInASessionArborNamedCanBePaused(t *testing.T) {
	n := &tree.Node{AgentRuntime: "grok", ResumeID: "6f1e2d3c-1111-4abc-8def-0123456789ab"}
	if why := pauseKindRefusal(n); why != "" {
		t.Errorf("named: %q", why)
	}
	for _, id := range []string{"", "ses_0123456789abcdefghijABCDEF", "latest"} {
		n.ResumeID = id
		if why := pauseKindRefusal(n); !strings.Contains(why, "Arbor doesn't know which Grok Build session it is in") {
			t.Errorf("%q: %q", id, why)
		}
	}
	n.ResumeID, n.Outside = "6f1e2d3c-1111-4abc-8def-0123456789ab", true
	if why := pauseKindRefusal(n); why != "Arbor didn't start this Grok Build agent, so it doesn't know which Grok Build session it is in" {
		t.Errorf("outside: %q", why)
	}
}

func TestPausingAGrokBuildAgentTypesItsOwnExit(t *testing.T) {
	st, h, _ := quitRig(t, "grok")
	why, err := stopOwnAgent(t.Context(), st.host, "grok", "keen", "%1", 100, true)
	if err != nil || why == "" || len(h.quits) != 1 || h.quits[0].quit.Typed != "/exit" || len(h.stopCalls) != 0 {
		t.Errorf("why %q err %v quits %v stops %v", why, err, h.quits, h.stopCalls)
	}
}
