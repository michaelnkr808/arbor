package programs

import "testing"

func TestEveryRowSaysWhichKeyVariablesItStrips(t *testing.T) {
	for _, k := range All() {
		l := k.Launch()
		if !l.KeepsKeys && (len(l.StripEnv) > 0) == l.StripOnlyShared {
			t.Errorf("%s: a row names its own key variables (StripEnv) or says it strips only the shared ones (StripOnlyShared), exactly one of the two", k.Name)
		}
	}
}
