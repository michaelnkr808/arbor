package tree

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// savedForm is the state as it goes into the file. Agents are live mirrors,
// so only their links are kept: an agent link is saved as its id, name,
// runtime, worktree and the facts a fold or a restore needs, with no state.
// Crew workers and reviews are not saved at all, and a plain link that nobody
// keeps (see Node.Kept) goes with its agent. The original state is never
// changed.
func savedForm(state *TreeState) *TreeState {
	out := &TreeState{RootID: state.RootID, ActiveNodeID: state.ActiveNodeID, Nodes: map[string]*Node{}}
	// keep returns the IDs of the saved nodes this subtree puts under parent
	// (the nearest saved ancestor). A node that is not saved hands its saved
	// children up to that ancestor, so nothing kept is lost with it.
	var keep func(id, parent string) []string
	visited := map[string]bool{} // a damaged tree whose children loop is walked once
	keep = func(id, parent string) []string {
		node := state.Nodes[id]
		if node == nil || visited[id] {
			return nil
		}
		visited[id] = true
		if node.Type.IsLive() || (node.Type == NodeAgent && node.ClaudeID == "" && !(node.Paused && node.Kept)) {
			var up []string
			for _, childID := range node.ChildrenIDs {
				up = append(up, keep(childID, parent)...)
			}
			return up
		}
		childIDs := []string{}
		for _, childID := range node.ChildrenIDs {
			childIDs = append(childIDs, keep(childID, id)...)
		}
		copied := *node
		copied.ParentID, copied.ChildrenIDs = parent, childIDs
		if node.Type == NodeAgent {
			if !node.Kept && len(childIDs) == 0 {
				return nil
			}
			status, summary := StatusIdle, ""
			switch node.Status {
			case StatusKilled:
				status = StatusKilled // ended stays ended until the user deletes the link
			case StatusFolded:
				status, summary = StatusFolded, node.Summary // a folded agent branch keeps its summary
			default:
				// a live agent's status is the poll's; it is not saved
			}
			copied = Node{
				ID: node.ID, ParentID: parent, Title: node.Title, Type: NodeAgent, Status: status,
				ChildrenIDs: childIDs,
				ClaudeID:    node.ClaudeID, ClaudeName: node.ClaudeName, ClaudeWorktree: node.ClaudeWorktree,
				AgentRuntime: node.AgentRuntime, Kept: node.Kept,
				BranchKind: agentBranchKind(node), WorktreePath: node.WorktreePath, WorktreeBranch: node.WorktreeBranch,
				BaseBranch: node.BaseBranch, ForkPoint: node.ForkPoint, ParentAgentID: node.ParentAgentID, Paused: node.Paused, ResumeID: node.ResumeID, ResumeSince: node.ResumeSince, ResumeReported: node.ResumeReported, ReportAs: node.ReportAs, ReportOwn: node.ReportOwn, ReportUnread: node.ReportUnread, ClaudeTitle: node.ClaudeTitle, PrevResumeIDs: append([]string(nil), node.PrevResumeIDs...), LeftResumeIDs: append([]string(nil), node.LeftResumeIDs...), GivenID: node.GivenID, Handover: node.Handover,
				Summary: summary, MergedNote: node.MergedNote,
				MergeAsked: node.MergeAsked, MergeAskSummary: node.MergeAskSummary,
				Outside: node.Outside, ClaudeCwd: node.ClaudeCwd,
				AgentModel: node.AgentModel, ModelFrom: node.ModelFrom, ModelSeen: node.ModelSeen, ModelShown: node.ModelShown,
				ModelRan: node.ModelRan, ModelSet: node.ModelSet, ModelSetAt: node.ModelSetAt, ModelSwitched: node.ModelSwitched, ModelConv: node.ModelConv, ModelConvAt: node.ModelConvAt, ModelPicks: append([]ModelPick(nil), node.ModelPicks...), SkipPermissions: node.SkipPermissions, SkipChosen: node.SkipChosen,
				AgentRole: node.AgentRole, AgentEffort: node.AgentEffort, AgentPermission: node.AgentPermission, AgentFlags: node.AgentFlags, AgentPromptFile: node.AgentPromptFile, LaunchLost: node.LaunchLost, LaunchGone: node.LaunchGone, AgentName: node.AgentName, AskedName: node.AskedName,
				EndedByYou: node.EndedByYou, StoppedByRestart: node.StoppedByRestart, EndUnseen: node.EndUnseen,
				// The process the tracking rule binds by (internal/tracking).
				Process: node.Process.saved(),
			}
		}
		out.Nodes[id] = &copied
		return []string{id}
	}
	keep(state.RootID, "")
	// The active node may be one that is not saved: fall back to its nearest
	// saved ancestor, or the root when the parents run out or loop.
	up := map[string]bool{}
	for id := state.ActiveNodeID; out.Nodes[out.ActiveNodeID] == nil; {
		node := state.Nodes[id]
		if node == nil || node.ParentID == "" || up[id] {
			out.ActiveNodeID = state.RootID
			break
		}
		up[id] = true
		id = node.ParentID
		out.ActiveNodeID = id
	}
	return out
}

// saved is the process as the session file keeps it: without the process a
// start replaced, which is memory only.
func (p Process) saved() Process {
	p.ReplacedPID, p.ReplacedStart = 0, ""
	return p
}

// nodeFields is Node without its methods, so the JSON methods below can use
// the plain encoding of its own fields.
type nodeFields Node

// MarshalJSON writes a node as the session file has always had it: the
// Process fields at the node's own level, under their own keys
// (tmux_session, agent_pid, ...), beside the node's other fields. Of the
// owner's extra flags it writes no value that may hold a secret
// (flagwords.Keep), and the names of such flags under launch_lost.
func (n Node) MarshalJSON() ([]byte, error) {
	n.AgentFlags, n.LaunchLost = n.savedFlags()
	return json.Marshal(struct {
		*nodeFields
		*Process
	}{(*nodeFields)(&n), &n.Process})
}

// UnmarshalJSON reads a node written by MarshalJSON, or by any earlier build
// (they wrote the same keys).
func (n *Node) UnmarshalJSON(data []byte) error {
	return json.Unmarshal(data, &struct {
		*nodeFields
		*Process
	}{(*nodeFields)(n), &n.Process})
}

// Save writes the state to path as JSON. It writes a temporary file first and
// then renames it, so a crash mid-write never leaves a half-written session.
// Agent nodes are saved as links only (see savedForm).
func Save(path string, state *TreeState) error {
	data, err := json.MarshalIndent(savedForm(state), "", "  ")
	if err != nil {
		return fmt.Errorf("encode session: %w", err)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create session directory: %w", err)
	}
	if err := writeFileAtomic(dir, "session-*.tmp", path, data); err != nil {
		return err
	}
	holdFlags(path, state)
	return nil
}

// writeFileAtomic writes data to a new temporary file in dir (named after
// pattern), syncs it, and renames it over path.
func writeFileAtomic(dir, pattern, path string, data []byte) error {
	tmp, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	// Remove the temp file on any failure; after a successful rename it no
	// longer exists, so this does nothing.
	defer os.Remove(tmp.Name())

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write session: %w", err)
	}
	// Sync forces the bytes onto the disk before the rename, so a power cut
	// can't leave an empty session file behind.
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("sync session: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close session: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("replace session file: %w", err)
	}
	return nil
}

// Load reads a saved state. It only reads: the file is never changed here.
// Fields a file has that Arbor does not know are ignored.
//
// An agent keeps running without Arbor, so its state is the next poll's: a
// link comes back Idle unless it had ended or was folded. A missing file
// returns an error satisfying errors.Is(err, fs.ErrNotExist).
func Load(path string) (*TreeState, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var state TreeState
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, fmt.Errorf("decode session: %w", err)
	}
	if state.Nodes[state.RootID] == nil {
		return nil, fmt.Errorf("session %s has no root node", path)
	}
	for id, node := range state.Nodes {
		if node == nil {
			return nil, fmt.Errorf("session %s has an empty entry for node %q", path, id)
		}
	}

	giveHeldFlags(path, &state)
	for _, node := range state.Nodes {
		if node.Type != NodeAgent {
			// Nothing of Arbor's own runs any more, so a root saved as busy
			// is simply at rest.
			if node.Status == StatusRunning || node.Status == StatusWaiting {
				node.Status = StatusIdle
			}
			continue
		}
		if node.AgentRuntime == "" {
			node.AgentRuntime = RuntimeClaude
		}
		node.ClaudeState = ""
		if node.Status != StatusFolded { // a folded agent branch keeps its summary
			node.Summary = ""
		}
		if node.Status != StatusKilled && node.Status != StatusFolded { // ended stays ended
			node.Status = StatusIdle
		}
	}
	return &state, nil
}

// agentBranchKind is the only BranchKind a saved agent link keeps.
func agentBranchKind(n *Node) string {
	if n.BranchKind == BranchAgent {
		return BranchAgent
	}
	return ""
}
