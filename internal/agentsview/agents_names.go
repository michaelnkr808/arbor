package agentsview

import (
	"math/rand/v2"
	"strings"
)

// This file makes the default name of a new agent.
//
// The idea in plain words: the name box used to start with the project's
// folder name, which tells you nothing about the agent. Now it starts with a
// short made-up name such as "calm-fern", so Enter alone is a fine answer and
// two agents never share a name by accident.

var nameAdjectives = []string{"calm", "bold", "brisk", "bright", "cosy", "keen", "swift", "quiet", "sunny", "witty", "merry", "plucky"}
var nameNouns = []string{"fern", "oak", "reed", "moss", "pine", "birch", "maple", "willow", "cedar", "clover", "aspen", "heron"}

// generatedAgentName is a short name that no agent Arbor knows about uses.
func (m *State) generatedAgentName() string {
	taken := map[string]bool{}
	for name := range m.agents.Started {
		taken[strings.ToLower(name)] = true
	}
	for _, r := range m.agentRowsWith(false) {
		taken[strings.ToLower(r.Name)] = true
		taken[strings.ToLower(r.TmuxName)] = true
	}
	for range 20 {
		name := nameAdjectives[rand.IntN(len(nameAdjectives))] + "-" + nameNouns[rand.IntN(len(nameNouns))]
		if !taken[name] {
			return name
		}
	}
	return "agent-" + string(rune('a'+rand.IntN(26))) + string(rune('a'+rand.IntN(26)))
}
