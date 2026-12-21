package agentsview

import (
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

func (m *State) SpentBy(k programs.Kind) (tokens.Spent, int) {
	var sum tokens.Spent
	n := 0
	for key, fig := range m.agents.Tokens {
		if _, ok := k.KeyID(key); !ok || fig.Spent.Text() == "" {
			continue
		}
		sum.In += fig.Spent.In
		sum.Out += fig.Spent.Out
		sum.Reasoning += fig.Spent.Reasoning
		sum.CacheRead += fig.Spent.CacheRead
		sum.CacheWrite += fig.Spent.CacheWrite
		sum.Cost += fig.Spent.Cost
		n++
	}
	return sum, n
}
