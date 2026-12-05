package app

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
)

// Arbor starts on Home, which is drawn on the one screen.
func TestOneScreenStartGoesToTheOneScreen(t *testing.T) {
	e := homeEnvAt(t, keys.DefaultSettings(), 80, 24)
	if e.m.view != common.ViewAgents {
		t.Errorf("Arbor started in view %v, want the one screen (the Agents view)", e.m.view)
	}
	if !e.m.oneShowing() {
		t.Error("the one screen is not what is showing")
	}
}
