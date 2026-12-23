package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestTheIdentitiesPageReadsTheSharedModelLists(t *testing.T) {
	sc := pickScene(t, anyoneAsks)
	listing(t, "agy", agyLines)
	lists := sc.m.settingsHost().RoleLists(programs.ByID(programs.IDAntigravity))()
	if len(lists.Models) != 1 || lists.Models[0].Value != "gemini-4-hydrogen-high" || lists.Models[0].Name != "Gemini 4 Hydrogen" {
		t.Errorf("models %+v", lists.Models)
	}
	for _, slug := range []string{"gemini-4-hydrogen-high", "gemini-4-hydrogen-low"} {
		if got := strings.Join(lists.Efforts[slug], " "); got != "low high" {
			t.Errorf("%s levels %q", slug, got)
		}
	}
	listing(t, "grok", "Available models:\\n  * grok-4\\n")
	lists = sc.m.settingsHost().RoleLists(programs.ByID(programs.IDGrok))()
	if len(lists.Models) != 1 || lists.Models[0].Value != "grok-4" || strings.Join(lists.Efforts["grok-4"], " ") != "none minimal low medium high xhigh max" {
		t.Errorf("grok %+v", lists)
	}
}
