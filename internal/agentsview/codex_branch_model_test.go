package agentsview

import (
	"context"
	"testing"

	"github.com/michaelnkr808/arbor/internal/modellist"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestACodexBranchKnowsTheModelItsParentRunsOn(t *testing.T) {
	for what, c := range map[string]struct{ recorded, from, seen, now, ran, want string }{
		"recorded":               {"gpt-a", tree.ModelPicked, "", "", "", "gpt-a"},
		"switched while it ran":  {"gpt-a", tree.ModelPicked, "", "", "gpt-b", "gpt-b"},
		"switched to an unknown": {"gpt-a", tree.ModelPicked, "gpt-a", "Something else", "", ""},
		"switched to a listed":   {"gpt-a", tree.ModelPicked, "gpt-a", "GPT C", "", "gpt-c"},
		"none known":             {},
	} {
		r := newBranchRig(t, tree.RuntimeCodex)
		t.Cleanup(SetListModels(func(context.Context, programs.Kind) (modellist.Result, error) {
			return modellist.Result{Names: []string{"gpt-a", "gpt-c"}}, nil
		}))
		n := r.parent
		n.AgentModel, n.ModelFrom, n.ModelSeen, n.ModelShown, n.ModelRan = c.recorded, c.from, c.seen, c.now, c.ran
		r.branch(t, "go on")
		if len(r.opts) != 1 || r.opts[0].Fork.Runs != c.want || r.opts[0].Model != "" {
			t.Errorf("%s: %+v, want %q", what, r.opts, c.want)
		}
	}
}
