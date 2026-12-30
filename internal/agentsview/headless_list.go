package agentsview

import (
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// This file is what `arbor list` (cmd/arbor/list.go) reads of a row beyond
// what the Agents view draws.
//
// The idea in plain words: the list already knows, for every row, who the
// agent is and what it is doing. A script wants those facts as words that do
// not change, not as the screen's text. So each fact is read here from the
// same places the view reads it (the same tracking tables, the same lead and
// specialist marks, the same warning flag), never decided again.

// ListStates is every state word Listing.State can hold; the doc must name each
// (cmd/arbor TestListDocNamesEveryStateWord).
var ListStates = []string{ListNeedsYou, ListQuiet, ListAsked, ListWorking, ListIdle, ListStarting, ListPaused,
	ListRestart, ListBackground, ListFinished, ListFailed, ListStopped, ListBlocked, ListTerminal, ListUnknown}

// The state words of Listing.State: the machine form of the words a row draws
// (docs/reference/list-json.md). Row.State keeps the words as drawn.
const (
	ListNeedsYou   = "needs_you"          // waiting for you (Warn on the needs-you rank)
	ListQuiet      = "quiet"              // working, but its screen has not changed for a while
	ListAsked      = "asked"              // idle, and its last message ended in a question (a guess)
	ListWorking    = "working"            //
	ListIdle       = "idle"               //
	ListStarting   = "starting"           // a start is under way
	ListPaused     = "paused"             // stopped on purpose; its record stays
	ListRestart    = "stopped_by_restart" // its process ended with a restart; R or w restores it
	ListBackground = "background"
	ListFinished   = "finished" // done
	ListFailed     = "failed"   //
	ListStopped    = "stopped"  //
	ListBlocked    = "blocked"  // a worker that reported BLOCKED
	ListTerminal   = "terminal" // a session in a terminal Arbor can't act on
	ListUnknown    = "unknown"  // a state Claude Code reported that Arbor does not know
)

// Listing is the extra facts of one row for `arbor list`. Agent is false on
// the rows that are not one agent (headings, notes, the workers and finished
// lines, the Recent group, leftover worktrees); the others are then empty.
type Listing struct {
	Agent    bool
	Program  string // "claude" or "codex"
	Position string // "lead", "specialist", "worker" or ""
	State    string // one of the List* words
	NeedsYou bool
	Origin   string // the published origin word (tracking.Origin.Public), "" when tracking says none (a Codex agent, a worker)
	Model    string // the model it was started with, "" when Arbor does not know
	Folder   string // the folder it works in, "" when unknown
	Started  time.Time
	// ProjectFolder is the folder of the project the row sits under, "" for
	// Personal and for Other.
	ProjectFolder string
}

// NeedsYou reports whether a row is an agent that needs you: the one test of
// the pinned "needs you" section, the headings, the inbox, W and the status note (a faint row, a worker, here or on another machine, and
// anything that is not an agent never do).
func (r Row) NeedsYou() bool {
	if r.Remote != nil && (r.Remote.CrewWorker || isRemoteRecent(r)) {
		return false
	}
	return !r.Head && !r.Header && !r.Dim && !r.Worker && r.Key != "" && r.Warn && r.Rank == RankNeedsYou
}

// listingOf reads the facts of one row; f is the tracking facts of this poll.
func (m *State) listingOf(h recordReader, f whoFacts, r Row) Listing {
	if !isAgentRow(r) || r.ProjectID == RecentKey || strings.HasPrefix(r.Key, "worktree:") {
		return Listing{}
	}
	l := Listing{Agent: true, Program: programs.Shown(r.Runtime), NeedsYou: r.NeedsYou()}
	l.State = listState(r)
	switch {
	case r.Worker:
		l.Position = "worker"
	case m.IsLead(r):
		l.Position = "lead"
	case m.IsSpecialist(r):
		l.Position = "specialist"
	}
	if r.ProjectID != "" {
		l.ProjectFolder = m.projectFolder(r.ProjectID)
	}

	var node *tree.Node
	switch {
	case r.Session != nil:
		if h != nil {
			_, node = h.recordOf(r.Session.ID)
		}
		l.Origin = m.whoOf(f, *r.Session).origin.Public()
		l.Folder, l.Started = r.Session.Cwd, r.Session.Started
	case r.NodeID != "":
		if h != nil {
			node = h.nodeIn(r.ProjectID, r.NodeID)
		}
		l.Origin = tracking.ByRecord.Public() // a record Arbor keeps of an agent that is not running
		if node != nil {
			if node.Outside {
				l.Origin = tracking.Adopted.Public()
			}
			l.Folder = firstText(node.ClaudeCwd, node.WorktreePath)
			l.Program = programs.Shown(node.AgentRuntime) // its own word, never Claude's for another program
		}
	case strings.HasPrefix(r.Key, "tmux:"):
		l.Origin = tracking.ByJournal.Public() // Arbor just started it
	case r.Worker:
		l.Folder = r.Worktree
	case programs.IsCodexKey(r.Key):
		l.Folder = r.PaneDir
		for _, p := range m.agents.CodexPanes {
			if p.Name == r.TmuxName {
				l.Started = p.Created
			}
		}
	}
	if node != nil && !node.Outside {
		l.Model = node.AgentModel
	}
	if programs.ByRuntime(l.Program).IsCodex() {
		l.Origin = "" // no origin for a Codex agent, in any state (docs/reference/list-json.md)
	}
	return l
}

// recordReader is where listingOf finds an agent's saved record: the
// headless host for `arbor list`, the window's own records for the event
// hooks (liveRecords). Nil reads no record.
type recordReader interface {
	recordOf(id string) (string, *tree.Node)
	nodeIn(projectID, nodeID string) *tree.Node
}

// liveRecords is recordReader in a running window: the record the tracking
// tables bind a listed session to (whoOf), and the trees the window holds.
type liveRecords struct {
	m *State
	f whoFacts
}

func (l liveRecords) recordOf(id string) (string, *tree.Node) {
	s := l.m.sessionByID(id)
	if s == nil {
		return "", nil
	}
	w := l.m.whoOf(l.f, *s)
	n := w.record
	if n == nil {
		n = w.adopted
	}
	if n == nil || n.Status == tree.StatusKilled {
		return "", nil
	}
	return w.recordProject, n
}

func (l liveRecords) nodeIn(projectID, nodeID string) *tree.Node {
	if t := l.f.trees[projectID]; t != nil {
		return t.Get(nodeID)
	}
	return nil
}

// listedRow is one row with the facts `arbor list` and the event hooks read
// of it (the project heading it sits under, its pane, its Listing). names is
// projectNames of the rows it came from.
func (m *State) listedRow(rec recordReader, f whoFacts, names map[string]string, r Row) HeadlessRow {
	h := HeadlessRow{Row: r, ProjectName: names[r.ProjectID], Pane: m.paneOf(r.running()), Listing: m.listingOf(rec, f, r)}
	h.TmuxName = r.running().TmuxName
	h.RecordPID, h.RecordStart = m.recordProcess(r)
	return h
}

// projectNames is each project's heading name among rows, by project id.
func projectNames(rows []Row) map[string]string {
	names := map[string]string{}
	for _, r := range rows {
		if r.Head {
			names[r.ProjectID] = headingName(r)
		}
	}
	return names
}

// nodeIn is a node of a project's tree by id, nil for none.
func (h *headlessHost) nodeIn(projectID, nodeID string) *tree.Node {
	for _, p := range h.ProjectTrees() {
		if p.ID == projectID {
			return p.Tree.Get(nodeID)
		}
	}
	return nil
}

// listState is the machine word for the state a row draws. The needs-you test
// is Row.NeedsYou, the same one the status note counts by.
func listState(r Row) string {
	word := stateWord(r.State)
	switch {
	case r.Worker:
		switch r.State {
		case "BLOCKED":
			return ListBlocked
		case "DONE", "finished":
			return ListFinished
		case endedUnfinishedWords:
			return ListStopped
		}
		return ListWorking
	case r.NeedsYou():
		return ListNeedsYou
	case r.Warn && r.Rank == RankQuiet || word == "quiet":
		return ListQuiet
	case r.Asked:
		return ListAsked
	case r.InBackground():
		return ListBackground
	case r.State == "paused":
		return ListPaused
	case r.State == StoppedByRestartWords:
		return ListRestart
	}
	switch word {
	case "working":
		return ListWorking
	case "idle":
		return ListIdle
	case "starting":
		return ListStarting
	case "done":
		return ListFinished
	case "failed":
		return ListFailed
	case "stopped":
		return ListStopped
	case "terminal":
		return ListTerminal
	}
	return ListUnknown
}
