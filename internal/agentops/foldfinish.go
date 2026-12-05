package agentops

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// This file finishes a fold the parent agent merged itself.
//
// The idea in plain words: when a fold can't merge directly (the parent has
// uncommitted work, or the merge would conflict), Arbor asks the parent to do
// the merge. Arbor then remembers it asked ("merge asked") and keeps looking:
// once the child's branch is part of the parent's branch the row says "merged
// by parent", and pressing u on it offers one confirm that stops the child and
// cleans up its folder and branch, through the same guards as a fold's cleanup
// (cleanupFolder in agentfold.go).

// errNotMerged is the refusal when the branch is not part of the target yet.
var errNotMerged = errors.New("the branch is not merged into its parent yet")

// ancestorGit is the read-only check the finish needs; *gitwork.Git has it.
type ancestorGit interface {
	IsAncestor(ctx context.Context, repoDir, branch, into, parent string) (bool, error)
}

// finishable says whether the node is an agent branch with a recorded parent,
// the only kind a parent can merge and a finish can clean up. A hand-edited
// top-level node is never finishable, whatever its saved fields say.
func finishable(n *tree.Node) bool {
	return n != nil && n.Type == tree.NodeAgent && n.BranchKind == tree.BranchAgent && n.ParentAgentID != ""
}

// watchSeq numbers the looks. A look's number is kept on each node it
// answers for (Node.MergeSeq), and an answer older than the newest one applied
// to that node is dropped, so overlapping looks can never apply stale results.
// (Package-wide, so no State field is needed; it only ever counts up.)
var watchSeq atomic.Uint64

// watchTimeout bounds one look at the asked branches.
const watchTimeout = 30 * time.Second

// foldWatchMsg is the answer of one look: for each asked agent node whose
// branches could be read, whether the child's branch is now in the target.
// The shell hands it to State.Update (see CheckFoldMerges).
type foldWatchMsg struct {
	Seq     uint64
	Project string // the project whose tree was looked at (MsgProject)
	Merged  map[string]bool
}

// markMergeAsked records, after the parent was asked, that this child awaits
// a merge: the branch tip that was shown and the summary that was sent.
func (m *State) markMergeAsked(f *agentFold) {
	n := m.host.Tree().Get(f.Plan.ChildID)
	if n == nil {
		return
	}
	n.MergeAsked = firstNonEmpty(f.Facts.Commit, f.Plan.Branch)
	n.MergeAskSummary, n.MergedByParent = f.Summary, false
	m.host.Persist()
}

// CheckFoldMerges is called after each poll. It collects, on the UI thread,
// the agents that are waiting for a parent's merge (no git), and returns a
// command that checks them off the UI thread. nil when none are waiting.
func (m *State) CheckFoldMerges() tea.Cmd {
	type ask struct{ id, repo, branch, into, parent string }
	var asks []ask
	for _, n := range m.host.Tree().State().Nodes {
		if !finishable(n) || n.MergeAsked == "" || n.Status == tree.StatusFolded || n.Paused {
			continue
		}
		p, why := m.planFoldOpts(n, true)
		if why != "" {
			continue
		}
		parent := ""
		if p.TargetIsArbor {
			parent = p.TargetBranch
		}
		asks = append(asks, ask{n.ID, p.RepoDir, p.Branch, p.TargetBranch, parent})
	}
	if len(asks) == 0 {
		return nil
	}
	g, err := m.foldGit()
	if err != nil {
		return nil
	}
	a, ok := g.(ancestorGit)
	if !ok {
		return nil
	}
	seq, project := watchSeq.Add(1), m.host.Project().ID
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), watchTimeout)
		defer cancel()
		out := foldWatchMsg{Seq: seq, Project: project, Merged: map[string]bool{}}
		for _, k := range asks {
			if merged, err := a.IsAncestor(ctx, k.repo, k.branch, k.into, k.parent); err == nil {
				out.Merged[k.id] = merged
			}
		}
		return out
	}
}

// handleFoldWatch puts what the look found on the nodes. Nothing is saved:
// the next look finds it again.
func (m *State) handleFoldWatch(msg foldWatchMsg) {
	changed := false
	for id, merged := range msg.Merged {
		n := m.host.Tree().Get(id)
		if !finishable(n) || n.MergeAsked == "" || n.Status == tree.StatusFolded || msg.Seq < n.MergeSeq {
			continue // not waiting, or an older look than one already applied
		}
		n.MergeSeq = msg.Seq
		if n.MergedByParent == merged {
			continue
		}
		n.MergedByParent, changed = merged, true
		if merged {
			name := agentName(n)
			m.host.LogEvent("Agent " + common.Quoted(name) + ": its branch " + n.WorktreeBranch + " is now merged into its parent's")
			m.host.SetNotice(name + " was merged by its parent; u finishes the fold")
		}
	}
	if changed {
	}
}

// startFinish is u on an agent whose branch the parent merged: one confirm.
// Nothing is changed until y.
func (m *State) startFinish(child *tree.Node) tea.Cmd {
	if !finishable(child) {
		m.host.SetNotice("Only an agent branched from another agent can be finished this way")
		return nil
	}
	plan, why := m.planFoldOpts(child, false) // the parent must be at rest, as for a fold
	if why != "" {
		m.host.SetNotice(why)
		return nil
	}
	g, err := m.foldGit()
	if err != nil {
		m.host.SetNotice(err.Error())
		return nil
	}
	summary := firstNonEmpty(child.MergeAskSummary, "Merged by "+plan.ParentName+".")
	ctx, cancel := context.WithCancel(context.Background())
	m.fold = &agentFold{Plan: plan, Phase: foldPreparing, Finish: true, Summary: summary, Cancel: cancel}
	m.host.SetNotice(m.finishHint())
	return func() tea.Msg {
		ctx, stop := context.WithTimeout(ctx, foldTimeout)
		defer stop()
		facts := &foldFacts{Commit: child.MergeAsked}
		var err error
		if facts.Ignored, err = g.IgnoredFiles(ctx, plan.Worktree); err != nil {
			return foldPreparedMsg{NodeID: plan.ChildID, Project: plan.Project, Err: err}
		}
		return foldPreparedMsg{NodeID: plan.ChildID, Project: plan.Project, Facts: facts}
	}
}

func (m *State) finishHint() string {
	f := m.fold
	if f.Phase == foldPreparing {
		return "Looking at the folder of " + f.Plan.ChildName + "..."
	}
	if f.Phase != foldReady {
		return "Finishing the fold of " + f.Plan.ChildName + "..."
	}
	return f.Plan.finishQuestion() + " y/n (folder " + homeShort(f.Plan.Worktree) + ")"
}

// finishQuestion is the one confirm: what is stopped and removed.
func (p foldPlan) finishQuestion() string {
	return "Stop " + p.ChildName + " and remove its worktree and branch " + p.Branch + "?"
}

func (m *State) finishView() string {
	f := m.fold
	p := f.Plan
	var b strings.Builder
	b.WriteString("Finish the fold of " + p.ChildName + "\n\n")
	b.WriteString(p.Branch + " is part of " + p.targetLabel() + " now: " + p.ParentName + " merged it.\n\n")
	b.WriteString("Summary that was sent:\n" + f.Summary + "\n\n")
	if fa := f.Facts; fa != nil && fa.Ignored != nil && fa.Ignored.Total > 0 {
		b.WriteString("Removing the folder deletes these ignored files: " + listSome(fa.Ignored.Entries, 8))
		if fa.Ignored.Total > len(fa.Ignored.Entries) {
			b.WriteString(" (" + strconv.Itoa(fa.Ignored.Total) + " in all)")
		}
		b.WriteString("\n\n")
	}
	b.WriteString("y stops the agent Arbor started, removes " + homeShort(p.Worktree) + " and deletes " + p.Branch + ".\n")
	b.WriteString("Arbor first checks again that the branch is merged and the folder has nothing uncommitted. The folder stays if any tmux pane is still in it, and nothing is stopped unless it is the agent Arbor started.\n\n")
	if f.Phase != foldReady {
		b.WriteString("Working...")
	} else {
		b.WriteString("n cancels (nothing changes)")
	}
	return b.String()
}

func (m *State) finishKey(key string) tea.Cmd {
	f := m.fold
	switch {
	case f.Phase == foldWorking:
		m.host.SetNotice("Still finishing the fold")
	case key == "n" || key == "esc":
		name := f.Plan.ChildName
		m.closeFold()
		m.host.SetNotice("Not finished; nothing changed and " + name + " keeps running")
	case key == "y" && f.Phase == foldReady:
		return m.finishParentMerged()
	}
	return nil
}

// finishParentMerged is y: plan again from the tree as it is now, check, then clean up.
func (m *State) finishParentMerged() tea.Cmd {
	f := m.fold
	child := m.host.Tree().Get(f.Plan.ChildID)
	if child == nil || !finishable(child) || !child.MergedByParent || child.Status == tree.StatusFolded {
		m.closeFold()
		m.host.SetNotice("Not finished: this agent is no longer waiting on a merge; nothing changed")
		return nil
	}
	p, why := m.planFoldOpts(child, false) // at rest again, right before
	if why != "" {
		m.closeFold()
		m.host.SetNotice("Not finished: " + why + "; nothing changed")
		return nil
	}
	g, err := m.foldGit()
	if err != nil {
		m.closeFold()
		m.host.SetNotice("Not finished: " + err.Error())
		return nil
	}
	f.Plan, f.Phase = p, foldWorking
	f.Merged = "merged by " + p.ParentName + " into " + p.TargetBranch
	host := m.host
	m.host.SetNotice("Finishing the fold of " + p.ChildName + "...")
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), foldTimeout)
		defer cancel()
		if err := finishCheck(ctx, g, p); err != nil {
			return foldMergedMsg{NodeID: p.ChildID, Project: p.Project, Err: err}
		}
		return cleanupFolder(ctx, g, host, p)
	}
}

// finishCheck is everything that must hold before anything is stopped: the
// branch is part of the target (checked again, now), the folder is on that
// branch and holds nothing uncommitted. The identity, pane, folder and branch
// guards follow in cleanupFolder.
func finishCheck(ctx context.Context, g foldGit, p foldPlan) error {
	a, ok := g.(ancestorGit)
	if !ok {
		return errors.New("this build can't check whether the branch is merged")
	}
	parent := ""
	if p.TargetIsArbor {
		parent = p.TargetBranch
	}
	merged, err := a.IsAncestor(ctx, p.RepoDir, p.Branch, p.TargetBranch, parent)
	if err != nil {
		return err
	}
	if !merged {
		return errNotMerged
	}
	on, err := claudecode.CurrentBranch(ctx, p.Worktree)
	if err != nil {
		return err
	}
	if on != p.Branch {
		return errors.New("the folder is on " + common.CleanLine(on, 60) + ", not " + p.Branch)
	}
	changes, err := claudecode.Changes(ctx, p.Worktree, "HEAD")
	if err != nil {
		return err
	}
	if len(changes) > 0 {
		return errors.New("the folder has uncommitted changes that removing it would lose")
	}
	return nil
}

// handleFinishRefused closes the pane when a check refused. Nothing was
// stopped or removed.
func (m *State) handleFinishRefused(msg foldMergedMsg) {
	f := m.fold
	name := f.Plan.ChildName
	m.closeFold()
	if errors.Is(msg.Err, errNotMerged) {
		if n := m.host.Tree().Get(msg.NodeID); n != nil {
			n.MergedByParent = false
		}
	}
	m.host.SetNotice("Not finished: " + common.CleanLine(msg.Err.Error(), 160) + ". Nothing changed and " + name + " keeps running")
}
