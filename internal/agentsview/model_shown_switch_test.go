package agentsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/modellist"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestAShownNameIsMatchedToExactlyOneListedModel(t *testing.T) {
	grok, agy, muse := programs.ByID(programs.IDGrok), programs.ByID(programs.IDAntigravity), programs.ByID(programs.IDMuse)
	levels := modellist.Result{Models: modellist.ParseTabLines(hydrogenLines+"solo-high\tSolo (High)\ntwin-a\tTwin\ntwin-b\tTwin\n", "")}
	for _, c := range []struct {
		k           programs.Kind
		list        modellist.Result
		shown, want string
	}{
		{grok, modellist.Result{Names: []string{"grok-4.7", "grok-4.7-fast", "grok-4"}}, "Grok 4.7", "grok-4.7"},
		{grok, modellist.Result{Names: []string{"grok-4.7", "grok-4.7-fast"}}, "Grok 4.7 Fast", "grok-4.7-fast"},
		{grok, modellist.Result{Names: []string{"grok-4.7", "grok-4.7"}}, "Grok 4.7", "grok-4.7"},
		{grok, modellist.Result{Names: []string{"x/grok", "x-grok"}}, "X Grok", ""},
		{grok, modellist.Result{Names: []string{"grok-4.7"}, Builtin: true}, "Grok 4.7", ""},
		{grok, modellist.Result{}, "Grok 4.7", ""},
		{agy, levels, "Gemini 4 Hydrogen (low)", "gemini-4-hydrogen-low"},
		{agy, levels, "Gemini 4 Hydrogen (medium)", ""},
		{agy, levels, "gemini-4-hydrogen-high", "gemini-4-hydrogen-high"},
		{agy, levels, "Plain Model (high)", "plain"},
		{agy, levels, "Solo (high)", "solo-high"},
		{agy, levels, "Twin (high)", ""},
		{muse, modellist.Result{Names: []string{"muse-large", "muse-small"}}, "muse-small", "muse-small"},
		{muse, modellist.Result{Names: []string{"meta/muse-small"}}, "muse-small", ""},
	} {
		if got := listedAs(c.k, c.list, c.shown); got != c.want {
			t.Errorf("%s: %q is %q, want %q", c.k.Name, c.shown, got, c.want)
		}
	}
}

func TestASwitchTheListSettlesNeedsNothingOfTheIdentity(t *testing.T) {
	k := programs.ByID(programs.IDGrok)
	r, _ := resumeRig(t)
	was := knownModels
	t.Cleanup(func() { knownModels = was })
	knownModels = func(programs.Kind) (modellist.Result, bool) {
		return modellist.Result{Names: []string{"grok-4.7", "grok-5"}, Models: []modellist.Model{{Name: "grok-4.7"}, {Name: "grok-5"}}}, true
	}
	litIdentity(t, r.h.ws, k, "agent", "grok-9")
	n := &tree.Node{Type: tree.NodeAgent, AgentRuntime: k.Runtime, AgentRole: "Lit", AgentModel: "grok-4.7", ModelFrom: tree.ModelOfIdentity, ModelSeen: "Grok 4.7", ModelShown: "Grok 4.7"}
	if why := r.s.identityModelProblem(n); !strings.Contains(why, "doesn't list") {
		t.Errorf("nobody switched: %q", why)
	}
	n.ModelShown = "Grok 5"
	if why := r.s.identityModelProblem(n); why != "" {
		t.Errorf("switched to a listed model: %q", why)
	}
}
