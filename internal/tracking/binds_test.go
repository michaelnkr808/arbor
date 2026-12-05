package tracking

import (
	"fmt"
	"testing"
	"time"
)

// The matrix of internal/agentops/process_matrix_test.go, against the rule
// itself: one record of an agent, every kind of listed process the earlier tests found, every place the agent's own pane can be seen from,
// every way its start time can be missing. Each case knows the truth (it
// built the processes); the rule may answer Unknown where the facts can't
// tell, but a Yes for any other process than the agent's fails.

var t0 = time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)

// at is a start time as ps prints it, d after t0.
func at(d time.Duration) string { return t0.Add(d).Format(PSTimeLayout) }

// proc is one made-up process of the matrix.
type proc struct {
	name      string
	pid       int
	start     string
	startedAt time.Time
	pane      Pane // its pane (Session: home), zero outside tmux
	under     bool
	conv      string
}

// The record is agent "par": pane %3 of tmux server srv1, conversation c1.
var (
	shell = Proc{290, at(-time.Second)}
	// the agent's claude: the pane's first process (direct) or below the shell (wrapped)
	direct  = proc{name: "the agent", pid: 300, start: at(0), startedAt: t0, pane: Pane{"srv1", "par", "%3", Proc{300, at(0)}}, conv: "c1"}
	wrapped = proc{name: "the agent", pid: 310, start: at(2 * time.Second), startedAt: t0.Add(2 * time.Second), pane: Pane{"srv1", "par", "%3", shell}, under: true, conv: "c1"}
)

func (p proc) sighting(card bool) Sighting {
	s := Sighting{ListID: "term-" + p.conv, Conv: p.conv, Proc: Proc{p.pid, p.start}, StartedAt: p.startedAt, Pane: p.pane,
		Here: p.pane.Session, Interactive: true}
	if !card {
		s.Proc.Start, s.StartedAt = "", time.Time{} // the poll knows its start only from ps then
	}
	return s
}

// others are the processes that are never the agent, for a record whose
// claude is agent.
func others(agent proc) []proc {
	first := agent.pane.First
	return []proc{
		{name: "its pid reused in its pane after a tmux restart", pid: agent.pid, start: "S-reused", startedAt: t0.Add(time.Hour),
			pane: Pane{"srv2", "par", "%3", Proc{agent.pid, "S-reused"}}, conv: "c9"},
		{name: "its pid reused in another pane", pid: agent.pid, start: "S-reused", startedAt: t0.Add(time.Hour),
			pane: Pane{"srv1", "other", "%7", Proc{agent.pid, "S-reused"}}, conv: "c1"},
		{name: "a hand copy in another pane of its session", pid: 500, start: "S5", startedAt: t0.Add(time.Minute),
			pane: Pane{"srv1", "par", "%9", Proc{500, "S5"}}, conv: "c1"},
		{name: "a hand copy in another window of its session", pid: 501, start: "S6", startedAt: t0.Add(time.Minute),
			pane: Pane{"srv1", "par", "%10", Proc{501, "S6"}}, conv: "c1"},
		{name: "a hand copy in another session", pid: 502, start: "S7", startedAt: t0.Add(time.Minute),
			pane: Pane{"srv1", "plain", "%20", Proc{502, "S7"}}, conv: "c1"},
		{name: "a hand copy in a plain terminal", pid: 503, start: "S8", startedAt: t0.Add(time.Minute), conv: "c1"},
		{name: "the owner's claude typed into the wrapper's shell later", pid: 520, start: at(2 * time.Minute), startedAt: t0.Add(2 * time.Minute),
			pane: Pane{"srv1", "par", "%3", first}, under: true, conv: "c7"},
		{name: "a second claude in its pane within the launch window", pid: 521, start: at(20 * time.Second), startedAt: t0.Add(20 * time.Second),
			pane: Pane{"srv1", "par", "%3", first}, under: true, conv: "c1"},
		{name: "another project's agent of the same name", pid: 530, start: "S11", startedAt: t0,
			pane: Pane{"srv1", "par-2", "%30", Proc{530, "S11"}}, conv: "c3"},
	}
}

// views are the places the agent's own process is seen from: its pane never
// changes, the session tmux puts it in does.
func views(p proc) map[string]Sighting {
	home := p.sighting(true)
	beside := home
	beside.Here = "main" // shown beside an Arbor window
	second := home
	second.Here = "main" // shown beside a second Arbor window in the same tmux session (the same session as the first)
	renamed := home
	renamed.Pane.Session, renamed.Here = "renamed", "renamed"
	cleared := home
	cleared.Conv, cleared.ListID = "c2", "term-c2" // after /clear
	return map[string]Sighting{"in its session": home, "shown beside Arbor": beside, "beside a second window": second,
		"its session renamed": renamed, "after /clear": cleared}
}

// psOf answers from the processes that run (the agent's and the others).
func psOf(unknown bool, ps ...proc) PS {
	return func(pid int) (string, bool) {
		if unknown {
			return "", false
		}
		for _, p := range ps {
			if p.pid == pid {
				return p.start, true
			}
		}
		if pid == shell.PID {
			return shell.Start, true
		}
		return "", true
	}
}

type recordState struct {
	name  string
	make  func(agent proc) RecordFacts
	shape string // "direct", "wrapped" or "both"
}

func base(agent proc) RecordFacts {
	return RecordFacts{Project: "p", Node: "1.1", Live: true, Pane: Pane{"srv1", "par", "%3", agent.pane.First}, Written: t0, Conv: "c1",
		Direct: !agent.under}
}

// twoInTheWindow is the one case the rule can't tell alone: a just-started
// wrapped record and a second claude below its shell within the launch
// window. Listed together, the Index finds both and binds neither (checked
// beside it); a later poll, once the record learned its claude, says No.
func twoInTheWindow(state, shape string, o proc) bool {
	return state == "just started" && shape == "wrapped" && o.pid == 521
}

func withID(s Sighting, id string) Sighting {
	s.ListID = id
	return s
}

var states = []recordState{
	{"running", func(a proc) RecordFacts {
		r := base(a)
		r.Claude, r.FirstClaudeSeen = Proc{a.pid, a.start}, true
		return r
	}, "both"},
	{"just started", func(a proc) RecordFacts { return base(a) }, "both"},
	{"paused", func(a proc) RecordFacts { r := base(a); r.Live, r.Claude = false, Proc{a.pid, a.start}; return r }, "both"},
	{"stopped by a restart", func(a proc) RecordFacts { r := base(a); r.Live = false; return r }, "both"},
	{"being replaced by Arbor", func(a proc) RecordFacts {
		r := base(a)
		r.Claude, r.Replacing = Proc{a.pid, a.start}, Proc{a.pid, a.start}
		return r
	}, "both"},
	{"saved by an earlier build", func(a proc) RecordFacts {
		r := base(a)
		r.Legacy, r.Written, r.Pane.Server, r.Pane.First.Start = true, time.Time{}, "", ""
		return r
	}, "direct"},
	{"saved by an earlier build, server changed", func(a proc) RecordFacts {
		r := base(a)
		r.Legacy, r.Written, r.Pane.Server, r.Pane.First.Start, r.ServerChanged = true, time.Time{}, "", "", true
		return r
	}, "direct"},
	{"written with its identity unknown", func(a proc) RecordFacts {
		r := base(a)
		r.IdentityUnknown, r.Pane.First.Start, r.Conv = true, "", ""
		return r
	}, "direct"},
}

// want is the design's answer for the agent's own process seen from view
// with or without its card, for a record in state.
func want(state, view string, card, psUnknown bool) Answer {
	unknownStart := !card && psUnknown
	switch state {
	case "paused", "stopped by a restart", "being replaced by Arbor":
		return No
	case "running", "just started":
		if unknownStart {
			return Unknown
		}
		return Yes
	case "saved by an earlier build":
		if view == "its session renamed" || view == "after /clear" {
			return No // only its own session and conversation bind a record with no identity
		}
		if unknownStart {
			return Unknown // it would learn a process with no start
		}
		return Yes
	case "saved by an earlier build, server changed":
		return No
	case "written with its identity unknown":
		if view == "its session renamed" {
			return No
		}
		if unknownStart {
			return Unknown
		}
		return Yes
	}
	panic(state)
}

func TestTheRuleAgainstARecordEveryCase(t *testing.T) {
	for _, st := range states {
		for shape, agent := range map[string]proc{"direct": direct, "wrapped": wrapped} {
			if st.shape != "both" && st.shape != shape {
				continue
			}
			for _, card := range []bool{true, false} {
				for _, psUnknown := range []bool{false, true} {
					r := st.make(agent)
					ps := psOf(psUnknown, agent)
					for view, s := range views(agent) {
						if !card {
							s.Proc.Start, s.StartedAt = "", time.Time{}
						}
						name := fmt.Sprintf("%s/%s/card=%v/ps unknown=%v/the agent %s", st.name, shape, card, psUnknown, view)
						got := Binds(r, s, ps)
						if w := want(st.name, view, card, psUnknown); got.Answer != w {
							t.Errorf("%s: %v (row %s), want %v", name, got.Answer, got.Row, w)
						}
					}
					for _, o := range others(agent) {
						s := o.sighting(card)
						running := []proc{o, agent} // ps answers a reused pid with the newer process
						if o.pid == agent.pid {
							running = []proc{o}
						}
						// Alone, and listed beside the agent's own listing: never bound.
						if got := Binds(r, s, psOf(psUnknown, running...)); got.Answer == Yes && !twoInTheWindow(st.name, shape, o) {
							t.Errorf("%s/%s/card=%v/ps unknown=%v: %s was bound to the record (row %s)", st.name, shape, card, psUnknown, o.name, got.Row)
						}
						own := agent.sighting(card)
						ix := Build([]RecordFacts{r}, []Sighting{own, withID(s, "term-other")}, psOf(psUnknown, running...))
						if _, _, ok := ix.Record(Local, "term-other"); ok {
							t.Errorf("%s/%s/card=%v/ps unknown=%v: %s, listed beside the agent, was bound", st.name, shape, card, psUnknown, o.name)
						}
					}
				}
			}
		}
	}
}

// A record that took the first claude of its pane (FirstClaudeSeen) never
// takes another one there, also one started within the launch window.
func TestThePaneRuleBindsOnlyTheFirstClaude(t *testing.T) {
	r := base(wrapped)
	if got := Binds(r, wrapped.sighting(true), psOf(false, wrapped)); got.Answer != Yes || got.Row != "5" {
		t.Fatalf("the launched claude: %+v", got)
	}
	r.Claude, r.FirstClaudeSeen = Proc{wrapped.pid, wrapped.start}, true
	second := others(wrapped)[7]
	if got := Binds(r, second.sighting(true), psOf(false, second, wrapped)); got.Answer != No {
		t.Errorf("a second claude in the pane while the agent runs: %+v", got)
	}
	// The agent's claude ended and a script started it again in its pane, in
	// its own conversation (TestCloseWrappedAgent's flow): the agent.
	if got := Binds(r, second.sighting(true), psOf(false, second)); got.Answer != Yes || got.Row != "5b" {
		t.Errorf("the agent started again in its own pane: %+v", got)
	}
	// Its claude was taken while ps could not read its start: the record has
	// the pid only, and the pane rule is used up all the same.
	r.Claude = Proc{wrapped.pid, ""}
	if got := Binds(r, second.sighting(true), psOf(false, second, wrapped)); got.Answer == Yes {
		t.Errorf("a second claude in the pane after the first was taken: %+v", got)
	}
	// The launched claude exited before the first poll; the owner's claude
	// from that shell, minutes later, is not the agent.
	r = base(wrapped)
	late := others(wrapped)[6]
	if got := Binds(r, late.sighting(true), psOf(false, late)); got.Answer != No {
		t.Errorf("the owner's later claude under the wrapper: %+v", got)
	}
}

// A listing of another computer is never bound, whatever its ids.
func TestARemoteListingIsNeverBound(t *testing.T) {
	r := base(direct)
	r.Claude = Proc{direct.pid, direct.start}
	s := direct.sighting(true)
	s.Source = "laptop"
	if got := Binds(r, s, psOf(false, direct)); got.Answer != No {
		t.Errorf("a remote listing: %+v", got)
	}
}
