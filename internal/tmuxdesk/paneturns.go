package tmuxdesk

import (
	"cmp"
	"slices"
	"sync"
)

type paneTurns struct {
	mu    sync.Mutex
	turn  uint64
	tried map[string]uint64
}

func (d *Desk) QuietTurn(panes []string, most int) []string {
	t := &d.quietTurns
	t.mu.Lock()
	defer t.mu.Unlock()
	t.turn++
	tried := map[string]uint64{}
	for _, p := range panes {
		if at, ok := t.tried[p]; ok {
			tried[p] = at
		}
	}
	order := slices.Clone(panes)
	slices.SortStableFunc(order, func(a, b string) int { return cmp.Compare(tried[a], tried[b]) })
	order = order[:min(len(order), max(most, 0))]
	for _, p := range order {
		tried[p] = t.turn
	}
	t.tried = tried
	return order
}
