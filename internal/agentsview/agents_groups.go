package agentsview

import (
	"slices"
	"sort"
	"strings"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Project groups, in plain words: a project whose folder is inside another
// project's folder is drawn under that project, after the parent's own agents,
// one step in. A parent's heading counts everything inside it, and folding a
// parent hides its whole group. The parents are not saved: they are worked out
// from the folders in every poll (workspace.ProjectParents).

// projectParents is the parent of each project that has one, worked out in
// the poll (it resolves folders on disk). nil when the list is unknown.
func projectParents(byID map[string]workspace.Project) map[string]string {
	if byID == nil {
		return nil
	}
	all := make([]workspace.Project, 0, len(byID))
	for _, p := range byID {
		all = append(all, p)
	}
	return workspace.ProjectParents(all)
}

// parentOf is a project's parent project, "" for none. Other, Recent and
// Personal have none.
func (m *State) parentOf(id string) string {
	if id == "" || id == RecentKey || id == workspace.PersonalID {
		return ""
	}
	return m.agents.Parents[id]
}

// ancestorsOf lists the projects a project sits inside, nearest first. A loop
// (which the folders can't make, but a stale list might) ends the walk.
func (m *State) ancestorsOf(id string) []string {
	var out []string
	seen := map[string]bool{id: true}
	for p := m.parentOf(id); p != "" && !seen[p]; p = m.parentOf(p) {
		seen[p] = true
		out = append(out, p)
	}
	return out
}

func (m *State) InFoldedProject(key string) bool {
	for _, r := range m.agentRowsWith(false) {
		if r.Key == key {
			return m.underFold(r.ProjectID)
		}
	}
	return false
}

func (m *State) underFold(id string) bool {
	return m.isFolded(id) || slices.ContainsFunc(m.ancestorsOf(id), m.isFolded)
}

// projectWithin reports whether project id is ancestor itself or inside it, at any depth.
func (m *State) projectWithin(id, ancestor string) bool {
	if id == ancestor {
		return true
	}
	for _, a := range m.ancestorsOf(id) {
		if a == ancestor {
			return true
		}
	}
	return false
}

// childrenOf lists the projects directly inside a project, in ProjectOrder.
func (m *State) childrenOf(id string) []string {
	var out []string
	for child, parent := range m.agents.Parents {
		if parent == id {
			out = append(out, child)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return OrdersOf(m).ProjectOrder(m.projectNameOf(out[i]), out[i], m.projectNameOf(out[j]), out[j])
	})
	return out
}

// projectTree orders the given projects as the list draws them: in
// ProjectOrder, each parent followed by the projects inside it, in the same
// order. No project comes first because it is "open": the order is the same in
// every window and after every restart. The result pairs each id with its
// level (0 for a top-most project). Every ancestor of a listed project is
// listed too, so a child is never drawn without the parent it sits in.
func (m *State) projectTree(ids []string, name func(string) string) []projectLevel {
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
		for _, a := range m.ancestorsOf(id) {
			want[a] = true
		}
	}
	kids := map[string][]string{}
	var roots []string
	for id := range want {
		if p := m.parentOf(id); p != "" && want[p] {
			kids[p] = append(kids[p], id)
		} else {
			roots = append(roots, id)
		}
	}
	order := func(list []string) {
		sort.Slice(list, func(i, j int) bool { return OrdersOf(m).ProjectOrder(name(list[i]), list[i], name(list[j]), list[j]) })
	}
	var out []projectLevel
	var walk func(id string, level int)
	walk = func(id string, level int) {
		out = append(out, projectLevel{id, level})
		order(kids[id])
		for _, k := range kids[id] {
			walk(k, level+1)
		}
	}
	order(roots)
	for _, r := range roots {
		walk(r, 0)
	}
	return out
}

// ProjectOrder is the one order projects are listed in, on the list and on
// the Projects page: the saved order (order.go), then the projects that are
// not in it by name, letter case aside, then by id so two projects of one
// name keep their places.
func (s Orders) ProjectOrder(nameA, idA, nameB, idB string) bool {
	if before, decided := s.savedProjects().Before([]string{idA}, []string{idB}); decided {
		return before
	}
	if a, b := strings.ToLower(nameA), strings.ToLower(nameB); a != b {
		return a < b
	}
	if nameA != nameB {
		return nameA < nameB
	}
	return idA < idB
}

// projectLevel is one project of projectTree and how deep it sits.
type projectLevel struct {
	id    string
	level int
}
