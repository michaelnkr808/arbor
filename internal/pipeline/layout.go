package pipeline

import "sort"

func Swappable(n TeamNode) bool {
	return n.Agent() && n.Kind != NodeLead && n.Owner != ""
}

func (t Team) Group(id string) []string {
	n, ok := t.Node(id)
	if !ok || !Swappable(n) {
		return nil
	}
	var out []string
	for _, o := range t.Nodes {
		if Swappable(o) && o.Owner == n.Owner {
			out = append(out, o.ID)
		}
	}
	return out
}

func (t Team) Ordered(order []string) Team {
	rank := map[string]int{}
	for i, id := range order {
		if _, ok := rank[id]; !ok {
			rank[id] = i
		}
	}
	used := false
	for _, n := range t.Nodes {
		if _, ok := rank[n.ID]; ok && Swappable(n) {
			used = true
		}
	}
	if !used {
		return t
	}
	ids := map[string]bool{}
	for _, n := range t.Nodes {
		ids[n.ID] = true
	}
	kids := map[string][]TeamNode{}
	var roots, steps []TeamNode
	for _, n := range t.Nodes {
		switch {
		case n.Kind == NodeStep:
			steps = append(steps, n)
		case n.Owner != "" && n.Owner != n.ID && ids[n.Owner]:
			kids[n.Owner] = append(kids[n.Owner], n)
		default:
			roots = append(roots, n)
		}
	}
	for owner, ks := range kids {
		sort.SliceStable(ks, func(i, j int) bool {
			if !Swappable(ks[i]) || !Swappable(ks[j]) {
				return false
			}
			ri, oki := rank[ks[i].ID]
			rj, okj := rank[ks[j].ID]
			if oki && okj {
				return ri < rj
			}
			return oki && !okj
		})
		kids[owner] = ks
	}
	out := make([]TeamNode, 0, len(t.Nodes))
	seen := map[string]bool{}
	var emit func(n TeamNode)
	emit = func(n TeamNode) {
		if seen[n.ID] {
			return
		}
		seen[n.ID] = true
		out = append(out, n)
		for _, k := range kids[n.ID] {
			emit(k)
		}
	}
	for _, n := range roots {
		emit(n)
	}
	for _, n := range t.Nodes {
		if n.Kind != NodeStep && !seen[n.ID] {
			emit(n)
		}
	}
	t.Nodes = append(out, steps...)
	return t
}
