package agentsview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/gitwork"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is undo in the turns view of the diff (D, then Tab into it): u
// undoes the turn shown, b rolls the folder back to before it (that turn and
// every later one). Each shows a preview first (the diff the undo makes, with
// counts), and y does it, n or Esc keeps the folder.
//
// The idea in plain words: Arbor puts back the bytes it recorded before the
// turn, but only into files that still hold exactly what the turn left. The
// git work (gitwork/turnundo.go) swaps each file in its own folder with
// renames that never replace, and checks the file once more after moving it
// aside, so an edit made in the meantime is never lost. Before writing,
// Arbor takes a snapshot of the folder; afterwards the undo is an entry of
// its own ("by you"), so it can be undone in turn. Then Arbor offers to tell
// the agent in one line, and sends nothing unless asked.

type turnUndoPhase int

const (
	undoIdle turnUndoPhase = iota
	undoPlanning
	undoAsking
	undoRunning
	undoOffering
)

const (
	turnUndoBy         = "you"
	turnNoteBeforeUndo = "taken just before an undo"
)

// turnUndoState is the undo under way in the diff pane, in memory only.
type turnUndoState struct {
	phase   turnUndoPhase
	run     int
	gen     int
	req     turnUndoReq
	plan    *gitwork.TurnUndoPlan
	saved   diffState
	line    string
	repairs map[string]bool
	started bool
	ops     turnUndoOps
}

// turnUndoReq is what one undo is about: the turn shown (its sequence number
// in the folder's timeline) and the agent whose turns are shown.
type turnUndoReq struct {
	key, name, dir, root string
	cur, pos             int
	roll                 bool
	words                string
	preview              *gitwork.TurnUndoPlan
}

// turnUndoMsg is the answer of a plan (done false) or of an undo (done true).
type turnUndoMsg struct {
	run     int
	done    bool
	why     string
	err     error
	plan    *gitwork.TurnUndoPlan
	commits []string
	result  *gitwork.TurnUndoResult
	view    *DiffMsg
}

// turnUndoOps does the work off the UI thread. Tests swap in their own.
type turnUndoOps interface {
	plan(ctx context.Context, r turnUndoReq) turnUndoMsg
	run(ctx context.Context, r turnUndoReq) turnUndoMsg
}

// turnUndoStore is what an undo needs of a repository's turn store.
type turnUndoStore interface {
	turnStore
	PlanUndo(ctx context.Context, workTree string, records []string, notCaptured []gitwork.TurnLeftOut) (*gitwork.TurnUndoPlan, error)
	ApplyUndo(ctx context.Context, plan *gitwork.TurnUndoPlan) (*gitwork.TurnUndoResult, error)
	TurnCommits(ctx context.Context, workTree string, start, end time.Time) ([]string, error)
	RecordWithDisplaced(ctx context.Context, record string, displaced []gitwork.TurnChange) (string, error)
}

func (m *State) undoOps() turnUndoOps {
	if m.agents.Undo.ops != nil {
		return m.agents.Undo.ops
	}
	return engineUndo{e: m.turnWatcher().engine, view: m.turnViewOrNil()}
}

func (m *State) turnViewOrNil() turnViewOps {
	v, err := m.turnView()
	if err != nil {
		return nil
	}
	return v
}

// turnUndoAnswer takes the keys of an undo under way: y, n and Esc while it
// asks. The bool is false for a key that is not the undo's.
func (m *State) turnUndoAnswer(msg tea.KeyMsg) (tea.Cmd, bool) {
	u := &m.agents.Undo
	key := msg.String()
	switch u.phase {
	case undoPlanning, undoRunning:
		if key == "esc" && u.phase == undoPlanning {
			m.endTurnUndo()
			m.host.SetNotice("Undo cancelled; the folder was not touched")
			return nil, true
		}
		if u.phase == undoRunning {
			m.host.SetNotice("Undoing; it takes a moment")
		} else {
			m.host.SetNotice("Working out what the undo would do; Esc cancels")
		}
		return nil, true
	case undoAsking:
		if m.agents.Diff.Gen != u.gen || !m.diffOn() {
			m.endTurnUndo()
			return nil, false
		}
		switch key {
		case "y":
			return m.runTurnUndo(), true
		case "n", "esc":
			m.restoreUndoView()
			m.endTurnUndo()
			m.host.SetNotice("Nothing undone; the folder is as it was")
		default:
			m.host.SetNotice("y undoes it, n or Esc keeps the folder as it is")
		}
		return nil, true
	case undoOffering:
		switch key {
		case "y":
			line, k := u.line, u.req.key
			m.endTurnUndo()
			cmd, _ := m.SendToAgent(k, "", line)
			return cmd, true
		case "n", "esc":
			m.endTurnUndo()
			m.host.SetNotice("Nothing sent")
			return nil, true
		}
		m.endTurnUndo()
	case undoIdle:
	}
	return nil, false
}

// turnUndoKey is u (roll false) or b (roll true) in the turns view while the
// diff has the keys. The bool is false when the key is not the undo's there.
func (m *State) turnUndoKey(roll bool) (tea.Cmd, bool) {
	n, d := &m.agents.Notes, &m.agents.Diff
	if !n.Focus || n.Box.Open || n.askDrop || d.Mode != diffTurns || !m.diffOn() {
		return nil, false
	}
	return m.startTurnUndo(roll), true
}

func (m *State) endTurnUndo() {
	u := &m.agents.Undo
	u.run++
	u.phase, u.plan, u.line, u.req = undoIdle, nil, "", turnUndoReq{}
}

// startTurnUndo is u (roll false) or b (roll true) on a shown turn.
func (m *State) startTurnUndo(roll bool) tea.Cmd {
	d := &m.agents.Diff
	if d.Loading || d.Turn.Cur == 0 {
		m.host.SetNotice("No turn is shown yet to undo")
		return nil
	}
	if m.readOnly {
		m.host.SetNotice("This Arbor window only reads; undo from the window that keeps the turns")
		return nil
	}
	r := turnUndoReq{cur: d.Turn.Cur, roll: roll, words: strings.TrimPrefix(d.Turn.Words, "of ")}
	for i, seq := range d.Turn.Seqs {
		if seq == d.Turn.Cur {
			r.pos = i + 1
		}
	}
	row, ok := m.diffRow(d.Key)
	if ok {
		r.key, r.name = row.Key, firstText(row.Name, row.Key)
		if dir := m.agentDir(row); filepath.IsAbs(dir) {
			r.dir = filepath.Clean(dir)
		}
	}
	if r.dir == "" {
		_, info := m.diffNodeFor(d.Key)
		r.dir = firstText(info.Worktree, info.ClaudeCwd)
	}
	if !filepath.IsAbs(r.dir) {
		m.host.SetNotice("Arbor doesn't know which folder that agent works in")
		return nil
	}
	r.root = m.turnsWorkTree(r.dir)
	if busy := m.undoBusy(r); busy != "" {
		m.host.SetNotice(busy)
		return nil
	}
	u := &m.agents.Undo
	u.run++
	u.phase, u.req, u.gen = undoPlanning, r, d.Gen
	m.host.SetNotice("Working out what the undo would do...")
	ops, run, parent := m.undoOps(), u.run, m.agentsCtx()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, 2*diffTimeout)
		defer cancel()
		msg := ops.plan(ctx, r)
		msg.run = run
		return msg
	}
}

// undoBusy says why no undo may run now: an agent in the folder is working,
// needs you, or can't be read.
func (m *State) undoBusy(r turnUndoReq) string {
	a := &m.agents
	panes := map[string]turnRead{}
	add := func(list []CodexPane, codex bool) {
		for _, p := range list {
			key, counts := programs.CodexKey(p.Name), true
			if !codex {
				k := programs.ByRuntime(p.Runtime)
				key, counts = k.RowKey(p.Name), countsScreen(k)
			}
			read := turnUnread
			if counts {
				read = paneTurnRead(p)
			}
			panes[key] = read
		}
	}
	add(a.CodexPanes, true)
	add(a.OpenCodePanes, false)
	add(a.BasicPanes, false)
	var working, unread []string
	for _, s := range turnReadsOf(m.agentRowsWith(false), a.EmptyPolls > 0, panes, m.agentDir) {
		if !m.undoSameTree(s.Dir, r) {
			continue
		}
		switch s.Read {
		case turnWorking, turnNeedsYou:
			working = append(working, common.CleanLine(s.Name, 30))
		case turnUnread:
			unread = append(unread, common.CleanLine(s.Name, 30))
		case turnIdle, turnEnded:
		}
	}
	if w := m.agents.turns; w != nil {
		working = append(working, w.engine.openTurns(r.root)...)
	}
	switch {
	case len(working) > 0:
		return "Nothing undone: " + strings.Join(uniqueSorted(working), ", ") + " is working or waiting for you in this folder; undo once every agent there is idle"
	case len(unread) > 0:
		return "Nothing undone: Arbor can't tell whether " + strings.Join(uniqueSorted(unread), ", ") + " is working in this folder; try again in a moment"
	}
	return ""
}

func (e *turnEngine) openTurns(root string) []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []string
	if t := e.trees[root]; t != nil && root != "" {
		for _, n := range t.open {
			out = append(out, common.CleanLine(n, 30))
		}
	}
	return uniqueSorted(out)
}

func (m *State) undoSameTree(dir string, r turnUndoReq) bool {
	if dir == "" {
		return false
	}
	if root := m.turnsWorkTree(dir); root != "" && r.root != "" {
		return root == r.root
	}
	dir = filepath.Clean(dir)
	for _, base := range []string{r.root, r.dir} {
		if base != "" && (dir == base || strings.HasPrefix(dir, base+string(filepath.Separator)) || strings.HasPrefix(base, dir+string(filepath.Separator))) {
			return true
		}
	}
	return false
}

func uniqueSorted(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

// handleTurnUndo takes the answer of a plan or of an undo.
func (m *State) handleTurnUndo(msg turnUndoMsg) tea.Cmd {
	u := &m.agents.Undo
	if msg.run != u.run {
		return nil
	}
	if msg.done {
		return m.turnUndoDone(msg)
	}
	if u.phase != undoPlanning {
		return nil
	}
	d := &m.agents.Diff
	fail := func(why string) tea.Cmd {
		m.endTurnUndo()
		m.host.SetNotice(why)
		return nil
	}
	switch {
	case msg.err != nil:
		return fail("Nothing undone: " + common.CleanLine(msg.err.Error(), 200))
	case msg.why != "":
		return fail(msg.why)
	case d.Gen != u.gen || !m.diffOn():
		return fail("Nothing undone: the diff pane moved on")
	case len(msg.plan.Changed) > 0:
		return fail("Nothing undone: " + filesWord(msg.plan.Changed) + " changed since the turn (" + listShort(msg.plan.Changed, 4) + "), so putting the turn back would lose that work")
	case len(msg.plan.Files) == 0 && len(msg.plan.Refused) > 0:
		return fail("Nothing to undo: Arbor won't touch any file of this turn (" + refusedShort(msg.plan.Refused, 3) + ")")
	case len(msg.plan.Files) == 0:
		return fail("Nothing to undo: the folder already holds what it held before")
	}
	u.plan, u.saved = msg.plan, *d
	restored, deleted, recreated, refused := msg.plan.Counts()
	n := &m.agents.Notes
	n.Cursor, n.Anchor = -1, -1
	d.Gen++
	u.gen = d.Gen
	d.Loading, d.Err, d.Scroll = false, "", 0
	d.Files, d.FilesCut = undoStats(msg.plan), false
	d.Text, d.Cut = "", false
	if msg.plan.Diff != nil {
		d.Text, d.Cut = msg.plan.Diff.Text, msg.plan.Diff.Truncated
	}
	d.Turn.Against = "what undoing " + u.req.words + " does to the folder"
	if u.req.roll {
		d.Turn.Against = "what rolling the folder back to before " + u.req.words + " does to it (that turn and every later one)"
	}
	d.Turn.Strip = undoStrip(u.req.roll, u.req.pos, restored, deleted, recreated, refused)
	d.Turn.Dim, d.Turn.Why = false, ""
	var after []string
	for i, r := range msg.plan.Refused {
		if i == 10 {
			after = append(after, fmt.Sprintf("refused: and %d more", len(msg.plan.Refused)-10))
			break
		}
		after = append(after, "refused: "+common.CleanLine(r.Path, 120)+" ("+common.CleanLine(r.Reason, 80)+")")
	}
	for _, c := range msg.commits {
		after = append(after, "the commit "+common.CleanLine(c, 80)+" stays; the folder will show its reversal as uncommitted")
	}
	after = append(after, "y: undo now   n or Esc: keep the folder as it is")
	d.Turn.After = after
	u.phase = undoAsking
	m.host.SetNotice(fmt.Sprintf("Undo %s? y changes %s, n keeps the folder as it is", u.req.words, filesWord(fileNames(msg.plan))))
	return nil
}

func undoStrip(roll bool, pos, restored, deleted, recreated, refused int) string {
	which := "the last turn"
	if pos > 0 {
		which = fmt.Sprintf("turn %d", pos)
	}
	what := "undo of " + which
	if roll {
		what = "roll back to before " + which
	}
	var parts []string
	for _, c := range []struct {
		n    int
		word string
	}{{restored, "restored"}, {deleted, "deleted"}, {recreated, "recreated"}} {
		if c.n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", c.n, c.word))
		}
	}
	parts = append(parts, fmt.Sprintf("%d refused", refused), "preview: "+what)
	return strings.Join(parts, " · ")
}

func fileNames(p *gitwork.TurnUndoPlan) []string {
	var out []string
	for _, f := range p.Files {
		out = append(out, f.Path)
	}
	return out
}

func filesWord(paths []string) string {
	if len(paths) == 1 {
		return "1 file"
	}
	return fmt.Sprintf("%d files", len(paths))
}

func listShort(paths []string, most int) string {
	var shown []string
	for i, p := range paths {
		if i == most {
			shown = append(shown, fmt.Sprintf("and %d more", len(paths)-most))
			break
		}
		shown = append(shown, common.CleanLine(p, 60))
	}
	return strings.Join(shown, ", ")
}

func refusedShort(r []gitwork.TurnLeftOut, most int) string {
	var shown []string
	for i, l := range r {
		if i == most {
			shown = append(shown, fmt.Sprintf("and %d more", len(r)-most))
			break
		}
		shown = append(shown, common.CleanLine(l.Path, 60)+": "+common.CleanLine(l.Reason, 60))
	}
	return strings.Join(shown, "; ")
}

// undoStats counts the added and deleted lines of each file in the preview.
func undoStats(p *gitwork.TurnUndoPlan) []gitwork.FileStat {
	var out []gitwork.FileStat
	idx := map[string]int{}
	for _, f := range p.Files {
		idx[f.Path] = len(out)
		out = append(out, gitwork.FileStat{Path: f.Path})
	}
	if p.Diff == nil {
		return out
	}
	cur := -1
	for _, l := range strings.Split(p.Diff.Text, "\n") {
		switch {
		case strings.HasPrefix(l, "diff --git "):
			cur = -1
			for path, i := range idx {
				if l == "diff --git a/"+path+" b/"+path {
					cur = i
				}
			}
		case cur < 0, strings.HasPrefix(l, "+++ "), strings.HasPrefix(l, "--- "):
		case strings.HasPrefix(l, "Binary files "):
			out[cur].Binary = true
		case strings.HasPrefix(l, "+"):
			out[cur].Added++
		case strings.HasPrefix(l, "-"):
			out[cur].Deleted++
		}
	}
	return out
}

func (m *State) restoreUndoView() {
	u := &m.agents.Undo
	d := &m.agents.Diff
	gen := d.Gen + 1
	*d = u.saved
	d.Gen = gen
	n := &m.agents.Notes
	n.Cursor, n.Anchor = -1, -1
}

// runTurnUndo is y on the preview: the agents are checked again, and the
// undo runs off the UI thread; it plans again there and does nothing if
// anything changed since the preview.
func (m *State) runTurnUndo() tea.Cmd {
	u := &m.agents.Undo
	if busy := m.undoBusy(u.req); busy != "" {
		m.restoreUndoView()
		m.endTurnUndo()
		m.host.SetNotice(busy)
		return nil
	}
	u.run++
	u.phase = undoRunning
	r := u.req
	r.preview = u.plan
	m.host.SetNotice("Undoing...")
	ops, run, parent := m.undoOps(), u.run, m.agentsCtx()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, 4*diffTimeout)
		defer cancel()
		msg := ops.run(ctx, r)
		msg.run, msg.done = run, true
		return msg
	}
}

// turnUndoDone shows the turns again (the undo is the latest entry), says
// what was done, and offers to tell the agent.
func (m *State) turnUndoDone(msg turnUndoMsg) tea.Cmd {
	u := &m.agents.Undo
	r := u.req
	d := &m.agents.Diff
	if msg.result == nil {
		m.restoreUndoView()
		m.endTurnUndo()
		switch {
		case msg.err != nil:
			m.host.SetNotice("Nothing undone: " + common.CleanLine(msg.err.Error(), 200))
		default:
			m.host.SetNotice(msg.why)
		}
		return nil
	}
	res := msg.result
	owner, key := u.saved.Owner, u.saved.Key
	d.Gen++
	*d = diffState{Mode: diffTurns, Key: key, Owner: owner, Gen: d.Gen}
	n := &m.agents.Notes
	n.Cursor, n.Anchor = -1, -1
	if msg.view != nil {
		v := *msg.view
		v.Gen = d.Gen
		m.handleDiff(v)
	}
	var said []string
	switch {
	case res.Stopped == "" && msg.err == nil:
		said = append(said, "Undone: "+filesWord(res.Done)+" back as before "+r.words)
	case len(res.Done) > 0 && res.Stopped == "":
		said = append(said, "The undo stopped partway: "+common.CleanLine(msg.err.Error(), 160)+". Done before it: "+listShort(res.Done, 4))
	case len(res.Done) > 0:
		said = append(said, "The undo stopped at "+common.CleanLine(res.Stopped, 80)+": "+common.CleanLine(res.Why, 160)+". Done before it: "+listShort(res.Done, 4))
	default:
		why := res.Why
		if msg.err != nil {
			why = msg.err.Error()
		}
		said = append(said, "Nothing undone: "+common.CleanLine(firstText(res.Stopped, "the folder"), 80)+": "+common.CleanLine(why, 160))
	}
	if len(res.KeptAside) > 0 {
		said = append(said, "kept aside for you to look at: "+listShort(res.KeptAside, 3))
	}
	if msg.err != nil && res.Stopped != "" {
		said = append(said, common.CleanLine(msg.err.Error(), 120))
	}
	d.Turn.After = append(append([]string{}, said...), d.Turn.After...)
	if len(res.Done) == 0 || r.key == "" {
		m.endTurnUndo()
		m.host.SetNotice(strings.Join(said, "; "))
		return nil
	}
	u.line = undoOfferLine(r, res, u.plan, msg.err != nil)
	u.phase = undoOffering
	m.host.SetNotice(strings.Join(said, "; ") + ". Tell " + common.CleanLine(r.name, 30) + "? y sends: " + u.line + " n doesn't")
	return nil
}

// undoOfferLine is the one line the agent may be told: which of its turns
// was undone, which files are back, and, when the undo stopped partway,
// which were left as they are.
func undoOfferLine(r turnUndoReq, res *gitwork.TurnUndoResult, plan *gitwork.TurnUndoPlan, failed bool) string {
	turn := "your last turn"
	if r.pos > 0 {
		turn = fmt.Sprintf("your turn %d", r.pos)
	}
	back := listShort(res.Done, 5) + " are back as they were before it"
	if len(res.Done) == 1 {
		back = common.CleanLine(res.Done[0], 60) + " is back as it was before it"
	}
	done := map[string]bool{}
	for _, p := range res.Done {
		done[p] = true
	}
	var left []string
	if plan != nil {
		for _, f := range plan.Files {
			if !done[f.Path] {
				left = append(left, f.Path)
			}
		}
	}
	if len(left) == 0 && res.Stopped != "" {
		left = []string{res.Stopped}
	}
	if res.Stopped == "" && (!failed || len(left) == 0) {
		if r.roll {
			return "I rolled this folder back to before " + turn + ", and every later turn here: " + back + "."
		}
		return "I undid " + turn + " in this folder: " + back + "."
	}
	what := "I partly undid " + turn + " in this folder"
	if r.roll {
		what = "I partly undid " + turn + " and every later turn in this folder"
	}
	if len(left) == 0 {
		return what + ": " + back + "."
	}
	return what + ": " + back + "; these files were left as they are: " + listShort(left, 5) + "."
}

// repairTurnsAtStart finishes, off the UI thread, every undo a crash cut
// short, as soon as Arbor starts: each folder with a journal is repaired
// then, not only at its next turn. showTurnRepairs says what it did.
func (m *State) repairTurnsAtStart() tea.Cmd {
	u := &m.agents.Undo
	if u.started || m.readOnly {
		return nil
	}
	u.started = true
	e, ctx := m.turnWatcher().engine, m.agentsCtx()
	journals, _ := filepath.Glob(filepath.Join(e.ws.TurnsDir(), "*", "undo-*.json"))
	if len(journals) == 0 {
		return nil
	}
	return func() tea.Msg {
		e.repairJournals(ctx, journals)
		return nil
	}
}

func (e *turnEngine) repairJournals(ctx context.Context, journals []string) {
	roots := map[string]string{}
	for _, j := range journals {
		data, err := os.ReadFile(j)
		if err != nil {
			continue
		}
		var head struct {
			Root string `json:"root"`
		}
		if json.Unmarshal(data, &head) != nil || !filepath.IsAbs(head.Root) {
			continue
		}
		roots[filepath.Base(filepath.Dir(j))] = head.Root
	}
	if len(roots) == 0 {
		return
	}
	w := e.holdWriter()
	if w == nil {
		return
	}
	ids := make([]string, 0, len(roots))
	for id := range roots {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		_, _ = e.prepare(ctx, w, id, roots[id])
	}
}

// showTurnRepairs says once what the start of the turns found and did about
// an undo a crash cut short, or turns whose snapshots are gone. It never
// waits: while a repair runs it says nothing, and a later poll says it.
func (m *State) showTurnRepairs() {
	w := m.agents.turns
	if w == nil {
		return
	}
	u := &m.agents.Undo
	e := w.engine
	if !e.prepMu.TryLock() {
		return
	}
	var lines []string
	ids := make([]string, 0, len(e.repairs))
	for id := range e.repairs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if u.repairs[id] {
			continue
		}
		if u.repairs == nil {
			u.repairs = map[string]bool{}
		}
		u.repairs[id] = true
		rep := e.repairs[id]
		lines = append(lines, rep.Undos...)
		if n := len(rep.Missing); n > 0 {
			lines = append(lines, fmt.Sprintf("%s of a folder's turns lost their snapshot and show no diff", common.Plural(n, "entry")))
		}
	}
	e.prepMu.Unlock()
	if len(lines) > 0 {
		m.host.SetNotice(common.CleanLine(strings.Join(lines, "; "), 400))
	}
}

// undoRange is the run of timeline entries an undo covers: the shown one
// alone, or it and every later one of the folder (roll). It refuses what may
// not be undone: a shared turn (view only), an unclear one or a gap (Arbor
// can't tell who made those changes), a snapshot that is gone.
func undoRange(tl workspace.Timeline, root string, cur int, roll bool) (records []string, left []gitwork.TurnLeftOut, start, end time.Time, why string) {
	var tr *workspace.TurnTree
	for i := range tl.Trees {
		if tl.Trees[i].Root == root {
			tr = &tl.Trees[i]
		}
	}
	if tr == nil {
		return nil, nil, start, end, "Nothing undone: Arbor has no turns of this folder"
	}
	at := -1
	for i, e := range tr.Turns {
		if e.Seq == cur {
			at = i
		}
	}
	if at < 0 {
		return nil, nil, start, end, "Nothing undone: that turn is no longer in Arbor's timeline (it was pruned)"
	}
	if at > 0 {
		start = tr.Turns[at-1].At
	}
	last := at
	if roll {
		last = len(tr.Turns) - 1
	}
	for i := at; i <= last; i++ {
		e := tr.Turns[i]
		end = e.At
		if e.Record == "" && !e.Missing {
			continue
		}
		which := "this turn"
		if i != at {
			which = "a later entry (" + common.CleanLine(firstText(e.Trigger.Agent, "an agent"), 30) + " at " + turnClock(e.At) + ")"
		}
		switch {
		case e.Missing:
			return nil, nil, start, end, "Nothing undone: the snapshot of " + which + " is gone from Arbor's store"
		case e.Kind == workspace.TurnKindGap:
			return nil, nil, start, end, "Nothing undone: " + which + " holds changes made while no agent was working, and Arbor can't tell whose they are"
		case e.Attribution == workspace.TurnShared:
			return nil, nil, start, end, "Nothing undone: " + which + " overlapped another agent's work, so it is view only"
		case e.Attribution != workspace.TurnOnly:
			return nil, nil, start, end, "Nothing undone: Arbor can't tell for sure who made the changes of " + which + " (" + common.CleanLine(strings.Join(e.Notes, "; "), 120) + ")"
		}
		records = append(records, e.Record)
		for _, l := range e.LeftOut {
			left = append(left, gitwork.TurnLeftOut{Path: l.Path, Reason: l.Why})
		}
	}
	if len(records) == 0 {
		return nil, nil, start, end, "Nothing to undo: nothing in the folder changed during this turn"
	}
	return records, left, start, end, ""
}

// engineUndo is the real undo: it runs under the turn watcher's turns.lock
// and the repository's lock, so no capture runs beside it.
type engineUndo struct {
	e    *turnEngine
	view turnViewOps
}

var errUndoNotWriter = errors.New("another Arbor window keeps the turns; undo from that window")

func (o engineUndo) open(ctx context.Context, r *turnUndoReq) (*workspace.TurnsWriter, turnUndoStore, string, error) {
	ops := o.e.gitOps()
	if ops == nil {
		return nil, nil, "", errTurnsNoRepo
	}
	if r.root == "" {
		root, err := ops.RepoRoot(ctx, r.dir)
		if err != nil {
			return nil, nil, "", err
		}
		r.root = filepath.Clean(root)
	}
	repoID, err := ops.RepoID(r.root)
	if err != nil {
		return nil, nil, "", err
	}
	w := o.e.holdWriter()
	if w == nil {
		return nil, nil, "", errUndoNotWriter
	}
	st, err := o.e.prepare(ctx, w, repoID, r.root)
	if err != nil {
		return nil, nil, "", err
	}
	us, ok := st.(turnUndoStore)
	if !ok {
		return nil, nil, "", errors.New("this turn store can't undo")
	}
	return w, us, repoID, nil
}

func (o engineUndo) plan(ctx context.Context, r turnUndoReq) turnUndoMsg {
	_, st, repoID, err := o.open(ctx, &r)
	if err != nil {
		return turnUndoMsg{err: err}
	}
	rl := o.e.repoLock(repoID)
	rl.RLock()
	defer rl.RUnlock()
	tl, err := o.e.ws.ReadTimeline(repoID)
	if err != nil {
		return turnUndoMsg{err: err}
	}
	records, left, start, end, why := undoRange(tl, r.root, r.cur, r.roll)
	if why != "" {
		return turnUndoMsg{why: why}
	}
	p, err := st.PlanUndo(ctx, r.root, records, left)
	if err != nil {
		return turnUndoMsg{err: err}
	}
	var commits []string
	if !start.IsZero() {
		commits, _ = st.TurnCommits(ctx, r.root, start, end)
	}
	return turnUndoMsg{plan: p, commits: commits}
}

func (o engineUndo) run(ctx context.Context, r turnUndoReq) turnUndoMsg {
	w, st, repoID, err := o.open(ctx, &r)
	if err != nil {
		return turnUndoMsg{err: err}
	}
	e := o.e
	rl := e.repoLock(repoID)
	rl.Lock()
	tl, err := e.ws.ReadTimeline(repoID)
	if err != nil {
		rl.Unlock()
		return turnUndoMsg{err: err}
	}
	records, left, _, _, why := undoRange(tl, r.root, r.cur, r.roll)
	if why != "" {
		rl.Unlock()
		return turnUndoMsg{why: why}
	}
	base := e.treeBase(r.root, tl)
	c, err := st.Capture(ctx, r.root, base)
	if errors.Is(err, gitwork.ErrTurnsBaseGone) {
		base = ""
		c, err = st.Capture(ctx, r.root, "")
	}
	if err != nil {
		rl.Unlock()
		return turnUndoMsg{err: fmt.Errorf("the snapshot before the undo failed: %w", err)}
	}
	if base != "" && len(c.Changes) > 0 {
		gap := workspace.TurnEntry{
			Kind: workspace.TurnKindGap, BaseTree: c.Base, Attribution: workspace.TurnUnclear,
			Trigger: workspace.TurnTrigger{Agent: turnUndoBy, Edge: workspace.TurnEdgeStart},
			Notes:   []string{turnNoteGap, turnNoteBeforeUndo},
		}
		if err := e.appendUndoEntry(ctx, w, st, repoID, r.root, c, gap); err != nil {
			rl.Unlock()
			return turnUndoMsg{err: err}
		}
	}
	e.settleRoot(r.root, c.Base, turnSnapTime(c, e.now()))
	p, err := st.PlanUndo(ctx, r.root, records, left)
	if err != nil {
		rl.Unlock()
		return turnUndoMsg{err: err}
	}
	if !p.Same(r.preview) {
		rl.Unlock()
		return turnUndoMsg{why: "Nothing undone: the folder changed since the preview; press u again to see what an undo would do now"}
	}
	if busy := e.openTurns(r.root); len(busy) > 0 {
		rl.Unlock()
		return turnUndoMsg{why: "Nothing undone: " + strings.Join(busy, ", ") + " started working in this folder; undo once every agent there is idle"}
	}
	res, applyErr := st.ApplyUndo(ctx, p)
	if res == nil {
		rl.Unlock()
		return turnUndoMsg{err: applyErr}
	}
	after, err := st.Capture(ctx, r.root, c.Base)
	if err == nil && after.Record != "" {
		note := "undo of " + r.words + ", by " + turnUndoBy
		if r.roll {
			note = "roll back to before " + r.words + ", by " + turnUndoBy
		}
		entry := workspace.TurnEntry{
			Kind: workspace.TurnKindTurn, BaseTree: after.Base, Attribution: workspace.TurnOnly,
			Trigger: workspace.TurnTrigger{Agent: turnUndoBy, Edge: workspace.TurnEdgeEnd},
			Working: []string{r.name}, Notes: []string{note},
		}
		if r.key != "" {
			entry.WorkingKeys = []string{r.key}
		}
		for _, dsp := range res.Displaced {
			entry.Notes = append(entry.Notes, "the bytes it replaced in "+dsp.Path+" are kept in Arbor's store")
		}
		for _, k := range res.KeptAside {
			entry.Notes = append(entry.Notes, "kept aside in the folder: "+k)
		}
		if after.Incomplete > 0 {
			entry.Attribution = workspace.TurnUnclear
		}
		if rec, derr := st.RecordWithDisplaced(ctx, after.Record, res.Displaced); derr == nil {
			after.Record = rec
		} else {
			err = derr
		}
		if err == nil {
			err = e.appendUndoEntry(ctx, w, st, repoID, r.root, after, entry)
		}
	}
	if err == nil {
		e.settleRoot(r.root, after.Base, turnSnapTime(after, e.now()))
		refs, _ := w.PruneTurns(repoID, st)
		e.dropped(repoID, refs)
	}
	rl.Unlock()
	out := turnUndoMsg{result: res, err: applyErr}
	if out.err == nil && err != nil {
		out.err = fmt.Errorf("the folder was changed, but the undo's own entry could not be written: %w", err)
	}
	if o.view != nil {
		v := readTurn(ctx, o.view, turnQuery{dir: r.dir, name: r.name, key: r.key, root: r.root})
		out.view = &v
	}
	return out
}

// treeBase is the base tree the next capture of a work tree starts from.
func (e *turnEngine) treeBase(root string, tl workspace.Timeline) string {
	e.mu.Lock()
	t := e.trees[root]
	loaded := t != nil && t.loaded
	base := ""
	if loaded {
		base = t.base
	}
	e.mu.Unlock()
	if loaded {
		return base
	}
	base, _ = lastBase(tl, root)
	return base
}

func (e *turnEngine) settleRoot(root, base string, at time.Time) {
	e.mu.Lock()
	t := e.trees[root]
	e.mu.Unlock()
	if t != nil {
		e.settle(t, base, at)
	}
}

func (e *turnEngine) appendUndoEntry(ctx context.Context, w *workspace.TurnsWriter, st turnUndoStore, repoID, root string, c *gitwork.TurnCapture, entry workspace.TurnEntry) error {
	seq, err := w.NextTurnSeq(repoID, root)
	if err != nil {
		return err
	}
	entry.Seq, entry.At = seq, c.End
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
	if c.Record != "" {
		entry.Record, entry.Ref = c.Record, gitwork.TurnRefName(root, seq)
		if err := st.UpdateTurnRef(ctx, entry.Ref, entry.Record); err != nil {
			return err
		}
	}
	if err := w.AppendTurn(repoID, root, entry); err != nil {
		if entry.Ref != "" {
			_ = st.DeleteTurnRefs([]string{entry.Ref})
		}
		return err
	}
	return nil
}
