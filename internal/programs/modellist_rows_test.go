package programs

import "testing"

func TestEveryProgramHasAModelListOrSaysWhyNot(t *testing.T) {
	for _, k := range append(All(), unknown) {
		ok, reason := k.ModelList()
		if ok == (reason != "") {
			t.Errorf("%s: list %v, reason %q: a program has a model list or a reason it has none", k.Name, ok, reason)
		}
	}
}
