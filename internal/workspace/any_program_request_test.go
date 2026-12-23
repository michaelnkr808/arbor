package workspace

import (
	"strings"
	"testing"
	"time"
)

func TestASpecialistOfAnAnyProgramIdentityNamesNoProgramUntilTheOwnerPicks(t *testing.T) {
	anyone := Role{Name: "Anyone", Kind: RoleAgent, Models: map[string]string{BackendCodex: "gpt-5.5"}}
	if got := SpecialistProgram(anyone, ""); got != "" {
		t.Errorf("no program asked: %q, want none", got)
	}
	if got := SpecialistProgram(anyone, BackendGrok); got != BackendGrok {
		t.Errorf("grok asked: %q", got)
	}
	if err := CheckSpecialistOn(anyone, "", ""); err != nil {
		t.Errorf("no program named: %v", err)
	}
	if err := CheckSpecialistOn(anyone, "", "gpt-5.5"); err == nil || !strings.Contains(err.Error(), "name the program too") {
		t.Errorf("a model with no program: %v", err)
	}
	r := Request{Kind: RequestSpecialist, Craft: "Anyone", Created: time.Now()}
	if got := requestFacts(r, anyone); strings.Contains(got, "Claude Code") || !strings.Contains(got, "y asks you for the program and model") {
		t.Errorf("facts %q", got)
	}
}
