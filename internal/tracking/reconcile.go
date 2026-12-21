package tracking

import (
	"strings"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// This file is the poll's sync of one project's records: which record follows
// which listing of the project's list, which listings need a record of their
// own, and what becomes of every record no listing is bound to (the fate table). The tree is changed by the caller
// (agentops SyncClaudeNodes), which logs and saves; what is decided here is
// decided only from the Index and the facts the caller read.

// SyncRecord is one agent node of the project as the sync reads it.
type SyncRecord struct {
	Facts RecordFacts // its Project and Node name it
	Asked string
	// Key is its row key now ("" for none). ByKey is a node the tracking
	// rule does not bind (a Codex agent, a crew worker): it follows the
	// listing of its row key, as nodes always did.
	Key   string
	ByKey bool
	// What the fate table reads beside the binding (FateFacts): ProcKnown
	// and ProcAlive from the poll's ps read of the process the record holds
	// (a record with no process of its own to ask about counts as known and
	// gone), SeenAlive and ServerSame from this run's memory, CanResume for
	// an agent Arbor started in tmux with a conversation to resume whose
	// process is provably gone.
	ProcKnown, ProcAlive  bool
	SeenAlive, ServerSame bool
	CanResume             bool
	// HereOnly is an adopted agent (one Arbor did not start): only a listing
	// on this project's list keeps it running; one whose folder left the
	// project is gone for this tree.
	HereOnly bool
	// WrittenAfterPoll is a record whose process Arbor wrote after the poll
	// began: the poll could not list it, so it is left as it is (no miss).
	WrittenAfterPoll bool
	// Gone is a record whose process ps proved gone this poll.
	Gone bool
	// Ended is a node whose agent ended (an ended line, not paused or
	// folded): a node of no process (Keyed) comes back when its row key is
	// listed again.
	Ended bool
	// Starting is a record some Arbor window is starting again right now (w,
	// the heading's bring-back, :restart, R): the caller read that its start
	// claim is held, in this window or in Arbor's home (agentops
	// startclaim.go). Its new process can be listed before the start's
	// answer writes it into the record.
	Starting bool
	// Paused is a record matched by its row key whose agent was stopped on
	// purpose (w, p, or a :restart between its stop and its start). A listing
	// of that key never gets a record of its own: from a poll that began
	// before the pause was recorded, or while its stop is under way
	// (PausedAfterPoll), it is the process just stopped; from a later poll, after Arbor started the record again since
	// its pause (StartedSincePause: a start that answered an error after it
	// had started it), it is the agent running again, and the paused record
	// follows it; any other (a session run by hand under that name) is made a
	// record of its own (Make), and the paused record stays paused. A start under way is
	// Starting, which comes first.
	Paused, PausedAfterPoll, StartedSincePause bool
}

// SyncListing is one row of the project's list.
type SyncListing struct {
	Key    string // its row key
	ListID string // the id the Index knows it by
	// ByKey is a row the tracking rule does not see (a Codex agent, a crew
	// worker, an agent started in tmux that Claude Code does not list yet):
	// it is matched by its row key only.
	ByKey bool
	// TmuxKey is the row key ("tmux:<name>") the agent had while it was
	// started in tmux and not listed yet, "" for none: a node made for that
	// row, with no process recorded on it, is this listing's. A row matched
	// by its key carries its tmux name here too, for a start again to know
	// its new process by (startingRecord).
	TmuxKey string
	// NoProc is a listing with no process to compare (no pid): it takes the
	// node known by its tmux name even when that node records a process.
	NoProc bool
	// Conv is the conversation the listing shows ("" for none).
	Conv string
}

// Step is what the sync does with one listing.
type Step int

const (
	Follow Step = iota // it is the process of Node: the node follows it
	Make               // no record anywhere claims it: it gets a node of its own here
	Skip               // its record is in another project, two records claim it, it is a process an action of Arbor's just replaced, or a start again of its record is under way
)

func (s Step) String() string { return [...]string{"follow", "make", "skip"}[s] }

// Match is the sync's answer for one listing.
type Match struct {
	Step Step
	Node string // the record it follows (Follow)
	// ByRule says the rule bound the listing to Node (its process is the
	// record's); false for a node that follows it by its row key or its tmux
	// name, which learns nothing of its process from it.
	ByRule bool
}

// Plan is the sync of one project after one poll.
type Plan struct {
	Listings map[string]Match // by row key
	// Fates is what becomes of each record that follows no listing of this
	// project's list (FateOf): Running for one bound to a listing of another
	// project's list.
	Fates map[string]Fate
	// Drop is the records of this project that lost a conflict
	// (ResolveConflict): they end, whatever their fate says.
	Drop map[string]bool
}

// Reconcile is the poll's sync of one project: every listing of its list is
// followed by the record the Index binds it to, made a node of its own when
// no record of any project claims it, or skipped; every record that follows
// none of them gets its fate from the fate table. A conflict (two records
// claim one listing) is resolved by ResolveConflict; until it can be, none
// of the records follows the listing, and none counts a miss. addMiss counts
// one more poll in a row that did not bind a record and returns the count
// (misses are kept by record); it is called only when the table would end
// the record at enough misses.
func Reconcile(ix *Index, project string, records []SyncRecord, listings []SyncListing, missesToEnd int, addMiss func(node string) int) Plan {
	p := Plan{Listings: map[string]Match{}, Fates: map[string]Fate{}, Drop: map[string]bool{}}
	byNode := map[string]SyncRecord{}
	for _, r := range records {
		byNode[r.Facts.Node] = r
	}
	followed := map[string]bool{}
	// Bound listings first, so a row key never goes to a node whose process
	// another listing proved to be.
	for _, l := range listings {
		if l.ByKey {
			continue
		}
		if claims := ix.Conflict(l.ListID); len(claims) > 0 {
			keep, drop, ok := ResolveConflict(claims, "")
			if !ok {
				keep, drop, ok = listedClaim(claims, l.ListID)
			}
			if ok {
				for _, d := range drop {
					if d.Project == project {
						p.Drop[d.Node] = true
					}
				}
				if keep.Project == project && !followed[keep.Node] {
					p.Listings[l.Key] = Match{Step: Follow, Node: keep.Node, ByRule: true}
					followed[keep.Node] = true
					continue
				}
			}
			p.Listings[l.Key] = Match{Step: Skip}
			continue
		}
		from, node, ok := ix.Record(Local, l.ListID)
		switch {
		case !ok && ix.Undecided(l.ListID):
			p.Listings[l.Key] = Match{Step: Skip} // a record may be its process: neither it nor a new node takes it yet
		case !ok:
			p.Listings[l.Key] = Match{Step: Make}
			starting := startingRecord(records, l)
			node := ""
			if !startingOwn(records, l) {
				node = earlyNode(ix, project, records, l, followed)
			}
			if node == "" {
				node = endedNode(records, l, followed)
			}
			switch {
			case node != "":
				p.Listings[l.Key] = Match{Step: Follow, Node: node}
				followed[node] = true
			case starting:
				p.Listings[l.Key] = Match{Step: Skip} // the start's answer writes its record a moment later
			}
		case from != project || ix.Replaced(l.ListID) || followed[node]:
			p.Listings[l.Key] = Match{Step: Skip}
		default:
			if _, here := byNode[node]; !here {
				p.Listings[l.Key] = Match{Step: Skip}
				continue
			}
			p.Listings[l.Key] = Match{Step: Follow, Node: node, ByRule: true}
			followed[node] = true
		}
	}
	// Rows the rule does not see follow the node of their row key, when no
	// listing bound that node.
	for _, l := range listings {
		if !l.ByKey {
			continue
		}
		if name, ok := strings.CutPrefix(l.Key, "tmux:"); ok && ix.NameKept(name) {
			p.Listings[l.Key] = Match{Step: Skip}
			continue
		}
		var hit []string
		for _, r := range records {
			if r.Key != "" && r.Key == l.Key && r.Facts.Live && !followed[r.Facts.Node] {
				if _, bound := ix.Sighting(project, r.Facts.Node); !bound {
					hit = append(hit, r.Facts.Node)
				}
			}
		}
		switch len(hit) {
		case 0:
			p.Listings[l.Key] = Match{Step: Make}
			if node := endedNode(records, l, followed); node != "" {
				p.Listings[l.Key] = Match{Step: Follow, Node: node}
				followed[node] = true
			} else if startingRecord(records, l) {
				p.Listings[l.Key] = Match{Step: Skip}
			} else if r, n := pausedRecord(records, l, followed); n > 0 {
				switch {
				case n > 1 || r.PausedAfterPoll:
					p.Listings[l.Key] = Match{Step: Skip}
				case r.StartedSincePause:
					p.Listings[l.Key] = Match{Step: Follow, Node: r.Facts.Node}
					followed[r.Facts.Node] = true
				}
			}
		case 1:
			p.Listings[l.Key] = Match{Step: Follow, Node: hit[0]}
			followed[hit[0]] = true
		default:
			p.Listings[l.Key] = Match{Step: Skip} // two nodes of one row key: neither is told apart by it
		}
	}
	for _, r := range records {
		n := r.Facts.Node
		if followed[n] {
			continue
		}
		_, bound := ix.Sighting(project, n)
		f := FateFacts{Bound: bound && !r.ByKey && !r.HereOnly, Unknown: !r.ByKey && !r.HereOnly && ix.Unknown(project, n), Live: r.Facts.Live,
			Moving: ix.Replacing(project, n) || r.WrittenAfterPoll, ProcKnown: r.ProcKnown, ProcAlive: r.ProcAlive,
			MissesToEnd: missesToEnd, SeenAlive: r.SeenAlive, ServerSame: r.ServerSame, CanResume: r.CanResume}
		// The table with no misses first: a record it keeps (running,
		// unchanged, waiting) counts no miss this poll.
		probe := f
		probe.Misses, probe.MissesToEnd = 0, 2
		if fate := FateOf(probe); fate != Missing {
			p.Fates[n] = fate
			continue
		}
		if addMiss != nil {
			f.Misses = addMiss(n) - 1
		}
		p.Fates[n] = FateOf(f)
	}
	return p
}

// earlyNode is the node made for an agent's row while it was started in
// tmux and not listed yet (known by its tmux name, with no process recorded
// on it, so the rule can't bind it), or a record of an earlier build known
// by that name whose recorded process is gone (a record saved before its
// agent was listed can name the pane tmux first gave it): the listing that
// now shows that agent in that session takes it, rather than a node of its
// own. "" when there is none, or more than one.
func earlyNode(ix *Index, project string, records []SyncRecord, l SyncListing, followed map[string]bool) string {
	if l.TmuxKey == "" {
		return ""
	}
	hit := ""
	for _, r := range records {
		if r.Key != l.TmuxKey || !(r.Facts.Keyed || r.Facts.Legacy && r.Gone || l.NoProc) || !r.Facts.Live || followed[r.Facts.Node] {
			continue
		}
		if _, bound := ix.Sighting(project, r.Facts.Node); bound {
			continue
		}
		if hit != "" {
			return ""
		}
		hit = r.Facts.Node
	}
	return hit
}

// startingRecord reports whether listing l may be the new process of a
// record a start again is bringing back (Starting): the record's answer is
// written a moment later, and until then the listing gets no record of its
// own. A second record would hold the agent's tmux name too, and its next
// start would be pushed to name-N by its own process. The listing is the
// start's when it shows the record's conversation, or runs under a name the
// start may give it: the record's own, or another of its plain name's
// (tmuxdesk.PlainName: name-2 to name-99; FreeName takes name-N, a start
// again may go back to the plain name). A resume that started fresh, or
// followed a /clear to a newer conversation, lists under another
// conversation than the record's, so the name is needed. An unrecorded
// listing of another agent of the same plain name only gets its record
// later, once the claim is given back; nothing is bound or written for it
// meanwhile.
func startingRecord(records []SyncRecord, l SyncListing) bool {
	name := strings.TrimPrefix(l.TmuxKey, "tmux:")
	for _, r := range records {
		if !r.Starting {
			continue
		}
		if l.Conv != "" && l.Conv == r.Facts.Conv {
			return true
		}
		if asked := tmuxdesk.SanitizeName(r.Asked); asked != "" {
			if name != "" && (name == r.Facts.Pane.Session || name == asked || tmuxdesk.ClashPlainName(name, asked) != "") {
				return true
			}
			continue
		}
		if name != "" && r.Facts.Pane.Session != "" && tmuxdesk.PlainName(name) == tmuxdesk.PlainName(r.Facts.Pane.Session) {
			return true
		}
	}
	return false
}

func pausedRecord(records []SyncRecord, l SyncListing, followed map[string]bool) (hit SyncRecord, n int) {
	for _, r := range records {
		if r.ByKey && r.Paused && r.Key != "" && r.Key == l.Key && !followed[r.Facts.Node] {
			hit, n = r, n+1
		}
	}
	return hit, n
}

func startingOwn(records []SyncRecord, l SyncListing) bool {
	for _, r := range records {
		switch {
		case !r.Starting:
		case l.Conv != "" && l.Conv == r.Facts.Conv:
			return true
		case r.Facts.Pane.Session != "" && l.TmuxKey == "tmux:"+r.Facts.Pane.Session:
			return true
		}
	}
	return false
}

// endedNode is an ended node of no process (a mirror, or a link Arbor keeps)
// whose row key is listed again: its agent is back, and the node comes back
// with it. "" when there is none, or more than one.
func endedNode(records []SyncRecord, l SyncListing, followed map[string]bool) string {
	hit := ""
	for _, r := range records {
		if !r.Ended || followed[r.Facts.Node] || r.Key != l.Key || !r.Facts.Keyed && !r.ByKey {
			continue
		}
		if hit != "" {
			return ""
		}
		hit = r.Facts.Node
	}
	return hit
}

// listedClaim settles a conflict ResolveConflict can't (no origin, no write
// time: adopted records, which keep none): the one record that lists under
// the listing's own id keeps it, as its row key says. ok is false when not
// exactly one does.
func listedClaim(claims []RecordFacts, listID string) (keep RecordFacts, drop []RecordFacts, ok bool) {
	pick := -1
	for i, r := range claims {
		if r.ListID == listID {
			if pick >= 0 {
				return keep, nil, false
			}
			pick = i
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
