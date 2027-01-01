package agentsview

import (
	"slices"
	"sort"
	"strings"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/pipeline"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type savedOrders struct {
	agents       map[string][]string
	projects     workspace.OrderPlaces
	projectsRead bool
	changes      int
	said         string
	off          bool
}

type readOrders struct {
	agents   map[string][]string
	projects []string
	changes  int
	why      string
}

type OrderRow struct {
	Key   string
	Name  string
	Names []string
	Fixed bool
}

func readSavedOrders(ws *workspace.Workspace, projects map[string]workspace.Project, changes int) *readOrders {
	if ws == nil || projects == nil {
		return nil
	}
	out := &readOrders{agents: map[string][]string{}, changes: changes}
	note := func(err error) {
		if err != nil && out.why == "" {
			out.why = err.Error()
		}
	}
	ids := make([]string, 0, len(projects))
	for id := range projects {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var err error
	for _, id := range ids {
		out.agents[id], err = ws.ReadPipelineOrder(id)
		note(err)
	}
	out.projects, err = ws.ReadProjectOrder()
	note(err)
	return out
}

func (m *State) takeOrders(got *readOrders) {
	o := &m.agents.order
	if got == nil || got.changes != o.changes {
		return
	}
	o.agents, o.projects, o.projectsRead = got.agents, workspace.PlacesOf(got.projects), true
	if got.why != "" && got.why != o.said {
		m.host.SetNotice("Could not read a saved order: " + common.CleanLine(got.why, 120))
	}
	o.said = got.why
}

func (m *State) ReadAgentOrder(projectID string) error {
	var keys []string
	var err error
	if ws := m.host.Workspace(); ws != nil {
		keys, err = ws.ReadPipelineOrder(projectID)
	}
	m.keepAgentOrder(projectID, keys)
	return err
}

func (m *State) keepAgentOrder(projectID string, keys []string) {
	o := &m.agents.order
	if o.agents == nil {
		o.agents = map[string][]string{}
	}
	o.agents[projectID] = keys
}

func (m *State) AgentOrder(projectID string) []string {
	o := &m.agents.order
	if o.off {
		return nil
	}
	if _, read := o.agents[projectID]; !read {
		_ = m.ReadAgentOrder(projectID)
	}
	return o.agents[projectID]
}

func (m *State) AgentOrderSaved(projectID string, keys []string) {
	m.agents.order.changes++
	m.keepAgentOrder(projectID, keys)
}

func (m *State) savedProjects() workspace.OrderPlaces {
	o := &m.agents.order
	if o.off {
		return nil
	}
	if !o.projectsRead {
		o.projectsRead = true
		if ws := m.host.Workspace(); ws != nil {
			ids, _ := ws.ReadProjectOrder()
			o.projects = workspace.PlacesOf(ids)
		}
	}
	return o.projects
}

func (m *State) ProjectOrderSaved(ids []string) {
	o := &m.agents.order
	o.changes++
	o.projects, o.projectsRead = workspace.PlacesOf(ids), true
}

func (m *State) InAutomaticOrder(read func()) {
	o := &m.agents.order
	was := o.off
	o.off = true
	defer func() { o.off = was }()
	read()
}

func orderName(name string) string { return "name:" + pipeline.NameKey(common.CleanLine(name, 60)) }

func (m *State) orderNames(rows []Row) map[string][]string {
	out := map[string][]string{}
	first := map[string]bool{}
	for _, r := range rows {
		if r.Key == "" {
			continue
		}
		if r.Worker {
			out[r.Key] = []string{orderName(r.Name)}
			continue
		}
		id := m.rowAgent(r)
		names := []string{r.Name, r.TmuxName, id.name}
		if r.NodeID != "" {
			names = []string{id.name, r.Name}
		}
		if t := m.treeOf(id.project); t != nil && id.node != "" {
			if n := t.Get(id.node); n != nil {
				names = append(names, n.Title)
			}
		}
		for _, n := range names {
			if k := orderName(n); strings.TrimSpace(n) != "" && !slices.Contains(out[r.Key], k) {
				out[r.Key] = append(out[r.Key], k)
			}
		}
		if len(out[r.Key]) > 0 {
			first[out[r.Key][0]] = true
		}
	}
	for key, names := range out {
		kept := names[:1]
		for _, n := range names[1:] {
			if !first[n] {
				kept = append(kept, n)
			}
		}
		out[key] = kept
	}
	return out
}

func (m *State) placeWorkers(projectID string, rows []Row, over func(Row) bool) {
	places := workspace.PlacesOf(m.AgentOrder(projectID))
	if len(places) == 0 {
		return
	}
	slots := map[string][]int{}
	for i, r := range rows {
		if !over(r) {
			slots[r.Indent] = append(slots[r.Indent], i)
		}
	}
	for _, at := range slots {
		group := make([]Row, len(at))
		for i, j := range at {
			group[i] = rows[j]
		}
		sort.SliceStable(group, func(i, j int) bool {
			before, _ := places.Before([]string{orderName(group[i].Name)}, []string{orderName(group[j].Name)})
			return before
		})
		for i, j := range at {
			rows[j] = group[i]
		}
	}
}

func (m *State) ListOrderGroups(projectID string, branched map[string]string) [][]OrderRow {
	var block []Row
	for _, r := range m.treeRows() {
		if r.ProjectID == projectID && isAgentRow(r) && r.Worktree == "" || r.ProjectID == projectID && r.Worker {
			block = append(block, r)
		}
	}
	names := m.orderNames(block)
	under := m.UnderLead(block, branched)
	here := map[string]bool{}
	for _, r := range block {
		here[r.Key] = true
	}
	var order []string
	groups := map[string][]OrderRow{}
	for _, r := range block {
		if m.IsLead(r) || r.Worker && m.workerIsFinished(m.agents.Crews[r.LeadID], r.WorkerID) {
			continue
		}
		g := "top"
		if up := under[r.Key]; r.Worker {
			g = "crew:" + r.LeadKey + r.Indent
		} else if starter := m.workerParentKey(block, r); starter != "" {
			g = "workers:" + starter
		} else if up != "" && here[up] && !slices.ContainsFunc(block, func(l Row) bool { return l.Key == up && m.IsLead(l) }) {
			g = "under:" + up
		}
		if groups[g] == nil {
			order = append(order, g)
		}
		groups[g] = append(groups[g], OrderRow{Key: r.Key, Name: r.Name, Names: names[r.Key]})
	}
	out := make([][]OrderRow, 0, len(order))
	for _, g := range order {
		out = append(out, groups[g])
	}
	return out
}

func (m *State) ProjectOrderGroups() [][]OrderRow {
	var order []string
	groups := map[string][]OrderRow{}
	for _, r := range m.agentRowsWith(false) {
		if !r.Head || r.Remote != nil || r.ProjectID == "" || r.ProjectID == RecentKey {
			continue
		}
		up := m.parentOf(r.ProjectID)
		if groups[up] == nil {
			order = append(order, up)
		}
		groups[up] = append(groups[up], OrderRow{Key: r.Key, Name: r.Name, Names: []string{r.ProjectID}, Fixed: r.ProjectID == workspace.PersonalID})
	}
	out := make([][]OrderRow, 0, len(order))
	for _, up := range order {
		out = append(out, groups[up])
	}
	return out
}

func (m *State) StaysPut(r Row) string {
	name := common.CleanLine(r.Name, 40)
	switch {
	case r.Remote != nil:
		return "Only this computer's projects and agents swap places: " + common.CleanLine(r.Remote.Machine, 30) + " keeps its own order"
	case r.ProjectID == "" && r.Head:
		return "Other stays at the end of the list: it is no project"
	case r.ProjectID == "":
		return name + " stays put: an agent in Other is in no project that could keep its place"
	case r.ProjectID == RecentKey:
		return "Recent stays in the order its agents ended"
	case r.ProjectID == workspace.PersonalID && r.Head:
		return "Personal stays where it is: it is no project folder"
	case r.ProjectID == workspace.PersonalID:
		return name + " stays put: Personal keeps no order of its agents"
	case r.Head:
		return ""
	case r.WorkersGroup, r.FinishedGroup:
		return "This line stays under its agent: pick up the agent, or a running worker under the line"
	case r.Worker && m.workerIsFinished(m.agents.Crews[r.LeadID], r.WorkerID):
		return "A finished worker stays in its fold"
	case !isAgentRow(r), !r.Worker && r.Worktree != "":
		return "Only a project or an agent swaps places"
	case m.IsLead(r):
		return name + " is the lead, and the lead stays first in its project"
	}
	return ""
}
