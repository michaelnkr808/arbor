package tree

import (
	"strconv"
	"strings"
)

// Finished workers stay out of the way.
//
// The idea in plain words: a lead that has run a dozen workers shows a dozen
// rows, and most of them are long finished. So the tree pane folds every
// finished worker (and every finished review) under a node into one row,
// "7 finished". Running workers, workers that need you and workers that said
// BLOCKED always show on their own. Enter on the row opens it; closing it puts
// the workers away again.
//
// The row is not a real node: it is made fresh each time it is asked for, is
// never saved. Whether it is open is remembered here per
// parent ("per lead"), in memory only.

// NodeFinishedGroup is the type of the "N finished" row.
const NodeFinishedGroup NodeType = "finished_group"

// groupSuffix is what makes a group row's ID: the parent's ID plus this.
const groupSuffix = "~finished"

// NodeWorkersGroup is the type of the "3 workers" row: a lead's live
// Claude Code workers folded into one line, closed until you open it. It is
// made fresh like the finished row and never saved.
const NodeWorkersGroup NodeType = "workers_group"

// workersSuffix is what makes a workers row's ID: the lead's ID plus this.
const workersSuffix = "~workers"

// WorkersID is the ID of the workers row under a lead.
func WorkersID(parentID string) string { return parentID + workersSuffix }

// GroupID is the ID of the finished row under a parent.
func GroupID(parentID string) string { return parentID + groupSuffix }

// GroupParent returns the parent an ID of a finished row belongs to. The bool
// is false for an ID that is not a finished row's.
func GroupParent(id string) (string, bool) {
	parent, _, ok := splitGroupID(id)
	return parent, ok
}

// splitGroupID tells a folding row's ID apart: its parent and which row it is.
func splitGroupID(id string) (parent string, typ NodeType, ok bool) {
	if p, found := strings.CutSuffix(id, groupSuffix); found {
		return p, NodeFinishedGroup, true
	}
	if p, found := strings.CutSuffix(id, workersSuffix); found {
		return p, NodeWorkersGroup, true
	}
	return "", "", false
}

// SetWorkersOpen opens or closes the workers row under a lead.
func (m *Manager) SetWorkersOpen(parentID string, open bool) {
	if m.workersOpen == nil {
		m.workersOpen = map[string]bool{}
	}
	m.workersOpen[parentID] = open
}

// liveWorker says whether a child folds into its parent's workers row: a
// Claude Code worker that is not finished.
func (m *Manager) liveWorker(n *Node) bool {
	return n.Type == NodeCrewWorker && !m.Groupable(n.ID)
}

// liveWorkers are the children of a parent that fold into its workers row.
func (m *Manager) liveWorkers(parentID string) []*Node {
	var out []*Node
	for _, child := range m.Children(parentID) {
		if m.liveWorker(child) {
			out = append(out, child)
		}
	}
	return out
}

// workersNode builds the workers row for a parent, or nil when it has no live
// worker. Its title is "3 workers", then " · 1 needs you" when some need you.
func (m *Manager) workersNode(parentID string) *Node {
	kids := m.liveWorkers(parentID)
	if len(kids) == 0 {
		return nil
	}
	ids := make([]string, len(kids))
	needs := 0
	for i, k := range kids {
		ids[i] = k.ID
		if k.ClaudeState == "needs-you" {
			needs++
		}
	}
	title := strconv.Itoa(len(kids)) + " workers"
	if len(kids) == 1 {
		title = "1 worker"
	}
	if needs > 0 {
		title += " · " + strconv.Itoa(needs) + " needs you"
	}
	return &Node{
		ID:          WorkersID(parentID),
		ParentID:    parentID,
		Title:       title,
		Type:        NodeWorkersGroup,
		Status:      StatusIdle,
		ChildrenIDs: ids,
	}
}

// SetFinishedOpen opens or closes the finished row under a parent.
func (m *Manager) SetFinishedOpen(parentID string, open bool) {
	if m.finishedOpen == nil {
		m.finishedOpen = map[string]bool{}
	}
	m.finishedOpen[parentID] = open
}

// finishedKind says whether a node is something that can be folded away once
// it is over: a Claude Code worker that is done (or failed or was stopped), or
// a review that is no longer running. A worker that needs you and one that is
// working are never finished.
func finishedKind(n *Node) bool {
	switch n.Type {
	case NodeCrewWorker:
		return n.ClaudeState == "done" || n.ClaudeState == "failed" || n.ClaudeState == "stopped"
	case NodeReview:
		return n.ClaudeState == "idle"
	case NodeRoot, NodeAgent, NodeFinishedGroup, NodeWorkersGroup:
		// the root and agent links are never folded away
	}
	return false
}

// Groupable reports whether a node folds into its parent's finished row: it is
// finished and so is everything under it (a review still running under a
// finished worker keeps that worker on show).
func (m *Manager) Groupable(id string) bool {
	node := m.state.Nodes[id]
	if node == nil || !finishedKind(node) {
		return false
	}
	for _, child := range m.Children(id) {
		if !m.Groupable(child.ID) {
			return false
		}
	}
	return true
}

// groupedChildren are the children of a parent that fold into its finished
// row, in creation order.
func (m *Manager) groupedChildren(parentID string) []*Node {
	var out []*Node
	for _, child := range m.Children(parentID) {
		if m.Groupable(child.ID) {
			out = append(out, child)
		}
	}
	return out
}

// groupNode builds the finished row for a parent, or nil when nothing under
// it has finished.
func (m *Manager) groupNode(parentID string) *Node {
	kids := m.groupedChildren(parentID)
	if len(kids) == 0 {
		return nil
	}
	ids := make([]string, len(kids))
	for i, k := range kids {
		ids[i] = k.ID
	}
	return &Node{
		ID:          GroupID(parentID),
		ParentID:    parentID,
		Title:       strconv.Itoa(len(kids)) + " finished",
		Type:        NodeFinishedGroup,
		Status:      StatusIdle,
		ChildrenIDs: ids,
	}
}

// ShownChildren are a node's children as the tree pane draws them: every
// child that is not finished, with one "N finished" row standing in for the
// finished ones, at the place of the first, and one "N workers" row for a
// lead's live workers. Under such a row, only while it is open, come the
// children it stands for. Inside a finished subtree nothing is grouped again.
func (m *Manager) ShownChildren(n *Node) []*Node {
	if parentID, typ, ok := splitGroupID(n.ID); ok {
		if typ == NodeWorkersGroup {
			if !m.workersOpen[parentID] {
				return nil
			}
			return m.liveWorkers(parentID)
		}
		if !m.finishedOpen[parentID] {
			return nil
		}
		return m.groupedChildren(parentID)
	}
	if m.Groupable(n.ID) {
		return m.Children(n.ID)
	}
	var out []*Node
	placed, placedWorkers := false, false
	for _, child := range m.Children(n.ID) {
		switch {
		case m.Groupable(child.ID):
			if !placed {
				out = append(out, m.groupNode(n.ID))
				placed = true
			}
		case m.liveWorker(child):
			if !placedWorkers { // the live workers fold into one row too
				out = append(out, m.workersNode(n.ID))
				placedWorkers = true
			}
		default:
			out = append(out, child)
		}
	}
	return out
}

// revealGroups opens the finished rows that hide a node, so the node is
// drawn. Reveal calls it.
func (m *Manager) revealGroups(id string) {
	for node := m.state.Nodes[id]; node != nil && node.ParentID != ""; node = m.state.Nodes[node.ParentID] {
		if m.Groupable(node.ID) && !m.Groupable(node.ParentID) {
			m.SetFinishedOpen(node.ParentID, true)
		}
		if m.liveWorker(node) && !m.Groupable(node.ParentID) {
			m.SetWorkersOpen(node.ParentID, true)
		}
	}
}
