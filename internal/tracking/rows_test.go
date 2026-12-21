package tracking

import (
	"testing"
	"time"
)

// One case per condition of every row of Binds, each the one that row
// decides: changing that condition fails this test (the mutation runs of the
// review found conditions no other test pinned).
func TestEveryConditionOfTheRuleHasItsCase(t *testing.T) {
	running := func(a proc) RecordFacts {
		r := base(a)
		r.Claude, r.FirstClaudeSeen = Proc{a.pid, a.start}, true
		return r
	}
	withConv := func(s Sighting, conv string) Sighting { s.Conv = conv; return s }
	inPane := func(s Sighting, server, session, pane string) Sighting {
		s.Pane.Server, s.Pane.Session, s.Pane.ID = server, session, pane
		return s
	}
	started := func(p proc, d time.Duration) proc {
		p.startedAt, p.start = t0.Add(d), at(d)
		return p
	}
	legacyRec := func() RecordFacts {
		r := base(direct)
		r.Legacy, r.Written, r.Pane.Server, r.Pane.First.Start = true, time.Time{}, "", ""
		return r
	}
	unknownRec := func() RecordFacts {
		r := base(direct)
		r.IdentityUnknown, r.Pane.First.Start = true, ""
		return r
	}
	gone := psOf(false) // nothing runs but what the case lists
	relaunch := proc{name: "relaunch", pid: 600, start: at(5 * time.Minute), startedAt: t0.Add(5 * time.Minute),
		pane: Pane{"srv1", "par", "%3", Proc{590, at(4 * time.Minute)}}, under: true, conv: "c1"}
	cases := []struct {
		name string
		r    RecordFacts
		s    Sighting
		ps   PS
		want Answer
		row  string
	}{
		{"1: paused", func() RecordFacts { r := running(direct); r.Live = false; return r }(), direct.sighting(true), psOf(false, direct), No, "1"},
		{"2: being replaced", func() RecordFacts { r := running(direct); r.Replacing = r.Claude; return r }(), direct.sighting(true), psOf(false, direct), No, "2"},
		{"3: its claude anywhere", running(direct), inPane(direct.sighting(true), "srv1", "elsewhere", "%3"), psOf(false, direct), Yes, "3"},
		{"3: its claude, card missing, ps knows", running(direct), direct.sighting(false), psOf(false, direct), Yes, "3"},
		{"7: its claude, card missing, ps can't say", running(direct), direct.sighting(false), psOf(true), Unknown, "7"},
		{"7: its pid in another pane, card missing, ps says no such process", running(direct), inPane(direct.sighting(false), "srv1", "x", "%8"), gone, Unknown, "7"},
		{"4: its pid, another start, another pane", running(direct), inPane(started(direct, time.Hour).sighting(true), "srv1", "x", "%8"), gone, No, "4"},
		{"4: its pid, another start, another conversation in its pane", running(direct), withConv(started(direct, time.Hour).sighting(true), "c9"), gone, No, "4"},
		{"5: a plain start's own process", base(direct), direct.sighting(true), psOf(false, direct), Yes, "5"},
		{"4: a plain start's pane pid with another start", base(direct), started(direct, time.Hour).sighting(true), gone, No, "4"},
		{"5: a plain start's pane on another server", base(direct), inPane(direct.sighting(true), "srv2", "par", "%3"), psOf(false, direct), No, "8"},
		{"5: a plain start never takes a claude below its process", base(direct), func() Sighting {
			s := started(wrapped, time.Second).sighting(true)
			s.Pane.First = direct.pane.First
			return s
		}(), psOf(false, direct), No, "8"},
		{"5: a start into a shell, its claude in the window", base(wrapped), wrapped.sighting(true), psOf(false, wrapped), Yes, "5"},
		{"5: a claude below the shell that started before the start", base(wrapped), started(wrapped, -10*time.Second).sighting(true), gone, No, "5"},
		{"5: a claude below the shell after the window", base(wrapped), started(wrapped, LaunchWindow+2*time.Second).sighting(true), gone, No, "5"},
		{"5: a claude below the shell ps reads two seconds early, its exact start after the write", base(wrapped), exactly(wrapped, -2*time.Second, 300*time.Millisecond), gone, Yes, "5"},
		{"5: a claude below the shell whose exact start is more than a second before the write", base(wrapped), exactly(wrapped, 0, -1100*time.Millisecond), gone, No, "5"},
		{"7: a claude below the shell, no start known", base(wrapped), wrapped.sighting(false), psOf(true), Unknown, "7"},
		{"7: a start into a shell with no write time", func() RecordFacts { r := base(wrapped); r.Written = time.Time{}; return r }(), wrapped.sighting(true), psOf(false, wrapped), Unknown, "7"},
		{"5: below a shell whose pid was reused (another start)", base(wrapped), func() Sighting {
			s := wrapped.sighting(true)
			s.Pane.First = Proc{shell.PID, at(30 * time.Second)}
			return s
		}(), psOf(false, wrapped), No, "8"},
		{"5b: relaunched in its pane and conversation", running(wrapped), relaunch.sighting(true), psOf(false, relaunch), Yes, "5b"},
		{"5b: its own claude still runs", running(wrapped), relaunch.sighting(true), psOf(false, relaunch, wrapped), No, "5b"},
		{"5b: in another conversation", running(wrapped), withConv(relaunch.sighting(true), "c9"), psOf(false, relaunch), No, "8"},
		{"5b: on another server", running(wrapped), inPane(relaunch.sighting(true), "srv2", "par", "%3"), psOf(false, relaunch), No, "8"},
		{"7: relaunched, its start unknown", running(wrapped), relaunch.sighting(false), psOf(false), Unknown, "7"},
		{"7: relaunched, ps can't say about the old claude", running(wrapped), relaunch.sighting(true), psOf(true), Unknown, "7"},
		{"6a: an earlier build's record", legacyRec(), direct.sighting(true), gone, Yes, "6a"},
		{"6a: another pane of its session", legacyRec(), inPane(direct.sighting(true), "srv1", "par", "%9"), gone, No, "6a"},
		{"6a: another session, its pane id", legacyRec(), inPane(direct.sighting(true), "srv1", "par2", "%3"), gone, No, "6a"},
		{"6a: another conversation", legacyRec(), withConv(direct.sighting(true), "c9"), gone, No, "6a"},
		{"6a: a conversation this run saw it go on to", func() RecordFacts { r := legacyRec(); r.Convs = []string{"c9"}; return r }(), withConv(direct.sighting(true), "c9"), gone, Yes, "6a"},
		{"6a: the tmux server changed since it was loaded", func() RecordFacts { r := legacyRec(); r.ServerChanged = true; return r }(), direct.sighting(true), gone, No, "6a"},
		{"6a: another process now first in its pane", legacyRec(), func() Sighting {
			s := direct.sighting(true)
			s.Proc, s.Pane.First = Proc{301, at(time.Hour)}, Proc{301, at(time.Hour)}
			return s
		}(), gone, No, "6a"},
		{"6b: written with its identity unknown", unknownRec(), direct.sighting(true), gone, Yes, "6b"},
		{"6b: another conversation", unknownRec(), withConv(direct.sighting(true), "c9"), gone, No, "6b"},
		{"6b: another server", unknownRec(), inPane(direct.sighting(true), "srv2", "par", "%3"), gone, No, "6b"},
		{"6b: another session", unknownRec(), inPane(direct.sighting(true), "srv1", "par2", "%3"), gone, No, "6b"},
		{"6b: another process now first in its pane", unknownRec(), func() Sighting {
			s := direct.sighting(true)
			s.Proc, s.Pane.First = Proc{301, at(time.Hour)}, Proc{301, at(time.Hour)}
			return s
		}(), gone, No, "6b"},
		{"8: a remote listing", running(direct), func() Sighting { s := direct.sighting(true); s.Source = "laptop"; return s }(), psOf(false, direct), No, "8"},
	}
	for _, c := range cases {
		if got := Binds(c.r, c.s, c.ps); got.Answer != c.want || got.Row != c.row {
			t.Errorf("%s: %v (row %s), want %v (row %s)", c.name, got.Answer, got.Row, c.want, c.row)
		}
	}
}
