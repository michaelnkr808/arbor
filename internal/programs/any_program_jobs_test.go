package programs

import (
	"strings"
	"testing"
)

func TestOpenCodeRunsReviewsTheFoldSummaryAndHeadlessJobsButNothingUnwatched(t *testing.T) {
	oc := ByID(IDOpenCode)
	for _, a := range []Action{ReviewManual, Headless, Fold} {
		r := oc.Rule(a)
		if !r.Allowed || r.Note == "" || r.Ref == "" {
			t.Errorf("action %d: %+v", a, r)
		}
		if !strings.Contains(r.Note, "denied") {
			t.Errorf("action %d must say every permission is denied: %q", a, r.Note)
		}
	}
	for _, a := range []Action{AutoReview, OutsideCheck} {
		if ok, why := oc.May(a); ok || !strings.Contains(why, "nobody watching") {
			t.Errorf("action %d: %v %q", a, ok, why)
		}
	}
	for _, id := range []string{IDGrok, IDAntigravity, IDMuse} {
		k := ByID(id)
		for _, a := range []Action{ReviewManual, Headless, Fold, AutoReview, OutsideCheck} {
			if k.Allows(a) {
				t.Errorf("%s allows action %d", k.Name, a)
			}
		}
		if why := k.Rule(Headless).Reason; !strings.Contains(why, "OpenCode") || !strings.Contains(why, k.Name) {
			t.Errorf("%s headless reason %q", k.Name, why)
		}
	}
}
