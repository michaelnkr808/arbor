package agentops

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestAnAgentWithNoPaneOnItsRecordIsNotBranchedAndSaysWhatHelps(t *testing.T) {
	eachNamed(t, func(t *testing.T, r *foldRig, _ *showingHost, _ programs.Kind, own, _ string) {
		if id, why, still := r.st.SessionToCopy(r.child, ""); id != own || why != "" || still == nil {
			t.Fatalf("with its pane: %q %q", id, why)
		}
		was := r.child.Process.TmuxPane
		r.child.Process.TmuxPane = ""
		id, why, _ := r.st.SessionToCopy(r.child, "")
		if id != "" || !strings.HasPrefix(why, notInTmux) || !strings.HasSuffix(why, "start a new agent with c and branch that one") {
			t.Errorf("with no pane: %q %q", id, why)
		}
		r.child.Process.TmuxPane, r.child.Paused = was, true
		if id, why, _ = r.st.SessionToCopy(r.child, ""); id != "" || why != "it is not running; bring it back first" {
			t.Errorf("paused: %q %q", id, why)
		}
	})
}
