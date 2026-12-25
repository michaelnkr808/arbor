package agentsview

import (
	"context"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestAModelNobodyExplainedIsKeptAndSaid(t *testing.T) {
	k := programs.ByID(programs.IDClaudeCode)
	r, _ := resumeRig(t)
	litIdentity(t, r.h.ws, k, "agent", "opus")
	for _, from := range []string{tree.ModelOfIdentity, tree.ModelPicked, tree.ModelDefault, tree.ModelUnnamed} {
		opts := tmuxdesk.StartOptions{Program: k.Program, Model: "opus"}
		g := modelGiven(r.s.modelNow(context.Background(), &opts, "Lit", from, shownModel{ran: "claude-sonnet-4-5"}), opts)
		if g.model != "claude-sonnet-4-5" || g.from != tree.ModelPicked || g.was != "kept on Sonnet, it was switched while it ran" {
			t.Errorf("from %q: %+v", from, g)
		}
	}
	opts := tmuxdesk.StartOptions{Program: k.Program, Model: "sonnet"}
	if g := modelGiven(r.s.modelNow(context.Background(), &opts, "Lit", tree.ModelOfIdentity, shownModel{}), opts); g.model != "opus" || g.was != "" {
		t.Errorf("nothing changed: %+v", g)
	}
}
