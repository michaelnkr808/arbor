package agentsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

func TestAGrokRowShowsTheUsageOfTheSessionArborNamed(t *testing.T) {
	const id = "5b6c7d8e-4444-4abc-9def-0123456789ab"
	home := t.TempDir()
	copyInto(t, "../tokens/testdata/grok-usage.json", tokens.GrokUsageFile(home, id))
	basic := []CodexPane{{Name: "gk", Path: "/work/g", Runtime: "grok"}}
	key := programs.ByID(programs.IDGrok).RowKey("gk")
	cache := &tokens.Cache{}
	figs := readPrograms(cache, programTargets(home, nil, basic, func(string) string { return id }, nil))
	if figs[key].Tokens != 14355 || figs[key].Spent.In != 28485 {
		t.Fatalf("figures %+v", figs)
	}
	for name, conv := range map[string]func(string) string{
		"no session":             func(string) string { return "" },
		"not a session id":       func(string) string { return "../" + id },
		"a session with no file": func(string) string { return "6f1e2d3c-1111-4abc-8def-0123456789ab" },
	} {
		if figs := readPrograms(cache, programTargets(home, nil, basic, conv, nil)); len(figs) != 0 {
			t.Errorf("%s: %+v", name, figs)
		}
	}
}

func TestAGrokRecordNamesItsSessionForItsUsage(t *testing.T) {
	const id = "5b6c7d8e-4444-4abc-9def-0123456789ab"
	b := &roleBook{records: map[string]sessionRecord{
		askedKey("p1", "gk"): {node: "n1", runtime: "grok", convs: []string{id, ""}},
		askedKey("p1", "ag"): {node: "n2", runtime: "agy", convs: []string{agyConvID, ""}},
		askedKey("p1", "cx"): {node: "n3", runtime: "codex", convs: []string{id, ""}},
	}}
	for session, want := range map[string]string{"gk": id, "ag": agyConvID, "cx": "", "none": ""} {
		if got := b.programConversation(session); got != want {
			t.Errorf("%s: %q, want %q", session, got, want)
		}
	}
	if got := b.agyConversation("gk"); got != "" {
		t.Errorf("an Antigravity read of a Grok Build record: %q", got)
	}
}
