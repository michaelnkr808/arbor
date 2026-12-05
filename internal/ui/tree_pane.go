package ui

import (
	"github.com/charmbracelet/lipgloss"

	"github.com/michaelnkr808/arbor/internal/tree"
)

// AllNodes lists every node in drawing order, including the ones hidden inside
// a collapsed subtree. Use it for "find every node that ..." questions; use
// VisibleNodes for anything about rows on screen.
func AllNodes(m *tree.Manager) []*tree.Node {
	return walkNodes(m, "", false)
}

// VisibleNodesFrom is VisibleNodes for the subtree of one node (the node
// first). Finished and killed records inside it
// are listed the way the whole tree lists them (under their "N finished" row).
// An empty or unknown root means the whole tree.
func VisibleNodesFrom(m *tree.Manager, rootID string) []*tree.Node {
	return walkNodes(m, rootID, true)
}

// treeRoot is the node a walk starts from: the named one, else the tree's root.
func treeRoot(m *tree.Manager, rootID string) *tree.Node {
	if rootID != "" {
		if n := m.Get(rootID); n != nil {
			return n
		}
	}
	return m.Root()
}

// shownChildren is a node's children as the tree pane shows them: none when
// the node is collapsed, and the finished ones folded into one "N finished"
// row (see tree.ShownChildren).
func shownChildren(m *tree.Manager, n *tree.Node) []*tree.Node {
	return m.ShownChildren(n)
}

// walkNodes does the walk for AllNodes and VisibleNodes.
func walkNodes(m *tree.Manager, rootID string, skipCollapsed bool) []*tree.Node {
	var nodes []*tree.Node
	// walk calls itself for each child. A Go function literal can't refer to
	// its own name until the variable exists, so we declare walk first and
	// assign the function to it on the next line.
	var walk func(n *tree.Node)
	walk = func(n *tree.Node) {
		nodes = append(nodes, n)
		children := m.Children(n.ID)
		if skipCollapsed {
			children = shownChildren(m, n)
		}
		for _, child := range children {
			walk(child)
		}
	}
	if root := treeRoot(m, rootID); root != nil {
		walk(root)
	}
	return nodes
}

// waitingStyle colors the "?" on a worker waiting for approval (amber).
var waitingStyle lipgloss.Style
