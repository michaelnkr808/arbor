package tracking

import "time"

// Proc is one process: its pid and the start time ps gives it. Together they
// are the process; the OS reuses a pid once its process has ended, so a pid
// alone names nothing for sure.
type Proc struct {
	PID   int
	Start string // as ps prints it; "" when not read
}

// Known reports whether both halves of the identity are there.
func (p Proc) Known() bool { return p.PID > 1 && p.Start != "" }

// Same reports whether p and o are provably the same process: the same pid
// and the same known start time.
func (p Proc) Same(o Proc) bool { return p.Known() && p.PID == o.PID && p.Start == o.Start }

// Pane is a tmux pane on one tmux server. A process never changes panes:
// showing it beside an Arbor window (join-pane), moving or renaming its
// session keep the pane id. Pane ids start over when the server is started
// again, so a pane id means something only together with its server.
type Pane struct {
	Server  string // the tmux server (its start time and pid); "" when not known
	Session string // the pane's home session: the one it belongs to, also while shown beside Arbor
	ID      string // such as "%12"; "" outside tmux
	First   Proc   // the pane's first process: claude itself, or the shell or wrapper it runs under
}

// SamePlace reports whether two panes are provably the same pane: the same
// known server and the same pane id.
func (p Pane) SamePlace(o Pane) bool {
	return p.Server != "" && p.ID != "" && p.Server == o.Server && p.ID == o.ID
}

// Source is where a listing comes from: "" for this computer, a machine's
// name for a row another computer sent. Only local listings are ever bound to
// a record.
type Source string

// Local is the source of this computer's own listings.
const Local Source = ""

// Sighting is one listed Claude process as one poll read it.
type Sighting struct {
	Source Source
	ListID string // the id the Agents view lists it under (agentsview GiveIDs)
	Conv   string // the conversation it is in now (it changes with /clear and /resume)
	Proc   Proc   // its pid, and its start time from its card ("" when the card is missing)
	// StartedAt is Proc.Start as a time, zero when the poll did not set it
	// (then it is read from the start time): the launch window of a start is
	// judged by it.
	StartedAt   time.Time
	Pane        Pane   // where it runs; Pane.Session is its home session
	Here        string // the session tmux puts its pane in right now (Arbor's own while shown beside it)
	Interactive bool   // a session in a terminal (a background claude -p is not an agent)
	Cwd         string // the folder it works in now
}

// RecordFacts is what a record says about the process it stands for, read
// from an agent node.
type RecordFacts struct {
	Project, Node string
	// Live is false for a record with no live claim: paused, stopped by a
	// restart, ended, folded, ended by the owner. Such a record binds nothing.
	Live bool
	// Replacing is the process Arbor is stopping or replacing right now (an
	// action of its own in flight): its listing is the old process, hidden,
	// and keys on it go to the record.
	Replacing Proc
	// Claude is the agent's claude process, once known: at the start for a
	// direct start or a wrapper's, at the first binding for a reused shell.
	Claude Proc
	// Pane is the pane Arbor started it in, with that pane's first process as
	// tmux and ps gave it at the start.
	Pane Pane
	// Direct says Arbor launched claude as the pane's first process (a plain
	// start); otherwise it runs claude below a shell in the pane (a leftover
	// wrapper reused).
	Direct bool
	// Written is when Arbor wrote this process into the record (a start,
	// resume, restore, :restart or :close); zero for a record of an earlier
	// build.
	Written time.Time
	// Legacy is a record saved by an earlier build: no server id and no start
	// time of its own.
	Legacy bool
	// IdentityUnknown is a record this build wrote while ps could not read its
	// process: it binds only by the strict rule and no stop key acts on it.
	IdentityUnknown bool
	// FirstClaudeSeen says the pane rule (Binds row 5) has been used for this
	// start: a later claude in the same pane is not this agent.
	FirstClaudeSeen bool
	// Conv is the conversation the record continues; Convs are the ones this
	// run saw it go on to (/clear, /resume).
	Conv  string
	Convs []string
	// ServerChanged says this run saw the tmux server change since the record
	// was loaded (a legacy record can't be bound across it).
	ServerChanged bool
	// Keyed is a node that records no process at all (a mirror of a listed
	// session, or an agent whose process was never recorded): it is matched by
	// ListID, its list key, and only by a listing no record with a process
	// binds (Index.Build). ListID is set for every node: a listing with no
	// process (no pid) can be matched only by it.
	Keyed     bool
	ListID    string
	KeepsName bool
}

// PS answers a process's start time from the poll's ps read: known is false
// when ps gave no clean answer about that pid; start "" with known true means
// no such process runs.
type PS func(pid int) (start string, known bool)

// LaunchWindow is how long after a start the pane rule may bind the claude
// Arbor launched (Binds row 5). A claude first seen later is not taken for it.
const LaunchWindow = 60 * time.Second
