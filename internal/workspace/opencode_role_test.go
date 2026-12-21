package workspace

import (
	"slices"
	"testing"
)

func TestAnIdentityMayNameOpenCodeAsItsAgentsProgram(t *testing.T) {
	if !slices.Contains(RoleBackends(), BackendOpenCode) || BackendOpenCode != "opencode" {
		t.Errorf("backends %v", RoleBackends())
	}
	if !CanDo(BackendOpenCode, RoleAgent) || !CanDo(BackendOpenCode, RoleHeadless) || !CanDo(BackendOpenCode, RoleReview) {
		t.Error("an OpenCode identity can be an agent, a headless job or a review")
	}
	r := Role{Name: "Ox", Kind: RoleAgent, Backend: BackendOpenCode}
	if err := r.validate(map[string]bool{}); err != nil {
		t.Errorf("agent: %v", err)
	}
	r.Kind = RoleHeadless
	if err := r.validate(map[string]bool{}); err != nil {
		t.Errorf("headless: %v", err)
	}
}
