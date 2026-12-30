package agentsview

import (
	"context"
	"errors"
	"fmt"
	"github.com/michaelnkr808/arbor/internal/programs"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/gitwork"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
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
	diffOff   diffMode = iota // the agent's normal pane
	diffFork                  // against the fork point: what this agent itself changed
	diffBase                  // against the base branch: everything that would land
	diffHead                  // an agent Arbor did not start: its folder against HEAD
	diffTurns                 // one turn of the folder's timeline (agents_diff.go turnsReader)
)

// diffTimeout bounds one read of a diff.
const diffTimeout = 30 * time.Second

// diffState is the diff pane, in memory only. It belongs to one agent (Key);
// when another agent is shown the pane is the normal one again.
type diffState struct {
	Mode diffMode
	Key  string // the row key of the agent the diff is for
	// Owner is the agent's record (notesOwner): a row key can change (an
	// agent Arbor just started is listed, an agent restarts), and the diff,
	// with its notes, follows the record.
	Owner    string
	Gen      int // bumped for every request, so an old answer is dropped
	Loading  bool
	Err      string
	Files    []gitwork.FileStat
	FilesCut bool
	Text     string
	Cut      bool
	Scroll   int
	Turn     turnShown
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
	Turn     *turnShown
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
		for _, n := range nodesOfKey(p.Tree, key) {
			if info, ok := n.BranchInfo(); ok {
				return n, info
			}
		}
	}
	return nil, tree.BranchInfo{}
}

func nodesOfKey(t *tree.Manager, key string) []*tree.Node {
	var current, ended []*tree.Node
	for _, n := range ui.AllNodes(t) {
		switch {
		case !n.Type.IsAgent() || nodeKey(n) != key:
		case tracking.Current(n):
			current = append(current, n)
		default:
			ended = append(ended, n)
		}
	}
	return append(current, ended...)
}

func sharedDir(n *tree.Node) string {
	if n == nil || !n.Type.IsAgent() || n.Outside || n.WorktreePath != "" || !filepath.IsAbs(n.ClaudeCwd) {
		return ""
	}
	return n.ClaudeCwd
}

func (m *State) handStartedDiffGap(key string) string {
	k, id, ok := programs.OfKey(key)
	if _, started := m.agents.Started[id]; !ok || !k.Known() || started {
		return ""
	}
	return k.Lacks(programs.HandStartedDiff)
}

func folderDiff(info tree.BranchInfo) bool {
	return info.Outside || info.Worktree == "" && info.ClaudeCwd != ""
}

func (m *State) diffNodeFor(key string) (*tree.Node, tree.BranchInfo) {
	if n, info := m.branchNodeFor(key); n != nil {
		return n, info
	}
	if key == "" {
		return nil, tree.BranchInfo{}
	}
	for _, p := range m.host.ProjectTrees() {
		for _, n := range nodesOfKey(p.Tree, key) {
			if dir := sharedDir(n); dir != "" {
				return n, tree.BranchInfo{ClaudeCwd: dir}
			}
		}
	}
	return nil, tree.BranchInfo{}
}

func rowRunning(r Row) bool {
	if r.Session != nil {
		switch r.Session.State {
		case claudecode.StateNeedsYou, claudecode.StateWorking, claudecode.StateIdle:
			return true
		case claudecode.StateDone, claudecode.StateFailed, claudecode.StateStopped, claudecode.StateUnknown:
		}
		return false
	}
	return r.TmuxName != "" && !r.Dim && r.Rank <= RankIdle
}

func (m *State) folderCompany(key, dir string) []string {
	if dir == "" {
		return nil
	}
	var names []string
	for _, r := range m.agentRowsWith(false) {
		if r.Head || r.Header || r.Worker || r.Remote != nil || r.Key == key || !rowRunning(r) {
			continue
		}
		there := m.agentDir(r)
		if there == "" {
			continue
		}
		if a, b := m.turnsWorkTree(there), m.turnsWorkTree(dir); a != "" && b != "" {
			if a != b {
				continue
			}
		} else if filepath.Clean(there) != filepath.Clean(dir) {
			continue
		}
		names = append(names, common.CleanLine(firstText(r.Name, r.Key), 30))
	}
	return names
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
	case diffOff, diffTurns:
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
	key := m.diffShownKey()
	if key == "" {
		return false
	}
	owner := m.notesOwner(key)
	if key != d.Key {
		if d.Owner == "" || owner != d.Owner {
			return false
		}
		d.Key = key // the same agent under a new row key: the diff stays on it
	}
	if owner != "" && d.Owner != "" && owner != d.Owner {
		// Another agent under this row key now (a record id reused): the
		// diff and its notes are not its own.
		d.Gen++
		*d = diffState{Gen: d.Gen}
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

func (m *State) noFolderYet() string {
	if row, ok := m.CursorRow(); ok {
		if why := m.StartingWhy(row, "D"); why != "" {
			return why
		}
	}
	return "Arbor doesn't know which folder that agent works in yet"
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
// turns, normal. A step that has nothing to compare with (no fork point recorded, no
// base branch) is skipped.
func (m *State) cycleDiff(key string) tea.Cmd {
	_, info := m.diffNodeFor(key)
	if folderDiff(info) {
		return m.cycleOutsideDiff(key, info)
	}
	if info.Worktree == "" {
		if why := m.handStartedDiffGap(key); why != "" {
			m.host.SetNotice(why)
			return nil
		}
		m.host.SetNotice(m.noFolderYet())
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
	case diffBase:
		next = diffTurns
	case diffTurns, diffHead: // diffHead is only an adopted agent's, which never gets here (cycleOutsideDiff)
		next = diffOff
	}
	if next == diffBase && info.Base == "" {
		next = diffTurns
	}
	d.Gen++
	*d = diffState{Mode: next, Key: key, Owner: m.notesOwner(key), Gen: d.Gen}
	if next == diffOff {
		return nil
	}
	return m.readDiff(next, info)
}

// readDiff starts the read of the pane's diff (its Mode set to mode): Loading
// while it runs, or Err when it can't start.
func (m *State) readDiff(mode diffMode, info tree.BranchInfo) tea.Cmd {
	d := &m.agents.Diff
	read, err := m.diffReader(mode, info)
	if err != nil {
		d.Err = "Can't read the diff: " + common.CleanLine(err.Error(), 200)
		return nil
	}
	d.Loading = true
	gen, parent := d.Gen, m.agentsCtx()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, diffTimeout)
		defer cancel()
		msg := read(ctx)
		msg.Gen = gen
		return msg
	}
}

// notesOtherView is D while the diff has the keys: the other view of the
// diff (fork point, base branch), read again, and the keys stay with the
// notes, ignored until it shows (diff_notes.go). It never goes on to the
// agent's normal pane, so a D typed in a note can't hand the rest of it to
// the list.
func (m *State) notesOtherView() tea.Cmd {
	d := &m.agents.Diff
	_, info := m.diffNodeFor(d.Key)
	next := diffOff
	switch d.Mode {
	case diffFork:
		next = diffTurns
		if info.Base != "" {
			next = diffBase
		}
	case diffBase:
		next = diffTurns
	case diffHead:
		next = diffTurns
	case diffTurns:
		switch {
		case folderDiff(info):
			next = diffHead
		case info.Fork != "":
			next = diffFork
		case info.Base != "":
			next = diffBase
		}
	case diffOff:
	}
	if next == diffOff {
		m.host.SetNotice("This diff has no other view; Tab or Esc gives the keys back to the list")
		return nil
	}
	owner, key := d.Owner, d.Key
	n := &m.agents.Notes
	n.Cursor, n.Anchor, n.armMaybe, n.armCold, n.waitN = -1, -1, false, false, 0 // placed again once the view shows (notesOn)
	d.Gen++
	*d = diffState{Mode: next, Key: key, Owner: owner, Gen: d.Gen}
	cmd := m.readDiff(next, info)
	m.host.SetNotice(m.notesWaitWhy()) // read, or why it can't be: the keys stay with the diff either way
	return cmd
}

// diffReader is the read of one view of the diff (mode) of the agent whose
// branch is info, to run off the UI thread: the answer's Gen is left for the
// caller. The notes read the shown view again with it before they are sent
// (diff_notes_send.go).
func (m *State) diffReader(mode diffMode, info tree.BranchInfo) (func(ctx context.Context) DiffMsg, error) {
	if mode == diffTurns {
		return m.turnsReader(info)
	}
	ops, err := m.diffGit()
	if err != nil {
		return nil, err
	}
	if mode == diffHead {
		dir := info.ClaudeCwd
		return func(ctx context.Context) DiffMsg {
			stats, cut, err := ops.DiffStatRepo(ctx, dir)
			if err != nil {
				return DiffMsg{Err: err}
			}
			res, err := ops.DiffRepo(ctx, dir, 0)
			return DiffMsg{Files: stats, FilesCut: cut, Result: res, Err: err}
		}, nil
	}
	ref, _ := diffRef(mode, info)
	worktree := info.Worktree
	return func(ctx context.Context) DiffMsg {
		ref := ref
		if mode == diffBase {
			// What would land: start from where the branch left the base, so
			// the base's newer changes are not shown in reverse.
			mb, err := ops.MergeBase(ctx, worktree, ref)
			if err != nil {
				return DiffMsg{Err: err}
			}
			ref = mb
		}
		stats, cut, err := ops.DiffStat(ctx, worktree, ref)
		if err != nil {
			return DiffMsg{Err: err}
		}
		res, err := ops.Diff(ctx, worktree, ref, 0)
		return DiffMsg{Files: stats, FilesCut: cut, Result: res, Err: err}
	}, nil
}

// cycleOutsideDiff is D on an agent that has no worktree and no branch of its
// own (one Arbor did not start, or one it started in a shared folder): normal,
// the folder it works in against HEAD (what is changed there and not
// committed), the folder's turns, normal.
func (m *State) cycleOutsideDiff(key string, info tree.BranchInfo) tea.Cmd {
	d := &m.agents.Diff
	cur := diffOff
	if d.Key == key {
		cur = d.Mode
	}
	if !filepath.IsAbs(info.ClaudeCwd) {
		m.host.SetNotice(m.noFolderYet())
		return nil
	}
	next := diffHead
	switch cur {
	case diffHead:
		next = diffTurns
	case diffTurns, diffFork, diffBase:
		next = diffOff
	case diffOff:
	}
	d.Gen++
	*d = diffState{Mode: next, Key: key, Owner: m.notesOwner(key), Gen: d.Gen}
	if next == diffOff {
		return nil
	}
	return m.readDiff(next, info)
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
	} else {
		d.Files, d.FilesCut = msg.Files, msg.FilesCut
		if msg.Turn != nil {
			d.Turn = *msg.Turn
		}
		if msg.Result != nil {
			m.notesNewText(msg.Result.Text, msg.Result.Truncated) // the line cursor found again, notes whose code changed marked (diff_notes.go)
		} else {
			m.notesCheck()
		}
	}
	m.notesShows() // the diff that has the keys: the notes are on now, or why not (diff_notes.go)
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
	node, info := m.diffNodeFor(d.Key)
	if node == nil {
		*d = diffState{Gen: d.Gen}
		return "", false
	}
	words := m.diffWords(d.Mode, info)
	if d.Mode == diffTurns {
		words = d.Turn.Against
	}
	where := info.Branch
	if folderDiff(info) {
		where = common.DisplayPath(info.ClaudeCwd, m.host.UserHome())
		if with := m.folderCompany(d.Key, info.ClaudeCwd); len(with) > 0 && d.Mode == diffHead {
			words = "the whole folder's changes against HEAD; they may include work by " + strings.Join(with, ", ")
		}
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
	if d.Mode == diffTurns {
		p.Turn, p.After, p.Dim = d.Turn.Strip, d.Turn.After, d.Turn.Dim
		p.Keys = "[ ]: other turn   D: next view   Shift+Up/Down or wheel: scroll"
		if d.Err == "" && !d.Loading && d.Turn.Why != "" {
			p.Note = d.Turn.Why
		}
	}
	m.notesDraw(&p) // the notes' marks, line cursor, box and footer (diff_notes.go)
	drawn := ui.DrawDiffPane(p)
	d.Scroll = drawn.Scroll
	m.agents.Notes.firstShown = drawn.FirstLine
	return drawn.Text, true
}

// shortSHA is the first seven characters of a commit id.
func shortSHA(s string) string {
	if len(s) > 7 {
		return s[:7]
	}
	return s
}

// diffWords is how a mode names what it compares with; a turn names itself
// (its agent, its number and its time), so a note written on it says which.
func (m *State) diffWords(mode diffMode, info tree.BranchInfo) string {
	if mode == diffTurns {
		return m.agents.Diff.Turn.Words
	}
	_, words := diffRef(mode, info)
	return words
}

// turnShown is the turns view of the diff pane: which turn is asked for,
// which of the agent's entries there are, and what the header says about the
// one read.
type turnShown struct {
	Want    int   // the sequence number asked for, 0 for the latest
	Seqs    []int // the agent's entries in the folder's timeline, oldest first
	Cur     int   // the sequence number shown, 0 for none
	Strip   string
	Words   string
	Against string
	After   []string
	Why     string // the reason there is no diff to show
	Dim     bool   // a gap entry, drawn dim
}

// turnViewOps is the part of the turn store and the timeline the turns view
// reads. A test's diffOps that also has these methods replaces them.
type turnViewOps interface {
	RepoRoot(ctx context.Context, dir string) (string, error)
	RepoID(root string) (string, error)
	Timeline(repoID string) (workspace.Timeline, error)
	Turn(ctx context.Context, repoID, root, record string) ([]gitwork.FileStat, bool, *gitwork.DiffResult, error)
}

type realTurnView struct {
	ws *workspace.Workspace
	g  *gitwork.Git
}

func (o realTurnView) RepoRoot(ctx context.Context, dir string) (string, error) {
	return o.g.RepoRoot(ctx, dir)
}

func (o realTurnView) RepoID(root string) (string, error) { return turnRepoID(root) }

func (o realTurnView) Timeline(repoID string) (workspace.Timeline, error) {
	return o.ws.ReadTimeline(repoID)
}

func (o realTurnView) Turn(ctx context.Context, repoID, root, record string) ([]gitwork.FileStat, bool, *gitwork.DiffResult, error) {
	if _, err := os.Lstat(filepath.Join(o.ws.TurnsDir(), repoID+".git")); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, false, nil, gitwork.ErrTurnSnapshotMissing
		}
		return nil, false, nil, err
	}
	s, err := o.g.OpenTurnStore(ctx, repoID, root)
	if err != nil {
		return nil, false, nil, err
	}
	stats, cut, err := s.DiffTurnStat(ctx, record)
	if err != nil {
		return nil, false, nil, err
	}
	res, err := s.DiffTurn(ctx, record, 0)
	return stats, cut, res, err
}

func (m *State) turnView() (turnViewOps, error) {
	if o, ok := m.agents.diffOps.(turnViewOps); ok {
		return o, nil
	}
	if m.host == nil || m.host.Workspace() == nil {
		return nil, errors.New("Arbor's home is not open")
	}
	g, err := gitwork.New(m.host.Workspace().Home())
	if err != nil {
		return nil, err
	}
	return realTurnView{ws: m.host.Workspace(), g: g}, nil
}

type turnQuery struct {
	dir, name, key, root, why string
	want                      int
	lock                      func(repoID string) func()
}

func (m *State) diffRow(key string) (Row, bool) {
	for _, r := range m.agentRowsWith(false) {
		if r.Key == key && !r.Head && !r.Header {
			return r, true
		}
	}
	return Row{}, false
}

func (m *State) turnsReader(info tree.BranchInfo) (func(ctx context.Context) DiffMsg, error) {
	ops, q, err := m.turnsQuery(info)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context) DiffMsg { return readTurn(ctx, ops, q) }, nil
}

func (m *State) turnsQuery(info tree.BranchInfo) (turnViewOps, turnQuery, error) {
	ops, err := m.turnView()
	if err != nil {
		return nil, turnQuery{}, err
	}
	d := &m.agents.Diff
	q := turnQuery{want: d.Turn.Want}
	if row, ok := m.diffRow(d.Key); ok {
		q.name, q.key = firstText(row.Name, row.Key), row.Key
		if dir := m.agentDir(row); filepath.IsAbs(dir) {
			q.dir = filepath.Clean(dir)
		}
	}
	if q.dir == "" {
		q.dir = firstText(info.Worktree, info.ClaudeCwd)
	}
	if !filepath.IsAbs(q.dir) {
		return nil, turnQuery{}, errors.New("Arbor doesn't know which folder that agent works in yet")
	}
	if q.name == "" {
		q.name = "this agent"
	}
	q.root, q.why = m.turnsWorkTree(q.dir), m.turnsRefusal(q.dir)
	if m.agents.turns != nil {
		e := m.agents.turns.engine
		q.lock = func(repoID string) func() {
			rl := e.repoLock(repoID)
			rl.RLock()
			return rl.RUnlock
		}
	}
	return ops, q, nil
}

func (m *State) refreshTurnView() tea.Cmd {
	d := &m.agents.Diff
	if d.Mode != diffTurns || d.Loading || d.Err != "" || d.Turn.Cur == 0 || !m.diffOn() {
		return nil
	}
	_, info := m.diffNodeFor(d.Key)
	ops, q, err := m.turnsQuery(info)
	if err != nil {
		return nil
	}
	q.want = d.Turn.Cur
	have, gen, parent := append([]int(nil), d.Turn.Seqs...), d.Gen, m.agentsCtx()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, diffTimeout)
		defer cancel()
		seqs, ok := turnSeqs(ctx, ops, q)
		if !ok || slices.Equal(seqs, have) {
			return nil
		}
		msg := readTurn(ctx, ops, q)
		msg.Gen = gen
		return msg
	}
}

func turnSeqs(ctx context.Context, ops turnViewOps, q turnQuery) ([]int, bool) {
	if q.why != "" {
		return nil, false
	}
	root := q.root
	if root == "" {
		r, err := ops.RepoRoot(ctx, q.dir)
		if err != nil {
			return nil, false
		}
		root = filepath.Clean(r)
	}
	repoID, err := ops.RepoID(root)
	if err != nil {
		return nil, false
	}
	if q.lock != nil {
		defer q.lock(repoID)()
	}
	tl, err := ops.Timeline(repoID)
	if err != nil {
		return nil, false
	}
	entries, _ := turnList(tl, root, q)
	var seqs []int
	for _, e := range entries {
		seqs = append(seqs, e.Seq)
	}
	return seqs, true
}

func turnList(tl workspace.Timeline, root string, q turnQuery) ([]workspace.TurnEntry, []time.Time) {
	var entries []workspace.TurnEntry
	var starts []time.Time
	own := false
	for _, tr := range tl.Trees {
		if tr.Root != root {
			continue
		}
		for i, e := range tr.Turns {
			if !turnMine(e, q.key, q.name) || e.Kind == workspace.TurnKindGap && !own {
				continue
			}
			own = own || e.Kind == workspace.TurnKindTurn
			var start time.Time
			if i > 0 {
				start = tr.Turns[i-1].At
			}
			entries, starts = append(entries, e), append(starts, start)
		}
	}
	return entries, starts
}

const turnsUnseen = "Arbor can't see edits you make yourself or edits by programs it does not watch."

func turnWhy(why string) DiffMsg { return DiffMsg{Turn: &turnShown{Why: why}} }

func turnClock(t time.Time) string { return t.Local().Format("15:04") }

func turnStamp(start, end time.Time) string {
	day := func(t time.Time) string {
		if t.Local().YearDay() == time.Now().YearDay() && t.Local().Year() == time.Now().Year() {
			return ""
		}
		return t.Local().Format("Jan 2 ")
	}
	if start.IsZero() {
		return day(end) + turnClock(end)
	}
	return day(start) + turnClock(start) + " to " + day(end) + turnClock(end)
}

func turnAttribution(e workspace.TurnEntry, name string) string {
	switch e.Attribution {
	case workspace.TurnOnly:
		return "only " + name
	case workspace.TurnShared:
		var others []string
		for _, w := range e.Working {
			if w != name {
				others = append(others, w)
			}
		}
		if len(others) == 0 {
			return "shared (view only)"
		}
		return "shared with " + strings.Join(others, ", ") + " (view only)"
	}
	return "unclear"
}

func turnMine(e workspace.TurnEntry, key, name string) bool {
	if e.Kind == workspace.TurnKindGap {
		return true
	}
	if len(e.WorkingKeys) > 0 && key != "" {
		for _, k := range e.WorkingKeys {
			if k == key {
				return true
			}
		}
		return false
	}
	for _, w := range e.Working {
		if w == name {
			return true
		}
	}
	return false
}

func readTurn(ctx context.Context, ops turnViewOps, q turnQuery) DiffMsg {
	vanished := false
	msg := readTurnOnce(ctx, ops, q, &vanished)
	if vanished {
		msg = readTurnOnce(ctx, ops, q, &vanished)
	}
	return msg
}

func readTurnOnce(ctx context.Context, ops turnViewOps, q turnQuery, vanished *bool) DiffMsg {
	if q.why != "" {
		return turnWhy("Arbor keeps no turns of this folder: " + common.CleanLine(q.why, 200))
	}
	root := q.root
	if root == "" {
		r, err := ops.RepoRoot(ctx, q.dir)
		if err != nil {
			return turnWhy("Arbor keeps no turns of this folder: " + common.CleanLine(err.Error(), 200))
		}
		root = filepath.Clean(r)
	}
	repoID, err := ops.RepoID(root)
	if err != nil {
		return turnWhy("Arbor keeps no turns of this folder: " + common.CleanLine(err.Error(), 200))
	}
	if q.lock != nil {
		defer q.lock(repoID)()
	}
	tl, err := ops.Timeline(repoID)
	if err != nil {
		return DiffMsg{Err: err}
	}
	entries, starts := turnList(tl, root, q)
	if len(entries) == 0 {
		return turnWhy("No turns recorded for " + q.name + " in this folder yet. Arbor takes a snapshot each time an agent starts and finishes working there. " + turnsUnseen)
	}
	at := len(entries) - 1
	for i, e := range entries {
		if q.want != 0 && e.Seq == q.want {
			at = i
		}
	}
	e, start := entries[at], starts[at]
	pos, total := at+1, len(entries)
	ts := &turnShown{Want: e.Seq, Cur: e.Seq, Dim: e.Kind == workspace.TurnKindGap}
	for _, x := range entries {
		ts.Seqs = append(ts.Seqs, x.Seq)
	}
	label := fmt.Sprintf("turn %d of %d", pos, total)
	ts.Words = fmt.Sprintf("of %s's turn %d (%s)", q.name, pos, turnStamp(start, e.At))
	ts.Against = "the folder's changes during " + q.name + "'s turn " + fmt.Sprint(pos)
	if e.Kind == workspace.TurnKindGap {
		label = fmt.Sprintf("gap %d of %d", pos, total)
		ts.Words = fmt.Sprintf("of a gap in the folder's timeline (%s)", turnStamp(start, e.At))
		ts.Against = "the folder's changes between turns"
	}
	if len(e.Notes) > 0 {
		ts.Against += ": " + strings.Join(e.Notes, "; ")
	}
	strip := []string{label, turnStamp(start, e.At)}
	finish := func(counts string) {
		if counts != "" {
			strip = append(strip, counts)
		}
		strip = append(strip, turnAttribution(e, q.name))
		ts.Strip = strings.Join(strip, " · ")
	}
	for _, l := range e.LeftOut {
		if len(ts.After) >= 10 {
			ts.After = append(ts.After, fmt.Sprintf("not captured: and %d more", len(e.LeftOut)-10))
			break
		}
		ts.After = append(ts.After, "not captured: "+common.CleanLine(l.Path, 120)+" ("+common.CleanLine(l.Why, 80)+")")
	}
	if e.Incomplete != nil {
		ts.After = append(ts.After, fmt.Sprintf("incomplete: %d files changed while being read (%s to %s)", e.Incomplete.Files, turnClock(e.Incomplete.Start), turnClock(e.Incomplete.End)))
	}
	ts.After = append(ts.After, turnsUnseen)
	kindWord := "turn"
	if e.Kind == workspace.TurnKindGap {
		kindWord = "gap"
	}
	gone := "This turn's snapshot is gone from Arbor's store (it was pruned or damaged), so its diff can't be shown."
	switch {
	case e.Missing:
		finish("")
		ts.Why = gone
		return DiffMsg{Turn: ts}
	case e.Record == "":
		finish("")
		ts.Why = "Nothing in the folder changed during this " + kindWord + ". " + turnsUnseen
		if len(e.Notes) > 0 {
			ts.Why = "This entry has no diff (" + strings.Join(e.Notes, "; ") + "). " + turnsUnseen
		}
		return DiffMsg{Turn: ts}
	}
	stats, cut, res, err := ops.Turn(ctx, repoID, root, e.Record)
	if err != nil {
		if errors.Is(err, gitwork.ErrTurnSnapshotMissing) {
			*vanished = true
			finish("")
			ts.Why = gone
			return DiffMsg{Turn: ts}
		}
		return DiffMsg{Err: err}
	}
	if len(stats) == 0 {
		finish("0 files")
		ts.Why = "Nothing in the folder changed during this " + kindWord + ". " + turnsUnseen
		return DiffMsg{Turn: ts}
	}
	added, deleted := 0, 0
	for _, s := range stats {
		added, deleted = added+s.Added, deleted+s.Deleted
	}
	files := common.Plural(len(stats), "file")
	if cut {
		files = fmt.Sprint(len(stats), "+ files")
	}
	finish(fmt.Sprintf("%s +%d -%d", files, added, deleted))
	return DiffMsg{Files: stats, FilesCut: cut, Result: res, Turn: ts}
}

// stepTurn is [ (dir -1, an older entry) and ] (dir 1, a newer one) while the
// diff pane shows turns; anywhere else it says how to get there.
func (m *State) stepTurn(dir int) (tea.Cmd, bool) {
	d := &m.agents.Diff
	if !m.diffOn() || d.Mode != diffTurns {
		m.host.SetNotice("[ and ] step through an agent's turns: press D until the diff pane shows them")
		return nil, true
	}
	t := d.Turn
	if len(t.Seqs) == 0 {
		m.host.SetNotice("No turns to step through yet")
		return nil, true
	}
	at := len(t.Seqs) - 1
	for i, s := range t.Seqs {
		if s == t.Cur {
			at = i
		}
	}
	to := at + dir
	switch {
	case to < 0:
		m.host.SetNotice("This is the oldest entry Arbor kept for this agent")
		return nil, true
	case to >= len(t.Seqs):
		m.host.SetNotice("This is the latest entry")
		return nil, true
	}
	_, info := m.diffNodeFor(d.Key)
	owner, key := d.Owner, d.Key
	n := &m.agents.Notes
	n.Cursor, n.Anchor, n.armMaybe, n.armCold, n.waitN = -1, -1, false, false, 0
	d.Gen++
	*d = diffState{Mode: diffTurns, Key: key, Owner: owner, Gen: d.Gen, Turn: turnShown{Want: t.Seqs[to], Seqs: t.Seqs, Cur: t.Seqs[to]}}
	cmd := m.readDiff(diffTurns, info)
	if n.Focus {
		m.host.SetNotice(m.notesWaitWhy())
	}
	return cmd, true
}
