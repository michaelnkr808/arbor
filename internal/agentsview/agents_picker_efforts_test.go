package agentsview

import (
	"slices"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestOnlyProgramsWhoseListCarriesLevelsWaitForIt(t *testing.T) {
	waits := map[string]bool{programs.IDCodex: true, programs.IDAntigravity: true}
	for _, k := range programs.All() {
		for name, ms := range map[string]listedModels{
			"loading":  {state: fetchLoading},
			"retrying": {state: fetchFailed, retrying: true},
		} {
			got := effortMenu(k, ms, "", "")
			loading := slices.ContainsFunc(got, func(it menuItem) bool { return it.name == "levels are loading…" })
			if loading != waits[k.ID] {
				t.Errorf("%s while %s: waits for levels %v, want %v", k.Name, name, loading, waits[k.ID])
			}
			if !waits[k.ID] && !slices.Equal(got, effortItems(k)) {
				t.Errorf("%s while %s: %+v, want its own levels", k.Name, name, got)
			}
		}
	}
}
