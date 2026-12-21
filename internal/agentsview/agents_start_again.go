package agentsview

import (
	"context"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func (m *State) StartAgainRefusal(n *tree.Node) string {
	if n == nil || !programs.ByRuntime(n.AgentRuntime).IsOpenCode() || n.AgentModel == "" && n.AgentRole == "" || m.desk == nil {
		return ""
	}
	if err := m.desk.OpenCodeSettingsProblem(context.Background()); err != nil {
		return err.Error()
	}
	return ""
}
