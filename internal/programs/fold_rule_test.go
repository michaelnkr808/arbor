package programs

import "testing"

func TestBranchAndFoldAreDecidedApart(t *testing.T) {
	for _, k := range []Kind{ByID(IDClaudeCode), ByID(IDCodex)} {
		if !k.Allows(Branch) || !k.Allows(Fold) || k.Rule(Fold).Ref == "" {
			t.Errorf("%s: branch %v fold %v", k.Name, k.Allows(Branch), k.Allows(Fold))
		}
	}
	oc := ByID(IDOpenCode)
	if !oc.Allows(Branch) {
		t.Error("an OpenCode agent can't be branched")
	}
	if !oc.Allows(Fold) || oc.Rule(Fold).Ref == "" {
		t.Errorf("OpenCode fold: %+v", oc.Rule(Fold))
	}
	for _, id := range []string{IDGrok, IDAntigravity, IDMuse} {
		k := ByID(id)
		if k.Allows(Branch) != (id == IDGrok) {
			t.Errorf("%s: branch %v", k.Name, k.Allows(Branch))
		}
		if ok, why := k.May(Fold); ok || why != "Arbor can't fold "+k.Name+" agents yet" {
			t.Errorf("%s fold: %v %q", k.Name, ok, why)
		}
	}
}
