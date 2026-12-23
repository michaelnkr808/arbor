package agentsview

import (
	"sort"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func (m *State) passProjects() []string {
	var ids []string
	for id := range m.agents.Projects {
		if id != "" && id != workspace.PersonalID {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

func readPasses(ws *workspace.Workspace, projects []string) map[string][]workspace.Delivered {
	out := map[string][]workspace.Delivered{}
	for _, id := range projects {
		if passes, err := ws.ReadDelivered(id); err == nil {
			out[id] = passes
		}
	}
	return out
}

func (m *State) takePasses(read map[string][]workspace.Delivered) {
	h := &m.agents.Answer.Held
	if h.Passes == nil {
		h.Passes = map[string][]workspace.Delivered{}
	}
	for id, passes := range read {
		h.Passes[id] = passes
	}
}

func (m *State) recordPass(msg heldMsg) tea.Cmd {
	ws := m.host.Workspace()
	if ws == nil || msg.kind != heldTried || !msg.sent || msg.pass.ID == "" {
		return nil
	}
	project, pass := msg.passIn, msg.pass
	return func() tea.Msg {
		passes, err := ws.RecordDelivered(project, pass)
		if err != nil {
			return heldMsg{kind: heldPassed}
		}
		return heldMsg{kind: heldPassed, passes: map[string][]workspace.Delivered{project: passes}}
	}
}

func (m *State) passesOf(r Row) []tokens.Handoff {
	if r.TmuxName == "" || r.Remote != nil {
		return nil
	}
	var out []tokens.Handoff
	for _, d := range m.agents.Answer.Held.Passes[r.ProjectID] {
		from, to := workspace.SameAgentName(d.From, r.TmuxName), workspace.SameAgentName(d.To, r.TmuxName)
		switch {
		case from == to:
		case from:
			out = append(out, tokens.Handoff{ID: d.ID, Out: true, Other: d.To, At: d.At})
		default:
			out = append(out, tokens.Handoff{ID: d.ID, Other: d.From, At: d.At})
		}
	}
	return out
}
