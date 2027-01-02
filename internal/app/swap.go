package app

import (
	"errors"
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

var errSwapByName = errors.New("the order is kept by name, and another one beside them has the same name")

type swapper struct{ m *Model }

func (m *Model) swaps() swapper { return swapper{m} }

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

func (s swapper) alone(name, what string) {
	m := s.m
	m.notice = common.CleanLine(name, 60) + " has no other " + what + " beside it to swap with"
}

func (s swapper) key(p swapPlace, key string) {
	m := s.m
	m.notice = ""
	switch key {
	case "esc":
		s.drop(p, "Put "+p.name(p.picked)+" back where it was")
	case "s":
		s.end(p)
	case "j", "down":
		s.aim(p, 1)
	case "k", "up":
		s.aim(p, -1)
	case "0":
		s.reset(p)
	}
}

func (s swapper) aim(p swapPlace, by int) {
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

func (s swapper) drop(p swapPlace, words string) {
	m := s.m
	p.drop()
	p.point(p.picked)
	m.notice = words
}

func (s swapper) saveRefused() bool {
	m := s.m
	if m.keyPasted || m.letterHold && !m.gate.quiet {
		m.notice = swapAloneNote
		return true
	}
	return false
}

func (s swapper) end(p swapPlace) {
	m := s.m
	name, toName := p.name(p.picked), p.name(p.aim)
	a, b := p.at(p.picked), p.at(p.aim)
	if b < 0 || a == b {
		s.drop(p, name+" stays where it was")
		return
	}
	if slices.ContainsFunc(p.group[a].Names, func(n string) bool { return slices.Contains(p.group[b].Names, n) }) {
		m.notice = "Both are called " + name + ", and the order is kept by name: these two cannot swap"
		return
	}
	if s.saveRefused() {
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
	s.drop(p, "Swapped "+name+" and "+toName+" · order saved · "+p.after)
}

func (s swapper) reset(p swapPlace) {
	m := s.m
	if p.reset == nil || s.saveRefused() {
		return
	}
	name := p.name(p.picked)
	saved, err := p.reset()
	switch {
	case err != nil:
		m.notice = "Could not put the order back: " + common.CleanLine(err.Error(), 120)
	case !saved:
		s.drop(p, name+" and the "+p.what+"s beside it are in their automatic order already")
	default:
		s.drop(p, name+" and the "+p.what+"s beside it are back in their automatic order · order saved")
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
	var picked []agentsview.OrderRow
	for i, g := range ours {
		ours[i] = sortSaved(g, old)
		order = addMissing(order, ours[i])
	}
	for _, g := range ours {
		if slices.Contains(swapIDs(g), member) {
			picked = changedGroup(g, change)
			continue
		}
		order = placeGroup(order, g)
	}
	order = placeGroup(order, picked)
	return trimOrder(order, append(slices.Clone(here), there...))
}

func changedGroup(g []agentsview.OrderRow, change func([]string) []string) []agentsview.OrderRow {
	byID := map[string]agentsview.OrderRow{}
	for _, r := range g {
		byID[r.Key] = r
	}
	var out []agentsview.OrderRow
	for _, id := range change(swapIDs(g)) {
		if r, ok := byID[id]; ok {
			out = append(out, r)
		}
	}
	return out
}

func groupOf(groups [][]agentsview.OrderRow, member string) []agentsview.OrderRow {
	if i := slices.IndexFunc(groups, func(g []agentsview.OrderRow) bool { return slices.Contains(swapIDs(g), member) }); i >= 0 {
		return groups[i]
	}
	return nil
}

func shownNames(rows []agentsview.OrderRow) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.Name
	}
	return out
}

func swapShows(old, next []string, here [][]agentsview.OrderRow, member string, change func([]string) []string) bool {
	was := sortSaved(groupOf(here, member), old)
	return slices.Equal(shownNames(sortSaved(was, next)), shownNames(changedGroup(was, change)))
}

func saveSwap(save func(func([]string) []string) error, here, there [][]agentsview.OrderRow, member string, change func([]string) []string) error {
	shows := true
	err := save(func(old []string) []string {
		next := orderAfterSwap(old, here, there, member, change)
		if shows = swapShows(old, next, here, member, change); !shows {
			return old
		}
		return next
	})
	if err == nil && !shows {
		return errSwapByName
	}
	return err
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

func namesOfRows(groups ...[]agentsview.OrderRow) map[string]bool {
	out := map[string]bool{}
	for _, g := range groups {
		for _, r := range g {
			for _, n := range r.Names {
				out[n] = true
			}
		}
	}
	return out
}

func hasName(names map[string]bool) func(agentsview.OrderRow) bool {
	return func(r agentsview.OrderRow) bool {
		return slices.ContainsFunc(r.Names, func(n string) bool { return names[n] })
	}
}

func wholeGroup(here, there [][]agentsview.OrderRow, member string) map[string]bool {
	picked := namesOfRows(groupOf(here, member))
	whole, inList := namesOfRows(groupOf(here, member)), hasName(namesOfRows(here...))
	for _, g := range there {
		kinds := map[string]bool{}
		for _, r := range g {
			if hasName(picked)(r) {
				kinds[r.Kind] = true
			}
		}
		for _, r := range g {
			if kinds[r.Kind] && !inList(r) {
				for _, n := range r.Names {
					whole[n] = true
				}
			}
		}
	}
	return whole
}

func groupAfterReset(automatic []agentsview.OrderRow, old []string, whole map[string]bool) []agentsview.OrderRow {
	out := slices.Clone(automatic)
	var kept []agentsview.OrderRow
	var at []int
	for i, r := range automatic {
		if !hasName(whole)(r) {
			kept, at = append(kept, r), append(at, i)
		}
	}
	for i, r := range sortSaved(kept, old) {
		out[at[i]] = r
	}
	return out
}

func orderAfterReset(old []string, here, there [][]agentsview.OrderRow, member string) []string {
	whole := wholeGroup(here, there, member)
	automatic := append(slices.Clone(here), there...)
	shown := namesOfRows(automatic...)
	old = slices.DeleteFunc(slices.Clone(old), func(n string) bool { return !shown[n] })
	wanted := make([][]agentsview.OrderRow, len(automatic))
	for i, g := range automatic {
		wanted[i] = groupAfterReset(g, old, whole)
	}
	shows := func(order []string) bool {
		for i, g := range automatic {
			if !slices.Equal(swapIDs(sortSaved(g, order)), swapIDs(wanted[i])) {
				return false
			}
		}
		return true
	}
	without := func(names map[string]bool) []string {
		return slices.DeleteFunc(slices.Clone(old), func(n string) bool { return names[n] })
	}
	ours, others := linkedGroups(here, there, member)
	if order := without(namesOfRows(append(ours, others...)...)); shows(order) {
		return order
	}
	rest := without(whole)
	if shows(rest) {
		return rest
	}
	if shows(old) {
		return old
	}
	order := slices.Clone(rest)
	linked := hasName(namesOfRows(append(ours, others...)...))
	for range wanted {
		for _, g := range wanted {
			if slices.ContainsFunc(g, linked) {
				order = placeGroup(addMissing(order, g), g)
			}
		}
		if shows(order) {
			return order
		}
	}
	return rest
}

func byNames(old []string) []string {
	return slices.DeleteFunc(slices.Clone(old), func(k string) bool { return !strings.HasPrefix(k, "name:") })
}

func (s swapper) saveAgentOrder(projectID string, change func(old []string) []string) error {
	m := s.m
	keys, err := m.ws.UpdatePipelineOrder(projectID, func(old []string) []string { return change(byNames(old)) })
	if err == nil {
		agentsview.OrdersOf(&m.agents).AgentOrderSaved(projectID, keys)
	}
	return err
}

func (s swapper) saveProjectOrder(change func(old []string) []string) error {
	m := s.m
	ids, err := m.ws.UpdateProjectOrder(change)
	if err == nil {
		agentsview.OrdersOf(&m.agents).ProjectOrderSaved(ids)
	}
	return err
}

func (s swapper) pipelineRows(t pipeline.Team) []agentsview.OrderRow {
	known := map[string][]string{}
	for _, g := range s.listAgentGroups(t.Project.ID) {
		for _, r := range g {
			known[r.Key] = r.Names
		}
	}
	var out []agentsview.OrderRow
	for _, n := range t.Nodes {
		if !pipeline.Swappable(n) {
			continue
		}
		names := slices.Clone(known[n.ID])
		if k := pipelineLayoutKey(n); !slices.Contains(names, k) {
			names = append(names, k)
		}
		row := agentsview.OrderRow{Key: n.ID, Name: n.Name, Names: names}
		if n.Kind == pipeline.NodeWorker {
			row.Kind = "worker"
		}
		out = append(out, row)
	}
	return out
}

func (s swapper) pipelineGroups(t pipeline.Team) [][]agentsview.OrderRow {
	rows := map[string]agentsview.OrderRow{}
	for _, r := range s.pipelineRows(t) {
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

func (s swapper) pipelineGroupsOf(projectID string) [][]agentsview.OrderRow {
	m := s.m
	boards, facts := m.pipelineBoards()
	for _, b := range boards {
		if b.Project.ID == projectID {
			return s.pipelineGroups(m.pipelineOrdered(pipeline.BuildTeam(m.pipelineTeamFacts(b, facts))))
		}
	}
	return nil
}

func (s swapper) listAgentGroups(projectID string) [][]agentsview.OrderRow {
	m := s.m
	return agentsview.OrdersOf(&m.agents).ListOrderGroups(projectID, m.oneNesting())
}
