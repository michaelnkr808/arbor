package app

import (
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type listPick struct {
	key     string
	project string
	names   []string
	heading bool
}

func (m *Model) listPicked() bool {
	return m.one.pick.key != "" && m.oneShowing() && m.one.overlay == ovNone && !m.inbox.Open
}

func (s swapper) listPickStart() {
	m := s.m
	line := slices.IndexFunc(m.oneLines(), func(l oneLine) bool { return l.row.Selected })
	row, ok := m.agents.CursorRow()
	if !ok || line < 0 {
		m.notice = "Nothing to swap: pick a row with j or k first"
		return
	}
	if why := m.agents.CursorJumped("s"); why != "" {
		m.notice = why
		return
	}
	if m.oneLines()[line].pinned {
		m.notice = "The needs-you rows at the top stay put: pick up the agent on its own row under its project"
		return
	}
	if why := agentsview.OrdersOf(&m.agents).StaysPut(row); why != "" {
		m.notice = why
		return
	}
	pick := listPick{key: row.Key, project: row.ProjectID, heading: row.Head}
	p, ok := s.listSwapPlace(pick)
	if !ok || m.ws == nil {
		m.notice = "This row cannot swap: it has no saved place in the list"
		return
	}
	if p.movable() < 2 {
		s.alone(p.name(pick.key), p.what)
		return
	}
	pick.names = p.group[p.at(pick.key)].Names
	m.one.pick = pick
	m.one.onPinned = false
}

func (s swapper) listPickGroups(pick listPick) [][]agentsview.OrderRow {
	m := s.m
	if pick.heading {
		return agentsview.OrdersOf(&m.agents).ProjectOrderGroups()
	}
	return s.listAgentGroups(pick.project)
}

func (s swapper) listSwapPlace(pick listPick) (swapPlace, bool) {
	m := s.m
	groups := s.listPickGroups(pick)
	p := swapPlace{picked: pick.key, what: "agent", after: "s, then 0 puts the group back"}
	if pick.heading {
		p.what = "project"
	}
	for _, by := range []func(agentsview.OrderRow) bool{
		func(r agentsview.OrderRow) bool { return r.Key == pick.key },
		func(r agentsview.OrderRow) bool {
			return slices.ContainsFunc(r.Names, func(n string) bool { return slices.Contains(pick.names, n) })
		},
	} {
		for _, g := range groups {
			if i := slices.IndexFunc(g, by); i >= 0 && p.group == nil {
				p.group, p.picked = g, g[i].Key
			}
		}
	}
	if p.group == nil {
		return p, false
	}
	p.aim = p.picked
	if row, ok := m.agents.CursorRow(); ok && p.at(row.Key) >= 0 {
		p.aim = row.Key
	}
	p.point = func(key string) { m.oneGo(oneLine{key: key}) }
	p.drop = func() { m.one.pick = listPick{} }
	p.save = func(change func([]string) []string) error {
		if pick.heading {
			there := s.projectPageGroups()
			return s.saveProjectOrder(func(old []string) []string { return orderAfterSwap(old, groups, there, p.picked, change) })
		}
		there := s.pipelineGroupsOf(pick.project)
		return s.saveAgentOrder(pick.project, func(old []string) []string { return orderAfterSwap(old, groups, there, p.picked, change) })
	}
	p.reset = func() (bool, error) { return s.listPickReset(pick, p, groups) }
	return p, true
}

func (s swapper) listPickReset(pick listPick, p swapPlace, groups [][]agentsview.OrderRow) (bool, error) {
	m := s.m
	var automatic [][]agentsview.OrderRow
	agentsview.OrdersOf(&m.agents).InAutomaticOrder(func() { automatic = s.listPickGroups(pick) })
	read := func() ([]string, error) { return m.ws.ReadPipelineOrder(pick.project) }
	if pick.heading {
		read = m.ws.ReadProjectOrder
	}
	if old, err := read(); err == nil {
		places := workspace.PlacesOf(old)
		if !slices.ContainsFunc(p.group, func(r agentsview.OrderRow) bool { _, ok := places.At(r.Names...); return ok }) {
			if pick.heading {
				agentsview.OrdersOf(&m.agents).ProjectOrderSaved(old)
			} else {
				agentsview.OrdersOf(&m.agents).AgentOrderSaved(pick.project, old)
			}
			return false, nil
		}
	}
	if pick.heading {
		there := s.projectPageGroups()
		return true, s.saveProjectOrder(func(old []string) []string { return orderAfterReset(old, groups, automatic, there, p.picked) })
	}
	there := s.pipelineGroupsOf(pick.project)
	return true, s.saveAgentOrder(pick.project, func(old []string) []string {
		return orderAfterReset(old, groups, automatic, there, p.picked)
	})
}

func (s swapper) projectPageGroups() [][]agentsview.OrderRow {
	m := s.m
	all, err := m.ws.ListProjects()
	if err != nil {
		return nil
	}
	var g []agentsview.OrderRow
	for _, p := range m.sortProjects(all) {
		g = append(g, agentsview.OrderRow{Key: p.ID, Name: p.Name, Names: []string{p.ID}})
	}
	return [][]agentsview.OrderRow{g}
}

func (s swapper) listPickKey(key string) {
	m := s.m
	p, ok := s.listSwapPlace(m.one.pick)
	if !ok {
		m.one.pick = listPick{}
		m.notice = "The row you picked up is not in the list any more"
		return
	}
	s.key(p, key)
}

func (s swapper) listPickMarks(lines []oneLine) {
	m := s.m
	if !m.listPicked() {
		return
	}
	p, ok := s.listSwapPlace(m.one.pick)
	if !ok {
		return
	}
	for i := range lines {
		switch {
		case lines[i].pinned:
		case lines[i].key == p.picked:
			lines[i].row.Swap = ui.TeamPickedMark
		case lines[i].key == p.aim:
			lines[i].row.Swap = ui.TeamTargetMark
		}
	}
}

func (s swapper) line() string {
	m := s.m
	var hints []ui.Hint
	switch {
	case m.one.overlay == ovPipeline && m.pipe.pick != "":
		hints = m.oneOverlayParts()
	case m.listPicked():
		what := "agent"
		if m.one.pick.heading {
			what = "project"
		}
		hints = swapHints(what, true)
	default:
		return ""
	}
	line := ""
	for _, h := range hints {
		next := strings.TrimPrefix(line+"   "+h.Text(), "   ")
		if m.listPicked() && ansi.StringWidth(next) > m.width-2 {
			break
		}
		line = next
	}
	return line
}
