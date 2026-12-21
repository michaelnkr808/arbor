package agentsview

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file connects Arbor's MCP list (workspace mcp.go) to the agents it
// starts (tmuxdesk mcp.go), and says what is wrong with the list.
//
// The idea in plain words: tmuxdesk asks, for each Claude start, which file
// of servers to name. The answer depends on the agent's project, which the
// start may know (its project id) or not (then its folder says, as for every
// other per-project choice). A list Arbor refuses, or a file it can't write,
// never stops the start: the agent starts without Arbor's servers, and the
// status bar says why.

// mcpStartProblem is the last reason a start got no servers because the file
// for it could not be written ("" for none). Starts run on their own
// goroutines; the poll shows it.
var mcpStartProblem struct {
	sync.Mutex
	text string
	// notes are what a start's load did about mcp.json (it made the file
	// private), waiting to be shown once.
	notes []string
}

// MCPHook is tmuxdesk.MCPConfigFor for the agents of this Arbor home.
func MCPHook(ws *workspace.Workspace) func(projectID, dir string) string {
	return func(projectID, dir string) string {
		if projectID == "" && dir != "" {
			if p, ok, err := projectForDir(ws, dir); err == nil && ok {
				projectID = p.ID
			}
		}
		path, notes, err := ws.MCPConfigFileFor(projectID)
		mcpStartProblem.Lock()
		mcpStartProblem.text = ""
		if err != nil {
			mcpStartProblem.text = err.Error()
		}
		mcpStartProblem.notes = append(mcpStartProblem.notes, notes...)
		mcpStartProblem.Unlock()
		return path
	}
}

// mcpNotice is what checkMCP has put in the status bar.
type mcpNotice struct {
	// problems is the problems' text last shown ("" for none).
	problems string
	// set is the exact text last given to the status bar.
	set string
	// notes are notes (the list was made private) not yet seen: each is
	// shown until it has stayed in the status bar for a whole poll (another
	// notice, such as a start's, can replace it at once), at most
	// mcpNoteTries times.
	notes   []string
	noteOut bool
	tries   int
}

const mcpNoteTries = 3

// checkMCP puts the MCP list's problems in the status bar while they last,
// once for each new set of them, and clears its own notice once they are
// fixed; and each note of what Arbor did about the file, once. Only where
// Arbor hands servers to agents (the screen, not arbor list or report, which
// only read).
func (m *State) checkMCP() {
	if tmuxdesk.MCPConfigFor == nil || m.host.Workspace() == nil {
		return
	}
	cfg := m.host.Workspace().LoadMCP()
	var parts []string
	if cfg.Refused != "" {
		parts = append(parts, cfg.Refused)
	}
	switch n := len(cfg.LeftOut); {
	case n == 1:
		parts = append(parts, "1 server of mcp.json is left out")
	case n > 1:
		parts = append(parts, fmt.Sprintf("%d servers of mcp.json are left out", n))
	}
	if cfg.Managed != "" && len(cfg.Servers) > 0 {
		parts = append(parts, "a managed-mcp.json is in place ("+cfg.Managed+"): Claude Code takes no other servers then, so Arbor passes none of mcp.json's")
	}
	mcpStartProblem.Lock()
	notes := append(append([]string{}, cfg.Notes...), mcpStartProblem.notes...)
	notes = append(notes, tmuxdesk.TakeMCPNotes()...)
	mcpStartProblem.notes = nil
	if mcpStartProblem.text != "" {
		parts = append(parts, mcpStartProblem.text)
	}
	mcpStartProblem.Unlock()
	problems := strings.Join(parts, "; ")
	n := &m.mcp
	for _, note := range notes {
		if !slices.Contains(n.notes, note) {
			n.notes = append(n.notes, note)
			n.tries = 0
		}
	}
	if len(n.notes) > 0 && n.noteOut && m.host.Notice() == n.set {
		n.notes, n.noteOut = nil, false // it stayed a whole poll: seen
	}
	if len(n.notes) > 0 {
		if n.tries >= mcpNoteTries {
			n.notes, n.noteOut = nil, false
		} else {
			if !n.noteOut || m.host.Notice() != n.set {
				n.tries++
				n.noteOut = true
				n.problems = problems
				m.setMCPNotice(strings.Join(append(append([]string{}, n.notes...), parts...), "; "))
			}
			return
		}
	}
	if problems == n.problems {
		return
	}
	n.problems = problems
	switch {
	case problems != "":
		m.setMCPNotice(problems)
	case n.set != "" && m.host.Notice() == n.set:
		m.host.SetNotice("") // fixed: take the old problem off the bar
		n.set = ""
	}
}

// setMCPNotice shows text in the status bar, pointing to arbor mcp once.
func (m *State) setMCPNotice(text string) {
	text = common.CleanLine(text, 300) + " (arbor mcp says more)"
	m.mcp.set = text
	m.host.SetNotice(text)
}

// PruneMCP removes the files of servers Arbor handed out that nothing needs
// any more (workspace PruneMCPFiles): a file a running process names, by its
// path or its fingerprint (the launcher of a server Arbor handed in another
// program's form), or whose fingerprint a live agent's pane records
// (tmuxdesk.MCPOption: an agent may start a server later), is kept. When the
// process list or the panes can't be read, nothing is removed.
func PruneMCP(ctx context.Context, ws *workspace.Workspace) {
	if ctx.Err() != nil {
		return
	}
	commands, err := processCommands()
	if err != nil || len(commands) == 0 {
		return
	}
	recorded, err := paneMCPPrints(ctx)
	if err != nil {
		return
	}
	ws.PruneMCPFiles(func(path string) bool {
		print := tmuxdesk.MCPPrintOfPath(path)
		if print != "" && recorded[print] {
			return true
		}
		for _, c := range commands {
			if strings.Contains(c, path) || print != "" && strings.Contains(c, print) {
				return true
			}
		}
		return false
	}, time.Now())
}

// processCommands is every process's command line (the code base's one
// process table, claudecode.ProcessCommands), kept swappable for tests.
var processCommands = claudecode.ProcessCommands

var paneMCPPrints = func(ctx context.Context) (map[string]bool, error) {
	d := tmuxdesk.New()
	if !d.Available() {
		return nil, nil
	}
	owners, err := d.PaneOwnerInfo(ctx)
	if err != nil {
		return nil, err
	}
	prints := map[string]bool{}
	for _, o := range owners {
		if o.MCP.Print != "" && o.MCP.Print != tmuxdesk.MCPNone {
			prints[o.MCP.Print] = true
		}
	}
	return prints, nil
}
