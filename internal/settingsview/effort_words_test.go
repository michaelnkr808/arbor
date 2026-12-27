package settingsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestAnIdentitysEffortLineGivesTheTablesWords(t *testing.T) {
	s, _ := identities(t)
	for _, k := range programs.All() {
		why := k.Lacks(programs.Effort)
		if why == "" {
			continue
		}
		r := workspace.Role{Name: "x", Kind: workspace.RoleAgent, Backend: k.ID}
		if got := s.listsNote(r, "effort"); got != why {
			t.Errorf("%s: note %q, want %q", k.Name, got, why)
		}
		if got := roleHint(r, "effort"); got != "nothing: "+why {
			t.Errorf("%s: hint %q, want %q", k.Name, got, why)
		}
	}
}
