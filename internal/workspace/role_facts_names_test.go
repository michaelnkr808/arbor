package workspace

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestRequestFactsNameEachProgramAsItNamesItself(t *testing.T) {
	for _, id := range RoleBackends() {
		if id == BackendClaudeCode {
			continue
		}
		role := Role{Name: "Fx", Kind: RoleAgent, Backend: id, Model: "old", Models: map[string]string{id: "used"}}
		got := requestFacts(Request{}, role)
		if !strings.HasSuffix(got, "on "+programs.ByID(id).Name) || !strings.Contains(got, "model used") {
			t.Errorf("%s: %q", id, got)
		}
	}
}
