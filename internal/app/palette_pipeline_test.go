package app

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
)

// Adding :pipeline took no letters from the words before it: each short
// prefix runs what it ran before the page came, a person's own "lint" is
// found by ":lin" again, and the page itself is found from ":pip" on.
func TestPipelineTookNoPrefixFromOtherWords(t *testing.T) {
	m := newHomeEnv(t, true, keys.DefaultSettings()).m
	writeCommands(t, m, `{"version": 1, "commands": [{"name": "lint", "run": "make lint"}]}`)
	m.ownLoad()
	if m.own.problem != "" {
		t.Fatalf("problem = %q", m.own.problem)
	}
	for word, want := range map[string]string{
		"p": "project", "pi": "autopilot", "pl": "autopilot", "li": "specialist", "pe": "specialist",
		"el": "specialist", "in": "machines", "lin": "lint",
		"pip": "pipeline", "pipe": "pipeline", "pipeline": "pipeline",
	} {
		got := m.paletteMatches(word)
		name := ""
		if len(got) > 0 {
			name = got[0].name
		}
		if name != want {
			t.Errorf(":%s runs %q, want %q", word, name, want)
		}
	}
	if got := m.paletteMatches("lin"); len(got) == 0 || got[0].own == nil {
		t.Error(":lin does not run the person's own lint")
	}
	found := false
	for _, c := range m.paletteMatches("") {
		found = found || c.name == "pipeline"
	}
	if !found {
		t.Error("an empty palette does not list pipeline")
	}
}
