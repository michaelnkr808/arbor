package agentsview

import (
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// paneMCP is what a start recorded on a pane about the MCP list it handed
// its agent, with the folder tmux started the pane in (for the project of an
// agent whose record names none).
type paneMCP struct {
	Rec   tmuxdesk.MCPRecord
	Tools string
	Dir   string
}

// paneMCPOf picks the records out of the pane list, by the name of each
// pane's tmux session. Of two panes in one session the one with the lower
// pane id counts.
func paneMCPOf(owners map[int]tmuxdesk.PaneOwner) map[string]paneMCP {
	out := map[string]paneMCP{}
	pane := map[string]string{}
	for _, o := range owners {
		if o.MCP.Print == "" || o.Session == "" {
			continue
		}
		if had, ok := pane[o.Session]; ok && !paneBefore(o.PaneID, had) {
			continue
		}
		pane[o.Session] = o.PaneID
		out[o.Session] = paneMCP{Rec: o.MCP, Tools: o.MCPTools, Dir: o.StartPath}
	}
	return out
}

func paneBefore(a, b string) bool {
	if len(a) != len(b) {
		return len(a) < len(b)
	}
	return a < b
}
