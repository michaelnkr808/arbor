package tmuxdesk

// HasAncestor reports whether one of the parents of pid (not pid itself) is in
// set. It walks the process table like ResolveIn does, with the same limits.
func HasAncestor(parents map[int]int, pid int, set map[int]bool) bool {
	cur := parents[pid]
	for i := 0; i < maxAncestors && cur > 1; i++ {
		if set[cur] {
			return true
		}
		next, known := parents[cur]
		if !known || next == cur {
			return false
		}
		cur = next
	}
	return false
}

// ResolvePanePID finds the pane an agent runs in: the session and pane id of the
// pane, and the pane's own process id (the ancestor of pid that tmux lists as
// the pane's first process). An agent Arbor did
// not start has to be recorded with it, because the pane process is
// usually the user's shell and an agent in the pane can come and go.
func ResolvePanePID(owners map[int]PaneOwner, parents map[int]int, pid int) (panePID int, owner PaneOwner, ok bool) {
	panePID, ok = walkToPane(parents, pid, func(p int) bool { _, found := owners[p]; return found })
	if !ok {
		return 0, PaneOwner{}, false
	}
	return panePID, owners[panePID], true
}
