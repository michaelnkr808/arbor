package agentsview

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/gitwork"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/review"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const (
	turnIdleReads   = 2
	turnUnreadPolls = 3
	turnMaxCaptures = 2
	turnSweepEvery  = 10 * time.Minute
	turnGCEvery     = time.Hour
	turnLooseMost   = 2000
	turnRetryFirst  = time.Minute
	turnRetryMost   = 30 * time.Minute
)

const (
	turnNoteOnePoll    = "may include a short earlier turn"
	turnNoteGap        = "changed while no agent was working"
	turnNoteFoldedGap  = "may include changes made while no agent was working"
	turnNoteFoldEdits  = "may include edits made just before it started"
	turnNoteFirst      = "the first snapshot of this folder, so this turn has no diff"
	turnNoteBaseGone   = "the snapshot before this turn was gone, so this turn has no diff"
	turnNoteIncomplete = "files changed while being read"
)

type turnRead uint8

const (
	turnUnread turnRead = iota
	turnWorking
	turnIdle
	turnNeedsYou
	turnEnded
)

type turnSeen struct {
	Key, Name, Dir string
	Read           turnRead
	Unseen         bool
}

type turnEdge struct {
	Key, Name, Dir string
	Edge           string
	At             time.Time
	Notes          []string
	Unclear        bool
	Fresh          bool
}

type turnAgent struct {
	name, dir  string
	open       bool
	missed     int
	working    int
	idle       int
	unread     int
	lastRead   time.Time
	unreadMost time.Duration
}

type turnAgents map[string]*turnAgent

func claudeTurnRead(s claudecode.State) turnRead {
	switch s {
	case claudecode.StateWorking:
		return turnWorking
	case claudecode.StateIdle:
		return turnIdle
	case claudecode.StateNeedsYou:
		return turnNeedsYou
	case claudecode.StateDone, claudecode.StateFailed, claudecode.StateStopped:
		return turnEnded
	case claudecode.StateUnknown:
	}
	return turnUnread
}

func screenTurnRead(s CodexState) turnRead {
	switch s {
	case CodexWorking:
		return turnWorking
	case CodexIdle:
		return turnIdle
	case CodexNeedsYou:
		return turnNeedsYou
	case CodexStarting:
	}
	return turnUnread
}

func paneTurnRead(p CodexPane) turnRead {
	if p.Unread && !p.told && p.State == CodexIdle {
		return turnUnread
	}
	return screenTurnRead(p.State)
}

func (m *State) turnReads(msg ClaudePollMsg) []turnSeen {
	a := &m.agents
	panes := map[string]turnRead{}
	add := func(ok bool, list []CodexPane, codex bool) {
		for _, p := range list {
			key, counts := programs.CodexKey(p.Name), true
			if !codex {
				k := programs.ByRuntime(p.Runtime)
				key, counts = k.RowKey(p.Name), countsScreen(k)
			}
			read := turnUnread
			if ok && counts {
				read = paneTurnRead(p)
			}
			panes[key] = read
		}
	}
	add(msg.Codex.Ok, a.CodexPanes, true)
	add(msg.OpenCode.Ok, a.OpenCodePanes, false)
	add(msg.Basic.Ok, a.BasicPanes, false)
	seen := turnReadsOf(m.agentRowsWith(false), msg.Err != nil || a.EmptyPolls > 0, panes, m.agentDir)
	for i := range seen {
		seen[i].Unseen = m.turnUnseen(seen[i].Key)
	}
	return seen
}

func turnReadsOf(rows []Row, claudeUnread bool, panes map[string]turnRead, dirOf func(Row) string) []turnSeen {
	var out []turnSeen
	seen := map[string]bool{}
	for _, r := range rows {
		if r.Key == "" || seen[r.Key] || r.Head || r.Header || r.Worker || r.FinishedGroup || r.WorkersGroup || r.Remote != nil {
			continue
		}
		dir := dirOf(r)
		if dir == "" || !filepath.IsAbs(dir) {
			continue
		}
		read := turnUnread
		if r.Session != nil {
			if !claudeUnread {
				read = claudeTurnRead(r.Session.State)
			}
		} else if pr, ok := panes[r.Key]; ok {
			read = pr
		} else {
			continue
		}
		seen[r.Key] = true
		out = append(out, turnSeen{Key: r.Key, Name: firstText(r.Name, r.Key), Dir: filepath.Clean(dir), Read: read})
	}
	return out
}

func (ag turnAgents) step(seen []turnSeen, at time.Time) []turnEdge {
	var edges []turnEdge
	here := map[string]bool{}
	for _, s := range seen {
		here[s.Key] = true
		a := ag[s.Key]
		fresh := a != nil && a.missed == 0
		if a == nil {
			a = &turnAgent{lastRead: at}
			ag[s.Key] = a
		}
		a.name, a.missed = s.Name, 0
		if !a.open {
			a.dir = s.Dir
		}
		if s.Read == turnUnread {
			if a.open {
				a.unread++
			}
			continue
		}
		a.endUnread(at)
		switch s.Read {
		case turnWorking:
			a.idle = 0
			if !a.open {
				edges = append(edges, a.begin(s.Key, at, fresh))
			}
			a.working++
		case turnNeedsYou:
			a.idle = 0
		case turnIdle:
			if !a.open && s.Unseen {
				start := a.begin(s.Key, at, false)
				a.working = 1
				end := a.close(s.Key, at)
				end.Unclear = true
				edges = append(edges, start, end)
			}
			if a.open {
				a.idle++
				if a.idle >= turnIdleReads {
					edges = append(edges, a.close(s.Key, at))
				}
			}
		case turnEnded:
			if a.open {
				edges = append(edges, a.close(s.Key, at))
			}
		case turnUnread:
		}
	}
	keys := make([]string, 0, len(ag))
	for k := range ag {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if here[k] {
			continue
		}
		a := ag[k]
		a.missed++
		if a.missed < MissesToRemove {
			continue
		}
		if a.open {
			a.endUnread(at)
			edges = append(edges, a.close(k, at))
		}
		delete(ag, k)
	}
	return edges
}

func (a *turnAgent) endUnread(at time.Time) {
	if a.unread > turnUnreadPolls {
		if d := at.Sub(a.lastRead); d > a.unreadMost {
			a.unreadMost = d
		}
	}
	a.unread, a.lastRead = 0, at
}

func (a *turnAgent) begin(key string, at time.Time, fresh bool) turnEdge {
	a.open, a.working, a.unreadMost = true, 0, 0
	return turnEdge{Key: key, Name: a.name, Dir: a.dir, Edge: workspace.TurnEdgeStart, At: at, Fresh: fresh}
}

func (a *turnAgent) close(key string, at time.Time) turnEdge {
	e := turnEdge{Key: key, Name: a.name, Dir: a.dir, Edge: workspace.TurnEdgeEnd, At: at}
	if a.unreadMost > 0 {
		mins := int(math.Ceil(a.unreadMost.Minutes()))
		if mins < 1 {
			mins = 1
		}
		e.Notes = append(e.Notes, fmt.Sprintf("state unread for %d min", mins))
		e.Unclear = true
	}
	if a.working == 1 {
		e.Notes = append(e.Notes, turnNoteOnePoll)
	}
	a.open, a.working, a.idle, a.unread, a.unreadMost = false, 0, 0, 0, 0
	return e
}

type turnOps interface {
	RepoRoot(ctx context.Context, dir string) (string, error)
	WorktreeRoots(ctx context.Context, dir string) ([]string, error)
	RepoID(root string) (string, error)
	OpenStore(ctx context.Context, repoID, root string) (turnStore, error)
}

type turnStore interface {
	workspace.TurnRefs
	Capture(ctx context.Context, workTree, prevBase string) (*gitwork.TurnCapture, error)
	UpdateTurnRef(ctx context.Context, ref, record string) error
}

type turnTidier interface {
	Tidy(ctx context.Context, bases []string) error
	LooseObjects() int
}

type gitTurnOps struct{ g *gitwork.Git }

func (o gitTurnOps) RepoRoot(ctx context.Context, dir string) (string, error) {
	return o.g.RepoRoot(ctx, dir)
}

func (o gitTurnOps) RepoID(root string) (string, error) { return turnRepoID(root) }

func (o gitTurnOps) WorktreeRoots(ctx context.Context, dir string) ([]string, error) {
	out, err := review.GitOutput(ctx, dir, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	var roots []string
	for _, one := range strings.Split(string(out), "\n\n") {
		if strings.Contains(one+"\n", "\nbare\n") {
			continue
		}
		for _, w := range review.ParseWorktrees([]byte(one)) {
			roots = append(roots, w.Dir)
		}
	}
	if len(roots) == 0 {
		return nil, errors.New("git listed no worktrees")
	}
	return roots, nil
}

func (o gitTurnOps) OpenStore(ctx context.Context, repoID, root string) (turnStore, error) {
	s, err := o.g.OpenTurnStore(ctx, repoID, root)
	if err != nil {
		return nil, err
	}
	return s, nil
}

var errTurnsNoRepo = errors.New("Arbor can't tell which repository this folder belongs to")

func turnRepoID(root string) (string, error) {
	dotgit := filepath.Join(root, ".git")
	info, err := os.Stat(dotgit)
	if err != nil {
		return "", errTurnsNoRepo
	}
	common := dotgit
	switch {
	case info.IsDir():
	case info.Mode().IsRegular():
		gitdir := linkedWorktreeGitdir(dotgit)
		if gitdir == "" {
			return "", errTurnsNoRepo
		}
		if !filepath.IsAbs(gitdir) {
			gitdir = filepath.Join(root, gitdir)
		}
		common = gitdir
		if cd := strings.TrimSpace(readSmallFile(filepath.Join(gitdir, "commondir"))); cd != "" {
			if !filepath.IsAbs(cd) {
				cd = filepath.Join(gitdir, cd)
			}
			common = cd
		}
	default:
		return "", errTurnsNoRepo
	}
	real, err := filepath.EvalSymlinks(common)
	if err != nil {
		return "", errTurnsNoRepo
	}
	sum := sha256.Sum256([]byte(filepath.Clean(real)))
	return hex.EncodeToString(sum[:12]), nil
}

type turnJob struct {
	edge      string
	trigger   string
	agents    map[string]string
	notes     []string
	unclear   bool
	foldedGap bool
	fold      bool
	foldEdits bool
	shared    bool
	opened    time.Time
}

func mergeTurnJobs(a, b *turnJob) *turnJob {
	out := &turnJob{edge: workspace.TurnEdgeStart, trigger: a.trigger, unclear: a.unclear || b.unclear, foldedGap: a.foldedGap || b.foldedGap,
		fold: a.fold, foldEdits: a.foldEdits || b.foldEdits, shared: a.shared || b.shared, opened: a.opened}
	switch {
	case b.edge == workspace.TurnEdgeEnd:
		out.edge, out.trigger, out.fold = workspace.TurnEdgeEnd, b.trigger, false
		switch {
		case a.edge != workspace.TurnEdgeStart:
		case a.fold:
			out.foldEdits = true
		default:
			out.foldedGap = true
		}
	case a.edge == workspace.TurnEdgeEnd:
		out.edge, out.fold = workspace.TurnEdgeEnd, false
	}
	out.agents = map[string]string{}
	for k, n := range a.agents {
		out.agents[k] = n
	}
	for k, n := range b.agents {
		out.agents[k] = n
	}
	out.notes = unionWords(a.notes, b.notes)
	if a.edge == workspace.TurnEdgeEnd && b.edge == workspace.TurnEdgeStart {
		out.unclear = true
		out.notes = unionWords(out.notes, []string{turnNoteFoldedGap})
	}
	return out
}

func (j *turnJob) names() []string {
	var out []string
	for _, n := range j.agents {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

func (j *turnJob) keys() []string {
	var out []string
	for k := range j.agents {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func copyAgents(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, n := range m {
		out[k] = n
	}
	return out
}

func unionWords(a, b []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, w := range append(append([]string{}, a...), b...) {
		if !seen[w] {
			seen[w] = true
			out = append(out, w)
		}
	}
	return out
}

type turnTree struct {
	root, repoID string
	open         map[string]string
	since        map[string]string
	overlap      map[string]bool
	folded       bool
	snapAt       time.Time
	job          *turnJob
	running      bool
	base         string
	loaded       bool
}

func (t *turnTree) enqueue(j *turnJob) {
	if t.job == nil {
		t.job = j
		return
	}
	t.job = mergeTurnJobs(t.job, j)
}

func (t *turnTree) apply(ed turnEdge) {
	switch ed.Edge {
	case workspace.TurnEdgeStart:
		quiet := len(t.since) == 0
		t.open[ed.Key] = ed.Name
		t.since[ed.Key] = ed.Name
		if quiet {
			t.enqueue(&turnJob{edge: workspace.TurnEdgeStart, trigger: ed.Name, agents: map[string]string{ed.Key: ed.Name}, fold: ed.Fresh, opened: ed.At})
		}
	case workspace.TurnEdgeEnd:
		delete(t.open, ed.Key)
		t.since[ed.Key] = ed.Name
		j := &turnJob{edge: workspace.TurnEdgeEnd, trigger: ed.Name, agents: copyAgents(t.since), notes: ed.Notes, unclear: ed.Unclear, shared: t.overlap[ed.Key]}
		delete(t.overlap, ed.Key)
		if t.overlap == nil {
			t.overlap = map[string]bool{}
		}
		for k := range t.open {
			t.overlap[k] = true
		}
		t.since = copyAgents(t.open)
		t.enqueue(j)
	}
}

type turnEngine struct {
	ws  *workspace.Workspace
	ops turnOps
	now func() time.Time

	mu         sync.Mutex
	roots      map[string]string
	refused    map[string]*turnRefused
	failed     map[string]string
	resolving  map[string]bool
	unresolved []string
	held       map[string][]turnEdge
	trees      map[string]*turnTree
	pumping    bool
	sweepDue   bool
	sweeping   bool
	lastSweep  time.Time
	writer     *workspace.TurnsWriter
	wake       chan struct{}
	slots      chan struct{}

	prepMu    sync.Mutex
	stores    map[string]turnStore
	repaired  map[string]bool
	repairs   map[string]workspace.TurnRepair
	repoLocks map[string]*sync.RWMutex
	lastGC    map[string]time.Time
	untidy    map[string]bool
}

func newTurnEngine(ws *workspace.Workspace, ops turnOps) *turnEngine {
	return &turnEngine{
		ws: ws, ops: ops, now: time.Now,
		roots: map[string]string{}, refused: map[string]*turnRefused{}, failed: map[string]string{},
		resolving: map[string]bool{}, held: map[string][]turnEdge{}, trees: map[string]*turnTree{},
		wake: make(chan struct{}, 1), slots: make(chan struct{}, turnMaxCaptures),
		stores: map[string]turnStore{}, repaired: map[string]bool{}, repairs: map[string]workspace.TurnRepair{},
		repoLocks: map[string]*sync.RWMutex{}, lastGC: map[string]time.Time{}, untidy: map[string]bool{},
	}
}

type turnRefused struct {
	why   string
	retry time.Time
	wait  time.Duration
}

func (e *turnEngine) refuseLocked(key, why string) {
	wait := turnRetryFirst
	if r := e.refused[key]; r != nil {
		wait = min(2*r.wait, turnRetryMost)
	}
	e.refused[key] = &turnRefused{why: why, retry: e.now().Add(wait), wait: wait}
}

func (e *turnEngine) blockedLocked(key string) bool {
	r := e.refused[key]
	return r != nil && e.now().Before(r.retry)
}

func (e *turnEngine) whyLocked(key string) string {
	if r := e.refused[key]; r != nil {
		return r.why
	}
	return ""
}

func (e *turnEngine) queueLocked(dir string) {
	if _, ok := e.roots[dir]; ok || e.resolving[dir] || e.blockedLocked(dir) {
		return
	}
	e.resolving[dir] = true
	e.unresolved = append(e.unresolved, dir)
}

type turnWatch struct {
	agents turnAgents
	engine *turnEngine
}

func (m *State) watchTurns(msg ClaudePollMsg) tea.Cmd {
	if m.readOnly || m.host == nil || m.host.Workspace() == nil {
		return nil
	}
	w := m.turnWatcher()
	seen := m.turnReads(msg)
	edges := w.agents.step(seen, msg.At)
	cmd := tea.Batch(w.engine.take(m.agentsCtx(), seen, edges), m.refreshTurnView(), m.repairTurnsAtStart())
	m.showTurnRepairs()
	return cmd
}

func (m *State) turnWatcher() *turnWatch {
	if m.agents.turns == nil {
		m.agents.turns = &turnWatch{agents: turnAgents{}, engine: newTurnEngine(m.host.Workspace(), nil)}
	}
	return m.agents.turns
}

func (m *State) turnsWorkTree(dir string) string {
	if m.agents.turns == nil || dir == "" {
		return ""
	}
	e := m.agents.turns.engine
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.roots[filepath.Clean(dir)]
}

func (m *State) turnsRefusal(dir string) string {
	if m.agents.turns == nil || dir == "" {
		return ""
	}
	e := m.agents.turns.engine
	e.mu.Lock()
	defer e.mu.Unlock()
	dir = filepath.Clean(dir)
	if why := e.whyLocked(dir); why != "" {
		return why
	}
	return e.whyLocked(e.roots[dir])
}

func (e *turnEngine) take(ctx context.Context, seen []turnSeen, edges []turnEdge) tea.Cmd {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, s := range seen {
		e.queueLocked(s.Dir)
	}
	for _, ed := range edges {
		e.route(ed)
	}
	if e.writer != nil && e.now().Sub(e.lastSweep) >= turnSweepEvery {
		e.sweepDue = true
	}
	if !e.workLocked() {
		return nil
	}
	if e.pumping {
		e.poke()
		return nil
	}
	e.pumping = true
	return func() tea.Msg {
		e.pump(ctx)
		return nil
	}
}

func (e *turnEngine) route(ed turnEdge) {
	if root, ok := e.roots[ed.Dir]; ok {
		e.applyLocked(root, ed)
		return
	}
	if e.blockedLocked(ed.Dir) {
		return
	}
	e.queueLocked(ed.Dir)
	e.held[ed.Dir] = append(e.held[ed.Dir], ed)
}

func (e *turnEngine) applyLocked(root string, ed turnEdge) {
	t := e.trees[root]
	if t == nil || e.blockedLocked(root) {
		return
	}
	t.apply(ed)
}

func (e *turnEngine) workLocked() bool {
	if len(e.unresolved) > 0 || e.sweepDue && !e.sweeping {
		return true
	}
	for _, t := range e.trees {
		if t.job != nil && !t.running {
			return true
		}
	}
	return false
}

func (e *turnEngine) poke() {
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

func (e *turnEngine) gitOps() turnOps {
	e.prepMu.Lock()
	defer e.prepMu.Unlock()
	if e.ops == nil {
		g, err := gitwork.New(e.ws.Home())
		if err != nil {
			return nil
		}
		e.ops = gitTurnOps{g: g}
	}
	return e.ops
}

func (e *turnEngine) pump(ctx context.Context) {
	var wg sync.WaitGroup
	for {
		e.mu.Lock()
		dirs := e.unresolved
		e.unresolved = nil
		e.mu.Unlock()
		if len(dirs) > 0 {
			e.resolve(ctx, dirs)
		}
		e.mu.Lock()
		if e.sweepDue && !e.sweeping {
			e.sweepDue, e.sweeping = false, true
			wg.Add(1)
			go func() {
				defer wg.Done()
				e.sweep(ctx)
				e.mu.Lock()
				e.sweeping = false
				e.mu.Unlock()
				e.poke()
			}()
		}
		roots := make([]string, 0, len(e.trees))
		for r := range e.trees {
			roots = append(roots, r)
		}
		sort.Strings(roots)
		busy := false
		for _, r := range roots {
			t := e.trees[r]
			if t.job != nil && !t.running {
				t.running = true
				wg.Add(1)
				go func() {
					defer wg.Done()
					e.drain(ctx, t)
				}()
			}
			busy = busy || t.running
		}
		if !busy && len(e.unresolved) == 0 && (!e.sweepDue || e.sweeping) || ctx.Err() != nil {
			e.pumping = false
			e.mu.Unlock()
			wg.Wait()
			return
		}
		e.mu.Unlock()
		select {
		case <-e.wake:
		case <-ctx.Done():
		}
	}
}

func (e *turnEngine) resolve(ctx context.Context, dirs []string) {
	ops := e.gitOps()
	for _, dir := range dirs {
		var root, id string
		err := errTurnsNoRepo
		if ops != nil {
			if root, err = ops.RepoRoot(ctx, dir); err == nil {
				root = filepath.Clean(root)
				id, err = ops.RepoID(root)
			}
		}
		e.mu.Lock()
		delete(e.resolving, dir)
		edges := e.held[dir]
		delete(e.held, dir)
		if err != nil {
			e.refuseLocked(dir, err.Error())
		} else {
			delete(e.refused, dir)
			e.roots[dir] = root
			if e.trees[root] == nil {
				e.trees[root] = &turnTree{root: root, repoID: id, open: map[string]string{}, since: map[string]string{}}
			}
			for _, ed := range edges {
				e.applyLocked(root, ed)
			}
		}
		e.mu.Unlock()
	}
}

func (e *turnEngine) drain(ctx context.Context, t *turnTree) {
	rl := e.repoLock(t.repoID)
	for {
		rl.RLock()
		e.slots <- struct{}{}
		e.mu.Lock()
		j := t.job
		t.job = nil
		done := j == nil || ctx.Err() != nil
		if done {
			t.running = false
		}
		e.mu.Unlock()
		var st turnStore
		if !done {
			st = e.runJob(ctx, t, j)
		}
		<-e.slots
		rl.RUnlock()
		if done {
			e.poke()
			return
		}
		if st != nil {
			e.collect(ctx, st, t.repoID)
		}
	}
}

func (e *turnEngine) holdWriter() *workspace.TurnsWriter {
	e.prepMu.Lock()
	defer e.prepMu.Unlock()
	e.mu.Lock()
	w := e.writer
	e.mu.Unlock()
	if w != nil {
		return w
	}
	w, ok, err := e.ws.HoldTurnsLock()
	if err != nil || !ok {
		return nil
	}
	_, _ = w.ClearStaleTempIndexes()
	e.mu.Lock()
	e.writer = w
	e.mu.Unlock()
	return w
}

func (e *turnEngine) prepare(ctx context.Context, w *workspace.TurnsWriter, repoID, root string) (turnStore, error) {
	ops := e.gitOps()
	if ops == nil {
		return nil, errTurnsNoRepo
	}
	e.prepMu.Lock()
	defer e.prepMu.Unlock()
	st := e.stores[repoID]
	if st == nil {
		var err error
		if st, err = ops.OpenStore(ctx, repoID, root); err != nil {
			return nil, err
		}
		e.stores[repoID] = st
	}
	if !e.repaired[repoID] {
		rep, err := w.RepairTurns(repoID, st, gitwork.RecoverTurnUndo)
		if err != nil {
			return nil, err
		}
		e.repaired[repoID], e.repairs[repoID] = true, rep
	}
	return st, nil
}

func (e *turnEngine) repoLock(repoID string) *sync.RWMutex {
	e.prepMu.Lock()
	defer e.prepMu.Unlock()
	l := e.repoLocks[repoID]
	if l == nil {
		l = &sync.RWMutex{}
		e.repoLocks[repoID] = l
	}
	return l
}

func turnRefusal(err error) bool {
	return errors.Is(err, gitwork.ErrTurnsNotGit) || errors.Is(err, gitwork.ErrTurnsBare) ||
		errors.Is(err, gitwork.ErrTurnsSparse) || errors.Is(err, gitwork.ErrTurnsNotTop)
}

func (e *turnEngine) runJob(ctx context.Context, t *turnTree, j *turnJob) turnStore {
	w := e.holdWriter()
	if w == nil {
		return nil
	}
	st, err := e.prepare(ctx, w, t.repoID, t.root)
	if err != nil {
		e.fail(t.root, err)
		return nil
	}
	dropped, err := e.capture(ctx, w, st, t, j)
	if err != nil {
		e.fail(t.root, err)
		return nil
	}
	e.dropped(t.repoID, dropped)
	return st
}

func (e *turnEngine) fail(root string, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if turnRefusal(err) {
		e.refuseLocked(root, err.Error())
		if t := e.trees[root]; t != nil {
			t.job = nil
		}
		return
	}
	e.failed[root] = err.Error()
}

func (e *turnEngine) capture(ctx context.Context, w *workspace.TurnsWriter, st turnStore, t *turnTree, j *turnJob) ([]string, error) {
	e.mu.Lock()
	base, loaded, snapAt := t.base, t.loaded, t.snapAt
	e.mu.Unlock()
	if !loaded {
		tl, err := e.ws.ReadTimeline(t.repoID)
		if err != nil {
			return nil, err
		}
		base, snapAt = lastBase(tl, t.root)
	}
	gap := j.opened.Sub(snapAt)
	recent := !snapAt.IsZero() && !j.opened.IsZero() && gap >= 0 && gap <= 2*PollInterval
	c, err := st.Capture(ctx, t.root, base)
	baseGone := false
	if errors.Is(err, gitwork.ErrTurnsBaseGone) {
		baseGone, base = true, ""
		c, err = st.Capture(ctx, t.root, "")
	}
	if err != nil {
		return nil, err
	}
	if j.edge == workspace.TurnEdgeStart && j.fold && recent && base != "" && len(c.Changes) > 0 {
		e.mu.Lock()
		t.base, t.loaded, t.snapAt, t.folded = base, true, snapAt, true
		e.mu.Unlock()
		return nil, nil
	}
	if j.edge == workspace.TurnEdgeStart && (base == "" || len(c.Changes) == 0) {
		e.settle(t, c.Base, turnSnapTime(c, e.now()))
		return nil, nil
	}
	e.mu.Lock()
	folded := t.folded
	e.mu.Unlock()
	foldEdits := j.edge == workspace.TurnEdgeEnd && (j.foldEdits && recent || folded)
	if j.edge == workspace.TurnEdgeEnd && j.foldEdits && !recent {
		j.foldedGap = true
	}
	entry := workspace.TurnEntry{
		At: c.End, Kind: workspace.TurnKindTurn, BaseTree: c.Base,
		Trigger: workspace.TurnTrigger{Agent: j.trigger, Edge: j.edge},
		Notes:   append([]string(nil), j.notes...),
	}
	if entry.At.IsZero() {
		entry.At = e.now()
	}
	for _, l := range c.LeftOut {
		entry.LeftOut = append(entry.LeftOut, workspace.TurnLeftOut{Path: l.Path, Why: l.Reason})
	}
	if c.Incomplete > 0 {
		entry.Incomplete = &workspace.TurnIncomplete{Files: c.Incomplete, Start: c.Start, End: c.End}
		entry.Notes = append(entry.Notes, turnNoteIncomplete)
	}
	unclear := j.unclear || c.Incomplete > 0
	switch {
	case j.edge == workspace.TurnEdgeStart:
		entry.Kind = workspace.TurnKindGap
		entry.Notes = append([]string{turnNoteGap}, entry.Notes...)
		unclear = true
	case base == "" && baseGone:
		entry.Notes = append(entry.Notes, turnNoteBaseGone)
		unclear = true
	case base == "":
		entry.Notes = append(entry.Notes, turnNoteFirst)
		unclear = true
	default:
		entry.Working = j.names()
	}
	if j.foldedGap {
		entry.Notes = unionWords(entry.Notes, []string{turnNoteFoldedGap})
		unclear = true
	}
	if foldEdits {
		entry.Notes = append(entry.Notes, turnNoteFoldEdits)
		unclear = true
	}
	switch {
	case (len(j.agents) > 1 || j.shared) && j.edge == workspace.TurnEdgeEnd:
		entry.Attribution = workspace.TurnShared
	case unclear:
		entry.Attribution = workspace.TurnUnclear
	default:
		entry.Attribution = workspace.TurnOnly
	}
	if entry.Kind == workspace.TurnKindTurn && entry.Working == nil {
		entry.Working = j.names()
	}
	if entry.Working != nil {
		entry.WorkingKeys = j.keys()
	}
	seq, err := w.NextTurnSeq(t.repoID, t.root)
	if err != nil {
		return nil, err
	}
	entry.Seq = seq
	if c.Record != "" {
		entry.Record, entry.Ref = c.Record, gitwork.TurnRefName(t.root, seq)
		if err := st.UpdateTurnRef(ctx, entry.Ref, entry.Record); err != nil {
			return nil, err
		}
	}
	if err := w.AppendTurn(t.repoID, t.root, entry); err != nil {
		if !e.appended(t, seq) {
			if entry.Ref != "" {
				_ = st.DeleteTurnRefs([]string{entry.Ref})
			}
			return nil, err
		}
	}
	e.settle(t, c.Base, entry.At)
	if j.edge == workspace.TurnEdgeEnd {
		e.mu.Lock()
		t.folded = false
		e.mu.Unlock()
	}
	return w.PruneTurns(t.repoID, st)
}

func (e *turnEngine) settle(t *turnTree, base string, at time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	t.base, t.loaded, t.snapAt = base, true, at
	delete(e.failed, t.root)
	delete(e.refused, t.root)
}

func (e *turnEngine) appended(t *turnTree, seq int) bool {
	tl, err := e.ws.ReadTimeline(t.repoID)
	if err != nil {
		return false
	}
	for _, tr := range tl.Trees {
		if tr.Root != t.root {
			continue
		}
		for _, en := range tr.Turns {
			if en.Seq == seq {
				return true
			}
		}
	}
	return false
}

func lastBase(tl workspace.Timeline, root string) (string, time.Time) {
	for _, tr := range tl.Trees {
		if tr.Root == root && len(tr.Turns) > 0 {
			last := tr.Turns[len(tr.Turns)-1]
			return last.BaseTree, last.At
		}
	}
	return "", time.Time{}
}

func turnSnapTime(c *gitwork.TurnCapture, now time.Time) time.Time {
	if c.End.IsZero() {
		return now
	}
	return c.End
}

func (e *turnEngine) dropped(repoID string, refs []string) {
	if len(refs) == 0 {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.untidy[repoID] = true
}

func (e *turnEngine) collect(ctx context.Context, st turnStore, repoID string) {
	tidier, ok := st.(turnTidier)
	if !ok {
		return
	}
	e.mu.Lock()
	due, untidy := e.now().Sub(e.lastGC[repoID]) >= turnGCEvery, e.untidy[repoID]
	e.mu.Unlock()
	if !due || !untidy && tidier.LooseObjects() < turnLooseMost {
		return
	}
	rl := e.repoLock(repoID)
	rl.Lock()
	defer rl.Unlock()
	tl, err := e.ws.ReadTimeline(repoID)
	if err != nil {
		return
	}
	e.mu.Lock()
	if e.now().Sub(e.lastGC[repoID]) < turnGCEvery {
		e.mu.Unlock()
		return
	}
	e.lastGC[repoID] = e.now()
	bases := e.basesLocked(repoID, tl)
	e.mu.Unlock()
	if err := tidier.Tidy(ctx, bases); err != nil {
		return
	}
	e.mu.Lock()
	delete(e.untidy, repoID)
	e.mu.Unlock()
}

func (e *turnEngine) basesLocked(repoID string, tl workspace.Timeline) []string {
	seen := map[string]bool{"": true}
	var out []string
	add := func(base string) {
		if !seen[base] {
			seen[base] = true
			out = append(out, base)
		}
	}
	for _, tr := range tl.Trees {
		base, _ := lastBase(tl, tr.Root)
		add(base)
	}
	for _, t := range e.trees {
		if t.repoID == repoID && t.loaded {
			add(t.base)
		}
	}
	sort.Strings(out)
	return out
}

func (e *turnEngine) sweep(ctx context.Context) {
	e.mu.Lock()
	w := e.writer
	e.lastSweep = e.now()
	e.mu.Unlock()
	ops := e.gitOps()
	if w == nil || ops == nil {
		return
	}
	ids, err := e.ws.TurnRepoIDs()
	if err != nil {
		return
	}
	for _, id := range ids {
		tl, err := e.ws.ReadTimeline(id)
		if err != nil {
			continue
		}
		var live []string
		for _, tr := range tl.Trees {
			if liveTurnRoot(ops, id, tr.Root) {
				live = append(live, tr.Root)
			}
		}
		for _, root := range e.knownRoots(id) {
			if liveTurnRoot(ops, id, root) {
				live = append(live, root)
			}
		}
		listed, whole, ok := e.listedWorktrees(ctx, ops, id, live)
		if !ok {
			continue
		}
		var gone []string
		for _, tr := range tl.Trees {
			if !listed[tr.Root] && turnRootGone(ops, id, tr.Root, whole) {
				gone = append(gone, tr.Root)
			}
		}
		st, err := e.prepare(ctx, w, id, live[0])
		if err != nil {
			continue
		}
		rl := e.repoLock(id)
		rl.RLock()
		if len(gone) > 0 {
			refs, _ := w.DropTurnTrees(id, gone, st)
			e.dropped(id, refs)
		}
		refs, _ := w.PruneTurns(id, st)
		e.dropped(id, refs)
		rl.RUnlock()
		e.collect(ctx, st, id)
	}
}

func (e *turnEngine) knownRoots(repoID string) []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []string
	for root, t := range e.trees {
		if t.repoID == repoID {
			out = append(out, root)
		}
	}
	sort.Strings(out)
	return out
}

func liveTurnRoot(ops turnOps, repoID, root string) bool {
	if _, err := os.Lstat(root); err != nil {
		return false
	}
	id, err := ops.RepoID(root)
	return err == nil && id == repoID
}

func turnRootGone(ops turnOps, repoID, root string, whole bool) bool {
	if _, err := os.Lstat(root); err != nil {
		return whole && errors.Is(err, fs.ErrNotExist)
	}
	id, err := ops.RepoID(root)
	return err == nil && id != repoID
}

func (e *turnEngine) listedWorktrees(ctx context.Context, ops turnOps, repoID string, live []string) (listed map[string]bool, whole, ok bool) {
	for _, root := range live {
		dirs, err := ops.WorktreeRoots(ctx, root)
		if err != nil {
			continue
		}
		listed, whole := map[string]bool{}, true
		for _, d := range dirs {
			if _, err := os.Lstat(d); err == nil && !liveTurnRoot(ops, repoID, d) {
				whole = false
			}
			listed[filepath.Clean(d)] = true
			listed[resolvedTurnPath(d)] = true
		}
		return listed, whole, true
	}
	return nil, false, false
}

func resolvedTurnPath(p string) string {
	p = filepath.Clean(p)
	rest := ""
	for cur := p; ; cur = filepath.Dir(cur) {
		if r, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(r, rest)
		}
		if filepath.Dir(cur) == cur {
			return p
		}
		rest = filepath.Join(filepath.Base(cur), rest)
	}
}
