package tree

import (
	"sync"

	"github.com/michaelnkr808/arbor/internal/flagwords"
)

type heldFlags struct{ kept, lost, full, was string }

var held = struct {
	sync.Mutex
	by map[string]map[string]heldFlags
}{by: map[string]map[string]heldFlags{}}

func ForgetHeldFlags() {
	held.Lock()
	defer held.Unlock()
	clear(held.by)
}

func (n *Node) savedFlags() (flags, lost string) {
	flags, dropped := flagwords.Keep(n.AgentFlags)
	return flags, flagwords.Lost(n.LaunchLost, dropped)
}

func holdFlags(path string, state *TreeState) {
	held.Lock()
	defer held.Unlock()
	delete(held.by, path)
	for id, n := range state.Nodes {
		kept, lost := n.savedFlags()
		if kept == n.AgentFlags {
			continue
		}
		if held.by[path] == nil {
			held.by[path] = map[string]heldFlags{}
		}
		held.by[path][id] = heldFlags{kept, lost, n.AgentFlags, n.LaunchLost}
	}
}

func giveHeldFlags(path string, state *TreeState) {
	held.Lock()
	defer held.Unlock()
	for id, h := range held.by[path] {
		if n := state.Nodes[id]; n != nil && n.AgentFlags == h.kept && n.LaunchLost == h.lost {
			n.AgentFlags, n.LaunchLost = h.full, h.was
		}
	}
}
