package codexcli

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

var liveOrder = []string{"gpt-6.2-sol", "gpt-6.2-astra", "gpt-6.1-terra", "gpt-6.1-sol", "gpt-6-astra", "gpt-6-sol", "gpt-6-luna", "gpt-5.6-luna"}

func TestParseCatalogReadsNamesLevelsAndDefaultsInPriorityOrder(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "codex-live-0.166.0-trimmed.json"))
	if err != nil {
		t.Fatal(err)
	}
	models, err := ParseCatalog(data)
	if err != nil {
		t.Fatal(err)
	}
	var slugs []string
	for _, m := range models {
		slugs = append(slugs, m.Slug)
	}
	if !slices.Equal(slugs, liveOrder) {
		t.Fatalf("slugs %q", slugs)
	}
	first, luna := models[0], models[6]
	if first.Display != "GPT-6.2-Sol" || first.DefaultEffort != "low" || !slices.Equal(first.Efforts, []string{"low", "medium", "high", "xhigh", "max", "ultra"}) {
		t.Errorf("first %+v", first)
	}
	if luna.Slug != "gpt-6-luna" || luna.DefaultEffort != "medium" || slices.Contains(luna.Efforts, "ultra") {
		t.Errorf("luna %+v", luna)
	}
	if models[2].Display != "GPT-6.1 Terra" {
		t.Errorf("terra %+v", models[2])
	}
}

func TestParseCatalogDropsUnsafeDisplayNamesAndLevels(t *testing.T) {
	models, err := ParseCatalog([]byte(`{"models":[
		{"slug":"a","visibility":"list","display_name":"bad\u001b[31m","default_reasoning_level":"ultra","supported_reasoning_levels":[{"effort":"low"},{"effort":"Hi Gh"},{"effort":"low"},{"effort":5}]},
		{"slug":"b","visibility":"list","display_name":5,"priority":"x","supported_reasoning_levels":"junk"}
	]}`))
	if err != nil || len(models) != 2 {
		t.Fatalf("%+v %v", models, err)
	}
	if a := models[0]; a.Display != "" || a.DefaultEffort != "" || !slices.Equal(a.Efforts, []string{"low"}) {
		t.Errorf("a %+v", a)
	}
	if b := models[1]; b.Slug != "b" || b.Display != "" || b.Efforts != nil {
		t.Errorf("b %+v", b)
	}
}
