package keys

import "testing"

func TestAllKeyVariablesOnlyCopiesAReadyList(t *testing.T) {
	AllKeyVariables()
	if n := testing.AllocsPerRun(100, func() { AllKeyVariables() }); n > 1 {
		t.Errorf("AllKeyVariables allocates %v times a call, want at most 1", n)
	}
}
