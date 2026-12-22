package agentsview

import (
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

type programStartHost interface {
	CheckAgentStartOn(role, program string) (tmuxdesk.StartOptions, string)
	ResolveAgentStartOn(role, program string) (tmuxdesk.StartOptions, string)
}

func (m *State) checkRoleOn(role, program string) (tmuxdesk.StartOptions, string) {
	if h, ok := m.host.(programStartHost); ok && program != "" {
		return h.CheckAgentStartOn(role, program)
	}
	return m.host.CheckAgentStart(role)
}

func (m *State) resolveRoleOn(role, program string) (tmuxdesk.StartOptions, string) {
	if h, ok := m.host.(programStartHost); ok && program != "" {
		return h.ResolveAgentStartOn(role, program)
	}
	return m.host.ResolveAgentStart(role)
}
