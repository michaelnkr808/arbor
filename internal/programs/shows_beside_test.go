package programs

import "testing"

func TestEveryKnownProgramIsShownBesideTheListAndNoUnknownOne(t *testing.T) {
	for _, k := range All() {
		if !k.ShowsBeside() {
			t.Errorf("%s is not shown beside the list", k.Name)
		}
	}
	for _, k := range []Kind{ByID("zzz"), ByRuntime("ollama"), {}} {
		if k.ShowsBeside() {
			t.Errorf("an unknown program %q is shown", k.ID)
		}
	}
}
