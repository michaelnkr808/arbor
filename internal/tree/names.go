package tree

// RecordHoldsName reports whether an agent record holds or keeps its tmux
// name: it runs, is paused, or was stopped (a restart, or its process killed)
// and is kept, so w or R can bring it back. A record the owner ended, one
// killed or folded, and a deleted one hold none. It is the one answer for a
// record: workspace's NameTaken (picking a name, y) and the start's own
// free-name step (internal/tracking) both read it, so no moment of a
// specialist's naming reads a record differently from another.
func RecordHoldsName(n *Node) bool {
	return n != nil && HoldsName(n.Type, n.Status, n.Process.TmuxSession, n.EndedByYou)
}

func HoldsName(kind NodeType, status NodeStatus, session string, endedByYou bool) bool {
	return kind == NodeAgent && session != "" && !endedByYou && status != StatusKilled && status != StatusFolded
}
