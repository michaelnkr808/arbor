package app

import (
	"slices"
	"sort"
	"strings"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/pipeline"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const swapOrderKeep = 400

const swapAloneNote = "That key was not taken: it came right behind another key, and an order is saved only by a key pressed by itself. Press it again"

type swapPlace struct {
	picked, aim string
	group       []agentsview.OrderRow
	what, after string
	point       func(id string)
	drop        func()
	save        func(change func([]string) []string) error
	reset       func() (bool, error)
}

func (p swapPlace) at(id string) int {
	return slices.IndexFunc(p.group, func(r agentsview.OrderRow) bool { return r.Key == id })
}

func (p swapPlace) name(id string) string {
	if i := p.at(id); i >= 0 {
		return common.CleanLine(p.group[i].Name, 60)
	}
	return ""
}

func (p swapPlace) movable() int {
	n := 0
	for _, r := range p.group {
		if !r.Fixed {
			n++
		}
	}
	return n
}

func (m *Model) swapAlone(name, what string) {
	m.notice = common.CleanLine(name, 60) + " has no other " + what + " beside it to swap with"
}

func (m *Model) swapKey(p swapPlace, key string) {
	m.notice = ""
	switch key {
	case "esc":
		m.swapDrop(p, "Put "+p.name(p.picked)+" back where it was")
	case "enter", "s":
		m.swapEnd(p)
	case "j", "down":
		m.swapAim(p, 1)
	case "k", "up":
		m.swapAim(p, -1)
	case "0":
		m.swapReset(p)
	}
}

func (m *Model) swapAim(p swapPlace, by int) {
	at := p.at(p.aim)
	if at < 0 {
		at = p.at(p.picked)
	}
	for i := at + by; i >= 0 && i < len(p.group); i += by {
		if !p.group[i].Fixed {
			at = i
			break
		}
	}
	p.point(p.group[at].Key)
}

func (m *Model) swapDrop(p swapPlace, words string) {
	p.drop()
	p.point(p.picked)
	m.notice = words
}

func (m *Model) swapSaveRefused() bool {
	if m.keyPasted || m.letterHold && !m.gate.quiet {
		m.notice = swapAloneNote
		return true
	}
	return false
}

func (m *Model) swapEnd(p swapPlace) {
	name, toName := p.name(p.picked), p.name(p.aim)
	a, b := p.at(p.picked), p.at(p.aim)
	if b < 0 || a == b {
		m.swapDrop(p, name+" stays where it was")
		return
	}
	if slices.ContainsFunc(p.group[a].Names, func(n string) bool { return slices.Contains(p.group[b].Names, n) }) {
		m.notice = "Both are called " + name + ", and the order is kept by name: these two cannot swap"
		return
	}
	if m.swapSaveRefused() {
		return
	}
	if err := p.save(func(ids []string) []string {
		i, j := slices.Index(ids, p.picked), slices.Index(ids, p.aim)
		if i >= 0 && j >= 0 {
			ids[i], ids[j] = ids[j], ids[i]
		}
		return ids
	}); err != nil {
		m.notice = "Could not save the swap: " + common.CleanLine(err.Error(), 120)
		return
	}
	m.swapDrop(p, "Swapped "+name+" and "+toName+" · order saved · "+p.after)
}

func (m *Model) swapReset(p swapPlace) {
	if p.reset == nil || m.swapSaveRefused() {
		return
	}
	name := p.name(p.picked)
	saved, err := p.reset()
	switch {
	case err != nil:
		m.notice = "Could not put the order back: " + common.CleanLine(err.Error(), 120)
	case !saved:
		m.swapDrop(p, name+" and the "+p.what+"s beside it are in their automatic order already")
	default:
		m.swapDrop(p, name+" and the "+p.what+"s beside it are back in their automatic order · order saved")
	}
}

func swapHints(what string, zero bool) []ui.Hint {
	parts := ui.Hints("Esc put it back", "j k choose the "+what+" to swap with", "↵ swap", "s swap")
	if zero {
		parts = ui.Hints("Esc put it back", "↵ swap", "0 automatic order", "j k choose the "+what+" to swap with")
	}
	return parts
}

func swapIDs(rows []agentsview.OrderRow) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.Key
	}
	return out
}

func sortSaved(rows []agentsview.OrderRow, order []string) []agentsview.OrderRow {
	places := workspace.PlacesOf(order)
	out := slices.Clone(rows)
	sort.SliceStable(out, func(i, j int) bool {
		before, _ := places.Before(out[i].Names, out[j].Names)
		return before
	})
	return out
}

func touchedGroups(groups [][]agentsview.OrderRow, names map[string]bool) [][]agentsview.OrderRow {
	var out [][]agentsview.OrderRow
	for _, g := range groups {
		if slices.ContainsFunc(g, func(r agentsview.OrderRow) bool {
			return slices.ContainsFunc(r.Names, func(n string) bool { return names[n] })
		}) {
			out = append(out, g)
		}
	}
	return out
}

func linkedGroups(here, there [][]agentsview.OrderRow, member string) (ours, others [][]agentsview.OrderRow) {
	names := map[string]bool{}
	for _, g := range here {
		if slices.Contains(swapIDs(g), member) {
			for _, r := range g {
				for _, n := range r.Names {
					names[n] = true
				}
			}
		}
	}
	for was := -1; was != len(names); {
		was = len(names)
		ours, others = touchedGroups(here, names), touchedGroups(there, names)
		for _, g := range append(slices.Clone(ours), others...) {
			for _, r := range g {
				for _, n := range r.Names {
					names[n] = true
				}
			}
		}
	}
	return ours, others
}

func savedName(places workspace.OrderPlaces, names []string) (string, bool) {
	for _, n := range names {
		if _, ok := places[n]; ok {
			return n, true
		}
	}
	return "", false
}

func addMissing(order []string, group []agentsview.OrderRow) []string {
	prev := ""
	for i, r := range group {
		places := workspace.PlacesOf(order)
		if n, ok := savedName(places, r.Names); ok {
			prev = n
			continue
		}
		if len(r.Names) == 0 {
			continue
		}
		at := len(order)
		if prev != "" {
			at = places[prev] + 1
		} else {
			for _, next := range group[i+1:] {
				if n, ok := savedName(places, next.Names); ok {
					at = places[n]
					break
				}
			}
		}
		prev = r.Names[0]
		order = slices.Insert(order, at, prev)
	}
	return order
}

func placeGroup(order []string, group []agentsview.OrderRow) []string {
	places := workspace.PlacesOf(order)
	var names []string
	var slots []int
	for _, r := range group {
		if n, ok := savedName(places, r.Names); ok && !slices.Contains(names, n) {
			names, slots = append(names, n), append(slots, places[n])
		}
	}
	slices.Sort(slots)
	for i, at := range slots {
		order[at] = names[i]
	}
	return order
}

func orderAfterSwap(old []string, here, there [][]agentsview.OrderRow, member string, change func([]string) []string) []string {
	ours, others := linkedGroups(here, there, member)
	order := slices.Clone(old)
	for _, g := range others {
		order = addMissing(order, sortSaved(g, old))
	}
	for i, g := range ours {
		ours[i] = sortSaved(g, old)
		order = addMissing(order, ours[i])
	}
	for _, g := range ours {
		if ids := swapIDs(g); slices.Contains(ids, member) {
			byID := map[string]agentsview.OrderRow{}
			for _, r := range g {
				byID[r.Key] = r
			}
			g = nil
			for _, id := range change(ids) {
				if r, ok := byID[id]; ok {
					g = append(g, r)
				}
			}
		}
		order = placeGroup(order, g)
	}
	return trimOrder(order, append(slices.Clone(here), there...))
}

func trimOrder(order []string, shown [][]agentsview.OrderRow) []string {
	on := map[string]bool{}
	for _, g := range shown {
		for _, r := range g {
			for _, n := range r.Names {
				on[n] = true
			}
		}
	}
	over := len(order) - swapOrderKeep
	return slices.DeleteFunc(order, func(n string) bool {
		if over <= 0 || on[n] {
			return false
		}
		over--
		return true
	})
}

func orderAfterReset(old []string, here, automatic, there [][]agentsview.OrderRow, member string) []string {
	ours, _ := linkedGroups(here, there, member)
	gone := map[string]bool{}
	for _, g := range ours {
		ids := swapIDs(sortSaved(g, old))
		auto := slices.ContainsFunc(automatic, func(a []agentsview.OrderRow) bool { return slices.Equal(swapIDs(a), ids) })
		if !auto && !slices.Contains(ids, member) {
			continue
		}
		for _, r := range g {
			for _, n := range r.Names {
				gone[n] = true
			}
		}
	}
	return slices.DeleteFunc(slices.Clone(old), func(n string) bool { return gone[n] })
}

func byNames(old []string) []string {
	return slices.DeleteFunc(slices.Clone(old), func(k string) bool { return !strings.HasPrefix(k, "name:") })
}

func (m *Model) saveAgentOrder(projectID string, change func(old []string) []string) error {
	keys, err := m.ws.UpdatePipelineOrder(projectID, func(old []string) []string { return change(byNames(old)) })
	if err == nil {
		m.agents.AgentOrderSaved(projectID, keys)
	}
	return err
}

func (m *Model) saveProjectOrder(change func(old []string) []string) error {
	ids, err := m.ws.UpdateProjectOrder(change)
	if err == nil {
		m.agents.ProjectOrderSaved(ids)
	}
	return err
}

func (m *Model) pipelineRows(t pipeline.Team) []agentsview.OrderRow {
	known := map[string][]string{}
	for _, g := range m.listAgentGroups(t.Project.ID) {
		for _, r := range g {
			known[r.Key] = r.Names
		}
	}
	var out []agentsview.OrderRow
	for _, n := range t.Nodes {
		if !pipeline.Swappable(n) {
			continue
		}
		names := []string{pipelineLayoutKey(n)}
		for _, k := range known[n.ID] {
			if k != names[0] {
				names = append(names, k)
			}
		}
		out = append(out, agentsview.OrderRow{Key: n.ID, Name: n.Name, Names: names})
	}
	return out
}

func (m *Model) pipelineGroups(t pipeline.Team) [][]agentsview.OrderRow {
	rows := map[string]agentsview.OrderRow{}
	for _, r := range m.pipelineRows(t) {
		rows[r.Key] = r
	}
	var out [][]agentsview.OrderRow
	seen := map[string]bool{}
	for _, n := range t.Nodes {
		if !pipeline.Swappable(n) || seen[n.Owner] {
			continue
		}
		seen[n.Owner] = true
		var g []agentsview.OrderRow
		for _, id := range t.Group(n.ID) {
			g = append(g, rows[id])
		}
		out = append(out, g)
	}
	return out
}

func (m *Model) pipelineGroupsOf(projectID string) [][]agentsview.OrderRow {
	boards, facts := m.pipelineBoards()
	for _, b := range boards {
		if b.Project.ID == projectID {
			return m.pipelineGroups(m.pipelineOrdered(pipeline.BuildTeam(m.pipelineTeamFacts(b, facts))))
		}
	}
	return nil
}

func (m *Model) listAgentGroups(projectID string) [][]agentsview.OrderRow {
	return m.agents.ListOrderGroups(projectID, m.oneNesting())
}
