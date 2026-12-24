package pipeline

import (
	"testing"
	"time"
)

func TestADraftMovesOnlyWhenItBecomesReady(t *testing.T) {
	now := at(102)
	team := func(draft, asks bool) Team {
		a := Agent{Key: "k-w", ProjectID: "p", Name: "builder", Role: "agent", Branch: "d", Top: "/w", State: StateIdle}
		if asks {
			a.State = StateNeedsYou
		}
		pr := openPR(7, "d", &GHPull{Number: 7, IsDraft: draft})
		pr.Draft = draft
		f := flowFactsFor(pr)
		f.Agents = []Agent{a}
		return BuildTeam(TeamFacts{Board: BuildFlow(f)[0], Members: []TeamMember{{Agent: a}}, Now: now})
	}
	if c := team(true, false).Chips; len(c) != 1 || c[0].Text != "#7 draft" || c[0].From != "k-w" {
		t.Fatalf("the draft's chip: %+v", c)
	}
	mo := WatchFrom("p", now)
	for i, step := range []struct{ draft, asks, moves bool }{
		{true, false, false}, {true, true, false}, {true, false, false}, {false, false, true}, {false, true, false}, {false, false, false},
	} {
		now = now.Add(10 * time.Second)
		tm := team(step.draft, step.asks)
		mo = mo.Observe(tm, Sight{Work: true, WorkAt: now}, now)
		got := lightsOf(LightPass, mo.Lights(tm, now))
		if (len(got) == 1) != step.moves {
			t.Errorf("step %d (%+v): %+v", i, step, got)
		}
		if step.moves && len(got) == 1 && (got[0].Route[0] != "k-w" || got[0].Route[len(got[0].Route)-1] != StepID(InReview)) {
			t.Errorf("the move: %+v", got[0])
		}
	}
}
