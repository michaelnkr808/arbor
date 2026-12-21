package tracking

import (
	"sort"
	"time"
)

// Index is Binds applied across every record of every project at once: for
// each listing, the records that say Yes. One Yes binds; several are a
// conflict, and then none of them is bound (no follow, no miss, no key acts)
// until the conflict is resolved (ResolveConflict).
type Index struct {
	bound     map[string]RecordFacts // list id -> its record
	byRecord  map[string]Sighting    // project|node -> its listing
	conflicts map[string][]RecordFacts
	unknown   map[string]bool        // project|node -> a binding to it was Unknown
	replaced  map[string]RecordFacts // list id -> the record whose start replaced that listing's process (rule row 2)
	verdicts  map[string]map[string]Verdict
	procs     map[string]Proc     // list id -> its process, the start read from ps when its card had none
	held      map[string][]string // list id -> the records, live or not, that hold that very process
	kept      map[string]bool
	starts    []RecordFacts
}

func recordKey(project, node string) string { return project + "|" + node }

// Build binds the local listings to the records. Listings of another source
// (another computer's rows) are never bound.
func Build(records []RecordFacts, sightings []Sighting, ps PS) *Index {
	ix := &Index{bound: map[string]RecordFacts{}, byRecord: map[string]Sighting{}, conflicts: map[string][]RecordFacts{},
		unknown: map[string]bool{}, verdicts: map[string]map[string]Verdict{}, replaced: map[string]RecordFacts{}, procs: map[string]Proc{},
		held: map[string][]string{}, kept: map[string]bool{}}
	for _, r := range records {
		if r.KeepsName && r.Pane.Session != "" {
			ix.kept[r.Pane.Session] = true
		}
		if r.Pane.ID != "" && r.Pane.First.PID > 1 {
			ix.starts = append(ix.starts, r)
		}
	}
	for _, s := range sightings { // Binds never binds another source's listing
		if s.Source == Local {
			p := s.Proc
			if p.Start == "" && p.PID > 1 {
				p.Start, _ = lookup(ps, p.PID)
			}
			ix.procs[s.ListID] = p
		}
		var yes, replacedBy []RecordFacts
		ix.verdicts[s.ListID] = map[string]Verdict{}
		for _, r := range records {
			if s.Source == Local && holds(r, s, ix.procs[s.ListID]) {
				ix.held[s.ListID] = append(ix.held[s.ListID], recordKey(r.Project, r.Node))
			}
			v := Binds(r, s, ps)
			ix.verdicts[s.ListID][recordKey(r.Project, r.Node)] = v
			switch v.Answer {
			case Yes:
				yes = append(yes, r)
			case Unknown:
				ix.unknown[recordKey(r.Project, r.Node)] = true
			case No:
				// Row 2, or row 1 for a record Arbor just stopped on purpose
				// (paused, stopped like a restart): its old process's
				// listing is the record's until a poll stops showing it.
				if (v.Row == "2" || v.Row == "1") && provablyReplaced(r, s, ps) {
					replacedBy = append(replacedBy, r)
				}
			}
		}
		if len(replacedBy) == 1 {
			ix.replaced[s.ListID] = replacedBy[0]
		}
		switch len(yes) {
		case 0:
		case 1:
			ix.bound[s.ListID] = yes[0]
		default:
			sort.Slice(yes, func(i, j int) bool {
				return recordKey(yes[i].Project, yes[i].Node) < recordKey(yes[j].Project, yes[j].Node)
			})
			ix.conflicts[s.ListID] = yes
			for _, r := range yes {
				ix.unknown[recordKey(r.Project, r.Node)] = true
			}
		}
	}
	// A node that records no process (a mirror) is matched by its list key,
	// and only by a listing no record with a process binds or claims. A
	// listing with no process (no pid: nothing to compare) is matched by its
	// list key to any live node, as before the rule.
	for _, s := range sightings {
		if _, bound := ix.bound[s.ListID]; bound || len(ix.conflicts[s.ListID]) > 0 || s.Source != Local {
			continue
		}
		var keyed []RecordFacts
		for _, r := range records {
			if (r.Keyed || s.Proc.PID <= 1) && r.Live && r.ListID != "" && r.ListID == s.ListID {
				keyed = append(keyed, r)
			}
		}
		switch len(keyed) {
		case 0:
		case 1:
			ix.bound[s.ListID] = keyed[0]
		default:
			ix.conflicts[s.ListID] = keyed
		}
	}
	// A record bound to two listings is a conflict of its own: neither binds.
	count := map[string][]string{}
	for id, r := range ix.bound {
		k := recordKey(r.Project, r.Node)
		count[k] = append(count[k], id)
	}
	for k, ids := range count {
		if len(ids) == 1 {
			ix.byRecord[k] = sightingOf(sightings, ids[0])
			continue
		}
		for _, id := range ids {
			ix.conflicts[id] = append(ix.conflicts[id], ix.bound[id])
			delete(ix.bound, id)
		}
		ix.unknown[k] = true
	}
	return ix
}

func sightingOf(ss []Sighting, id string) Sighting {
	for _, s := range ss {
		if s.Source == Local && s.ListID == id {
			return s
		}
	}
	return Sighting{}
}

// Record is the record a listing is bound to, else the one whose start
// replaced the listing's process (rule row 2: until a poll stops listing
// it, its row and keys go to the agent Arbor started in its place). A
// listing of another source, one bound to no record, or one in conflict has
// none.
func (ix *Index) Record(src Source, listID string) (project, node string, ok bool) {
	if src != Local {
		return "", "", false
	}
	r, ok := ix.bound[listID]
	if !ok && len(ix.conflicts[listID]) == 0 {
		r, ok = ix.replaced[listID]
	}
	return r.Project, r.Node, ok
}

// Replaced reports whether the listing's process is one a start of its
// record replaced (Record then answers with that record).
func (ix *Index) Replaced(listID string) bool {
	_, bound := ix.bound[listID]
	_, ok := ix.replaced[listID]
	return ok && !bound
}

// Bound is the record the listing is bound to (one Yes, no conflict), not a
// record whose start replaced it.
func (ix *Index) Bound(listID string) (RecordFacts, bool) {
	r, ok := ix.bound[listID]
	return r, ok
}

// ReplacedBy is the record whose start or stop replaced the listing's
// process (rule row 2), when the listing is bound to none.
func (ix *Index) ReplacedBy(listID string) (RecordFacts, bool) {
	if _, bound := ix.bound[listID]; bound || len(ix.conflicts[listID]) > 0 {
		return RecordFacts{}, false
	}
	r, ok := ix.replaced[listID]
	return r, ok
}

// Stopped reports whether the listing is the process Arbor stopped on
// purpose for a record that now has no live claim (a pause, p): the list
// still names it until the next poll, and the record's own paused or
// stopped row is drawn instead (the Agents view hides the listing).
func (ix *Index) Stopped(listID string) bool {
	r, ok := ix.replaced[listID]
	_, bound := ix.bound[listID]
	return ok && !bound && !r.Live
}

// Held reports whether a record other than project's node, live or not, of
// any project holds the listing's very process: its claude with the same
// start, or (a record of an earlier build, or one whose start was never
// read) its pid in its pane and session with no start to tell them apart. A
// record is never written onto a node for such a listing: one process has
// one record (guarantee 1 in agent-tracking.md).
func (ix *Index) Held(listID, project, node string) bool {
	for _, k := range ix.held[listID] {
		if k != recordKey(project, node) {
			return true
		}
	}
	return false
}

// holds is Held for one record.
func holds(r RecordFacts, s Sighting, p Proc) bool {
	switch {
	case r.Claude.Known():
		return r.Claude.Same(p)
	case r.Claude.PID > 1:
		return r.Claude.PID == p.PID && r.Pane.ID == s.Pane.ID && r.Pane.Session == s.Pane.Session
	case r.Legacy:
		return r.Pane.First.PID == p.PID && r.Pane.ID == s.Pane.ID && r.Pane.Session == s.Pane.Session
	}
	return false
}

// Sighting is the listing bound to a record.
func (ix *Index) Sighting(project, node string) (Sighting, bool) {
	s, ok := ix.byRecord[recordKey(project, node)]
	return s, ok
}

// Unknown reports whether a binding to the record could not be decided this
// poll (FateFacts.Unknown), or the record is in a conflict.
func (ix *Index) Unknown(project, node string) bool { return ix.unknown[recordKey(project, node)] }

// Replacing reports whether a listing of this poll is the process a start
// of the record replaced (rule row 2): Arbor's own action on it is still in
// flight, so the record's fate waits.
func (ix *Index) Replacing(project, node string) bool {
	for _, r := range ix.replaced {
		if r.Project == project && r.Node == node {
			return true
		}
	}
	return false
}

// Undecided reports whether some record's binding to the listing was
// Unknown this poll (rule row 7): the listing is no record's yet, and none
// may be made for it either, until its start can be read.
func (ix *Index) Undecided(listID string) bool {
	for _, v := range ix.verdicts[listID] {
		if v.Answer == Unknown {
			return true
		}
	}
	return false
}

func (ix *Index) NameKept(name string) bool { return name != "" && ix.kept[name] }

func (ix *Index) StartHeld(p Pane, listID string) bool {
	b, bound := ix.bound[listID]
	for _, r := range ix.starts {
		if bound && r.Project == b.Project && r.Node == b.Node {
			continue
		}
		if r.Pane.ID == p.ID && r.Pane.First.PID == p.First.PID && agree(r.Pane.First.Start, p.First.Start) && agree(r.Pane.Server, p.Server) {
			return true
		}
	}
	return false
}

func (ix *Index) StartTaken(p Pane, listID string, asked time.Time) bool {
	if asked.IsZero() {
		return false
	}
	b, bound := ix.bound[listID]
	for _, r := range ix.starts {
		if r.Pane.ID == p.ID && agree(r.Pane.Server, p.Server) && !r.Written.Before(asked.Add(-time.Second)) && !(bound && r.Node == b.Node && r.Project == b.Project) {
			return true
		}
	}
	return false
}

func agree(a, b string) bool { return a == "" || b == "" || a == b }

// Conflict is the records that all claim one listing, nil for none.
func (ix *Index) Conflict(listID string) []RecordFacts { return ix.conflicts[listID] }

// Learned is the process a record learns this poll: the listing bound to it
// by its pane or by the facts of an earlier build (rule rows 5, 5b, 6a, 6b),
// with its start time as the rule read it. From then on only that process
// binds the record (row 3). ok is false when the record learns nothing.
func (ix *Index) Learned(project, node string) (Proc, bool) {
	s, ok := ix.byRecord[recordKey(project, node)]
	if !ok {
		return Proc{}, false
	}
	switch v := ix.verdicts[s.ListID][recordKey(project, node)]; v.Row {
	case "5", "5b", "6a", "6b":
	default:
		return Proc{}, false
	}
	p := ix.procs[s.ListID]
	return p, p.Known()
}

// Proc is a local listing's process as the rule read it: its start from its
// card, else from ps ("" when neither could say).
func (ix *Index) Proc(listID string) Proc { return ix.procs[listID] }

// Listed reports whether a local listing of this poll is the process with
// that pid (and, when both are known, that start time).
func (ix *Index) Listed(p Proc) bool {
	for _, q := range ix.procs {
		if q.PID == p.PID && (q.Start == "" || p.Start == "" || q.Start == p.Start) {
			return true
		}
	}
	return false
}

// Verdict is Binds' answer for a listing against a record, as Build got it.
func (ix *Index) Verdict(listID, project, node string) (Verdict, bool) {
	v, ok := ix.verdicts[listID][recordKey(project, node)]
	return v, ok
}

// ResolveConflict picks the record that keeps a listing several records
// claim: the one in the project the listing's origin names, else the one
// whose process was written last. The others are to be ended (a kept record
// keeps its launch facts). ok is false when nothing decides (then all stay
// unbound).
func ResolveConflict(claims []RecordFacts, originProject string) (keep RecordFacts, drop []RecordFacts, ok bool) {
	if len(claims) < 2 {
		return keep, nil, false
	}
	pick := -1
	if originProject != "" {
		for i, r := range claims {
			if r.Project == originProject {
				if pick >= 0 {
					pick = -2 // two records in that project: the write time decides
					break
				}
				pick = i
			}
		}
	}
	if pick < 0 {
		pick = -1
		for i, r := range claims {
			switch {
			case r.Written.IsZero():
			case pick < 0 || r.Written.After(claims[pick].Written):
				pick = i
			case r.Written.Equal(claims[pick].Written):
				return keep, nil, false // a tie is never broken by node id or list order
			}
		}
	}
	if pick < 0 {
		return keep, nil, false
	}
	for i, r := range claims {
		if i != pick {
			drop = append(drop, r)
		}
	}
	return claims[pick], drop, true
}

// provablyReplaced reports whether the listing is, provably, the process the
// record's start (or stop) replaced: the same pid and the same known start
// time, or the same pid whose process ps proves gone (the list lags a stop
// by one poll; a gone process can be no other agent). A record with no live
// claim that noted no stop (one paused before Arbor was opened again) hides
// only its own process in its own pane once ps proves it gone. Row 2 also
// answers No for a pid it can't tell apart, but only a proven one hands its
// row to the record.
func provablyReplaced(r RecordFacts, s Sighting, ps PS) bool {
	old, noted := r.Replacing, true
	if old.PID <= 1 && !r.Live {
		old, noted = r.Claude, false
		if old.PID <= 1 {
			old = r.Pane.First // a record of an earlier build: claude was the pane's own process
		}
		if r.Pane.ID == "" || r.Pane.ID != s.Pane.ID {
			return false
		}
	}
	if old.PID <= 1 || s.Proc.PID != old.PID {
		return false
	}
	start := s.Proc.Start
	if start == "" {
		var known bool
		if start, known = lookup(ps, s.Proc.PID); known && start == "" {
			return true // that pid runs no process now
		}
	}
	return noted && old.Known() && start == old.Start
}
