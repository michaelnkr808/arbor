package agentsview

import (
	"strings"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// This file is where the Agents view asks the tables of
// docs/reference/agent-tracking.md who a listed agent is: "Did Arbor start
// it?" (tracking.OriginOf), "Which project?" (tracking.ProjectOf) and "Which
// name does its row show?" (tracking.NameOf). Nothing here decides on its
// own: it reads the facts (the Index's binding, this window's start
// journal, the marks the poll checked, the owner's m filing, the folder, the
// names) and hands them to the tables.

// who is what the tables answer for one listed session.
type who struct {
	origin tracking.Origin
	// project is ProjectOf's answer: the project the agent belongs to, ""
	// for none. The owner's m filing moves where an agent Arbor started is
	// drawn (refile), never this.
	project string
	// evidence is the project its start journal entry or its marks name,
	// with or without a record ("" for neither): a record bound to it in
	// another project was filed wrong by an earlier build (app
	// repairMisfiled).
	evidence string
	// journal is the tmux name of this window's start record that is this
	// very process (origin row 3, also once a record is bound to it: its
	// launch facts go on the record), "" for none.
	journal string
	// marks are its marks when they prove Arbor started it (origin row 4).
	marks *recognisedAgent
	// record is the record of an agent Arbor started that the rule binds it
	// to; adopted is the record of one Arbor did not start; recordProject is
	// the project whose tree holds either.
	record, adopted *tree.Node
	recordProject   string
}

// startedByArbor reports whether Arbor started it.
func (w who) startedByArbor() bool { return w.origin.StartedByArbor() }

// outside reports whether it is an agent Arbor did not start in a pane of
// Arbor's tmux server (adopted, or to adopt).
func (w who) outside() bool { return w.origin == tracking.Adopted || w.origin == tracking.Adoptable }

// whoFacts are the facts every listed session is judged by, read once.
type whoFacts struct {
	ix        *tracking.Index
	sightings map[string]tracking.Sighting
	journal   []tracking.JournalEntry
	names     []string // the tmux name of each journal entry
	trees     map[string]*tree.Manager
	all       *whoFacts
}

// readWhoFacts reads the facts as they are now.
func (m *State) readWhoFacts() whoFacts {
	f := whoFacts{ix: m.trackIndex(), sightings: map[string]tracking.Sighting{}, trees: map[string]*tree.Manager{}}
	for _, s := range m.Sightings() {
		f.sightings[s.ListID] = s
	}
	f.journal, f.names = m.journalOf()
	if m.host != nil {
		for _, p := range m.host.ProjectTrees() {
			f.trees[p.ID] = p.Tree
		}
	}
	if h, ok := m.host.(everyTreeHost); ok {
		if trees := h.EveryTree(); trees != nil {
			all := f
			all.ix, all.trees = m.indexOf(trees), map[string]*tree.Manager{}
			for _, p := range trees {
				all.trees[p.ID] = p.Tree
			}
			f.all = &all
		}
	}
	return f
}

// journalOf is this window's start journal as the origin table reads it:
// each start record with the pane Arbor started it in, on its tmux server,
// and that pane's process with its start time (read right after the start,
// else by a later poll: recordedPIDs asks ps about it).
func (m *State) journalOf() ([]tracking.JournalEntry, []string) {
	a, r := &m.agents, &m.agents.restore
	var entries []tracking.JournalEntry
	var names []string
	for _, name := range a.startedNames() {
		st := a.Started[name]
		if st.Pane == "" || st.PID <= 1 {
			continue
		}
		start, server := st.Start, st.Server
		if start == "" && r.asked[st.PID] {
			start = r.pidStarts[st.PID]
		}
		switch {
		case r.server == "":
			server = unknownServer // the polls can't say which server: see unknownServer
		case server == "":
			server = r.server // tmux did not say at the start: the server of this run's polls
		}
		written := st.At
		if !st.Began.IsZero() {
			written = st.Began
		}
		entries = append(entries, tracking.JournalEntry{
			Pane:    tracking.Pane{Server: server, Session: name, ID: st.Pane, First: tracking.Proc{PID: st.PID, Start: start}},
			Written: written, Project: st.ProjectID,
		})
		names = append(names, name)
	}
	return entries, names
}

// unknownServer stands for the tmux server this window's polls read when
// tmux does not say which one it is. A start record is this run's, and its
// pane is compared with this poll's panes: with no server id on either side
// they are taken to be on the one server this window polls (a server that
// went away took the start record's session with it: forgetGoneAgents).
const unknownServer = "(this window's tmux server)"

func (f whoFacts) journalFor(listID string, pid int) []tracking.JournalEntry {
	out := make([]tracking.JournalEntry, len(f.journal))
	for i, j := range f.journal {
		p := j.Pane
		if p.Server == unknownServer {
			p.Server = ""
		}
		j.Used = j.Used || pid != p.First.PID && (f.ix.StartHeld(p, listID) || f.ix.StartTaken(p, listID, j.Written))
		out[i] = j
	}
	return out
}

// whoIs is whoOf with the facts as they are now.
func (m *State) whoIs(s claudecode.Session) who { return m.whoOf(m.readWhoFacts(), s) }

// whoOf answers the tables for one listed session.
func (m *State) whoOf(f whoFacts, s claudecode.Session) who {
	a := &m.agents
	var w who
	sg, ok := f.sightings[s.ID]
	if !ok {
		sg = tracking.Sighting{Source: tracking.Local, ListID: s.ID, Conv: s.SessionID, Proc: tracking.Proc{PID: s.PID}}
	}
	if sg.Pane.ID != "" && sg.Pane.Server == "" {
		sg.Pane.Server = unknownServer // as journalOf: compared with this run's start records only
	}
	if p := f.ix.Proc(s.ID); sg.Proc.Start == "" && p.PID == sg.Proc.PID && p.Start != "" {
		// Its card gave no start: the one the rule read from ps.
		if sg.Pane.First.PID == sg.Proc.PID {
			sg.Pane.First.Start = p.Start
		}
		sg.Proc.Start = p.Start
	}
	of := tracking.OriginFacts{OnServer: a.TmuxPanes[s.ID] != "", Journal: f.journalFor(s.ID, s.PID)}
	rec, recognised := a.Recognised[s.ID]
	if recognised {
		of.Marks = rec.Marks
	}
	// What the journal and the marks say, with no record: the evidence a
	// record's project is checked against, and the start record that is
	// this process even once a record holds it.
	o, evidence, entry := tracking.OriginOf(sg, of)
	if o == tracking.ByJournal || o == tracking.ByMarks {
		w.evidence = evidence
	}
	if o == tracking.ByJournal {
		w.journal = f.names[entry]
	}
	// A node that records no process (a mirror of a listing) is no record of
	// anyone's agent: only a record with a process counts.
	// The process a start of a record replaced (a :close, :restart, w or R
	// just started the agent again; the list shows the old one until the next
	// poll) is that record's row too (rule row 2): Arbor's, never outside.
	r, ok := f.ix.Bound(s.ID)
	if !ok {
		r, ok = f.ix.ReplacedBy(s.ID)
	}
	if ok && !r.Keyed {
		if t := f.trees[r.Project]; t != nil {
			if n := t.Get(r.Node); n != nil {
				of.Bound, of.Outside, w.recordProject = &r, n.Outside, r.Project
				if n.Outside {
					w.adopted = n
				} else {
					w.record = n
				}
			}
		}
	}
	w.origin, _, _ = tracking.OriginOf(sg, of)
	if w.origin == tracking.ByMarks {
		w.marks = &rec
	}
	pf := tracking.ProjectFacts{Origin: w.origin, OriginProject: w.evidence, FolderProject: a.autoGroups[s.ID].ProjectID}
	if w.record != nil || w.adopted != nil {
		// The project whose tree holds its record (row 1), for an agent
		// Arbor did not start too: a saved record's project never changes
		// on an upgrade, also when its folder is in no project now.
		pf.RecordProject = of.Bound.Project
	}
	if fl, ok := a.Filings[a.TmuxNames[s.ID]]; ok && a.TmuxNames[s.ID] != "" {
		pf.Filed = fl.ProjectID
	}
	w.project = tracking.ProjectOf(pf)
	return w
}

// nameOf is the name a listed session's row shows (tracking.NameOf).
func (m *State) nameOf(w who, s claudecode.Session) string {
	a := &m.agents
	home := a.TmuxNames[s.ID] // its own session, also while shown beside an Arbor window (applyShown)
	nf := tracking.NameFacts{HomeSession: home, ClaudeName: s.Name}
	nf.AloneInHome = home != "" && !m.sharesTmuxSession(s.ID, home)
	// The name Arbor started it under is the one it passed with --name: its
	// tmux session's (NameAsSession).
	started, asked := "", ""
	switch {
	case w.journal != "":
		started, asked = w.journal, a.Started[w.journal].Asked
	case w.marks != nil:
		started, asked = w.marks.Session, w.marks.Asked
	}
	if w.record != nil && w.record.AskedName != "" {
		asked = w.record.AskedName
	}
	if s.NameByUser && s.Name != "" && !(w.startedByArbor() && arborsName(s.Name, home, started, asked, w.record)) {
		nf.OwnerNamed = s.Name // a /rename, or a --name the owner typed: never the --name Arbor passes
	}
	if w.record != nil {
		nf.RecordName = recordName(w.record)
	}
	if w.startedByArbor() {
		nf.StartedName = started
	}
	name := tracking.NameOf(nf)
	if name == "" {
		// Claude has no name for it and its session hosts several: the
		// session's name still says more than the list id.
		name = home
	}
	if name == "" {
		return common.SessionName(s)
	}
	return common.CleanLine(name, common.MaxTitleRunes)
}

// arborsName reports whether a conversation's name is the --name Arbor
// passed when it started the agent: its tmux session's name, that name
// without a clash suffix, the name it was asked to start under, or its
// record's own name. (The --name an agent's owner gave it, tree.Node
// AgentName, which Arbor passes again, is the owner's: NameOf row 1.)
func arborsName(name, session, started, asked string, record *tree.Node) bool {
	switch name {
	case "":
		return false
	case session, tmuxdesk.PlainNameAsked(session, asked), started:
		return true
	}
	return record != nil && (name == record.Process.TmuxSession || name == recordName(record))
}

// recordName is a record's own name (NameOf row 2): the Arbor name, the one
// it was started with and passes as --name, which is its tmux session's
// (the owner's standing rule: the Arbor name is always the name). Only a
// session tmux gave name-2 (name-3, ...) because its own name was taken
// reads the name the agent itself has, its arbor/ branch's or its title,
// when that is the session's plain name. A record of no tmux session reads
// its title.
func recordName(n *tree.Node) string {
	if n.Process.TmuxSession == "" {
		return n.Title
	}
	if plain := tmuxdesk.PlainNameAsked(n.Process.TmuxSession, n.AskedName); plain != n.Process.TmuxSession {
		names := []string{n.Title}
		if branch, ok := strings.CutPrefix(n.WorktreeBranch, "arbor/"); ok {
			names = append([]string{branch}, names...)
		}
		for _, name := range names {
			if name != "" && tmuxdesk.SanitizeName(name) == plain {
				return name
			}
		}
	}
	return n.Process.TmuxSession
}

// RowProject is the project an agent row's keys work in: the project whose
// tree holds the record of its process, else the project the tables give it
// (tracking.ProjectOf), else the one it is drawn under. An agent Arbor
// started that the owner filed under another project (m) is drawn there, but
// its keys act on its record in its own project.
func (m *State) RowProject(row Row) string {
	if row.Session != nil && row.Remote == nil {
		w := m.whoIs(*row.Session)
		if w.recordProject != "" {
			return w.recordProject
		}
		if w.startedByArbor() && w.project != "" {
			return w.project
		}
	}
	return row.ProjectID
}
