package app

import (
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// This file puts the lookups "which record is this listed agent?" on the one
// tracking rule (internal/tracking, docs/reference/agent-tracking.md).

// trackState is the Index and what it was built from.
type trackState struct {
	ix      *tracking.Index // nil once anything the rule reads may have changed (trackStale)
	server  string          // the tmux server of this run's first poll: a record of an earlier build is not bound across a change
	changed map[string]changedRecord
}

type changedRecord struct {
	at   time.Time
	word string
}

func (m *Model) noteChanged(projectID string, st, fresh *tree.TreeState, base map[string]bool) {
	changed := map[string]string{}
	for id, n := range st.Nodes {
		if !n.Type.IsAgent() {
			continue
		}
		if word := changedElsewhere(n, fresh.Nodes[id], base[id]); word != "" {
			changed[id] = word
		}
	}
	if len(changed) == 0 {
		return
	}
	ix := m.trackIndex()
	for _, sg := range m.agents.Sightings() {
		if project, node, ok := ix.Record(sg.Source, sg.ListID); ok && project == projectID && changed[node] != "" {
			if m.track.changed == nil {
				m.track.changed = map[string]changedRecord{}
			}
			m.track.changed[sg.ListID] = changedRecord{at: time.Now(), word: changed[node]}
		}
	}
	m.trackStale()
}

func changedElsewhere(o, f *tree.Node, saved bool) string {
	switch {
	case f == nil && saved:
		return "was removed in another Arbor window"
	case f == nil || !tracking.LiveClaim(o) || tracking.LiveClaim(f):
		return ""
	case f.EndedByYou && f.Status == tree.StatusKilled:
		return "was deleted in another Arbor window"
	case f.Status == tree.StatusFolded:
		return "was folded in another Arbor window"
	case f.Paused || f.StoppedByRestart:
		return "is not running the way this row shows it any more (another Arbor window saved that)"
	}
	return ""
}

func (m *Model) keptChanged(polledAt time.Time) {
	if len(m.track.changed) == 0 {
		return
	}
	listed := map[string]bool{}
	for _, sg := range m.agents.Sightings() {
		listed[sg.ListID] = true
	}
	for id, noted := range m.track.changed {
		if !listed[id] || polledAt.After(noted.at) {
			delete(m.track.changed, id)
		}
	}
}

// trackStale drops the Index, so the next lookup builds it again from the
// records and listings as they are then. Called whenever either may have
// changed: each message Update handles that may read or change the tree (a
// poll's answer, the end of a start or a stop; not a treeFreeMsg), and each
// save of a record (a key's write within one message).
func (m *Model) trackStale() { m.track.ix = nil }

// trackBaseline notes the tmux server the records were loaded under: the
// first one a poll saw.
func (m *Model) trackBaseline() {
	if m.track.server == "" {
		m.track.server = m.agents.TmuxServerNow()
	}
}

// trackFacts is every listed project's agent records, as the rule reads them.
func (m *Model) trackFacts() []tracking.RecordFacts {
	now := m.agents.TmuxServerNow()
	changed := now != "" && m.track.server != "" && now != m.track.server
	var out []tracking.RecordFacts
	for _, s := range m.usableStores() {
		for _, n := range s.tree.State().Nodes {
			if tracking.BindsByProcess(n) {
				out = append(out, tracking.FactsOf(s.proj.ID, n, changed))
			}
		}
	}
	return out
}

// trackIndex is the Index for the agents as they are now, built once until
// something it reads changes (trackStale).
func (m *Model) trackIndex() *tracking.Index {
	if m.track.ix == nil {
		m.track.ix = tracking.Build(m.trackFacts(), m.agents.Sightings(), m.agents.TrackPS())
	}
	return m.track.ix
}

// trackedNode is the record of project projectID the listed session id is
// bound to by the tracking rule, nil for none. A record ended since is no
// answer.
func (m *Model) trackedNode(projectID, id string) *tree.Node {
	s := m.stores[projectID]
	if s == nil || s.bad != nil || id == "" {
		return nil
	}
	project, node, ok := m.trackIndex().Record(tracking.Local, id)
	if !ok || project != projectID {
		return nil
	}
	n := s.tree.Get(node)
	if n == nil || n.Status == tree.StatusKilled {
		return nil
	}
	return n
}

// holdingRecord is the record of project projectID that holds the listed
// process listID (its claude, or its pane's process) although the rule binds
// the listing to no record: Arbor stopped or replaced that process for the
// record (a pause, :close, :restart, here or in another window) and the list
// still shows it. nil when no record of that project, or more than one,
// holds it. It reads only the Index's answers (Bound, Held).
func (m *Model) holdingRecord(projectID, listID string) *tree.Node {
	s := m.stores[projectID]
	if s == nil || s.bad != nil || listID == "" {
		return nil
	}
	ix := m.trackIndex()
	if _, bound := ix.Bound(listID); bound || !ix.Held(listID, projectID, "") {
		return nil
	}
	// Held is true for every record but the one holder: that one is the
	// record for which it is false.
	var hit *tree.Node
	for _, n := range s.tree.State().Nodes {
		if n.Type != tree.NodeAgent || ix.Held(listID, projectID, n.ID) {
			continue
		}
		if hit != nil {
			return nil
		}
		hit = n
	}
	return hit
}

// repairMisfiled moves a record an earlier build filed under the wrong
// project into the project its agent was started for (case "misfiled record" in agent-tracking.md): the
// record is bound to a listed process (the tracking rule) whose marks or
// start name another project. The record moves whole (its launch facts with
// it), under both projects' locks; a project held elsewhere waits for a
// later poll. A record with agents under it is left where it is. It runs in
// the poll's sync, under the open project's lock.
func (m *Model) repairMisfiled() {
	if m.hold.elsewhere {
		return
	}
	ix := m.trackIndex()
	for _, sg := range m.agents.Sightings() {
		from, node, ok := ix.Record(tracking.Local, sg.ListID)
		if !ok || ix.Replaced(sg.ListID) {
			continue
		}
		to := m.agents.OriginProject(sg.ListID)
		if to == "" || to == from {
			continue
		}
		src, dst := m.stores[from], m.stores[to]
		if src == nil || dst == nil || src.bad != nil || dst.bad != nil {
			continue
		}
		if n := src.tree.Get(node); n != nil && !n.Outside && n.Type == tree.NodeAgent && len(n.ChildrenIDs) == 0 {
			m.moveRecord(src, dst, n)
		}
	}
}

// moveRecord moves agent record n from store src to store dst, each under
// its lock (the open project's is held by the caller), and saves both.
func (m *Model) moveRecord(src, dst *projectStore, n *tree.Node) {
	var locked []*projectStore
	defer func() {
		for _, s := range locked {
			m.unlockOther(s)
		}
	}()
	for _, s := range []*projectStore{src, dst} {
		if s == m.projectStore || s.lock != nil {
			continue
		}
		if !m.lockOther(s, m.otherWait(s)) {
			return // held elsewhere: a later poll tries again
		}
		locked = append(locked, s)
	}
	moved, err := dst.tree.AddRecordCopy(n)
	if err != nil {
		return
	}
	if err := src.tree.RemoveNode(n.ID); err != nil {
		_ = dst.tree.RemoveNode(moved.ID)
		return
	}
	m.trackStale()
	for _, s := range []*projectStore{dst, src} {
		if s == m.projectStore {
			m.persist()
		} else if err := m.saveOther(s); err != nil {
			m.saveNotice = "Save failed for " + s.proj.Name + ": " + err.Error()
		}
	}
	_ = m.logEventIn(dst.proj.Name, "Agent "+common.Quoted(moved.Title)+": its record moves here from "+src.proj.Name+", the project it was started for")
}
