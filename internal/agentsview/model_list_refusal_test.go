package agentsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/modellist"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestOnlyAListTheProgramItselfGaveStopsAStartAgain(t *testing.T) {
	eachIdentityProgram(t, func(t *testing.T, k programs.Kind) {
		before, now := modelsFor(k)
		r, _ := resumeRig(t)
		list := modellist.Result{Names: []string{before}, Models: []modellist.Model{{Name: before}}, Builtin: true}
		was := knownModels
		t.Cleanup(func() { knownModels = was })
		knownModels = func(programs.Kind) (modellist.Result, bool) { return list, true }
		litIdentity(t, r.h.ws, k, "agent", now)
		n := &tree.Node{Type: tree.NodeAgent, AgentRuntime: k.Runtime, AgentRole: "Lit", AgentModel: before, ModelFrom: tree.ModelOfIdentity}
		if why := r.s.StartAgainRefusal(n); strings.Contains(why, "doesn't list") {
			t.Errorf("a list built into the program: %q", why)
		}
		list.Builtin = false
		if why := r.s.StartAgainRefusal(n); !strings.Contains(why, k.Name+" doesn't list") {
			t.Errorf("the program's own list: %q", why)
		}
	})
}
