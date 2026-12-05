package tracking

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"
)

// Bugs come in sequences (a pause, then a hand copy, then a
// restart in the gap). This walks a small made-up world through thousands of
// random steps of what the owner and Arbor do, and after every step checks
// that the Index never binds a listing to a record of another process, never
// binds one record twice, and binds every record whose process it can tell.

type wproc struct {
	id                    int
	pid                   int
	start                 string
	startedAt             time.Time
	server, session, pane string
	first                 *wproc // the pane's first process (itself for a direct claude)
	claude, alive         bool
	conv                  string
}

type wrec struct {
	f     RecordFacts
	truth *wproc // the process the record stands for (nil: none of its own runs)
	dup   bool   // a copy an older build misfiled: it claims its original's process
}

type world struct {
	t       *testing.T
	rnd     *rand.Rand
	now     time.Time
	server  string
	servers int
	panes   int
	procs   []*wproc
	recs    []*wrec
	nodes   int
	convs   int
	log     []string
}

func (w *world) tick() { w.now = w.now.Add(time.Second) }

// spawn makes a live process with a pid from a small pool, so pids are
// reused all the time.
func (w *world) spawn(claude bool) *wproc {
	used := map[int]bool{}
	for _, p := range w.procs {
		if p.alive {
			used[p.pid] = true
		}
	}
	for len(used) >= 30 { // the pool is nearly full: something ends first
		for _, p := range w.procs {
			if p.alive && w.rnd.Intn(3) == 0 {
				p.alive = false
				delete(used, p.pid)
			}
		}
	}
	pid := 100 + w.rnd.Intn(40)
	for used[pid] {
		pid = 100 + w.rnd.Intn(40)
	}
	w.tick()
	p := &wproc{id: len(w.procs) + 1, pid: pid, start: w.now.Format(PSTimeLayout), startedAt: w.now, claude: claude, alive: true}
	w.procs = append(w.procs, p)
	return p
}

func (w *world) newPane(session string) (server, pane string) {
	w.panes++
	return w.server, fmt.Sprintf("%%%d", w.panes)
}

func (w *world) conv() string { w.convs++; return fmt.Sprintf("c%d", w.convs) }

func (w *world) node() string { w.nodes++; return fmt.Sprintf("1.%d", w.nodes) }

func procOf(p *wproc) Proc { return Proc{p.pid, p.start} }

func paneOf(p *wproc) Pane {
	return Pane{Server: p.server, Session: p.session, ID: p.pane, First: procOf(p.first)}
}

// startDirect is a plain start by Arbor: claude is the pane's first process,
// and the record knows it at once (or, when ps failed, is written with its
// identity unknown).
func (w *world) startDirect() {
	c := w.spawn(true)
	c.session = fmt.Sprintf("a%d", w.nodes+1)
	c.server, c.pane = w.newPane(c.session)
	c.first, c.conv = c, w.conv()
	r := RecordFacts{Project: "p", Node: w.node(), Live: true, Direct: true, Pane: paneOf(c), Written: w.now, Conv: c.conv}
	if w.rnd.Intn(6) == 0 {
		r.IdentityUnknown, r.Pane.First.Start = true, ""
	} else {
		r.Claude, r.FirstClaudeSeen = procOf(c), true
	}
	w.recs = append(w.recs, &wrec{f: r, truth: c})
}

// startWrapped is a start into a shell: the claude Arbor launched runs below
// it, a moment later; the record learns it from the pane rule.
func (w *world) startWrapped() {
	sh := w.spawn(false)
	sh.session = fmt.Sprintf("a%d", w.nodes+1)
	sh.server, sh.pane = w.newPane(sh.session)
	sh.first = sh
	r := RecordFacts{Project: "p", Node: w.node(), Live: true, Pane: paneOf(sh), Written: w.now}
	c := w.spawn(true)
	c.server, c.session, c.pane, c.first, c.conv = sh.server, sh.session, sh.pane, sh, w.conv()
	r.Conv = c.conv
	w.recs = append(w.recs, &wrec{f: r, truth: c})
}

func (w *world) pick(ok func(*wrec) bool) *wrec {
	var in []*wrec
	for _, r := range w.recs {
		if ok(r) {
			in = append(in, r)
		}
	}
	if len(in) == 0 {
		return nil
	}
	return in[w.rnd.Intn(len(in))]
}

func (w *world) kill(p *wproc) {
	if p != nil {
		p.alive = false
	}
}

func (w *world) step() {
	live := func(r *wrec) bool { return !r.dup && r.f.Live && r.truth != nil && r.truth.alive }
	switch n := w.rnd.Intn(15); n {
	case 0, 1:
		w.log = append(w.log, "start")
		w.startDirect()
	case 2:
		w.log = append(w.log, "start into a shell")
		w.startWrapped()
	case 3: // a hand copy of an agent's conversation
		if r := w.pick(live); r != nil {
			c := w.spawn(true)
			c.conv, c.first = r.truth.conv, c
			switch w.rnd.Intn(3) {
			case 0:
				c.session = r.truth.session // another pane of its session
				c.server, c.pane = w.newPane(c.session)
			case 1:
				c.session = "plain"
				c.server, c.pane = w.newPane(c.session)
			} // else a plain terminal
			w.log = append(w.log, "hand copy of "+r.f.Node+" in "+c.session)
		}
	case 4: // the agent's claude ends; the owner types a claude of their own into the shell left there
		if r := w.pick(func(r *wrec) bool { return live(r) && r.truth.first != r.truth }); r != nil {
			w.kill(r.truth)
			w.now = w.now.Add(2 * time.Minute)
			c := w.spawn(true)
			c.server, c.session, c.pane, c.first, c.conv = r.truth.server, r.truth.session, r.truth.pane, r.truth.first, w.conv()
			w.log = append(w.log, "owner's claude in "+r.f.Node+"'s shell")
		}
	case 5: // a script starts the agent again in its own pane, in its conversation
		if r := w.pick(func(r *wrec) bool { return live(r) && r.f.Claude.Known() && r.truth.pane != "" }); r != nil {
			old := r.truth
			w.kill(old)
			sh := w.spawn(false)
			sh.server, sh.session, sh.pane, sh.first = old.server, old.session, old.pane, sh
			c := w.spawn(true)
			c.server, c.session, c.pane, c.first, c.conv = old.server, old.session, old.pane, sh, old.conv
			r.truth = c
			w.log = append(w.log, "script relaunch of "+r.f.Node)
		}
	case 6: // its session renamed (or moved): the pane keeps its id
		if r := w.pick(live); r != nil && r.truth.pane != "" {
			for _, p := range w.procs {
				if p.pane == r.truth.pane && p.server == r.truth.server {
					p.session = p.session + "x"
				}
			}
			w.log = append(w.log, "rename "+r.f.Node)
		}
	case 7: // /clear
		if r := w.pick(live); r != nil {
			r.truth.conv = w.conv()
			w.log = append(w.log, "clear "+r.f.Node)
		}
	case 8: // pause
		if r := w.pick(live); r != nil {
			r.f.Live = false
			w.kill(r.truth)
			w.log = append(w.log, "pause "+r.f.Node)
		}
	case 9: // resume a paused one: Arbor starts it again directly
		if r := w.pick(func(r *wrec) bool { return !r.dup && !r.f.Live }); r != nil {
			c := w.spawn(true)
			c.session = fmt.Sprintf("r%d", c.id)
			c.server, c.pane = w.newPane(c.session)
			c.first, c.conv = c, r.f.Conv
			if c.conv == "" {
				c.conv = w.conv()
			}
			r.f = RecordFacts{Project: r.f.Project, Node: r.f.Node, Live: true, Direct: true, Pane: paneOf(c), Written: w.now,
				Conv: c.conv, Claude: procOf(c), FirstClaudeSeen: true}
			r.truth = c
			w.log = append(w.log, "resume "+r.f.Node)
		}
	case 10: // a claude ends
		var alive []*wproc
		for _, p := range w.procs {
			if p.alive && p.claude {
				alive = append(alive, p)
			}
		}
		if len(alive) > 0 {
			w.kill(alive[w.rnd.Intn(len(alive))])
			w.log = append(w.log, "a claude ends")
		}
	case 11: // the tmux server goes (a reboot): pane ids start over
		for _, p := range w.procs {
			if p.pane != "" {
				p.alive = false
			}
		}
		w.servers++
		w.server, w.panes = fmt.Sprintf("srv%d", w.servers), 0
		for _, r := range w.recs {
			if r.f.Legacy {
				r.f.ServerChanged = true
			}
		}
		w.log = append(w.log, "tmux restart")
	case 12: // a record of an earlier build
		if r := w.pick(func(r *wrec) bool { return live(r) && r.truth.first == r.truth && !r.f.ServerChanged }); r != nil {
			r.f.Legacy, r.f.Claude, r.f.FirstClaudeSeen, r.f.Written = true, Proc{}, false, time.Time{}
			r.f.Pane.Server, r.f.Pane.First.Start = "", ""
			w.log = append(w.log, "legacy "+r.f.Node)
		}
	case 13: // a copy misfiled in another project
		if r := w.pick(func(r *wrec) bool { return !r.dup }); r != nil {
			d := &wrec{f: r.f, truth: r.truth, dup: true}
			d.f.Project = "q"
			w.recs = append(w.recs, d)
			w.log = append(w.log, "misfiled copy of "+r.f.Node)
		}
	case 14: // a claude in a pane reuses a dead agent's pid
		w.log = append(w.log, "a stranger")
		c := w.spawn(true)
		c.session, c.first, c.conv = "s", c, w.conv()
		c.server, c.pane = w.newPane(c.session)
	}
}

// check builds the Index for the world as a poll would see it, checks it,
// and lets the records learn what Reconcile would write.
func (w *world) check() {
	psUnknown := w.rnd.Intn(20) == 0
	ended := map[int]bool{} // listed, but ended before ps was asked (the list lags): no card, ps says gone
	ps := func(pid int) (string, bool) {
		if psUnknown {
			return "", false
		}
		for _, p := range w.procs {
			if p.alive && p.pid == pid && !ended[p.id] {
				return p.start, true
			}
		}
		return "", true
	}
	var ss []Sighting
	byID := map[string]*wproc{}
	for _, p := range w.procs {
		if !p.alive || !p.claude {
			continue
		}
		s := Sighting{ListID: fmt.Sprintf("L%d", p.id), Conv: p.conv, Proc: procOf(p), StartedAt: p.startedAt, Interactive: true}
		if w.rnd.Intn(7) == 0 {
			s.Proc.Start, s.StartedAt = "", time.Time{} // its card is missing
			if w.rnd.Intn(2) == 0 {
				ended[p.id] = true
			}
		}
		if p.pane != "" {
			s.Pane, s.Here = paneOf(p), p.session
			if !p.first.alive {
				s.Pane.First = Proc{} // its pane's process went (a respawned pane's first is the new shell)
			}
		}
		ss = append(ss, s)
		byID[s.ListID] = p
	}
	var facts []RecordFacts
	for _, r := range w.recs {
		facts = append(facts, r.f)
	}
	ix := Build(facts, ss, ps)
	key := func(f RecordFacts) string { return f.Project + "|" + f.Node }
	bound := map[string]string{}
	for _, s := range ss {
		project, node, ok := ix.Record(Local, s.ListID)
		if !ok || ix.Replaced(s.ListID) {
			continue // a process Arbor's own start or stop replaced: the record's row, not a binding
		}
		var r *wrec
		for _, x := range w.recs {
			if x.f.Project == project && x.f.Node == node {
				r = x
			}
		}
		if r.truth != byID[s.ListID] {
			w.fail("listing %s (pid %d) bound to record %s|%s of another process", s.ListID, s.Proc.PID, project, node)
		}
		if prev, twice := bound[key(r.f)]; twice {
			w.fail("record %s bound to %s and %s", key(r.f), prev, s.ListID)
		}
		bound[key(r.f)] = s.ListID
	}
	// Every record the facts can tell is bound: a live record of this build
	// whose own process runs, with no misfiled copy, while ps answers.
	for _, r := range w.recs {
		if psUnknown || r.dup || !r.f.Live || r.truth == nil || !r.truth.alive || ended[r.truth.id] || r.f.Legacy || r.f.IdentityUnknown {
			continue
		}
		copies := 0
		for _, x := range w.recs {
			if x.truth == r.truth {
				copies++
			}
		}
		knows := r.f.Claude.Same(procOf(r.truth)) // it knows its process: seen anywhere, it is bound
		launching := !r.f.Claude.Known() && r.truth.first.alive && !r.truth.startedAt.After(r.f.Written.Add(LaunchWindow))
		if copies > 1 || !knows && !launching {
			continue // a relaunch the record has not seen yet may be missed for good (a /clear before Arbor saw it)
		}
		if _, ok := bound[key(r.f)]; !ok && len(ix.Conflict(fmt.Sprintf("L%d", r.truth.id))) == 0 {
			v, _ := ix.Verdict(fmt.Sprintf("L%d", r.truth.id), r.f.Project, r.f.Node)
			w.fail("record %s of a running process (pid %d) is not bound: %+v\nrecord %+v\nprocess %+v", key(r.f), r.truth.pid, v, r.f, *r.truth)
		}
	}
	// What Reconcile does with a conflict: the record of the project the
	// origin names (here always "p", where the world starts agents) keeps the
	// process, and the misfiled copy ends.
	for _, s := range ss {
		if claims := ix.Conflict(s.ListID); len(claims) > 1 {
			if _, drop, ok := ResolveConflict(claims, "p"); ok {
				for _, d := range drop {
					for _, x := range w.recs {
						if x.f.Project == d.Project && x.f.Node == d.Node {
							x.f.Live = false
						}
					}
				}
			}
		}
	}
	// What Reconcile writes when a record is bound: its claude as the poll
	// read it (the card's start, else ps's), its pane's session now, the
	// conversation it went on to. A binding with no start to learn breaks
	// "a process is its pid and its start".
	listed := map[string]Sighting{}
	for _, s := range ss {
		listed[s.ListID] = s
	}
	for _, r := range w.recs {
		id, ok := bound[key(r.f)]
		if !ok {
			continue
		}
		p, s := byID[id], listed[id]
		learned := s.Proc
		if learned.Start == "" {
			learned.Start, _ = ps(learned.PID)
		}
		if learned.Start == "" {
			w.fail("record %s was bound to %s with no start time to learn", key(r.f), id)
		}
		r.f.Claude, r.f.FirstClaudeSeen, r.f.Legacy, r.f.IdentityUnknown = learned, true, false, false
		r.f.Pane.Server, r.f.Pane.Session, r.f.Conv = p.server, p.session, p.conv
		if r.f.Written.IsZero() {
			r.f.Written = w.now
		}
	}
}

func (w *world) fail(format string, args ...any) {
	w.t.Helper()
	steps := w.log
	if len(steps) > 40 {
		steps = steps[len(steps)-40:]
	}
	w.t.Fatalf(format+"\nlast steps: %s", append(args, strings.Join(steps, ", "))...)
}

func TestTheIndexThroughRandomSequences(t *testing.T) {
	seeds, steps := 60, 400
	if testing.Short() {
		seeds = 10
	}
	for seed := 1; seed <= seeds; seed++ {
		w := &world{t: t, rnd: rand.New(rand.NewSource(int64(seed))), now: t0, server: "srv0"}
		for i := 0; i < steps; i++ {
			w.step()
			w.check()
		}
	}
}
