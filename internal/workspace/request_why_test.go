package workspace

import (
	"strings"
	"testing"
)

func TestAWhyTooLongIsRefusedWhole(t *testing.T) {
	ask := SpecialistAsk{Name: "lit", Why: strings.Repeat("é", maxWhy)}
	if why, err := checkSpecialistAsk(ask); err != nil || why != ask.Why {
		t.Errorf("%d characters: %q, %v", maxWhy, why, err)
	}
	ask.Why += "é"
	if why, err := checkSpecialistAsk(ask); err == nil || why != "" || !strings.Contains(err.Error(), "201 characters and may have at most 200") {
		t.Errorf("201 characters: %q, %v", why, err)
	}
	ask.Why = strings.Repeat("a", 100) + "\n\n" + strings.Repeat(" ", 200) + "b"
	if why, err := checkSpecialistAsk(ask); err != nil || !strings.HasSuffix(why, "a b") {
		t.Errorf("counted before the spaces were made one: %q, %v", why, err)
	}
}
