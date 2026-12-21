package scenario

import (
	"testing"
	"time"
)

func TestTheWaitBudgetFollowsTheMachine(t *testing.T) {
	cases := []struct {
		what  string
		m     Machine
		limit time.Duration
		want  float64
	}{
		{"a quiet machine", Machine{PS: 100 * time.Millisecond, Tmux: 2 * time.Millisecond, Load: 1, Cores: 12}, 15 * time.Minute, 1},
		{"a slow process list", Machine{PS: 750 * time.Millisecond, Tmux: 2 * time.Millisecond, Load: 1, Cores: 12}, 15 * time.Minute, 3},
		{"a slow tmux", Machine{PS: 100 * time.Millisecond, Tmux: 50 * time.Millisecond, Load: 1, Cores: 12}, 15 * time.Minute, 2},
		{"twice the load the cores take", Machine{PS: 100 * time.Millisecond, Tmux: 2 * time.Millisecond, Load: 24, Cores: 12}, 15 * time.Minute, 2},
		{"a very busy machine, at the ceiling", Machine{PS: 10 * time.Second, Tmux: 2 * time.Millisecond, Load: 60, Cores: 12}, 15 * time.Minute, budgetLimit},
		{"a short go test timeout", Machine{PS: 10 * time.Second, Tmux: 2 * time.Millisecond, Load: 60, Cores: 12}, 4 * time.Minute, 2},
		{"a timeout too short to scale", Machine{PS: 10 * time.Second, Tmux: 2 * time.Millisecond, Load: 60, Cores: 12}, time.Minute, 1},
	}
	for _, c := range cases {
		if got := c.m.Factor(BudgetLimit(c.limit)); got != c.want {
			t.Errorf("%s: factor %.2f, want %.2f", c.what, got, c.want)
		}
		if wait := time.Duration(float64(baseTimeout) * c.m.Factor(BudgetLimit(c.limit))); wait > c.limit/4 && c.m.Factor(BudgetLimit(c.limit)) > 1 {
			t.Errorf("%s: a wait of %s comes near go test's timeout of %s", c.what, wait, c.limit)
		}
	}
}
