package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestEachProgramThatCanSkipSaysThatItStartsWithoutIt(t *testing.T) {
	m := newCloseEnv(t).m
	says := []string{"so it asks for permissions", "so Arbor starts it without skip", "asking for permissions since", "started without Arbor's skip since"}
	for _, k := range programs.All() {
		for _, n := range []*tree.Node{
			{AgentRuntime: k.Runtime, SkipPermissions: true, LaunchLost: "--disallowedTools"},
			{AgentRuntime: k.Runtime, SkipPermissions: true, LaunchGone: "--disallowedTools"},
		} {
			words := m.closeLeftNow(&closeState{}, n, "lit", nil).Words()
			said := slices.ContainsFunc(says, func(s string) bool { return strings.Contains(words, s) })
			if can := k.Launch().SkipFlag != ""; said != can {
				t.Errorf("%s (skip %v): the question says %q", k.Name, can, words)
			}
		}
	}
}
