package agentops

import (
	"context"
	"errors"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// This file is the tree side of the Claude sessions Arbor did not start
// (the finding of them is agentsview/agents_outside.go).
//
// The idea in plain words: such a session is an ordinary agent node with an
// "outside" mark. The poll says which process it is (pid and start time) and
// which conversation and folder it is in now; this file keeps the node in step,
// in place, when the conversation changes (/clear, /resume), never lets two
// nodes claim one process, and answers the keys that mean something different
// on it: u and P explain that its branch is where they work, and w stops it
// politely (after a y) so it can be resumed from Arbor later.

// outsideFoldNotice is what u and P say on an adopted node itself.
const outsideFoldNotice = "started outside Arbor: branch it with b, then fold or ship the branch"

// outsideStopWords is the question w asks on an adopted agent; the busy note,
// when there is one, goes before the y/n.
const outsideStopWords = " started outside Arbor; stop it? you can resume it from Arbor."

// ---- keeping the node in step with the poll ----

// endOutside makes a node stop being an adopted agent whose process is no longer
// the one it recorded: it releases the conversation key and the process, keeps
// nothing that could be mistaken for a live session (no resume id), and ends
// (or goes, when nothing is kept under it).
func (m *State) endOutside(n *tree.Node) {
	tracking.Unadopt(n)
	n.ClaudeID, n.LiveKey, n.ResumeID = "", "", ""
	m.dropAgentNode(n, recordKept)
}

// keepOldConversation leaves an ended line for the conversation a node just
// moved away from, so it can still be resumed, unless that conversation is
// already shown or a live session claims it.
func (m *State) keepOldConversation(n *tree.Node, oldSession string, e AgentEntry) {
	if oldSession == "" || oldSession == e.SessionID {
		return
	}
	for _, s := range m.host.AgentSessions() {
		if s.SessionID == oldSession {
			return // a live card claims it: it is not ended
		}
	}
	t := m.host.Tree()
	for _, other := range t.State().Nodes {
		if other.Type == tree.NodeAgent && other != n && other.ResumeID == oldSession {
			return
		}
	}
	rec, err := t.AddAgentNode(n.ParentID, common.CleanLine(firstNonEmpty(n.ClaudeName, n.Title), 60)+" (earlier conversation)", tree.NodeAgent, "")
	if err != nil {
		return
	}
	rec.Kept, rec.AgentRuntime, rec.ResumeID, rec.ClaudeCwd = true, tree.RuntimeClaude, oldSession, n.ClaudeCwd
	_ = t.MarkClaudeRemoved(rec.ID)
}

// followOutside copies what the poll learned onto the node: it is outside, which
// process it is and its tmux place (written by tracking.Adopt), the folder
// and conversation it is in now.
// It touches only a node that Arbor did not start (an agent Arbor started has
// its own record). It returns true when something that is saved changed.
func (m *State) followOutside(n *tree.Node, e AgentEntry) bool {
	if n.Type != tree.NodeAgent || n.Paused || n.WorktreePath != "" || (!n.Outside && n.Process.TmuxSession != "") {
		return false
	}
	if n.Outside && (n.Process.ClaudePID != e.PID || n.Process.ClaudeStart != e.ProcStart) {
		return false // never re-pointed at another process (outsideNode ends such a node)
	}
	changed := !n.Outside || n.Process.ClaudePID != e.PID || n.Process.ClaudeStart != e.ProcStart || n.ClaudeCwd != e.Cwd ||
		n.ResumeID != e.SessionID || n.Process.TmuxSession != e.TmuxSession || n.Process.TmuxPane != e.Pane || n.Process.TmuxPID != e.PanePID
	tracking.Adopt(n, tracking.AdoptedProc{PID: e.PID, Start: e.ProcStart, Session: e.TmuxSession, Pane: e.Pane, PanePID: e.PanePID})
	n.ClaudeCwd, n.ResumeID, n.OutsideBranch = e.Cwd, e.SessionID, e.Branch
	return changed
}

// claimOutside turns a node that holds, as one Arbor did not start, the very
// process this window started (the tracking rule bound the listing to it,
// and this window's start record names its pane) into that agent's own
// record: the "outside" mark and its process record go, and SyncClaudeNodes
// writes the record of an agent Arbor started on it
// (tracking.WriteProcess). It returns true when the node changed.
func (m *State) claimOutside(n *tree.Node, e AgentEntry) bool {
	if !n.Outside || e.Outside || !e.StartedHere || e.Worker || e.PID <= 1 || e.ProcStart == "" || e.TmuxName == "" ||
		n.Process.ClaudePID != e.PID || n.Process.ClaudeStart != e.ProcStart {
		return false
	}
	tracking.Unadopt(n)
	tracking.ClearProcess(n) // the record is written from the entry, next
	m.host.LogEvent("Agent " + common.Quoted(agentName(n)) + " is one Arbor started: it is no longer marked outside")
	return true
}

// ---- u and P ----

// refuseOutsideFold says the one-line reason u and P do nothing on an adopted
// node, and reports whether it did.
func (m *State) refuseOutsideFold(n *tree.Node) bool {
	if n == nil || !n.Outside {
		return false
	}
	m.host.SetNotice(outsideFoldNotice)
	return true
}

// ---- w: stop an adopted agent, resume it later ----

// outsideStopMsg is the answer of stopping an adopted agent.
type outsideStopMsg struct {
	NodeID   string
	Project  string // the project whose tree holds the node (MsgProject)
	Launched tracking.Launched
	Err      error
	Noted    string
}

// outsideResumeMsg is the answer of resuming an adopted agent that was stopped.
type outsideResumeMsg struct {
	NodeID  string
	Name    string
	Project string
	// Pane is where it runs now: session, pane and process, with the
	// process's identity (Host.Identifier).
	Pane   tracking.Pane
	Unsure string // as resumeDoneMsg's
	Err    error
	// ClaimKey is the start claim given back with this answer (startclaim.go).
	ClaimKey string
	Mark     startMark
	Held     string
	HeldOpen bool
	Left     tracking.Left
	Answer   *Answer
}

// resumable reports whether w resumes this node: an agent that was an adopted
// session, now stopped (w stopped it) or ended (an earlier conversation).
func resumable(n *tree.Node) bool {
	return n.Type == tree.NodeAgent && !n.Outside && n.WorktreePath == "" && n.ResumeID != "" && n.ClaudeCwd != "" &&
		(n.Paused || n.Status == tree.StatusKilled)
}

// askOutsideStop opens the stronger y/n question of w on an adopted agent.
func (m *State) askOutsideStop(n *tree.Node) tea.Cmd {
	if n.Status == tree.StatusKilled {
		m.host.SetNotice("That agent has ended")
		return nil
	}
	if why := m.host.OutsideStopRefusal(n); why != "" {
		m.host.SetNotice(why)
		return nil
	}
	if why := m.pauseBackgroundWhy(agentName(n), n.Process.ClaudePID); why != "" {
		m.host.SetNotice(why)
		return nil
	}
	// The question is about this process and no other: the pid and start time
	// are recorded now, and y acts on exactly this pair.
	m.stopNode, m.stopName, m.stopOutside, m.stopProject = n.ID, agentName(n), true, m.host.Project().ID
	m.stopPID, m.stopStart = n.Process.ClaudePID, n.Process.ClaudeStart
	return nil
}

// outsideStopPrompt is the question for the status bar.
func (m *State) outsideStopPrompt() string {
	q := common.Quoted(m.stopName) + outsideStopWords
	if n := m.host.Tree().Get(m.stopNode); n != nil && n.ClaudeState == "working" {
		q += " It is in the middle of a turn."
	}
	return q + " y/n"
}

// stopTimeout limits the stop (the signal, then waiting for the process to go).
const stopTimeout = 20 * time.Second

// outsideStopRun is y on that question: SIGTERM to the recorded Claude process,
// after the Agents view re-checks that it is the very process Arbor recorded.
func (m *State) outsideStopRun(n *tree.Node, pid int, start string) tea.Cmd {
	id, host, project := n.ID, m.host, m.host.Project().ID
	launched, note := launchedBy(host.LaunchOf(pid, start)), stopNote{For: stopToPause}
	tracking.NoteLaunched(&note, launched)
	noted, err := m.noteStop(n, note)
	if err != nil {
		m.host.SetNotice("Not stopped: " + agentName(n) + ": " + err.Error())
		return nil
	}
	m.host.SetNotice("Stopping " + agentName(n) + "...")
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), stopTimeout)
		defer cancel()
		return outsideStopMsg{NodeID: id, Project: project, Launched: launched, Noted: noted, Err: host.OutsideStop(ctx, pid, start)}
	}
}

func (m *State) handleOutsideStop(msg outsideStopMsg) {
	defer m.stopAnswered(msg.Noted)
	t := m.host.Tree()
	n := t.Get(msg.NodeID)
	if n == nil {
		return
	}
	name := agentName(n)
	if msg.Err != nil {
		m.host.SetNotice("Not stopped: " + name + ": " + common.CleanLine(msg.Err.Error(), 160) + "; nothing else was touched")
		m.host.LogEvent("Agent " + common.Quoted(name) + ": stop refused (" + common.CleanLine(msg.Err.Error(), 100) + ")")
		return
	}
	// The process ended; its pane and shell are the owner's and stay. The node
	// is now a stopped agent that w resumes the way Arbor starts agents.
	m.pauseOutside(n, n.Process.TmuxSession, msg.Launched)
	lost := tracking.LostWords(n.LaunchLost)
	if lost != "" {
		lost = ", " + lost
	}
	m.host.Persist()
	m.host.LogEvent("Agent " + common.Quoted(name) + " stopped (it was started outside Arbor); its session " + shortID(n.ResumeID) + " can be resumed" + lost)
	m.host.SetNotice("Stopped " + name + ": only its Claude process ended, your terminal is as it was. w resumes it" + lost)
}

// startOutsideResume is w on a stopped adopted agent: start it again, continuing
// its own conversation, in the folder it worked in.
func (m *State) startOutsideResume(n *tree.Node) tea.Cmd {
	if k := programs.ByRuntime(n.AgentRuntime); !k.Learns(programs.ConversationListed) {
		m.refuse(Outcome{Kind: NotBack, Name: agentName(n), Reason: "Arbor starts only Claude Code this way, and this is a " + k.Name + " agent, so nothing was started"})
		return nil
	}
	id, dir, name, host, nodeID, project := n.ResumeID, n.ClaudeCwd, agentName(n), m.host, n.ID, m.host.Project().ID
	// The start claim (startclaim.go), until handleOutsideResume has written
	// the answer. This resume opens no pane, so the claim is also what keeps
	// a second w here from starting it again meanwhile.
	key := startClaimKey(n, project)
	if claim := m.claimStart(key, name); claim.Kind != NoOutcome {
		m.refuse(claim)
		return nil
	}
	identify, runs, panes, held := m.host.Identifier(), m.conversationHeld(), m.host.PaneReader(), n.Process.TmuxSession
	left := m.leftOutIn(n, name, id, dir)
	m.host.SetNotice("Resuming " + name + "... (checking that no other Claude has its conversation)" + left.Words())
	launched, answer, mark := tracking.LaunchedOf(n), m.asked, markOf(n)
	job := m.trackStart(key, name, func() tea.Msg {
		ctx, cancel := context.WithTimeout(tracking.StartAgainContext(tracking.WithLaunched(context.Background(), launched), left), 3*foldTimeout)
		defer cancel()
		out := outsideResumeMsg{NodeID: nodeID, Name: name, Project: project, ClaimKey: key, Mark: mark, Held: held, Left: left, Answer: answer}
		if err := runs(id, dir); err != nil {
			out.Err = err
			return out
		}
		out.Pane.Session, out.Pane.ID, out.Pane.First.PID, out.Err = host.ResumeAgent(ctx, tree.RuntimeClaude, id, dir, name, false) // Arbor did not start it: never skip
		if out.Err == nil && held != "" && out.Pane.Session != held {
			out.HeldOpen = sessionOpen(ctx, panes, held)
		}
		if out.Err == nil && out.Pane.First.PID > 1 {
			out.Pane.First.Start, out.Pane.Server = identify(ctx, out.Pane.First.PID)
			why, unsure := resumeEndedAtOnce(ctx, identify, out.Pane.First.PID, out.Pane.First.Start, startedGone(host))
			if why != "" {
				out.Err = tmuxdesk.NothingStarted(errors.New(why))
			}
			out.Unsure = unsure
		}
		return out
	})
	return job.cmd()
}

func sessionOpen(ctx context.Context, panes func(context.Context) ([]TmuxPane, error), session string) bool {
	list, err := panes(ctx)
	if err != nil {
		return false
	}
	for _, p := range list {
		if p.Session == session {
			return true
		}
	}
	return false
}

func resumedWhere(held, session string, heldOpen bool) string {
	switch {
	case session == "" || session == held:
		return ""
	case heldOpen:
		return ". It runs in tmux session " + common.CleanLine(session, 40) + "; " + common.CleanLine(held, 40) + " is still open, and Arbor leaves it alone"
	}
	return ". It runs in tmux session " + common.CleanLine(session, 40)
}

func (m *State) handleOutsideResume(msg outsideResumeMsg) {
	defer m.releaseStart(msg.ClaimKey) // after the answer is written, under the project's lock (startclaim.go)
	t := m.host.Tree()
	n := m.recordStillAt(msg.Mark, resumable)
	if n == nil {
		if msg.Err != nil {
			m.tellNotResumedUnrecorded(msg.Answer, msg.Name, msg.Err, "")
			return
		}
		m.tellResumedUnrecorded(msg.Answer, msg.Name, msg.Pane, false, msg.Unsure)
		return
	}
	name := agentName(n)
	if msg.Err != nil {
		m.tell(msg.Answer, startOutcome(notResumedLead, name, msg.Err, 400, "", ". It stays stopped").recordAt(msg.NodeID, n))
		return
	}
	if n.Status == tree.StatusKilled {
		_ = t.ReviveAgent(n.ID)
	}
	n.Paused = false
	lost := msg.Left.Words()
	n.SkipPermissions = n.SkipPermissions && !msg.Left.Barred
	tracking.WriteProcess(n, tracking.Written{Pane: msg.Pane, At: time.Now()}) // a new process
	if msg.Pane.Session != "" {
		// Like any agent Arbor starts: known by its tmux name until the poll
		// lists it. Its id stays, so the node is still saved if the project is
		// switched before then (restore.go).
		startedAs(n, msg.Pane.Session)
		noteResumed(m.host, n, name, "", n.ClaudeCwd, msg.Pane)
	}
	_ = t.SetClaudeState(n.ID, "", tree.StatusIdle)
	m.host.Persist()
	m.host.LogEvent("Agent " + common.Quoted(name) + " resumed in " + n.ClaudeCwd + lost)
	kind, note := CameBack, lost+resumedWhere(msg.Held, msg.Pane.Session, msg.HeldOpen)
	if msg.Unsure != "" {
		kind = CameBackUnsure
		note += ". " + msg.Unsure
	}
	m.tell(msg.Answer, cameBack(kind, name, " in "+homeShort(n.ClaudeCwd)+", continuing its own conversation"+note+msg.Left.WayOut(name)))
}

// outsideStopKey is the y/n answer of the stronger question; it returns the
// command, and whether it handled the key.
func (m *State) outsideStopKey(msg tea.KeyMsg, node string) (tea.Cmd, bool) {
	if !m.stopOutside {
		return nil, false
	}
	m.stopOutside = false
	pid, start := m.stopPID, m.stopStart
	m.stopPID, m.stopStart = 0, ""
	n := m.host.Tree().Get(node)
	if msg.String() != "y" || n == nil || m.host.CursorNode().ID != node || !n.Outside {
		m.host.SetNotice("Not stopped")
		return nil, true
	}
	if n.Process.ClaudePID != pid || n.Process.ClaudeStart != start || pid <= 1 {
		m.host.SetNotice("Not stopped: that agent is a different process now than the one asked about")
		return nil, true
	}
	if why := m.pauseBackgroundWhy(agentName(n), pid); why != "" {
		m.host.SetNotice(why)
		return nil, true
	}
	return m.outsideStopRun(n, pid, start), true
}
