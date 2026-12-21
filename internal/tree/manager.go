package tree

import (
	"errors"
	"fmt"
	"strconv"
)

// RootID is the ID of the root node in every tree.
const RootID = "1"

// Manager wraps a TreeState and enforces the rules for changing it. It is not
// safe for concurrent use: call it only from the Bubbletea Update loop.
type Manager struct {
	state *TreeState
	// finishedOpen says, per parent, whether its "N finished" row is open
	// (finished.go). Memory only.
	finishedOpen map[string]bool
	// workersOpen is the same for the "N workers" row; closed by default.
	workersOpen map[string]bool
}

// NewManager creates a tree containing only a root node.
func NewManager(rootTitle string) *Manager {
	root := &Node{
		ID:          RootID,
		Title:       rootTitle,
		Type:        NodeRoot,
		Status:      StatusIdle,
		ChildrenIDs: []string{},
	}
	return &Manager{state: &TreeState{
		RootID:       RootID,
		ActiveNodeID: RootID,
		Nodes:        map[string]*Node{RootID: root},
	}}
}

// NewManagerFromState wraps an existing state, such as one returned by Load.
func NewManagerFromState(state *TreeState) (*Manager, error) {
	if state == nil || state.Nodes[state.RootID] == nil {
		return nil, errors.New("tree state has no root node")
	}
	if state.Nodes[state.ActiveNodeID] == nil {
		state.ActiveNodeID = state.RootID
	}
	return &Manager{state: state}, nil
}

// State returns the underlying state, for saving.
func (m *Manager) State() *TreeState {
	return m.state
}

// Root returns the root node.
func (m *Manager) Root() *Node {
	return m.state.Nodes[m.state.RootID]
}

// addNode creates a child of parentID and returns it. The new ID is the
// parent's ID plus a dot and the child's position, like "1.2.1".
func (m *Manager) addNode(parentID, title string, nodeType NodeType) (*Node, error) {
	parent, ok := m.state.Nodes[parentID]
	if !ok {
		return nil, fmt.Errorf("parent node %q not found", parentID)
	}
	// Normally the next free position. A node that was removed (see
	// RemoveNode) leaves a gap, so the next one may already be taken: skip it.
	position := len(parent.ChildrenIDs) + 1
	id := parentID + "." + strconv.Itoa(position)
	for m.state.Nodes[id] != nil {
		position++
		id = parentID + "." + strconv.Itoa(position)
	}
	node := &Node{
		ID:          id,
		ParentID:    parentID,
		Title:       title,
		Type:        nodeType,
		Status:      StatusIdle,
		ChildrenIDs: []string{},
	}
	m.state.Nodes[id] = node
	parent.ChildrenIDs = append(parent.ChildrenIDs, id)
	return node, nil
}

// FoldAgent marks an agent branch Folded with its summary: its
// code was merged into its parent and its worktree removed, so the node stays
// only as a folded line. The worktree path is cleared (the folder is gone);
// the branch name and the rest of the link stay for the record.
func (m *Manager) FoldAgent(id, summary string) error {
	node, ok := m.state.Nodes[id]
	if !ok {
		return fmt.Errorf("node %q not found", id)
	}
	if node.Type != NodeAgent || node.WorktreePath == "" {
		return errors.New("only an agent with its own worktree can be folded this way")
	}
	if node.Status == StatusFolded {
		return errors.New("this agent is already folded")
	}
	node.Status, node.Summary, node.ClaudeState = StatusFolded, summary, ""
	node.WorktreePath, node.Kept = "", true
	node.MergeAsked, node.MergeAskSummary, node.MergedByParent = "", "", false
	node.StoppedByRestart = false
	return nil
}

// Reveal opens the "N finished" and "N workers" rows that hide a node, so the
// node is drawn.
func (m *Manager) Reveal(id string) {
	m.revealGroups(id)
}

// Get returns the node with the given ID, or nil if there is none. The ID of
// a finished row ("N finished", see finished.go) gives that row.
func (m *Manager) Get(id string) *Node {
	if parentID, typ, ok := splitGroupID(id); ok {
		if typ == NodeWorkersGroup {
			return m.workersNode(parentID)
		}
		return m.groupNode(parentID)
	}
	return m.state.Nodes[id]
}

// Children returns a node's children in creation order. For a finished row it
// is the finished nodes it holds.
func (m *Manager) Children(id string) []*Node {
	if parentID, typ, ok := splitGroupID(id); ok {
		if typ == NodeWorkersGroup {
			return m.liveWorkers(parentID)
		}
		return m.groupedChildren(parentID)
	}
	node := m.state.Nodes[id]
	if node == nil {
		return nil
	}
	children := make([]*Node, 0, len(node.ChildrenIDs))
	for _, childID := range node.ChildrenIDs {
		if child := m.state.Nodes[childID]; child != nil {
			children = append(children, child)
		}
	}
	return children
}

// Active returns the active node.
func (m *Manager) Active() *Node {
	return m.state.Nodes[m.state.ActiveNodeID]
}

// AddAgentNode creates a mirror node under parentID for an agent Arbor found
// (not one it started): an agent link, a crew worker or a review. key is the
// Agents view's row key. The node is not Kept, so a plain agent link goes when
// its agent does.
func (m *Manager) AddAgentNode(parentID, title string, nodeType NodeType, key string) (*Node, error) {
	if !nodeType.IsAgent() {
		return nil, fmt.Errorf("%q is not an agent node type", nodeType)
	}
	node, err := m.addNode(parentID, title, nodeType)
	if err != nil {
		return nil, err
	}
	node.LiveKey = key
	return node, nil
}

// AddRecordCopy adds, under the root, a copy of agent record n from another
// project's tree (a record moved to the project it was started for, app
// moveRecord): every field of n, its process fields too, with a place of its
// own here: a new id, the root as parent, no children, and no ParentAgentID
// (that names a node of the other tree, and no link crosses trees).
func (m *Manager) AddRecordCopy(n *Node) (*Node, error) {
	moved, err := m.AddAgentNode(RootID, n.Title, NodeAgent, n.LiveKey)
	if err != nil {
		return nil, err
	}
	id := moved.ID
	*moved = *n
	moved.ID, moved.ParentID, moved.ChildrenIDs, moved.ParentAgentID = id, RootID, nil, ""
	return moved, nil
}

// ReviveAgent brings an ended agent link back: its agent is listed again (a
// session id is never reused, but a tmux session name can be).
func (m *Manager) ReviveAgent(id string) error {
	node, ok := m.state.Nodes[id]
	if !ok {
		return fmt.Errorf("node %q not found", id)
	}
	if node.Type != NodeAgent {
		return fmt.Errorf("node %q is not an agent link", id)
	}
	if node.Status == StatusKilled {
		node.Status = StatusIdle
		node.ClaudeState = ""
	}
	return nil
}

// RemoveNode deletes an agent node that has no children (its mirror is gone,
// or the user deleted an ended link). If it was the active node, its parent
// becomes active. Anything else is refused.
func (m *Manager) RemoveNode(id string) error {
	node, ok := m.state.Nodes[id]
	if !ok {
		return fmt.Errorf("node %q not found", id)
	}
	switch {
	case !node.Type.IsAgent():
		return errors.New("only an agent link can be removed this way")
	case len(node.ChildrenIDs) > 0:
		return errors.New("this link has other agents under it")
	}
	if parent := m.state.Nodes[node.ParentID]; parent != nil {
		kept := parent.ChildrenIDs[:0:0]
		for _, childID := range parent.ChildrenIDs {
			if childID != id {
				kept = append(kept, childID)
			}
		}
		parent.ChildrenIDs = kept
	}
	if m.state.ActiveNodeID == id {
		m.state.ActiveNodeID = node.ParentID
	}
	delete(m.state.Nodes, id)
	return nil
}

// SetClaudeState records the state a poll saw for a Claude node and the
// status that goes with it. The status must be Idle, Running or Waiting: a
// session can be continued, so it is never final here. Only
// MarkClaudeRemoved ends a Claude node.
func (m *Manager) SetClaudeState(id, state string, status NodeStatus) error {
	node, ok := m.state.Nodes[id]
	if !ok {
		return fmt.Errorf("node %q not found", id)
	}
	if !node.Type.IsAgent() {
		return fmt.Errorf("node %q is not an agent", id)
	}
	if status.isFinal() {
		return fmt.Errorf("a Claude session status can't be %s", status)
	}
	if node.Status.isFinal() {
		return fmt.Errorf("node %q is %s, which is final", id, node.Status)
	}
	node.ClaudeState = state
	node.Status = status
	return nil
}

// MarkClaudeRemoved ends a Claude node: its session no longer exists. The
// node becomes Killed (final). Call it only after a poll that succeeded and
// did not list the session.
func (m *Manager) MarkClaudeRemoved(id string) error {
	node, ok := m.state.Nodes[id]
	if !ok {
		return fmt.Errorf("node %q not found", id)
	}
	if !node.Type.IsAgent() {
		return fmt.Errorf("node %q is not an agent", id)
	}
	if node.Status.isFinal() {
		return nil
	}
	node.Status = StatusKilled
	return nil
}
