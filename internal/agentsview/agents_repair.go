package agentsview

import (
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// This file finds, for a record a restart left stale, the process its agent
// runs as now (docs/reference/agents.md, "A record left behind"; the Tree's
// part is agentops/restore.go repairStale).
//
// The idea in plain words: when an agent Arbor started was started again
// without its record following it, its node still names the old pane and
// process, so every check that compares the two refuses it. Arbor may point
// the record at the new process only when that process provably is the agent:
// the one live Claude process in its conversation, in its folder, in the
// agent's own tmux session, started with this project's prompt file for it
// (or, with no prompt file, with the agent's --name in a session Arbor tagged
// with this project). The search runs in the poll's own goroutine, since it
// reads command lines and runs ps, and a candidate that was refused is not
// read again for a while unless it changes.

// repairRetry is how long a refused candidate (the same node, recorded
// process and candidate process) is left alone before it is read again.
var repairRetry = 5 * time.Minute

// staleNode is what the search needs of one agent node Arbor started, read
// on the screen thread before the poll.
type staleNode struct {
	ID, ProjectID  string
	ResumeID       string
	Dir            string // the folder it works in
	Session, Title string // its tmux session and its title, for --name
	Asked          string // the name it was asked to start under (tree.Node.AskedName), for --name
	PID            int    // the recorded process
	Start          string // its recorded start time, "" when none
	Prompts        string // this project's prompts folder, "" when unknown
	Flags          string // the owner's extra flags it was started with (tree.Node.AgentFlags)
}

// repairFound is one record's new process, with what the record said when the
// poll looked (RestartedProcessOf answers only while it still says so).
type repairFound struct {
	Process   LiveProcess
	ProjectID string
	ResumeID  string
	OldPID    int
}

// repairInput is everything the search reads, copied for the poll.
type repairInput struct {
	nodes []staleNode
	home  string
	ps    claudecode.ProcStartFunc        // nil means the real one
	argv  func(pid int) ([]string, error) // nil means the real one
	tried map[string]time.Time
}

// repairSetup copies, on the screen thread, the stale-record candidates of
// every listed project and what the search needs.
func (m *State) repairSetup() repairInput {
	in := repairInput{home: m.host.UserHome(), argv: m.agents.launchArgv, tried: map[string]time.Time{}}
	_, in.ps = m.cardOps()
	for k, v := range m.agents.restore.tried {
		in.tried[k] = v
	}
	for _, p := range m.host.ProjectTrees() {
		in.nodes = append(in.nodes, m.staleNodes(p)...)
	}
	return in
}

// staleNodes are the stale-record candidates of one project's tree.
func (m *State) staleNodes(p ProjectTree) []staleNode {
	project := p.ID
	prompts := ""
	if project != "" {
		prompts = filepath.Join(filepath.Dir(m.host.Workspace().SessionPath(project)), "prompts")
	}
	var nodes []staleNode
	for _, n := range p.Tree.State().Nodes {
		switch {
		case !tracking.BindsByProcess(n) || n.Outside || !programs.ByRuntime(n.AgentRuntime).Allows(programs.BringBack):
		case n.Status == tree.StatusFolded || n.Status == tree.StatusKilled:
		case n.Paused || n.EndedByYou || n.StoppedByRestart:
		case n.Process.TmuxSession == "" || n.Process.TmuxPID <= 1 || n.ResumeID == "":
		default:
			dir := n.ClaudeCwd
			if dir == "" {
				dir = n.WorktreePath
			}
			nodes = append(nodes, staleNode{ID: n.ID, ProjectID: project, ResumeID: n.ResumeID, Dir: dir,
				Session: n.Process.TmuxSession, Title: n.ClaudeTitle, PID: n.Process.TmuxPID, Start: n.Process.ClaudeStart, Prompts: prompts, Flags: n.AgentFlags, Asked: n.AskedName})
		}
	}
	return nodes
}

// repairKey is what a found process is kept under: node ids repeat across
// projects, so the project is part of it.
func repairKey(projectID, nodeID string) string { return projectID + "|" + nodeID }

// findRestarted runs in the poll's goroutine, after a tmux read that worked:
// for each node whose recorded process this poll read as gone, the one live
// process its agent runs as now, if there is one that passes every check. It
// also returns the refused candidates, with when they were checked (kept
// until repairRetry has passed).
func findRestarted(in repairInput, cards map[int]claudecode.Card, sessions []claudecode.Session, tm tmuxResult,
	pidStarts map[int]string, asked map[int]bool, now time.Time) (map[string]repairFound, map[string]time.Time) {
	found := map[string]repairFound{}
	tried := map[string]time.Time{}
	ps := in.ps
	if ps == nil {
		ps = claudecode.PSStart
	}
	argv := in.argv
	if argv == nil {
		argv = readArgv
	}
	for _, n := range in.nodes {
		if !recordGone(n, pidStarts, asked) {
			continue
		}
		c, listID, ok := oneCandidate(in.home, n, cards, sessions, tm)
		if !ok {
			continue
		}
		key := n.ProjectID + "|" + n.ID + "|" + strconv.Itoa(n.PID) + "|" + strconv.Itoa(c.PID) + "|" + c.ProcStart
		if at, seen := in.tried[key]; seen && now.Sub(at) < repairRetry {
			tried[key] = at // refused a moment ago: not read again yet
			continue
		}
		if whole := tm.Flags[listID]; tracking.KeptOf(n.Flags, whole) {
			n.Flags = whole
		}
		if !c.IsLive(ps) || !launchedForAgent(n, argv, c.PID, tm.Projects[listID]) || !c.IsLive(ps) {
			tried[key] = now
			continue
		}
		found[repairKey(n.ProjectID, n.ID)] = repairFound{ProjectID: n.ProjectID, ResumeID: n.ResumeID, OldPID: n.PID,
			Process: LiveProcess{Session: tm.Names[listID], Pane: tm.Panes[listID], PID: c.PID, Start: c.ProcStart}}
	}
	return found, tried
}

// recordGone reports whether this poll read the recorded process cleanly and
// it is gone (no process with its pid, or one with another start time), the
// rule ProcessGone keeps.
func recordGone(n staleNode, pidStarts map[int]string, asked map[int]bool) bool {
	if !asked[n.PID] {
		return false
	}
	running, ok := pidStarts[n.PID]
	switch {
	case !ok || running == "":
		return true
	case n.Start == "":
		return false
	}
	return !claudecode.SameProcess(n.PID, n.Start, claudecode.FromTable(pidStarts))
}

// oneCandidate is the one live process that may be the node's agent, before
// its command line is read: the only live card (of any kind) in the node's
// conversation or the one it went on as by a /clear; an interactive card in
// the node's folder; listed once; in a tmux pane that its card names; and in
// the tmux session its card says it started in, which is not Arbor's own
// (a pane shown beside another Arbor window is in that window's session and
// is refused: its home can't be proven).
func oneCandidate(home string, n staleNode, cards map[int]claudecode.Card, sessions []claudecode.Session, tm tmuxResult) (claudecode.Card, string, bool) {
	var none claudecode.Card
	if n.Dir == "" || !filepath.IsAbs(n.Dir) || n.ResumeID == "" {
		return none, "", false
	}
	convs := map[string]bool{n.ResumeID: true}
	if sdir := claudeSessionDir(home, n.Dir); sdir != "" {
		convs[latestConversation(sdir, n.ResumeID)] = true
	}
	var in []claudecode.Card
	for _, c := range cards {
		if convs[c.SessionID] {
			in = append(in, c)
		}
	}
	if len(in) != 1 {
		return none, "", false // none, or two processes in the conversation: ambiguous
	}
	c := in[0]
	if !c.Interactive() || c.PID <= 1 || c.ProcStart == "" || !sameDir(c.Cwd, n.Dir) {
		return none, "", false
	}
	listID := ""
	for _, s := range sessions {
		if s.PID == c.PID {
			if listID != "" {
				return none, "", false
			}
			listID = s.ID
		}
	}
	name, pane := tm.Names[listID], tm.Panes[listID]
	cardSession, _, _ := strings.Cut(c.Tmux, ":")
	switch {
	case listID == "" || name == "" || pane == "":
		return none, "", false // not in a pane of Arbor's tmux server
	case c.PaneID() == "" || c.PaneID() != pane:
		return none, "", false // the card names no pane, or another one
	case cardSession == "" || cardSession != name || name == tm.Own:
		return none, "", false // not in the session it started in, or in Arbor's own
	}
	return c, listID, true
}

// launchedForAgent reads the command line of pid and reports whether Arbor
// would have produced it for this agent: a prompt file must be in this
// project's prompts folder (Arbor writes one there for each agent it starts;
// a prompt file anywhere else always refuses); with no prompt file, its
// --name must be the agent's (relaunchNamed) and its tmux session must
// carry this project's tag (@arbor-project, which Arbor sets on the sessions
// it starts).
func launchedForAgent(n staleNode, argv func(int) ([]string, error), pid int, sessionProject string) bool {
	args, err := argv(pid)
	if err != nil || len(args) == 0 {
		return false
	}
	l, why := ParseLaunchWithout(args, n.Flags) // the owner's extra flags are not Arbor's to check
	if why != "" {
		return false
	}
	if l.PromptFile != "" {
		return n.Prompts != "" && filepath.Dir(filepath.Clean(l.PromptFile)) == n.Prompts
	}
	if sessionProject == "" || sessionProject != n.ProjectID {
		return false
	}
	for i := 0; i+1 < len(l.Args); i++ {
		if l.Args[i] != "--name" {
			continue
		}
		if relaunchNamed(n, l.Args[i+1]) {
			return true
		}
	}
	return false
}

// relaunchNamed reports whether a --name is the agent's: its title, its tmux
// session's name, or the name it was asked to start under when the session
// has that name with a clash suffix (never a name cut by its shape: "arb" is
// not the --name of an agent asked to start as "arb-97").
func relaunchNamed(n staleNode, name string) bool {
	return name != "" && (name == n.Title || name == n.Session || name == tmuxdesk.ClashPlainName(n.Session, n.Asked))
}
