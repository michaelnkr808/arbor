package modellist

import (
	"slices"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestAHiddenModelIsKeptApartFromTheListedOnes(t *testing.T) {
	out := `{"models":[
		{"slug":"gpt-a","visibility":"list","priority":1,"supported_reasoning_levels":[{"effort":"low"}]},
		{"slug":"gpt-hidden","visibility":"hide","priority":2,"default_reasoning_level":"max","supported_reasoning_levels":[{"effort":"max"}]}]}`
	form := formats[programs.CatalogCodexJSON]
	names, models, _, err := form.read(programs.ByID("codex"), out)
	if err != nil || !slices.Equal(names, []string{"gpt-a"}) || len(models) != 1 {
		t.Errorf("listed %q %v %v", names, models, err)
	}
	got := form.unlisted(out)
	if len(got) != 1 || got[0].Name != "gpt-hidden" || got[0].DefaultEffort != "max" || !slices.Equal(got[0].Efforts, []string{"max"}) {
		t.Errorf("unlisted %+v", got)
	}
}
