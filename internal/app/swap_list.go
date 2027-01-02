package app

import (
	"errors"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/ui"
)

const (
	listPickGone = "The row you picked up is not in the list any more"
	boxPickGone  = "The box you picked up is not on the diagram any more"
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
		return saveSwap(s.listOrderSave(pick), groups, s.otherPlaceGroups(pick), p.picked, change)
	}
	p.reset = func() (bool, error) { return s.listPickReset(pick, p.picked) }
	return p, true
}

func (s swapper) otherPlaceGroups(pick listPick) [][]agentsview.OrderRow {
	if pick.heading {
		return s.projectPageGroups()
	}
	return s.pipelineGroupsOf(pick.project)
}

func (s swapper) listOrderSave(pick listPick) func(func([]string) []string) error {
	if pick.heading {
		return s.saveProjectOrder
	}
	return func(change func([]string) []string) error { return s.saveAgentOrder(pick.project, change) }
}

func (s swapper) listPickReset(pick listPick, member string) (bool, error) {
	m := s.m
	orders := agentsview.OrdersOf(&m.agents)
	var here, there [][]agentsview.OrderRow
	orders.InAutomaticOrder(func() { here, there = s.listPickGroups(pick), s.otherPlaceGroups(pick) })
	if pick.heading && there == nil {
		return false, errors.New("the projects could not be read")
	}
	change := func(old []string) []string { return orderAfterReset(old, here, there, member) }
	read, keep := m.ws.ReadProjectOrder, orders.ProjectOrderSaved
	if !pick.heading {
		read = func() ([]string, error) {
			keys, err := m.ws.ReadPipelineOrder(pick.project)
			return byNames(keys), err
		}
		keep = func(keys []string) { orders.AgentOrderSaved(pick.project, keys) }
	}
	if old, err := read(); err == nil && slices.Equal(old, change(old)) {
		keep(old)
		return false, nil
	}
	return true, s.listOrderSave(pick)(change)
}

func (s swapper) projectPageGroups() [][]agentsview.OrderRow {
	m := s.m
	all, err := m.ws.ListProjects()
	if err != nil {
		return nil
	}
	var g []agentsview.OrderRow
	for _, p := range m.sortProjects(all) {
		g = append(g, agentsview.OrderRow{Key: p.ID, Name: p.Name, Names: []string{p.ID}, Kind: agentsview.OrdersOf(&m.agents).ParentOf(p.ID)})
	}
	return [][]agentsview.OrderRow{g}
}

func (s swapper) listPickKey(key string) {
	m := s.m
	p, ok := s.listSwapPlace(m.one.pick)
	if !ok {
		m.one.pick = listPick{}
		m.notice = listPickGone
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

func (s swapper) detail(d *ui.OneDetail) *ui.OneDetail {
	m := s.m
	if d == nil {
		row, _ := m.agents.CursorRow()
		d = &ui.OneDetail{Name: row.Name}
	}
	d.Held, d.Enter = "", "swap"
	if s.gone() != "" {
		d.Enter = "go on"
	}
	return d
}

func (s swapper) gone() string {
	m := s.m
	if m.listPicked() {
		if _, ok := s.listSwapPlace(m.one.pick); !ok {
			return listPickGone
		}
		return ""
	}
	if m.pipe.pick != "" {
		t, _, _, ok := m.pipelineTeam()
		if _, found := t.Node(m.pipe.pick); !ok || !found {
			return boxPickGone
		}
	}
	return ""
}

func (s swapper) line() string {
	m := s.m
	var hints []ui.Hint
	gone := ""
	if m.listPicked() || m.one.overlay == ovPipeline {
		gone = s.gone()
	}
	switch {
	case gone != "":
		return gone + ": press any key to go on"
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
