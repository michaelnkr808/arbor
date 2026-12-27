package app

import (
	"slices"
	"sort"
	"strings"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
)

// agentNamed is the agent a typed name means, for ":close NAME" and
// ":restart NAME" (pickNamed).
func (m *Model) agentNamed(name, word string) (key, why string) {
	return pickNamed(m.agents.RestartRows(), name, word)
}

// pickNamed is the one listed agent with a typed name (ignoring case), in
// any project; a paused one gives way to a running one of its name there.
// "PROJECT/NAME" picks it in that project only, for when two
// projects have an agent of the same name (an agent's name never has a "/").
// why says, in one line, why none was picked: no agent has that name, it is
// a crew worker (it belongs to its lead), or several have it, with the
// qualified names that tell them apart.
func pickNamed(rows []agentsview.RestartRow, name, word string) (key, why string) {
	want, project := strings.TrimSpace(name), ""
	if i := strings.LastIndex(want, "/"); i >= 0 {
		project, want = strings.TrimSpace(want[:i]), strings.TrimSpace(want[i+1:])
	}
	shown := common.CleanLine(want, 40)
	var found []agentsview.RestartRow
	worker, running := false, map[string]bool{}
	for _, r := range rows {
		if !strings.EqualFold(strings.TrimSpace(r.Name), want) || project != "" && !strings.EqualFold(strings.TrimSpace(r.Project), project) {
			continue
		}
		if r.Worker {
			worker = true
			continue
		}
		found = append(found, r)
		running[r.ProjectID] = running[r.ProjectID] || !r.NodeRow
	}
	found = slices.DeleteFunc(found, func(r agentsview.RestartRow) bool { return r.NodeRow && running[r.ProjectID] })
	switch {
	case len(found) == 1:
		return found[0].Key, ""
	case len(found) == 0 && worker:
		return "", shown + " is a crew worker, which belongs to its lead: :" + word + " its lead instead"
	case len(found) == 0 && project != "":
		return "", "No agent is named " + shown + " in " + common.CleanLine(project, 30)
	case len(found) == 0:
		return "", "No agent is named " + shown + " (:" + word + " NAME takes the name its row shows)"
	}
	var qualified []string
	projects := map[string]bool{}
	for _, r := range found {
		p := common.CleanLine(r.Project, 30)
		qualified = append(qualified, ":"+word+" "+p+"/"+shown)
		projects[strings.ToLower(r.Project)] = true
	}
	sort.Strings(qualified)
	if len(projects) == len(found) {
		return "", common.Plural(len(found), "agent") + " are named " + shown + ": type " + strings.Join(qualified, " or ")
	}
	// Two of the same name in one project: a name can't tell them apart.
	if word == "close" {
		return "", common.Plural(len(found), "agent") + " are named " + shown + " in one project: put the cursor on the one you mean and type :close"
	}
	return "", common.Plural(len(found), "agent") + " are named " + shown + " in one project, and a name can't tell them apart: give one of them another name (/rename in its pane), then :restart NAME takes it"
}

// cursorOn reports whether the list's cursor is on the row with this key.
func (m *Model) cursorOn(key string) bool {
	row, ok := m.agents.CursorRow()
	return ok && row.Key == key
}
