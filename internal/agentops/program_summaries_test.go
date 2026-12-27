package agentops

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestFoldAndShipReadACopyOfTheAgentsOwnConversation(t *testing.T) {
	for _, c := range []struct {
		id, conversation string
		child            func(r *foldRig)
	}{
		{programs.IDCodex, "t-1", func(r *foldRig) {
			codexChild(r)
			r.h.sources[r.child.LiveKey] = SideSource{Fork: "t-1"}
		}},
		{programs.IDOpenCode, ocSession, func(r *foldRig) { ocChild(r) }},
	} {
		for name, run := range map[string]func(r *foldRig, t *testing.T){
			"fold": func(r *foldRig, t *testing.T) { r.open(t) },
			"ship": func(r *foldRig, t *testing.T) { r.ship(t) },
		} {
			t.Run(c.id+"/"+name, func(t *testing.T) {
				r := newFoldRig(t, true)
				c.child(r)
				var built []string
				r.st.Factory = func(id, _, _ string) (llm.Provider, error) {
					built = append(built, id)
					return r.fake, nil
				}
				run(r, t)
				reqs := r.fake.AllRequests()
				if len(built) != 1 || built[0] != c.id || len(reqs) != 1 || reqs[0].ForkFrom != c.conversation || reqs[0].Dir != r.cwt {
					t.Fatalf("built %q, requests %+v, notice %q", built, reqs, r.h.notice)
				}
				if f := r.st.fold; f == nil || !f.Forked || f.Tail || f.Summary == "" {
					t.Errorf("fold %+v", f)
				}
			})
		}
	}
}
