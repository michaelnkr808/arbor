package workspace

import (
	"strings"
	"testing"
)

func TestReviewAndHeadlessIdentitiesMayRunOnOpenCode(t *testing.T) {
	for _, kind := range []RoleKind{RoleReview, RoleHeadless, RoleAgent} {
		if !CanDo(BackendOpenCode, kind) {
			t.Errorf("OpenCode can't do %s", kind)
		}
		r := Role{Name: "Ox", Kind: kind, Backend: BackendOpenCode, Model: "opencode/big-pickle"}
		if err := r.validate(map[string]bool{}); err != nil {
			t.Errorf("%s on OpenCode: %v", kind, err)
		}
	}
	for _, b := range []string{BackendGrok, BackendAntigravity, BackendMuse} {
		for _, kind := range []RoleKind{RoleReview, RoleHeadless} {
			r := Role{Name: "Gx", Kind: kind, Backend: b}
			if err := r.validate(map[string]bool{}); err == nil || !strings.Contains(err.Error(), "only runs agents") {
				t.Errorf("%s %s: %v", b, kind, err)
			}
		}
	}
}
