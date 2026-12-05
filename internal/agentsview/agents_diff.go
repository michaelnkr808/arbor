package agentsview

import (
	"context"
	"path/filepath"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/gitwork"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// This file is the diff mode of the right pane. D on an agent
// that works in its own worktree cycles the pane: its normal view, then what
// that agent changed since it was forked, then everything that differs from
// its base branch, then back. Uncommitted changes are included. Both the Agents
// view and the agentops package call the same code, so the two always agree.
//
// The git work runs as a command (never on the UI thread) through gitwork,
// which runs no external diff or textconv program and caps the output.

// diffMode says what the right pane shows for the agent.
type diffMode int

const (
	diffOff  diffMode = iota // the agent's normal pane
	diffFork                 // against the fork point: what this agent itself changed
	diffBase                 // against the base branch: everything that would land
	diffHead                 // an agent Arbor did not start: its folder against HEAD
)

// diffTimeout bounds one read of a diff.
const diffTimeout = 30 * time.Second

// diffState is the diff pane, in memory only. It belongs to one agent (Key);
// when another agent is shown the pane is the normal one again.
type diffState struct {
	Mode     diffMode
	Key      string // the row key of the agent the diff is for
	Gen      int    // bumped for every request, so an old answer is dropped
	Loading  bool
	Err      string
	Files    []gitwork.FileStat
	FilesCut bool
	Text     string
	Cut      bool
	Scroll   int
}

// diffOps is the part of gitwork the pane uses. Tests swap in their own.
type diffOps interface {
	Diff(ctx context.Context, worktree, base string, maxBytes int) (*gitwork.DiffResult, error)
	DiffStat(ctx context.Context, worktree, base string) ([]gitwork.FileStat, bool, error)
	MergeBase(ctx context.Context, worktree, base string) (string, error)
	// DiffRepo and DiffStatRepo are Diff and DiffStat against HEAD for the folder
	// of an agent Arbor did not start (read only).
	DiffRepo(ctx context.Context, dir string, maxBytes int) (*gitwork.DiffResult, error)
	DiffStatRepo(ctx context.Context, dir string) ([]gitwork.FileStat, bool, error)
}

// DiffMsg is the answer to one diff read.
type DiffMsg struct {
	Gen      int
	Files    []gitwork.FileStat
	FilesCut bool
	Result   *gitwork.DiffResult
	Err      error
}

// SetDiffOps replaces gitwork for the diff pane. Tests only.
func (m *State) SetDiffOps(o diffOps) { m.agents.diffOps = o }

func (m *State) diffGit() (diffOps, error) {
	if m.agents.diffOps != nil {
		return m.agents.diffOps, nil
	}
	return gitwork.New(m.host.Workspace().Home())
}

// branchNodeFor is the agent node with this row key that has a worktree of
// its own, or nil. It is looked for in every project's tree (the open
// project's first): an agent's node is in its own project, open or not.
func (m *State) branchNodeFor(key string) (*tree.Node, tree.BranchInfo) {
	if key == "" {
		return nil, tree.BranchInfo{}
	}
	for _, p := range m.host.ProjectTrees() {
		for _, n := range ui.AllNodes(p.Tree) {
			if !n.Type.IsAgent() || nodeKey(n) != key {
				continue
			}
			if info, ok := n.BranchInfo(); ok {
				return n, info
			}
		}
	}
	return nil, tree.BranchInfo{}
}

// diffRef is the commit or branch a mode compares with, and how it is named.
func diffRef(mode diffMode, info tree.BranchInfo) (ref, words string) {
	switch mode {
	case diffFork:
		return info.Fork, "against the fork point (" + shortSHA(info.Fork) + ")"
	case diffBase:
		return info.Base, "against the base branch (" + common.Shorten(info.Base, 40) + ")"
	case diffHead:
		return "HEAD", "against HEAD of its folder (uncommitted changes and new files)"
	case diffOff:
		// nothing to compare with
	}
	return "", ""
}

// diffShownKey is the row key of the agent whose pane is on screen (the
// Agents cursor's), "" when none is.
func (m *State) diffShownKey() string {
	if m.host.View() != common.ViewAgents {
		return ""
	}
	row, ok := m.CursorRow()
	if !ok || row.Head || row.Worker {
		return ""
	}
	return row.Key
}

// diffOn reports whether the diff pane is what the right pane shows now.
func (m *State) diffOn() bool {
	d := &m.agents.Diff
	if d.Mode == diffOff {
		return false
	}
	if key := m.diffShownKey(); key == "" || key != d.Key {
		return false
	}
	return true
}

// DiffShown reports whether the right pane is the diff pane; the shell then
// sends scrolling to DiffScroll.
func (m *State) DiffShown() bool { return m.diffOn() }

// DiffScroll scrolls the diff pane by lines (negative is up). The drawing
// keeps the position inside the diff. It returns false, and does nothing, when
// the diff is not what is shown.
func (m *State) DiffScroll(lines int) bool {
	if !m.diffOn() {
		return false
	}
	d := &m.agents.Diff
	d.Scroll = max(0, d.Scroll+lines)
	return true
}

// agentsDiff is D in the Agents view.
func (m *State) agentsDiff() tea.Cmd {
	key := m.diffShownKey()
	if key == "" {
		m.host.SetNotice("D shows a diff for an agent that has its own worktree")
		return nil
	}
	return m.cycleDiff(key)
}

// cycleDiff moves the pane on one step: normal, fork point, base branch,
// normal. A step that has nothing to compare with (no fork point recorded, no
// base branch) is skipped.
func (m *State) cycleDiff(key string) tea.Cmd {
	_, info := m.branchNodeFor(key)
	if info.Outside {
		return m.cycleOutsideDiff(key, info)
	}
	if info.Worktree == "" {
		m.host.SetNotice("D shows a diff for an agent that has its own worktree; this one works in a shared folder")
		return nil
	}
	d := &m.agents.Diff
	cur := diffOff
	if d.Key == key {
		cur = d.Mode
	}
	next := diffOff
	switch cur {
	case diffOff:
		next = diffFork
		if info.Fork == "" {
			next = diffBase
		}
	case diffFork:
		next = diffBase
	case diffBase, diffHead: // diffHead is only an adopted agent's, which never gets here (cycleOutsideDiff)
		next = diffOff
	}
	if next == diffBase && info.Base == "" {
		next = diffOff
	}
	d.Gen++
	*d = diffState{Mode: next, Key: key, Gen: d.Gen}
	if next == diffOff {
		return nil
	}
	ref, _ := diffRef(next, info)
	ops, err := m.diffGit()
	if err != nil {
		d.Err = "Can't read the diff: " + common.CleanLine(err.Error(), 200)
		return nil
	}
	d.Loading = true
	gen, worktree := d.Gen, info.Worktree
	parent := m.agentsCtx()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, diffTimeout)
		defer cancel()
		if next == diffBase {
			// What would land: start from where the branch left the base, so
			// the base's newer changes are not shown in reverse.
			mb, err := ops.MergeBase(ctx, worktree, ref)
			if err != nil {
				return DiffMsg{Gen: gen, Err: err}
			}
			ref = mb
		}
		stats, cut, err := ops.DiffStat(ctx, worktree, ref)
		if err != nil {
			return DiffMsg{Gen: gen, Err: err}
		}
		res, err := ops.Diff(ctx, worktree, ref, 0)
		return DiffMsg{Gen: gen, Files: stats, FilesCut: cut, Result: res, Err: err}
	}
}

// cycleOutsideDiff is D on an agent Arbor did not start. It has no Arbor
// worktree and no branch of its own, so the pane is only the folder it works in
// against HEAD: what it has changed and not committed. D again puts it away.
func (m *State) cycleOutsideDiff(key string, info tree.BranchInfo) tea.Cmd {
	d := &m.agents.Diff
	if d.Key == key && d.Mode != diffOff {
		d.Gen++
		*d = diffState{Gen: d.Gen}
		return nil
	}
	dir := info.ClaudeCwd
	if !filepath.IsAbs(dir) {
		m.host.SetNotice("Arbor doesn't know which folder that agent works in yet")
		return nil
	}
	ops, err := m.diffGit()
	d.Gen++
	*d = diffState{Mode: diffHead, Key: key, Gen: d.Gen}
	if err != nil {
		d.Err = "Can't read the diff: " + common.CleanLine(err.Error(), 200)
		return nil
	}
	d.Loading = true
	gen, parent := d.Gen, m.agentsCtx()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, diffTimeout)
		defer cancel()
		stats, cut, err := ops.DiffStatRepo(ctx, dir)
		if err != nil {
			return DiffMsg{Gen: gen, Err: err}
		}
		res, err := ops.DiffRepo(ctx, dir, 0)
		return DiffMsg{Gen: gen, Files: stats, FilesCut: cut, Result: res, Err: err}
	}
}

// agentsCtx is the context the commands of this view run under.
func (m *State) agentsCtx() context.Context {
	if m.agents.Ctx != nil {
		return m.agents.Ctx
	}
	return context.Background()
}

// handleDiff keeps an answer only if it is for the request still wanted.
func (m *State) handleDiff(msg DiffMsg) tea.Cmd {
	d := &m.agents.Diff
	if msg.Gen != d.Gen || d.Mode == diffOff {
		return nil
	}
	d.Loading = false
	if msg.Err != nil {
		d.Err = "Can't read the diff: " + common.CleanLine(msg.Err.Error(), 200)
		return nil
	}
	d.Files, d.FilesCut = msg.Files, msg.FilesCut
	if msg.Result != nil {
		d.Text, d.Cut = msg.Result.Text, msg.Result.Truncated
	}
	return nil
}

// diffPane draws the diff pane when it is the one shown. The bool is false
// when the normal pane should be drawn (and a diff left over from another
// agent is forgotten).
func (m *State) diffPane(width, height int) (string, bool) {
	d := &m.agents.Diff
	if d.Mode == diffOff {
		return "", false
	}
	if !m.diffOn() {
		if m.diffShownKey() != d.Key && m.diffShownKey() != "" {
			*d = diffState{Gen: d.Gen}
		}
		return "", false
	}
	node, info := m.branchNodeFor(d.Key)
	if node == nil {
		*d = diffState{Gen: d.Gen}
		return "", false
	}
	_, words := diffRef(d.Mode, info)
	where := info.Branch
	if info.Outside {
		where = common.DisplayPath(info.ClaudeCwd, m.host.UserHome())
	}
	p := ui.DiffPane{
		Title:   "Diff: " + common.CleanLine(firstText(node.ClaudeName, node.Title), 80) + " (" + common.CleanLine(where, 60) + ")",
		Against: words, Scroll: d.Scroll, Width: width, Height: height,
	}
	switch {
	case d.Err != "":
		p.Note = d.Err
	case d.Loading:
		p.Note = "Reading the diff..."
	default:
		for _, f := range d.Files {
			p.Files = append(p.Files, ui.DiffFile{Path: f.Path, Added: f.Added, Deleted: f.Deleted, Binary: f.Binary})
		}
		p.FilesCut, p.Text, p.Cut = d.FilesCut, d.Text, d.Cut
	}
	out, scroll := ui.RenderDiffPane(p)
	d.Scroll = scroll
	return out, true
}

// shortSHA is the first seven characters of a commit id.
func shortSHA(s string) string {
	if len(s) > 7 {
		return s[:7]
	}
	return s
}
