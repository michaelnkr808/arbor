// Package tree is the store of a project's agent links: which agents Arbor
// knows, how they hang together, their worktrees, and what a fold or a restore
// needs to know about them. A Manager enforces the rules for changing it, and
// Save and Load keep it in the project's session.json. It began as the tree of
// Arbor's own chats, which are gone; Load drops what is left of them in older
// files (see Load). It uses only the standard library.
package tree

// NodeType says what kind of node a node is.
type NodeType string

// The kinds of node.
const (
	NodeRoot NodeType = "root"
	// NodeAgent is a link to an agent that runs outside Arbor (a Claude Code
	// or Codex agent in tmux). It is a live mirror: its
	// state follows the agent (see Manager.SetClaudeState) and is never final
	// until the agent is gone. Only the link is saved (see Save).
	NodeAgent NodeType = "agent_link"
	// NodeCrewWorker is one subagent of a Claude Code lead, shown under the
	// lead's node. It lives in memory only: it is read from the lead's files
	// on every poll and is never saved.
	NodeCrewWorker NodeType = "crew_worker"
	// NodeReview is a review of a worker's branch, shown under that worker
	// while it runs or its findings are on screen. Memory only.
	NodeReview NodeType = "agent_review"
)

// The kinds of agent that BranchInfo tells apart.
const (
	// BranchAgent is an agent branch: a NodeAgent link whose agent
	// runs in its own worktree and forked the parent's conversation. It is the
	// only value Node.BranchKind keeps.
	BranchAgent = "agent_branch"
	// KindOutsideAgent is what BranchInfo calls a Claude session Arbor did not
	// start and found running in tmux; see Node.Outside.
	KindOutsideAgent = "outside_agent"
	// KindWorktreeAgent is what BranchInfo calls a top-level agent started "in a
	// new worktree" from the c picker; its BranchKind stays empty.
	KindWorktreeAgent = "worktree_agent"
)

// The runtimes an agent link can have. An empty runtime means Claude.
const (
	RuntimeClaude = "claude"
	RuntimeCodex  = "codex"
)

// IsAgent reports whether the type is one of the live mirrors of something
// that runs outside Arbor: an agent, a crew worker or a review.
func (t NodeType) IsAgent() bool {
	return t == NodeAgent || t == NodeCrewWorker || t == NodeReview
}

// IsLive reports whether the type exists only in memory: it is rebuilt from
// each poll, so Save leaves it out.
func (t NodeType) IsLive() bool {
	return t == NodeCrewWorker || t == NodeReview || t == NodeFinishedGroup || t == NodeWorkersGroup
}

// NodeStatus is where a node is in its life cycle.
type NodeStatus string

// The possible node states. Folded, Completed and Killed are final. An agent
// is Idle, Running or Waiting (it needs you) while it lives, Killed once it has
// ended and Folded once a fold merged it into its parent.
const (
	StatusIdle      NodeStatus = "idle"
	StatusRunning   NodeStatus = "running"
	StatusWaiting   NodeStatus = "waiting"
	StatusFolded    NodeStatus = "folded"
	StatusCompleted NodeStatus = "completed"
	StatusKilled    NodeStatus = "killed"
)

// Node is one node in the tree: the root or an agent.
type Node struct {
	ID       string     `json:"id"`
	ParentID string     `json:"parent_id"` // Empty for root
	Title    string     `json:"title"`
	Type     NodeType   `json:"type"`
	Status   NodeStatus `json:"status"`

	// Summary is a folded agent branch's fold summary (see FoldAgent).
	Summary string `json:"summary,omitempty"`

	// The fields below are only used by agent nodes. ClaudeID is the agent's
	// id (a Claude Code session's short id; a Codex agent's tmux session
	// name), ClaudeName its name, ClaudeWorktree the worktree name Arbor gave
	// a session it started, AgentRuntime which program it is ("claude" or
	// "codex"), and ClaudeState the last state seen in a poll ("working",
	// "needs-you", "idle", "done", "failed", "stopped"). They are plain
	// strings so this package needs no knowledge of Claude Code.
	//
	// The link is ClaudeID, ClaudeName, ClaudeWorktree and AgentRuntime; it is
	// all that is saved. ClaudeState is a mirror of the last poll and is not
	// saved (see Save).
	ClaudeID       string `json:"claude_id,omitempty"`
	ClaudeName     string `json:"claude_name,omitempty"`
	ClaudeWorktree string `json:"claude_worktree,omitempty"`
	ClaudeState    string `json:"claude_state,omitempty"`
	AgentRuntime   string `json:"agent_runtime,omitempty"`

	// Kept says the link stays in the tree (and in the saved session) after
	// its agent has ended: it was started from Arbor. A plain
	// mirror of an agent Arbor only found is dropped once the agent is gone.
	Kept bool `json:"kept,omitempty"`

	// LiveKey is the Agents view's row key for this agent ("claude:<id>",
	// "codex:<name>", "worker:<lead>:<id>"). It is memory only: the Tree
	// sync fills it in, and uses it to match nodes to rows.
	LiveKey string `json:"-"`

	// BranchKind says what kind of agent with a worktree this is (BranchAgent
	// for an agent branch). Only BranchAgent is saved.
	BranchKind string `json:"branch_kind,omitempty"`

	// Worktree fields of an agent link, all omitted when empty so
	// old files load unchanged. WorktreePath is the Arbor-owned worktree the
	// agent works in, WorktreeBranch its arbor/<slug> branch, BaseBranch the
	// branch the project folder was on when it started, ForkPoint the commit it
	// started from (the snapshot), ParentAgentID the node id of the agent it was
	// branched from, and Paused says it is paused (its worktree may be gone).
	WorktreePath   string `json:"worktree_path,omitempty"`
	WorktreeBranch string `json:"worktree_branch,omitempty"`
	BaseBranch     string `json:"base_branch,omitempty"`
	ForkPoint      string `json:"fork_point,omitempty"`
	ParentAgentID  string `json:"parent_agent,omitempty"`
	Paused         bool   `json:"paused,omitempty"`
	// ResumeID is the id the agent's own program knows its session by (a Claude
	// session id, a Codex thread id), saved when it is paused so resume can
	// continue that very session. It is not the row id the poll uses. Omitted
	// when empty.
	ResumeID string `json:"resume_id,omitempty"`
	// ResumeSince, for a conversation learned from its program's own files in
	// the agent's worktree, is when the tmux session it was learned in began
	// (RFC 3339): every conversation that began in that worktree since then is
	// one the agent may be in.
	ResumeSince string `json:"resume_since,omitempty"`
	// ResumeReported says ResumeID is the conversation the agent's own
	// process last reported (ReportAs), not one learned from its program's
	// files. Omitted when false.
	ResumeReported bool `json:"resume_reported,omitempty"`
	// ReportAs is the name of the report the agent's last start gave it
	// (tmuxdesk.Report; its secret is never saved): its program tells Arbor
	// its conversation under that name after each turn. ReportOwn says that
	// start gave none because the person has that setting of their own.
	// Empty for every other start and for old files.
	ReportAs  string `json:"report_as,omitempty"`
	ReportOwn bool   `json:"report_own,omitempty"`
	// ReportUnread says ReportOwn came from a config file Arbor could not
	// read for certain, not from a setting found in one.
	ReportUnread bool `json:"report_unread,omitempty"`
	// PrevResumeIDs are the conversations :close (and :refresh before it) left
	// behind, oldest first: each was the agent's conversation before Arbor
	// started it again as a new one (internal/app/close.go). Their transcripts stay on
	// disk untouched, so claude --resume ID in the agent's folder brings one
	// back by hand. Omitted when empty.
	PrevResumeIDs []string `json:"prev_resume_ids,omitempty"`
	LeftResumeIDs []string `json:"left_resume_ids,omitempty"`
	// GivenID is the id Arbor last gave a new conversation of this agent
	// itself (claude --session-id: :close's fresh start, or a restore that
	// starts fresh for want of a transcript), recorded as ResumeID at once so
	// the record knows it before any look at the agents lists it. Each such
	// start makes a new id that replaces it; it is never given again. Empty
	// for an agent no such start has run for, and for old files.
	GivenID  string    `json:"given_id,omitempty"`
	Handover *Handover `json:"handover,omitempty"`
	// ClaudeTitle is a title Claude Code gave a Claude agent in tmux, saved by
	// older builds. Arbor no longer writes it and never passes it back with
	// --name (a start again names the conversation after the agent); it is read
	// only to find an agent's process (agents_repair.go). Omitted when empty.
	ClaudeTitle string `json:"claude_title,omitempty"`
	// Process is the process the record stands for (see Process). Only
	// internal/tracking writes it. Its fields are saved at the node's own
	// level of the session file, under the keys they always had
	// (Node.MarshalJSON).
	Process Process `json:"-"`
	// Outside marks a Claude session Arbor did not start, found running in tmux
	// and adopted as a full agent node. It works in the user's
	// own folder, so it has no worktree or branch of its own; its process is
	// Process.ClaudePID and Process.ClaudeStart. ClaudeCwd is the folder it
	// works in now; ResumeID follows its session id (it changes on /clear and
	// /resume). Both are omitted when empty.
	Outside   bool   `json:"outside,omitempty"`
	ClaudeCwd string `json:"claude_cwd,omitempty"`
	// What a restore after a restart needs of an agent Arbor started in tmux
	// Its conversation is ResumeID, kept current by the
	// poll; its process start time is Process.ClaudeStart and the folder it
	// works in ClaudeCwd (above, shared with outside agents). AgentModel is the
	// model it was started on ("" for Claude's default) and SkipPermissions says
	// Arbor started it with the permission prompts skipped, so a restore repeats
	// exactly that and never more. EndedByYou is set when you stopped or
	// removed it from Arbor, so it is never offered back. StoppedByRestart says
	// it was running when the machine or tmux went away: its row is dim and R
	// (or w on it) restores it. All omitted when empty.
	AgentModel      string      `json:"agent_model,omitempty"`
	ModelFrom       string      `json:"model_from,omitempty"`
	ModelSeen       string      `json:"model_seen,omitempty"`
	ModelShown      string      `json:"model_shown,omitempty"`
	ModelRan        string      `json:"model_ran,omitempty"`
	ModelSet        string      `json:"model_set,omitempty"`
	ModelSetAt      int64       `json:"model_set_at,omitempty"`
	ModelSwitched   bool        `json:"model_switched,omitempty"`
	ModelConv       string      `json:"model_conv,omitempty"`
	ModelConvAt     int64       `json:"model_conv_at,omitempty"`
	ModelPicks      []ModelPick `json:"model_picks,omitempty"`
	ModelWas        string      `json:"-"`
	SkipPermissions bool        `json:"skip_permissions,omitempty"`
	SkipChosen      bool        `json:"skip_chosen,omitempty"`
	EndedByYou      bool        `json:"ended_by_you,omitempty"`
	// AgentRole is the identity (role) the agent was started with, and
	// AgentEffort and AgentPermission its effort and permission mode, so a
	// resume or a restore can give it the identity's current prompt again.
	// Empty for a plain start and for old files.
	AgentRole       string `json:"agent_role,omitempty"`
	AgentEffort     string `json:"agent_effort,omitempty"`
	AgentPermission string `json:"agent_permission,omitempty"`
	// AgentFlags are the owner's extra flags for claude, as typed in the c
	// picker's Command line (words split like a shell, saved in the form
	// tmuxdesk.JoinFlags writes), given again at every start of the agent.
	// Empty for none and for old files. The file gets none of their values that
	// may hold a secret (MarshalJSON); this window holds them whole.
	AgentFlags      string `json:"agent_flags,omitempty"`
	AgentPromptFile string `json:"agent_prompt_file,omitempty"`
	LaunchLost      string `json:"launch_lost,omitempty"`
	LaunchGone      string `json:"launch_gone,omitempty"`
	// AgentName is the --name the owner gave an agent Arbor did not start
	// (claude --name hd in a tmux session of another name), kept once Arbor
	// takes the agent over (:restart, :close): every later start (R, w,
	// :restart, :close) names the conversation with it again, never with the
	// tmux session's name. Empty for agents Arbor started and for old files.
	AgentName string `json:"agent_name,omitempty"`
	// AskedName is the name the agent was asked to start under, by the person
	// or a lead (the c picker's name, an approved specialist's), written once
	// when its record is made and never changed by a restart, resume or
	// restore. A session that got name-2 only because the asked name was taken
	// may go back to it on a later start (tmuxdesk.ClashPlainName); digits the
	// asker put in the name are never taken away. Empty for records saved
	// before it existed: those keep their tmux name as it is.
	AskedName        string `json:"asked_name,omitempty"`
	StoppedByRestart bool   `json:"stopped_by_restart,omitempty"`
	EndUnseen        bool   `json:"end_unseen,omitempty"`
	// OutsideBranch is the branch of the linked worktree an outside agent works
	// in ("" in the project's own folder). It is read again on every poll and
	// never saved.
	OutsideBranch string `json:"-"`
	ByHand        bool   `json:"-"`
	// MergedNote is set when a fold merged this agent's code into its parent
	// but the agent could not be stopped (so it is still running and keeps its
	// folder and branch): the fold's summary. The node then stays a live agent,
	// marked "merged, still running". Omitted when empty.
	MergedNote string `json:"merged_note,omitempty"`
	// MergeAsked is set when a fold could not merge directly and the parent was
	// asked to merge instead: the child's branch tip at that moment. It makes the
	// row say "merge asked" and tells Arbor to watch for the merge.
	// MergeAskSummary is the fold summary that was sent, kept for the folded
	// line. MergedByParent (memory only, found again on every poll) says the
	// branch is now part of the parent's branch. All but the last are omitted
	// when empty.
	MergeAsked      string `json:"merge_asked,omitempty"`
	MergeAskSummary string `json:"merge_ask_summary,omitempty"`
	MergedByParent  bool   `json:"-"`
	MergeSeq        uint64 `json:"-"` // number of the newest look applied (foldfinish.go)

	// ChildrenIDs lists child node IDs in creation order.
	ChildrenIDs []string `json:"children_ids"`
}

// Process is what an agent record says about the process it stands for. Only
// internal/tracking writes it (WriteProcess, Learn, Adopt and the other
// writers there; a guard test checks every other package). All omitted from
// the session file when empty.
type Process struct {
	// What Arbor recorded when it started the agent in tmux: the session name,
	// the pane id and the pane's process id. Together they say "this is the
	// very agent Arbor started" (a name alone can be reused by another agent),
	// which Arbor checks before it ever stops one (after a fold).
	TmuxSession string `json:"tmux_session,omitempty"`
	TmuxPane    string `json:"tmux_pane,omitempty"`
	TmuxPID     int    `json:"tmux_pid,omitempty"`
	// The identity of the process Arbor recorded, written at the moment it
	// wrote the process (internal/tracking WriteProcess,
	// docs/reference/agent-tracking.md): the tmux server it runs on, the start
	// time of the pane's process (ps), the agent's claude process once known
	// (for Arbor's own starts the pane's process itself), when it was written,
	// and whether ps could not read it then. Records of earlier builds have
	// none of these.
	ProcServer  string `json:"proc_server,omitempty"`
	PaneStart   string `json:"pane_start,omitempty"`
	AgentPID    int    `json:"agent_pid,omitempty"`
	AgentStart  string `json:"agent_start,omitempty"`
	ProcAt      int64  `json:"proc_at,omitempty"` // unix milliseconds
	ProcUnknown bool   `json:"proc_unknown,omitempty"`
	ProcByHand  bool   `json:"proc_by_hand,omitempty"`
	// ReplacedPID and ReplacedStart are the process this run's last start
	// for the record replaced (a :close, :restart, R or w that started it
	// again). Memory only, never saved: until the poll stops listing it, its
	// row and its keys go to the record (internal/tracking, rule row 2).
	ReplacedPID   int    `json:"-"`
	ReplacedStart string `json:"-"`
	// ClaudePID and ClaudeStart (the process start time, UTC, as ps prints
	// it) say which process an Outside agent is: the pane and its shell can
	// outlive the session, so the tmux fields are not enough. ClaudeStart is
	// also the start time of an agent Arbor started (what a restore checks).
	ClaudePID   int    `json:"claude_pid,omitempty"`
	ClaudeStart string `json:"claude_start,omitempty"`
	Since       int64  `json:"agent_since,omitempty"`
	GoneOn      string `json:"gone_on,omitempty"`
	GreetedAt   int64  `json:"greeted_at,omitempty"`
}

// TreeState is everything that gets saved to disk.
type TreeState struct {
	RootID       string           `json:"root_id"`
	ActiveNodeID string           `json:"active_node_id"`
	Nodes        map[string]*Node `json:"nodes"`
}

// isFinal reports whether the status can never change again.
func (s NodeStatus) isFinal() bool {
	return s == StatusFolded || s == StatusCompleted || s == StatusKilled
}

// BranchInfo is what the diff, fold and ship code need to know about an agent
// that works in its own worktree. It is read from one place for every node
// that has one (an agent branch or a worktree agent).
type BranchInfo struct {
	Kind     string // BranchAgent or KindWorktreeAgent
	Worktree string
	Branch   string
	Base     string
	Fork     string // the fork point commit
	Parent   string // the parent agent node id, "" for a top-level agent
	Paused   bool
	ResumeID string // see Node.ResumeID
	// The tmux session Arbor started the agent in, its pane id and the pane's
	// process id ("" and 0 when not recorded).
	Session string
	Pane    string
	PID     int
	// For an agent Arbor did not start (Outside): the Claude process and its
	// start time, and the folder it works in. Worktree and Branch are empty then.
	Outside     bool
	ClaudePID   int
	ClaudeStart string
	ClaudeCwd   string
}

func (n *Node) AwaitsRestore() bool {
	return n.Type == NodeAgent && n.StoppedByRestart && n.Status != StatusFolded
}

// BranchInfo returns the facts of an agent that has a worktree of its own, or
// of an agent Arbor did not start (Outside, with no worktree: Worktree and
// Branch are empty and the Outside fields are set). It is false for any other
// node. Callers that need a worktree must check info.Worktree or info.Outside.
func (n *Node) BranchInfo() (BranchInfo, bool) {
	if n == nil || (n.WorktreePath == "" && !n.Outside) {
		return BranchInfo{}, false
	}
	kind := n.BranchKind
	if kind == "" {
		kind = KindWorktreeAgent
	}
	if n.WorktreePath == "" {
		kind = KindOutsideAgent
	}
	return BranchInfo{Kind: kind, Worktree: n.WorktreePath, Branch: n.WorktreeBranch, Base: n.BaseBranch,
		Fork: n.ForkPoint, Parent: n.ParentAgentID, Paused: n.Paused, ResumeID: n.ResumeID,
		Session: n.Process.TmuxSession, Pane: n.Process.TmuxPane, PID: n.Process.TmuxPID,
		Outside: n.Outside, ClaudePID: n.Process.ClaudePID, ClaudeStart: n.Process.ClaudeStart, ClaudeCwd: n.ClaudeCwd}, true
}
