package app

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// A figure an agent's status line saves after startup reaches the border
// figure on the next poll, without opening :usage; an older figure on disk never
// replaces a newer one held in memory.
func TestUsageFigureFollowsTheSavedFileOnThePoll(t *testing.T) {
	sc := oneScene(t, 160, 45)
	m := sc.m
	m.usage = nil
	m.keys.Settings.UsagePins = []string{"claudecode"}
	far := time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)
	t0 := time.Unix(1_700_000_000, 0)
	save := func(used float64, seen time.Time) {
		t.Helper()
		err := m.ws.SaveClaudeUsage(map[string]workspace.UsageFigure{
			"seven_day": {Label: "week", Used: used, ResetsAt: far, SeenAt: seen},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	forms := func() string {
		f, _ := m.oneUsageFigure()
		if len(f) == 0 {
			return ""
		}
		return f[len(f)-1]
	}
	if got := forms(); got != "–" {
		t.Fatalf("a figure before anything was saved: %q", got)
	}

	save(0.42, t0)
	m.Update(agentsview.ClaudePollMsg{})
	if got := forms(); got != "42%" {
		t.Errorf("after the poll: %q", got)
	}

	save(0.10, t0.Add(-time.Hour)) // older than what we hold
	m.Update(agentsview.ClaudePollMsg{})
	if got := forms(); got != "42%" {
		t.Errorf("an older figure replaced a newer one: %q", got)
	}

	save(0.55, t0.Add(time.Minute)) // newer
	m.Update(agentsview.ClaudePollMsg{})
	if got := forms(); got != "55%" {
		t.Errorf("a newer figure was not taken: %q", got)
	}
}
