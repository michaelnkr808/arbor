package agentsview

import (
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// State is everything the Agents view keeps. Its zero value is "nothing loaded
// yet"; the shell calls Start, and EnableClaude and EnableDesk when the
// programs exist.
type State struct {
	host Host
	// keySeq is how many keys the host has had (SetKeySeq, agents_branch.go).
	keySeq    int
	keyPasted bool
	// claude is nil until EnableClaude gives it one; then nothing talks to the claude program.
	claude *claudecode.Client
	agents agentsState
	// notes are the start notes for the log (agents_startnotes.go).
	notes  startNotes
	starts startBook
	// roles remembers, by tmux session name, the identity each agent Arbor
	// started was started with (agents_lead.go). The mutex is there because a
	// resume reads it from a command goroutine.
	roles roleBook
	// desk runs tmux for the Agents view (agents_desk.go); nil until EnableDesk.
	desk *tmuxdesk.Desk
	// sidebar shows an agent's pane beside Arbor (live.go); nil until EnableDesk.
	sidebar liveSidebar
	// notify is the bell and macOS notifications (notify.go).
	notify notifyState
	// hooks are the person's event hooks (hooks.go).
	hooks hooksState
	// mcp is what the MCP list has put in the status bar (mcp.go).
	mcp         mcpNotice
	helperNotes []heldNote
	// mcpOld is what the polls worked out about agents with an old MCP list
	// (mcp_old.go).
	mcpOld mcpOldState
	// onAgentEvents are told what happened to the agents after each poll
	// (the fan-out in notify.go).
	onAgentEvents []common.AgentListener
	// history is the agent history and the Recent group (agents_history.go).
	history historyState
	// labels are the agent letters (agents_labels.go).
	labels labelState
	// crewReader reads the leads' workers from Claude Code's files; made on
	// the first poll (agents_crew.go).
	crewReader *crew.Reader
	// readOnly is set by NewHeadless (headless.go, `arbor report`): the poll
	// may read but never write. loadFilings then reads agent_projects.json
	// without pruning it, and writeRecord queues no history record.
	readOnly bool
	// machines are the other computers' agents (agents_machines.go).
	machines machinesState
	// viewers are the other computers' agents opened beside Arbor
	// (agents_viewer.go).
	viewers viewersState
	// team is the team files and their descriptions (agents_team.go).
	team teamState
}
