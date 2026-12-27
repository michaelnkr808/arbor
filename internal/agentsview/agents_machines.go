package agentsview

import (
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// This file is the other machines' agents in the list (internal/machines).
//
// The idea in plain words: after every local row, each saved machine gets a
// heading (its name, how many agents and how many need you, or what is wrong
// in words), then the rows that machine's own Arbor sent, in exactly the order
// it sent them, except that a lead's workers are folded behind one line, as
// the local list folds them (foldRemoteCrews below). They are a kind of row of their own: a remote row carries a
// Remote reference (which machine, its id there, its pane there) and none of
// the local fields (no session, tmux name, node, worktree, folder, lead). A
// pane id such as %12 on that machine also exists here, so nothing local may
// ever act for a remote row: the shell refuses every key and palette word on
// one except moving, folding, s, Esc, Enter, the labels and the words that act
// on no row (internal/app/remote_guard.go), and Enter goes to openRemote
// (agents_viewer.go). A remote agent that Enter can open gets a label from the
// same pool as this computer's agents (agents_labels.go); its label opens it
// through openRemote too.
//
// The rows come from the machines' clients, which run on their own
// goroutines; SyncRemote copies their latest statuses in once per message, so
// the list never waits on ssh and stays the same while one message is handled.

// MachinePrefix starts the project id of a machine's block ("machine:studio"),
// so the fold keys and the cursor treat the block like a project's.
const MachinePrefix = "machine:"

// RemoteRef is what a remote row knows about the agent it stands for.
type RemoteRef struct {
	// Machine is the saved machine's name.
	Machine string
	// ID is the row's id on the wire (machines.Row.ID); "" on the machine's
	// own heading and on the note under it.
	ID string
	// Ident is the agent's stable identity there (machines.Row.Ident), ""
	// when the ID is stable or that machine's Arbor is older; its label is
	// kept by it (agents_labels.go).
	Ident string
	// Pane is the tmux pane that opens the row on that machine ("%12"), ""
	// for none. It is a pane of that machine, never of this one.
	Pane string
	// Project is the name of the project the row is under on that machine.
	Project string
	// Heading is true on a project heading of that machine; CrewWorker on a
	// lead's worker and its workers and finished lines; Terminal on a session
	// that machine's Arbor draws faint (one of its owner's terminals).
	Heading, CrewWorker, Terminal bool
	// Fold is "workers" or "finished" on the lines this computer makes under
	// a remote lead (foldRemoteCrews), "" on every row that machine sent. Such
	// a line has no pane: Enter, Space and z only open or close it. Lead is
	// the key the lead's lines are kept open or closed by, on those lines and
	// on the lead and its workers (so z there folds the lead's workers); ""
	// on every other row.
	Fold, Lead string
	// Stale is true while the machine is not connected: the row is from its
	// last report and is drawn faint.
	Stale      bool
	PaneUnsent bool
	// The dim lines under the agent: its catch-up line and age, and the first
	// line of what it said last.
	Catch, CatchAge, Last string
}

// machinesState is what the view keeps of the machines: where to read their
// statuses, and the copy taken for the message being handled.
type machinesState struct {
	read   func() []machines.Status
	remote []machines.Status
	// crewOpen and finishedOpen are which remote leads' workers lines and
	// "N finished" lines are open, by the lead's fold key (RemoteRef.Lead).
	// They live here, on the viewer: the far side's folds are not used.
	crewOpen, finishedOpen map[string]bool
}

// EnableMachines gives the view the machines' statuses (machines.Fleet.Statuses).
func (m *State) EnableMachines(read func() []machines.Status) {
	m.machines.read = read
	m.SyncRemote()
}

// SyncRemote takes in the machines' latest statuses. The shell calls it once
// at the start of every message; it only reads memory.
func (m *State) SyncRemote() {
	if m.machines.read != nil {
		m.machines.remote = m.machines.read()
	}
}

func (m *State) RemoteChanged() bool {
	if m.machines.read == nil {
		return false
	}
	now := m.machines.read()
	if len(now) != len(m.machines.remote) {
		return true
	}
	for i, s := range now {
		was := m.machines.remote[i]
		s.At, was.At = time.Time{}, time.Time{}
		if !reflect.DeepEqual(s, was) {
			return true
		}
	}
	return false
}

// RemoteStatus is the latest status of the machine called name.
func (m *State) RemoteStatus(name string) (machines.Status, bool) {
	for _, s := range m.machines.remote {
		if s.Machine.Name == name {
			return s, true
		}
	}
	return machines.Status{}, false
}

// machineBlocks is every machine's part of the list, in saved order.
func (m *State) machineBlocks(honorFolds bool) []Row {
	var rows []Row
	for _, st := range m.machines.remote {
		rows = append(rows, m.machineBlock(st, honorFolds)...)
	}
	return rows
}

// machineBlock is one machine's heading, the note that says what is wrong
// (when something is), and its rows as sent.
func (m *State) machineBlock(st machines.Status, honorFolds bool) []Row {
	name := st.Machine.Name
	id := MachinePrefix + name
	live := st.Phase == machines.Connected
	rows := remoteRows(st, id, !live)
	head := Row{Head: true, ProjectID: id, Key: "head:" + id, Remote: &RemoteRef{Machine: name}}
	folded := honorFolds && m.isFolded(id)
	mark := MarkOpen
	if folded {
		mark = MarkFolded
	}
	head.AgentRow = ui.AgentRow{Header: true, Name: name, ShortName: name, Fold: mark}
	if live {
		agents, needs := remoteCounts(rows)
		head.Summary, head.ShortSummary = common.Plural(agents, "agent"), strconv.Itoa(agents)
		switch {
		case needs == 1:
			head.Summary += " · 1 needs you"
			head.ShortSummary += " · 1 needs you"
		case needs > 1:
			head.Summary += " · " + strconv.Itoa(needs) + " need you"
			head.ShortSummary += " · " + strconv.Itoa(needs) + " need you"
		}
		head.Warn = needs > 0
	} else {
		head.Summary, head.ShortSummary = st.Words(), st.Words()
		head.Warn = st.Phase != machines.Connecting
	}
	out := []Row{head}
	if folded {
		return out
	}
	if !live {
		out = append(out, Row{ProjectID: id, Remote: &RemoteRef{Machine: name},
			AgentRow: ui.AgentRow{Header: true, Dim: true, Name: st.Detail()}})
	}
	return append(out, m.foldRemoteCrews(rows)...)
}

// remoteRows turns a machine's latest snapshot into rows, in the order sent.
// stale draws them all faint.
func remoteRows(st machines.Status, projectID string, stale bool) []Row {
	if st.Snap == nil {
		return nil
	}
	name := st.Machine.Name
	rows := make([]Row, 0, len(st.Snap.Rows))
	for _, w := range st.Snap.Rows {
		ref := &RemoteRef{Machine: name, ID: w.ID, Ident: w.Ident, Pane: w.Pane, Project: w.Project, Heading: w.Heading, CrewWorker: w.CrewWorker,
			Terminal: w.Dim, Stale: stale, Catch: w.Catch, CatchAge: w.CatchAge, Last: w.Last}
		k := programs.ByRuntime(w.Runtime)
		ref.PaneUnsent = !st.Snap.AllPanes && w.Pane == "" && k.Known() && !k.Has(programs.OutsideTmux) && !w.Header && !w.Heading && !w.CrewWorker && !w.Dim
		r := Row{Key: "remote:" + name + ":" + w.ID, ProjectID: projectID, Remote: ref, Rank: remoteRank(w)}
		r.AgentRow = ui.AgentRow{
			Header: w.Header || w.Heading, // a heading of that machine is drawn, never selected
			Name:   w.Name, Indent: w.Indent, Fold: w.Fold, Summary: w.Summary, ShortSummary: w.ShortSummary,
			ShortName: w.ShortName, Title: w.Title, State: w.State, Age: w.Age, Tag: w.Tag, Mark: w.Mark,
			Warn: w.Warn, Dim: w.Dim || stale, Runtime: w.Runtime, Context: w.Context,
			Compacted: w.Compacted, Cold: w.Cold, Asked: w.Asked,
			// no Label from the wire: that is the far side's own letter. This
			// computer hands out its own (agents_labels.go), drawn from LabelOf.
		}
		rows = append(rows, r)
	}
	return rows
}

// ---- a remote lead's workers, folded on this computer ----
//
// The idea in plain words: the far side sends every lead's workers laid out
// open (its finished ones too), because its report lists the Tree's lookup.
// Drawn as sent, a busy lead buries the list. So the viewer folds them the way
// the local list does (agents_crew.go): one "N workers · K needs you" line
// under the lead, closed until you open it, and while it is open the live
// workers, with the finished ones behind an "N finished" line of their own.
// The machine's heading still counts from the rows as sent.

// foldRemoteCrews puts each remote lead's workers behind its workers line.
// A lead is an agent row of that machine; its workers are the crew rows right
// after it. A crew that already carries a fold line (a far side that folded it
// itself) is left as sent.
func (m *State) foldRemoteCrews(rows []Row) []Row {
	out := make([]Row, 0, len(rows))
	for i := 0; i < len(rows); {
		lead := rows[i]
		out = append(out, lead)
		i++
		if !remoteCanLead(lead) {
			continue
		}
		j := i
		for j < len(rows) && rows[j].Remote != nil && rows[j].Remote.CrewWorker && !rows[j].Header {
			j++
		}
		crew := rows[i:j]
		i = j
		if len(crew) == 0 {
			continue
		}
		if remoteCrewFolded(crew) {
			out = append(out, crew...)
			continue
		}
		out = append(out, m.remoteCrewRows(lead, crew)...)
	}
	return out
}

// remoteCanLead is true for a remote agent row (not a heading, a note or a
// crew row): the rows a crew follows.
func remoteCanLead(r Row) bool {
	ref := r.Remote
	return ref != nil && !r.Head && !r.Header && ref.ID != "" && !ref.Heading && !ref.CrewWorker && ref.Fold == ""
}

// remoteCrewFolded reports whether a crew as sent already holds a fold line.
func remoteCrewFolded(crew []Row) bool {
	for _, r := range crew {
		name := strings.TrimSpace(r.Name)
		for _, mark := range []string{MarkFolded + " ", MarkOpen + " ", "▾ "} {
			if strings.HasPrefix(name, mark) {
				return true
			}
		}
	}
	return false
}

// remoteWorkerFinished reports whether a remote worker is over, from the
// words its lead's Arbor gave it (agents_crew.go workerWords: DONE and
// finished are over; BLOCKED and running are not).
func remoteWorkerFinished(r Row) bool {
	switch stateWord(r.State) {
	case "DONE", "finished":
		return true
	}
	return r.State == endedUnfinishedWords
}

func remoteOverWord(crew []Row) string {
	for _, r := range crew {
		if r.State == endedUnfinishedWords {
			return "ended"
		}
	}
	return "finished"
}

// remoteFoldKey is what a remote lead's lines are kept open by: the machine
// and the lead's identity there (as its label is kept).
func remoteFoldKey(lead Row) string { return remoteIdent(lead) }

// remoteCrewRows is what stands under a remote lead: the workers line, then,
// while it is open, the live workers and the finished ones behind their line.
func (m *State) remoteCrewRows(lead Row, crew []Row) []Row {
	key := remoteFoldKey(lead)
	// The lead and its workers know whose line they are under, so z on any of
	// them folds that line (foldRemoteCrew), as it does for a local lead.
	lead.Remote.Lead = key
	for _, w := range crew {
		w.Remote.Lead = key
	}
	var live []Row
	finished := 0
	needs := 0
	for _, w := range crew {
		if remoteWorkerFinished(w) {
			finished++
			continue
		}
		live = append(live, w)
		if w.Warn {
			needs++
		}
	}
	text := common.Plural(len(live), "worker")
	if len(live) == 0 {
		text = common.Plural(len(crew), "worker") + " · all " + remoteOverWord(crew)
	}
	if needs > 0 {
		text += " · " + strconv.Itoa(needs) + " needs you"
	}
	open := m.machines.crewOpen[key]
	line := m.remoteFoldLine(lead, "workers", key, open, text)
	line.Dim = needs == 0 || lead.Remote.Stale
	out := []Row{line}
	if !open {
		return out
	}
	if finished == 0 {
		return append(out, crew...)
	}
	// The finished ones go behind one line, where the first of them was.
	fOpen := m.machines.finishedOpen[key]
	group := m.remoteFoldLine(lead, "finished", key, fOpen, strconv.Itoa(finished)+" "+remoteOverWord(crew))
	group.Dim = true
	placed := false
	for _, w := range crew {
		switch {
		case !remoteWorkerFinished(w):
			out = append(out, w)
		case !placed:
			out, placed = append(out, group), true
			if fOpen { // every finished one follows its line
				for _, f := range crew {
					if remoteWorkerFinished(f) {
						out = append(out, f)
					}
				}
			}
		}
	}
	return out
}

// remoteFoldLine is a workers or finished line under a remote lead. It has
// no pane and an id of its own, so nothing could ever open it.
func (m *State) remoteFoldLine(lead Row, kind, key string, open bool, text string) Row {
	mark := MarkFolded
	if open {
		mark = MarkOpen
	}
	ref := lead.Remote
	return Row{
		Key: "remotefold:" + kind + ":" + lead.Key, ProjectID: lead.ProjectID, Rank: RankOther,
		Remote: &RemoteRef{Machine: ref.Machine, ID: kind + ":" + ref.ID, Project: ref.Project, CrewWorker: true,
			Stale: ref.Stale, Fold: kind, Lead: key},
		AgentRow: ui.AgentRow{Name: mark + " " + text, Indent: "  ↳ "},
	}
}

// foldRemoteLine opens ("o"), closes ("c") or flips ("a", Enter, Space) a
// remote lead's workers or finished line. Only this computer's memory
// changes; the cursor stays on the line.
func (m *State) foldRemoteLine(row Row, op string) {
	ref := row.Remote
	set := &m.machines.crewOpen
	if ref.Fold == "finished" {
		set = &m.machines.finishedOpen
	}
	if *set == nil {
		*set = map[string]bool{}
	}
	open := (*set)[ref.Lead]
	switch op {
	case "o":
		open = true
	case "c":
		open = false
	default:
		open = !open
	}
	(*set)[ref.Lead] = open
	m.PointAgentsAt(row.Key)
}

// foldRemoteCrew is za, zo or zc on a remote lead or one of its workers:
// it opens or closes that lead's workers line, the way foldCrew does for a
// local lead. It returns false, so the key folds the machine instead, when
// the workers are closed already and the key would close them (c, or a).
func (m *State) foldRemoteCrew(op string, row Row) bool {
	key := row.Remote.Lead
	open := m.machines.crewOpen[key]
	if (op == "c" || op == "a") && !open {
		return false
	}
	switch op {
	case "o":
		open = true
	case "c":
		open = false
	default:
		open = !open
	}
	if m.machines.crewOpen == nil {
		m.machines.crewOpen = map[string]bool{}
	}
	m.machines.crewOpen[key] = open
	if !open && row.Remote.CrewWorker { // the worker the cursor was on is hidden now: onto its line
		for _, r := range m.AgentRows() {
			if r.Remote != nil && r.Remote.Fold == "workers" && r.Remote.Lead == key {
				m.PointAgentsAt(r.Key)
				break
			}
		}
	}
	return true
}

// isRemoteFoldLine reports whether a row is a workers or finished line under
// a remote lead.
func isRemoteFoldLine(r Row) bool { return r.Remote != nil && r.Remote.Fold != "" }

// remoteRank is a remote row's rank, from the words and the warning it was
// sent with.
func remoteRank(w machines.Row) agentRank {
	word := ""
	if f := strings.Fields(w.State); len(f) > 0 {
		word = f[0]
	}
	switch {
	case word == "quiet":
		return RankQuiet
	case w.Warn || word == "needs":
		return RankNeedsYou
	case word == "working" || word == "starting":
		return RankWorking
	case word == "idle" || word == "asked?":
		return RankIdle
	}
	return RankOther
}

// remoteCounts is how many agents a machine's rows hold, and how many of
// them need you (headings, notes, workers and finished records left out).
func remoteCounts(rows []Row) (agents, needs int) {
	for _, r := range rows {
		ref := r.Remote
		if r.Header || ref.Heading || ref.CrewWorker || r.Key == "" {
			continue
		}
		if isRemoteRecent(r) {
			continue
		}
		agents++
		if remoteNeedsYou(r) {
			needs++
		}
	}
	return agents, needs
}

// isRemoteRecent reports whether a remote row is one of that machine's
// finished agents (its Recent group).
func isRemoteRecent(r Row) bool { return r.Remote != nil && r.Remote.Project == "Recent" }

func RemotePaneUnsent(r Row) string {
	if r.Remote == nil || !r.Remote.PaneUnsent || isRemoteRecent(r) {
		return ""
	}
	return "Update Arbor there: " + common.CleanLine(r.Remote.Machine, 30) + "'s Arbor doesn't say which pane that " + programs.ByRuntime(r.Runtime).Name + " agent is in"
}

// remoteNeedsYou reports whether a remote agent row needs you, the same test
// the local rows get (a faint row never does).
func remoteNeedsYou(r Row) bool {
	return r.Remote != nil && !r.Dim && !r.Remote.CrewWorker && r.Warn && r.Rank == RankNeedsYou
}
