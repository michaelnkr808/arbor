package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func searchOn(t *testing.T, words string, runtimes ...string) string {
	t.Helper()
	s := newSearchScene(t, 80, 24)
	i := 0
	for _, st := range s.m.usableStores() {
		for _, n := range st.tree.State().Nodes {
			if n != nil && n.Type == tree.NodeAgent {
				n.AgentRuntime = runtimes[i%len(runtimes)]
				i++
			}
		}
	}
	if i < len(runtimes) {
		t.Fatalf("%d agents for %d programs", i, len(runtimes))
	}
	openSearch(t, s.m)
	typeWords(s.m, words)
	settleSearch(t, s.m, pressCmd(s.m, "enter"))
	return strings.Join(strings.Fields(strings.ReplaceAll(oneScreenText(s.m), "│", "")), " ")
}

func TestSearchNamesTheProgramsItDidNotSearch(t *testing.T) {
	for _, k := range programs.All() {
		if k.Has(programs.Search) {
			continue
		}
		screen := searchOn(t, "zebra", k.Runtime)
		if strings.Contains(screen, "conversations of Arbor's agents") || !strings.Contains(screen, "Not found in the conversations of Claude Code and Codex agents") || !strings.Contains(screen, "not searched: "+k.Name) {
			t.Errorf("only %s agents:\n%s", k.Name, screen)
		}
	}
	if screen := searchOn(t, "lantern", "claude", "grok"); !strings.Contains(screen, "newest first · not searched: Grok Build") {
		t.Errorf("results with a Grok Build agent about:\n%s", screen)
	}
	if screen := searchOn(t, "zebra", "claude", "codex"); !strings.Contains(screen, "Not found in the conversations of Arbor's agents") || strings.Contains(screen, "not searched") {
		t.Errorf("only programs it searches:\n%s", screen)
	}
}
