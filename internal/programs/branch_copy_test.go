package programs

import (
	"slices"
	"testing"
)

func TestGrokBuildCopiesASessionInItsOwnStart(t *testing.T) {
	g := ByID(IDGrok)
	if !g.Allows(Branch) || g.Allows(Fold) || g.Rule(Branch).Ref == "" {
		t.Errorf("branch %+v, fold %+v", g.Rule(Branch), g.Rule(Fold))
	}
	l := g.Launch()
	if got := Filled(l.Fork, "OLD", "/w"); !slices.Equal(got, []string{"--resume", "OLD", "--fork-session"}) || !slices.Contains(l.Fork, l.ForkFlag) {
		t.Errorf("fork words %q, flag %q", got, l.ForkFlag)
	}
	for _, k := range All() {
		if k.ID != IDGrok && k.Launch().ForkFlag != "" {
			t.Errorf("%s names its own copy", k.Name)
		}
	}
}

func TestTheProgramsArborCannotBranchYetSayTheProgramItselfCan(t *testing.T) {
	for id, want := range map[string]string{
		IDAntigravity: "Arbor can't branch Antigravity agents yet: Antigravity can copy a conversation, but Arbor hasn't built that yet",
		IDMuse:        "Arbor can't branch Muse Code agents yet: Muse Code can copy a session (its own /fork makes one), but Arbor hasn't built that yet",
	} {
		if ok, why := ByID(id).May(Branch); ok || why != want {
			t.Errorf("%s: %v %q", id, ok, why)
		}
	}
}
