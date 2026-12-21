package agentsview

import (
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// SetMCPRecords gives the Agents view the records of the lists a poll would
// have read for these Claude agents (session id to fingerprint), and works
// out what each would get now, as a poll does (tests of other packages,
// which run no poll).
func (m *State) SetMCPRecords(prints map[string]string) {
	recs := map[string]tmuxdesk.MCPRecord{}
	tools := map[string]string{}
	for id, p := range prints {
		recs[id] = tmuxdesk.MCPRecord{Print: p}
		tools[id] = "1"
	}
	m.agents.MCPPrints = recs
	m.mcpOld.look = lookMCPNow(m.host.Workspace(), m.agents.Sessions, tmuxResult{MCP: recs, MCPTools: tools})
}

// TellMCP runs what each poll says in the status bar about MCP lists: the
// agents with an old list, and a sign-in a server may need.
func (m *State) TellMCP() { m.tellMCPOld() }
