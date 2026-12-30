package tracking

import (
	"time"

	"github.com/michaelnkr808/arbor/internal/flagwords"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// Written is a process Arbor just started for a record (a start, w resume,
// :restart, :close, R), as tmux and ps gave it: the pane on its tmux server,
// in its session, with the pane's process and that process's start time
// ("" when ps could not read it), and when it was written.
type Written struct {
	Pane Pane
	At   time.Time
}

// WriteProcess records a new process on an agent node. It is the one place
// a record's process is written: the fields every older reader uses
// (TmuxSession, TmuxPane, TmuxPID, and ClaudeStart set to the start read
// now, so a record is whole from the moment it is written: case "record without a start time" in agent-tracking.md) and
// the identity the tracking rule binds by. Arbor starts claude as the pane's
// own process, so that process is the agent's claude too. A start ps could
// not read ("") writes the record "identity unknown": no stop key acts on it
// (IdentityUnknown) until a poll binds it by rule row 6b and Learn clears
// the mark. ProcUnknown also notes an unknown tmux server, but a process is
// its pid and its start: with the start read, rule row 3 binds the record
// and the keys act on it (the server matters only for pane comparisons).
func WriteProcess(n *tree.Node, w Written) {
	p := w.Pane
	if old := claudeOf(n); old.PID > 1 && old.PID != p.First.PID {
		Replacing(n, old) // the process this start replaces, still listed until the next poll
	}
	r := &n.Process
	if r.Since == 0 {
		r.Since = r.ProcAt
	}
	n.SkipPermissions = SkipAgain(n)
	n.LaunchGone, n.LaunchLost = flagwords.Lost(n.LaunchGone, n.LaunchLost), ""
	n.EndUnseen, r.GoneOn, r.GreetedAt = false, "", 0
	n.KeepModelPick(w.At.UnixMilli())
	n.ModelSeen, n.ModelShown, n.ModelWas = "", "", ""
	n.ModelRan, n.ModelSet, n.ModelSetAt, n.ModelSwitched = "", "", 0, false
	n.ModelConv, n.ModelConvAt = "", 0
	r.TmuxSession, r.TmuxPane, r.TmuxPID, r.ClaudeStart = p.Session, p.ID, p.First.PID, p.First.Start
	r.ProcServer, r.PaneStart, r.ProcUnknown = p.Server, p.First.Start, p.First.Start == "" || p.Server == ""
	r.AgentPID, r.AgentStart, r.ProcByHand = p.First.PID, p.First.Start, false
	r.ProcAt = 0
	if !w.At.IsZero() {
		r.ProcAt = w.At.UnixMilli()
	}
	if r.Since == 0 {
		r.Since = r.ProcAt
	}
}

func WriteStarted(n *tree.Node, w Written, listed Proc, learn bool) {
	if listed.PID == w.Pane.First.PID && w.Pane.First.Start == "" {
		w.Pane.First.Start = listed.Start
	}
	WriteProcess(n, w)
	if learn {
		Learn(n, listed, w.Pane.Server)
	}
}

func WrittenAfter(n *tree.Node, polledAt time.Time) bool {
	return n.Process.ProcAt > 0 && !polledAt.IsZero() && time.UnixMilli(n.Process.ProcAt).After(polledAt)
}

func LearnsAtStart(first, listed Proc, conv, startConv string, qualifying int) bool {
	return listed.Known() && listed.PID != first.PID && qualifying == 1 && (startConv == "" || conv == startConv)
}

// ClearProcess forgets the process a node recorded (an agent stopped and not
// started again, or no longer one Arbor started). The claude process of an
// adopted agent is Unadopt's.
func ClearProcess(n *tree.Node) {
	r := &n.Process
	r.TmuxSession, r.TmuxPane, r.TmuxPID = "", "", 0
	r.ProcServer, r.PaneStart, r.AgentPID, r.AgentStart, r.ProcAt, r.ProcUnknown = "", "", 0, "", 0, false
	r.GoneOn, r.GreetedAt, r.ProcByHand = "", 0, false
}

func WriteFound(n *tree.Node, w Written) {
	WriteProcess(n, w)
	n.Process.ProcByHand = true
}

func LearnAgain(n *tree.Node, p Proc, server string) {
	again := claudeOf(n).Known()
	Learn(n, p, server)
	n.Process.ProcByHand = n.Process.ProcByHand || again
}

func RunsWithSkip(n *tree.Node, p Proc, server string) bool {
	held := claudeOf(n)
	return LiveClaim(n) && !n.Outside && n.SkipPermissions && !n.Process.ProcByHand &&
		p.PID > 1 && held.PID == p.PID && agree(held.Start, p.Start) && agree(n.Process.ProcServer, server)
}

// Learn records the claude process a record was bound to (Binds rows 5, 5b,
// 6a, 6b): from then on only that process binds it.
func Learn(n *tree.Node, p Proc, server string) {
	n.Process.AgentPID, n.Process.AgentStart, n.Process.ProcUnknown, n.Process.GoneOn = p.PID, p.Start, false, ""
	if server != "" {
		n.Process.ProcServer = server
	}
}

// AdoptedProc is the process of an agent Arbor did not start, as a poll found
// it: its claude (pid and start), its tmux session and pane, and the pane's
// first process (the owner's shell, usually).
type AdoptedProc struct {
	PID           int
	Start         string
	Session, Pane string
	PanePID       int
}

// Adopt records on n, an agent Arbor did not start, the process a poll bound
// it to (agentops followOutside). It marks the node outside.
func Adopt(n *tree.Node, a AdoptedProc) {
	n.Outside, n.Process.ClaudePID, n.Process.ClaudeStart = true, a.PID, a.Start
	n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID = a.Session, a.Pane, a.PanePID
}

// Unadopt forgets the claude process an adopted agent recorded and its
// outside mark (w stopped it, a restart could not start it again, it turned
// out to be Arbor's own, or it ended). Its tmux place is ClearProcess's.
func Unadopt(n *tree.Node) {
	n.Outside, n.Process.ClaudePID, n.Process.ClaudeStart, n.OutsideBranch = false, 0, "", ""
}

// LearnStart gives a record of an earlier build, whose claude is the pane's
// own process (TmuxPID), the start time the rule bound it by (its card's),
// so from then on only that process binds it. It returns whether it changed.
func LearnStart(n *tree.Node, start string) bool {
	if start == "" || n.Process.ClaudeStart == start {
		return false
	}
	n.Process.ClaudeStart = start
	return true
}

// ForgetReplaced forgets the process a start of the record replaced (rule
// row 2), once no listing shows it any more.
func ForgetReplaced(n *tree.Node) { n.Process.ReplacedPID, n.Process.ReplacedStart = 0, "" }

// Probe is a stand-in record of one adopted process (pid and start), for the
// checks a stop or a fork of that process makes before any record of it
// exists (d on an unrecorded agent, :restart of a listed one). It is never
// saved.
func Probe(pid int, start string) *tree.Node {
	return &tree.Node{Type: tree.NodeAgent, Outside: true, Process: tree.Process{ClaudePID: pid, ClaudeStart: start}}
}

// IdentityUnknown reports whether a record of an agent Arbor started was
// written while ps could not read its process's start: no stop key acts on
// it until a poll has read its identity (agent-tracking.md, "Records are whole when written"; Learn clears it). An
// unknown tmux server alone is not: the pid and start are the process (FactsOf
// reads it the same way).
func IdentityUnknown(n *tree.Node) bool {
	return n != nil && LiveClaim(n) && !n.Outside && n.Process.ProcUnknown && n.Process.AgentPID > 1 && n.Process.AgentStart == ""
}

// UnknownIdentityWords is what a stop key says on such a record, and on a row
// whose process the rule can't tell yet.
const UnknownIdentityWords = "Arbor can't tell yet which process this is; try again in a moment"

// Holding notes the tmux session name a record holds while Arbor starts its
// agent in it (an adopted agent :close makes Arbor's). It is not for setting
// a process: the new start's process is written by WriteProcess once tmux
// answers.
func Holding(n *tree.Node, session string) { n.Process.TmuxSession = session }

// CopyRecord writes src over dst, process fields and all, but for the
// process dst noted as replaced, which is never saved (CarryReplaced): the
// in-memory node read again from its session file (app projectlock). A
// record moved to another project's tree is tree.Manager.AddRecordCopy's. It is not for setting
// a process: it moves a record as it was saved; a new process goes through
// WriteProcess, Adopt or Learn.
func CopyRecord(dst, src *tree.Node) {
	was := *dst
	*dst = *src
	CarryReplaced(dst, &was)
}

func CarryReplaced(to, from *tree.Node) {
	keep := from.Process.ReplacedPID > 1 && to.Process.ReplacedPID == 0 && claudeOf(from).Same(claudeOf(to)) && sameStand(from, to)
	if keep {
		to.Process.ReplacedPID, to.Process.ReplacedStart = from.Process.ReplacedPID, from.Process.ReplacedStart
	}
}

func sameStand(a, b *tree.Node) bool {
	return Current(a) == Current(b) && a.Paused == b.Paused && a.StoppedByRestart == b.StoppedByRestart
}

// LiveClaim reports whether an agent node stands for a running process: a
// Current record that is not paused or stopped by a restart.
func LiveClaim(n *tree.Node) bool {
	return Current(n) && !n.Paused && !n.StoppedByRestart
}

// Current reports whether a node is an agent record that still stands for
// an agent: not ended by the owner, ended or folded. A paused agent, or one
// stopped by a restart, is still current (LiveClaim is not).
func Current(n *tree.Node) bool {
	return n.Type == tree.NodeAgent && !n.EndedByYou && n.Status != tree.StatusKilled && n.Status != tree.StatusFolded
}

// FactsOf reads what an agent node of project says about its process.
// serverChanged is whether this run saw the tmux server change since the
// records were loaded (only a record of an earlier build reads it).
func FactsOf(project string, n *tree.Node, serverChanged bool) RecordFacts {
	f := RecordFacts{Project: project, Node: n.ID, Live: LiveClaim(n), KeepsName: HoldsName(n) && !LiveClaim(n), Conv: n.ResumeID, Direct: !n.Outside, ListID: n.ClaudeID,
		Replacing: Proc{n.Process.ReplacedPID, n.Process.ReplacedStart},
		Pane:      Pane{Server: n.Process.ProcServer, Session: n.Process.TmuxSession, ID: n.Process.TmuxPane, First: Proc{n.Process.TmuxPID, n.Process.PaneStart}}}
	if n.Process.ProcAt > 0 {
		f.Written = time.UnixMilli(n.Process.ProcAt)
	}
	claude, kind := recorded(n)
	switch kind {
	case recordOutside:
		// An agent Arbor did not start: its claude is recorded on its own
		// (the pane's first process is the owner's shell).
		f.Claude = claude
		f.Pane.First = Proc{n.Process.TmuxPID, ""}
	case recordAgent:
		f.Claude = claude
		f.IdentityUnknown = n.Process.ProcUnknown && n.Process.AgentStart == ""
	case recordPaneStarted:
		f.Claude = claude
	case recordLegacy:
		f.Legacy, f.ServerChanged = true, serverChanged
	default:
		f.Keyed = true // no process recorded: only its list key says which listing it mirrors
	}
	f.FirstClaudeSeen = f.Claude.Known()
	return f
}

// recordKind says which fields of a record hold its claude process.
type recordKind int

const (
	recordNone        recordKind = iota // no process recorded
	recordOutside                       // an agent Arbor did not start: ClaudePID, ClaudeStart
	recordAgent                         // this build's record: AgentPID, AgentStart
	recordPaneStarted                   // an earlier build's record a poll gave its start: TmuxPID, ClaudeStart
	recordLegacy                        // an earlier build's record with no start: TmuxPID only
)

// recorded is the one reading of which process a record holds: its claude
// (zero when none; for recordLegacy the pid alone) and which kind of record
// it is. FactsOf and claudeOf both read it.
func recorded(n *tree.Node) (Proc, recordKind) {
	switch {
	case n.Outside:
		return Proc{n.Process.ClaudePID, n.Process.ClaudeStart}, recordOutside
	case n.Process.AgentPID > 1:
		return Proc{n.Process.AgentPID, n.Process.AgentStart}, recordAgent
	case n.Process.TmuxPID > 1 && n.Process.ClaudeStart != "":
		return Proc{n.Process.TmuxPID, n.Process.ClaudeStart}, recordPaneStarted
	case n.Process.TmuxPID > 1:
		return Proc{n.Process.TmuxPID, ""}, recordLegacy
	}
	return Proc{}, recordNone
}

// claudeOf is the claude process a record holds now (zero when none).
func claudeOf(n *tree.Node) Proc {
	p, _ := recorded(n)
	return p
}

func ProcessOf(n *tree.Node) Proc { return claudeOf(n) }

// Stopped notes, in memory, that Arbor stops the record's own process on
// purpose (a pause, p): until a poll no longer lists that process, its
// listing is the record's (rule row 2), whose paused or stopped row stands
// for it (Index.Stopped). A stop that fails takes it back (ForgetReplaced).
func Stopped(n *tree.Node) { Replacing(n, claudeOf(n)) }

// Replacing notes, in memory, the process a start of the record replaces:
// the listing of that process, until a poll no longer shows it, is the
// record's (Binds row 2), so its row and keys go to the agent Arbor just
// started instead of the process that is gone (the "replaced process" cases in agent-tracking.md).
func Replacing(n *tree.Node, old Proc) {
	if old.PID > 1 {
		n.Process.ReplacedPID, n.Process.ReplacedStart = old.PID, old.Start
	}
}
