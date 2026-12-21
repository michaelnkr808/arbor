package app

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

const mcpSignInOpenWait = 5 * time.Second

type mcpSignInOpenedMsg struct{ notice string }

// mcpSignInKey is S after the status bar said a server may need a sign-in
// (agentsview mcp_signin.go) and while that notice is still showing: it opens
// the program's own login for it in a pane beside Arbor, which closes when
// the login ends, so Arbor keeps running meanwhile. The work (finding the
// program, writing a helper file, asking tmux for the pane) runs in a
// command; what to tell the person comes back as mcpSignInOpenedMsg. With no
// offer pending S keeps its other meaning (an agent's label).
func (m *Model) mcpSignInKey() (tea.Cmd, bool) {
	plan, ok := m.agents.TakeMCPSignIn()
	if !ok {
		return nil, false
	}
	agents := &m.agents
	return func() tea.Msg {
		run := agents.MCPSignInRun(plan)
		if run.Say != "" {
			return mcpSignInOpenedMsg{notice: run.Say}
		}
		ctx, cancel := context.WithTimeout(context.Background(), mcpSignInOpenWait)
		defer cancel()
		return mcpSignInOpenedMsg{notice: agents.OpenSignIn(ctx, run)}
	}, true
}
