package workspace

import (
	"slices"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestAWorkersPageGivesTheTablesWordsOnEveryProgram(t *testing.T) {
	for _, k := range programs.All() {
		r := Role{Name: "Lit search", File: "lit.md", Kind: RoleWorker, When: "finding papers", Prompt: "Find papers.", Backend: k.ID}
		gaps := HelperGaps(NewHelperAnswers([]Role{r}, map[string]HelperAnswer{k.ID: {}}), r)
		if why := k.Lacks(programs.WorkerHelpers); slices.Contains(gaps, why+".") != (why != "") {
			t.Errorf("%s: %q, the table says %q", k.Name, gaps, why)
		}
	}
}
