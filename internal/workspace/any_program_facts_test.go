package workspace

import (
	"strings"
	"testing"
	"time"
)

func TestARequestWithNoProgramSaysTheIdentitySkipsPermissionPrompts(t *testing.T) {
	r := Request{Kind: RequestSpecialist, Craft: "Anyone", Created: time.Now()}
	got := requestFacts(r, Role{Name: "Anyone", Kind: RoleAgent, SkipPermissions: true, Permission: "plan"})
	for _, want := range []string{"skips permission prompts on any program you pick", "permission plan on Claude Code", "y asks you for the program and model"} {
		if !strings.Contains(got, want) {
			t.Errorf("facts %q lack %q", got, want)
		}
	}
	if !strings.HasPrefix(got, "skips permission prompts") {
		t.Errorf("a narrow line would cut it: %q", got)
	}
}
