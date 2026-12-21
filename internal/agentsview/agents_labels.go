package agentsview

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// This file is the agent letters: switching agents as fast as switching
// AeroSpace workspaces.
//
// The idea in plain words: every agent Arbor can show beside itself gets a
// label of capital letters, drawn in front of its row. Pressing the label swaps
// that agent in beside the list and moves typing into it, the same swap Enter
// does. The label is kept for as long as the agent lives: it is handed out the
// first time the agent is seen and only taken back after the agent has been
// missing for a while, so a refresh, a re-sort or a fold never re-letters
// anyone. The keys themselves (ui.LabelKeys) are chosen so they clash with no
// other key.
//
// The first fourteen agents get one letter each. After that the labels are two
// letters, O or I and then one more (ui.LabelOrder), so pressing O or I waits
// for the second letter (labelPress below; the shell drops the wait on any
// other key).
//
// Another machine's agents (agents_machines.go) get labels from the same pool,
// kept by that machine's name and the agent's identity there. Their label
// opens them through openRemote and nothing else: a remote row never reaches
// liveRow or any other function that acts on a pane of this computer.

// labelGrace is how long an agent may be missing from the list before it is
// taken to be gone and its letter freed. A poll that briefly loses a session
// must not hand its letter to somebody else.
var labelGrace = 30 * time.Second

// labelState is who holds which label. Labels are kept by a stable identity
// (Row.ident): the row key for most agents, the process (pid and start time) for
// an agent Arbor did not start, whose row key changes with /clear and /resume.
// A remote agent's identity is remoteIdent's.
type labelState struct {
	byKey   map[string]string    // identity -> label
	missing map[string]time.Time // identity -> when it was first not seen
	ident   map[string]string    // row key -> identity, as of the last sync
	// machine is the machine of each remote identity, so a removed machine's
	// labels go at once and a stale one's are kept.
	machine map[string]string
	// tmux is the tmux session name each of this computer's identities was last
	// seen in, so a restarted agent can take over its predecessor's label.
	tmux map[string]string
	// since is when each identity that waits for its letter (labelSettle)
	// was first seen.
	since map[string]time.Time
	// refreshing guards the border refresh against re-entering syncLabels.
	refreshing bool
	// prefix is O or I while Arbor waits for the second letter of a
	// two-letter label, "" otherwise.
	prefix string
	// shared is the labels as this window last read or wrote them in the
	// Arbor home's labels file (sharedLabels), and sharedMod that file's
	// time then: every Arbor window hands out letters from the one file, so
	// an agent has the same letter in each.
	shared     map[string]string
	sharedMod  time.Time
	sharedSize int64
}

// labelEligible is true for a row an agent letter can show: an agent that lives
// in a tmux session (the same rows Enter shows beside Arbor).
func labelEligible(r Row) bool {
	return r.Key != "" && r.TmuxName != "" && !r.Head && !r.Header && !r.Dim && !r.Worker &&
		!r.FinishedGroup && !r.WorkersGroup && r.NodeID == "" && r.Worktree == "" && r.ProjectID != RecentKey
}

// syncLabels gives a letter to every eligible agent that has none and takes
// back the letters of agents that have been gone longer than labelGrace. It
// reads every project's agents (folded or not), so folding a project never
// frees a letter. It runs on the Update goroutine.
//
// Another machine's agents are read from its latest snapshot (all of them,
// folded or not). While a machine is not connected its agents keep their
// labels whatever its old snapshot says; a machine that is no longer saved
// gives its labels back at once.
func (m *State) syncLabels() {
	l := &m.labels
	if l.byKey == nil {
		l.byKey, l.missing, l.machine = map[string]string{}, map[string]time.Time{}, map[string]string{}
	}
	if l.tmux == nil {
		l.tmux = map[string]string{}
	}
	l.ident = map[string]string{}
	m.readSharedLabels()
	defer m.writeSharedLabels()
	now := time.Now()
	present := map[string]bool{}
	taken := map[string]bool{}
	for _, label := range l.byKey {
		taken[label] = true
	}
	// The agents shown now, in hand-out order: this computer's rows, then other
	// machines' (the list order).
	var order []labelled
	seen := map[string]bool{}
	add := func(row Row, id string, local bool) {
		l.ident[row.Key] = id
		present[id] = true
		delete(l.missing, id)
		if local {
			l.tmux[id] = row.TmuxName
		}
		if !seen[id] {
			seen[id] = true
			order = append(order, labelled{row: row, id: id, local: local})
		}
	}
	f := m.readWhoFacts()
	// A record of an agent Arbor started keeps its letter for its whole
	// life: from its start until it ends (killed, folded, deleted), whether
	// a row shows it now or not (paused, stopped by a restart, between a
	// stop and the listing of its new process, or not yet read by this
	// window). held is the tmux names those records hold.
	held := map[string]bool{}
	for p, t := range f.trees {
		for _, n := range t.State().Nodes {
			if tracking.HoldsName(n) && !n.Outside {
				present[recordIdent(p, n.ID)] = true
				delete(l.missing, recordIdent(p, n.ID))
				held[n.Process.TmuxSession] = true
			}
		}
	}
	if l.since == nil {
		l.since = map[string]time.Time{}
	}
	settling := map[string]bool{}
	for _, r := range m.treeRows() {
		if !labelEligible(r) {
			continue
		}
		id := m.labelIdentWith(f, r)
		add(r, id, true)
		// A listing or a start the rule can't tie to a record yet, in the
		// tmux session a record holds, may be that record's agent passing
		// through (this window has not read the other window's write yet,
		// the list still shows a stopped process): it waits labelSettle
		// before it gets a letter of its own, so it never takes one the
		// record will hold. It is never given the record's letter: an
		// agent the owner started by hand in that session gets its own.
		if !isRecordIdent(id) && held[r.TmuxName] {
			since, ok := l.since[id]
			if !ok {
				since = now
				l.since[id] = since
			}
			settling[id] = now.Sub(since) < labelSettle
		}
	}
	for id := range l.since {
		if !present[id] {
			delete(l.since, id)
		}
	}
	// A listing's or a start's key that holds a letter in the tmux session a
	// record holds, with no row of it here, is left from an earlier build: the
	// record's agent is lettered by the record, so it goes now.
	for id, label := range l.byKey {
		if name, ok := strings.CutPrefix(id, "tmux:"); ok && !present[id] && held[name] {
			delete(l.byKey, id)
			delete(l.missing, id)
			delete(l.tmux, id)
			delete(taken, label)
		}
	}
	saved, stale := map[string]bool{}, map[string]bool{}
	for _, st := range m.machines.remote {
		name := st.Machine.Name
		saved[name] = true
		live := st.Phase == machines.Connected
		stale[name] = !live
		for _, r := range remoteRows(st, MachinePrefix+name, !live) {
			if remoteLabelEligible(r) {
				id := remoteIdent(r)
				l.machine[id] = name
				add(r, id, false)
			}
		}
	}
	for id, label := range l.byKey {
		if present[id] {
			continue
		}
		free := false
		if name, remote := l.machine[id]; remote {
			switch {
			case !saved[name]: // the machine was removed: nothing of it is shown any more
				free = true
			case stale[name]: // not connected: its old snapshot says nothing about who is gone
				delete(l.missing, id)
				continue
			}
		}
		since, ok := l.missing[id]
		if !ok && !free {
			l.missing[id] = now
			continue
		}
		if free || now.Sub(since) > labelGrace {
			delete(l.byKey, id)
			delete(l.missing, id)
			delete(l.machine, id)
			delete(l.tmux, id)
			delete(taken, label)
		}
	}

	// A restarted agent keeps its label: when exactly one identity of this
	// computer in a tmux session is new and exactly one holder of a label in
	// that session is missing right now (inside its grace), the new one takes
	// that label over at once. A record's letter is never taken over: it
	// stays the record's (records keep theirs by the record, above), so an
	// agent the owner starts by hand in a paused agent's session never gets
	// it.
	newBy, goneBy := map[string][]string{}, map[string][]string{}
	for _, o := range order {
		if _, has := l.byKey[o.id]; !has && o.local && !settling[o.id] {
			newBy[o.row.TmuxName] = append(newBy[o.row.TmuxName], o.id)
		}
	}
	for id := range l.byKey {
		if _, remote := l.machine[id]; !remote && !present[id] && !isRecordIdent(id) {
			if t := l.tmux[id]; t != "" {
				goneBy[t] = append(goneBy[t], id)
			}
		}
	}
	for t, news := range newBy {
		if gone := goneBy[t]; len(news) == 1 && len(gone) == 1 {
			l.byKey[news[0]] = l.byKey[gone[0]]
			delete(l.byKey, gone[0])
			delete(l.missing, gone[0])
			delete(l.tmux, gone[0])
		}
	}

	// Everyone else new gets the first free label.
	for _, o := range order {
		if _, ok := l.byKey[o.id]; ok || settling[o.id] {
			continue
		}
		for _, label := range ui.LabelOrder() {
			if !taken[label] {
				l.byKey[o.id], taken[label] = label, true
				break
			}
		}
	}

	// Moving up: an agent on a two-letter label takes a free one-letter label,
	// in list order. Never during a prefix wait: a label must not change
	// between the two keys of a press.
	moved := map[string]bool{}
	if l.prefix == "" {
		for _, o := range order {
			old, ok := l.byKey[o.id]
			if !ok || len(old) < 2 {
				continue
			}
			for _, label := range ui.LabelOrder() {
				if len(label) == 1 && !taken[label] {
					l.byKey[o.id], taken[label] = label, true
					delete(taken, old)
					moved[o.id] = true
					break
				}
			}
		}
	}
	if len(moved) > 0 && !l.refreshing {
		l.refreshing = true
		defer func() { l.refreshing = false }()
		for _, o := range order {
			if moved[o.id] {
				m.refreshBorder(o)
			}
		}
	}
}

// labelIdent is what this computer's row keeps its letter by: the record of
// an agent Arbor keeps one of (its project and node), so the letter stays
// through :restart, :close, w and R, which start a new process with a new
// row key; else the row's own identity (Row.ident).
func (m *State) labelIdent(r Row) string { return m.labelIdentWith(m.readWhoFacts(), r) }

// labelIdentWith is labelIdent with the facts read once. The record is the
// one the tracking rule binds the row's process to (origin.go: also the old
// process a :close, :restart, w or R just replaced, still listed until the
// next poll, rule row 2), or the one this window's own start of that very
// process (its pane and pid) was written on, while the list does not show
// the new process yet or the rule has not bound it yet. Nothing else ties a
// row to a record: an agent Arbor did not start keeps its own identity.
func (m *State) labelIdentWith(f whoFacts, r Row) string {
	if r.Outside != nil || r.Remote != nil {
		return r.ident()
	}
	if r.Session != nil {
		w := m.whoOf(f, *r.Session)
		if w.record != nil && w.recordProject != "" {
			return recordIdent(w.recordProject, w.record.ID)
		}
		if w.journal != "" {
			if id := m.startedRecord(f, w.journal); id != "" {
				return id
			}
		}
		return r.ident()
	}
	if r.Key == "tmux:"+r.TmuxName { // a start this window made, not listed yet (unlistedRows)
		if id := m.startedRecord(f, r.TmuxName); id != "" {
			return id
		}
	}
	return r.ident()
}

// startedRecord is the letter identity of the record this window's start
// record name was written on: a live record of an agent Arbor started that
// holds that session and the very pane and process the start made
// (tracking.WriteProcess). "" for none.
func (m *State) startedRecord(f whoFacts, name string) string {
	st, ok := m.agents.Started[name]
	if !ok || st.Pane == "" || st.PID <= 1 {
		return ""
	}
	for p, t := range f.trees {
		for _, n := range t.State().Nodes {
			if tracking.HoldsName(n) && !n.Outside && n.Process.TmuxSession == name && n.Process.TmuxPane == st.Pane && n.Process.TmuxPID == st.PID {
				return recordIdent(p, n.ID)
			}
		}
	}
	return ""
}

// recordIdent is the letter identity of a record: its project and node.
func recordIdent(project, node string) string { return "record:" + project + ":" + node }

// isRecordIdent reports whether a letter identity is a record's.
func isRecordIdent(id string) bool { return strings.HasPrefix(id, "record:") }

// labelSettle is how long a listing or a start the rule can't tie to a
// record yet waits for a letter of its own when a record holds its tmux
// session (syncLabels). Tests replace it.
var labelSettle = 10 * time.Second

// labelled is an agent shown in the list with its identity.
type labelled struct {
	row   Row
	id    string
	local bool
}

// refreshBorder redraws the border label of an agent whose label just changed
// when that agent is the one shown beside Arbor: this computer's through
// setShownBorder, another machine's on its viewer pane.
func (m *State) refreshBorder(o labelled) {
	if m.sidebar == nil {
		return
	}
	if !o.local {
		if _, shown := m.viewerOfRow(o.row); shown {
			ctx, cancel := context.WithTimeout(context.Background(), liveTimeout)
			defer cancel()
			m.sidebar.SetLabel(ctx, labelBorderOne(m.LabelOf(o.row.Key), common.CleanLine(o.row.Name, common.MaxTitleRunes), common.CleanLine(o.row.Remote.Machine, 30), "", ""))
		}
		return
	}
	if m.desk == nil {
		return
	}
	if target, why := m.showTargetFor(o.row); why == "" && m.shownBeside(target.Pane.PaneID) {
		m.setShownBorder(o.row)
	}
}

// remoteLabelEligible is true for another machine's row that Enter can open:
// an agent with a pane there, not a heading, a note, a worker or a workers
// line, one of that machine's own terminals, or a finished agent of its Recent.
// A row of a machine that is not connected stays eligible (it keeps its label).
func remoteLabelEligible(r Row) bool {
	ref := r.Remote
	return ref != nil && r.Key != "" && !r.Head && !r.Header && ref.ID != "" && !ref.Heading && !ref.CrewWorker &&
		!ref.Terminal && ref.Fold == "" && !isRemoteRecent(r) && machines.ValidPane(ref.Pane)
}

// remoteIdent is a remote agent's identity for its label: the machine, then
// the identity that machine's Arbor sent (machines.Row.Ident: the agent's
// process for one it did not start, so /clear and /resume keep the label), or
// the row's id when an older Arbor there sent none.
func remoteIdent(r Row) string {
	id := r.Remote.Ident
	if id == "" {
		id = r.Remote.ID
	}
	return "remote\x00" + r.Remote.Machine + "\x00" + id
}

// SyncLabels hands out and frees letters (see syncLabels). The shell calls it
// once before it draws the Tree, then asks LabelOf for each node.
func (m *State) SyncLabels() { m.syncLabels() }

// LabelOf is the label of an agent row key (this computer's or another
// machine's), "" when it has none.
func (m *State) LabelOf(key string) string {
	if id, ok := m.labels.ident[key]; ok {
		return m.labels.byKey[id]
	}
	return m.labels.byKey[key]
}

// keyOfLabel is the row key that holds a label, "" when none does.
func (m *State) keyOfLabel(label string) string {
	if label == "" {
		return ""
	}
	for id, l := range m.labels.byKey {
		if l != label {
			continue
		}
		for key, rowID := range m.labels.ident { // the row that has that identity now
			if rowID == id {
				return key
			}
		}
		return id
	}
	return ""
}

// LabelKey is a label key pressed in the list: show the agent that holds the
// label beside Arbor and move into it. The bool is false when the key does
// nothing here, so it goes on to whatever else may take it.
//
// A label is one key or two (O or I, then one more). O or I starts a wait for
// the second key when some agent holds a label that starts with it, and does
// nothing otherwise; the second key ends the wait and shows that agent. When
// that agent is already the one beside Arbor, the key only moves typing into
// it (a second press must not put it away). Another machine's agent opens
// through openRemote (agents_viewer.go), never through a local show.
func (m *State) LabelKey(key string) (tea.Cmd, bool) {
	if !ui.IsLabelKey(key) || m.host == nil {
		m.labels.prefix = ""
		return nil, false
	}
	m.syncLabels()
	label, waiting := m.labelPress(key)
	if waiting {
		m.host.SetNotice(key + "… press the second letter of the agent's label (Esc cancels)")
		return nil, true
	}
	if label == "" {
		return nil, false
	}
	rowKey := m.keyOfLabel(label)
	if rowKey == "" {
		if len(label) > 1 { // the wait took the first letter: say why nothing showed
			m.host.SetNotice("No agent has the label " + label)
			return nil, true
		}
		return nil, false
	}
	for _, r := range m.treeRows() {
		if r.Key == rowKey && r.Remote == nil {
			return m.showLabelled(r), true
		}
	}
	for _, r := range m.machineBlocks(false) {
		if r.Key == rowKey && remoteLabelEligible(r) {
			return m.showRemoteLabelled(r), true
		}
	}
	return nil, false
}

// labelPress reads one label key: the whole label it completes, or waiting
// true when it is the first key of a two-letter label someone holds (the wait
// is then on). It ends any wait. A prefix key nobody's label starts with gives
// "" and no wait.
func (m *State) labelPress(key string) (label string, waiting bool) {
	l := &m.labels
	if l.prefix != "" {
		label, l.prefix = l.prefix+key, ""
		return label, false
	}
	if !ui.IsLabelPrefix(key) {
		return key, false
	}
	if m.prefixHeld(key) {
		l.prefix = key
		return "", true
	}
	return "", false
}

// prefixHeld reports whether some agent holds a two-letter label starting
// with this key.
func (m *State) prefixHeld(prefix string) bool {
	for _, label := range m.labels.byKey {
		if len(label) == 2 && strings.HasPrefix(label, prefix) {
			return true
		}
	}
	return false
}

// LabelPrefixHeld reports whether some agent holds a two-letter label that
// starts with this key (O or I), so pressing it would wait for the second.
func (m *State) LabelPrefixHeld(key string) bool {
	if !ui.IsLabelPrefix(key) {
		return false
	}
	m.syncLabels()
	return m.prefixHeld(key)
}

// LabelTarget is the label a press of this key would show, without pressing
// it: the waiting first letter and this one, the key itself, or "" when the
// key would only start a wait (or is no label key). The one screen moves the
// cursor to that agent's row before the key is handled.
func (m *State) LabelTarget(key string) string {
	switch {
	case !ui.IsLabelKey(key):
		return ""
	case m.labels.prefix != "":
		return m.labels.prefix + key
	case ui.IsLabelPrefix(key):
		return ""
	}
	return key
}

// LabelWaiting is the first letter of a two-letter label Arbor is waiting to
// complete (O or I), "" when it waits for none.
func (m *State) LabelWaiting() string { return m.labels.prefix }

// CancelLabelWait drops the wait for a label's second letter. The shell calls
// it for any key that is not a label key, and whenever a prompt, a reply box,
// a panel or Settings opens.
func (m *State) CancelLabelWait() { m.labels.prefix = "" }

// showRemoteLabelled is another machine's agent's label: open it through
// openRemote, the same open Enter does. When that agent is already the one
// shown, the key only moves typing into it (Enter would close it). Nothing of
// this computer's panes is read or moved for it.
func (m *State) showRemoteLabelled(row Row) tea.Cmd {
	if row.Remote == nil {
		return nil
	}
	if _, shown := m.viewerOfRow(row); shown && m.sidebar != nil {
		ctx, cancel := context.WithTimeout(context.Background(), liveTimeout)
		defer cancel()
		m.movedInto(m.sidebar.Focus(ctx))
		return nil
	}
	return m.openRemote(row)
}

// showLabelled shows a labelled agent's row of this computer beside Arbor.
// A remote row never gets here (LabelKey sends it to showRemoteLabelled); one
// that did would only be refused.
func (m *State) showLabelled(row Row) tea.Cmd { return m.showLabelledKeys(row, true) }

func (m *State) showLabelledKeys(row Row, keys bool) tea.Cmd {
	if row.Remote != nil {
		m.host.SetNotice("That works on " + common.CleanLine(row.Remote.Machine, 30) + " itself.")
		return nil
	}
	if m.sidebar != nil && m.desk != nil && m.desk.InTmux() {
		if target, why := m.showTargetFor(row); why == "" && m.shownBeside(target.Pane.PaneID) {
			if !keys {
				return nil
			}
			ctx, cancel := context.WithTimeout(context.Background(), liveTimeout)
			defer cancel()
			m.movedInto(m.sidebar.Focus(ctx))
			return nil
		}
	}
	return m.showRow(row, keys)
}

func (m *State) movedInto(err error) {
	if err != nil {
		m.host.SetNotice("Couldn't move into it (" + common.CleanLine(err.Error(), 80) + ")")
		return
	}
	m.host.SetNotice(m.focusBack() + " back to the list")
}

func (m *State) FocusBackKey() string { return m.focusBack() }

// setShownBorder puts the label on the border of the pane just shown. A
// failure is only a missing label, never a reason to refuse the show.
func (m *State) setShownBorder(row Row) {
	if m.sidebar == nil {
		return
	}
	m.syncLabels()
	ctx, cancel := context.WithTimeout(context.Background(), liveTimeout)
	defer cancel()
	if m.desk != nil {
		m.desk.FocusKey(ctx) // the owner's own way back, read from tmux (cached after the first good read)
	}
	m.sidebar.SetLabel(ctx, labelBorderOne(m.LabelOf(row.Key), row.Name, m.rowProjectName(row), m.rowBranch(row), row.Context))
}

// labelBorderOne is the shown agent's header on the one screen, the way board
// A writes it: "F · name · project · branch · ctx 38k". A part that is not
// known is left out.
func labelBorderOne(letter, name, project, branch, context string) string {
	clean := func(s string) string {
		return strings.NewReplacer("#", "", "\n", " ", "\r", " ").Replace(common.CleanLine(s, common.MaxTitleRunes))
	}
	var parts []string
	for _, p := range []string{letter, name, project, branch} {
		if p = clean(p); p != "" {
			parts = append(parts, p)
		}
	}
	if c := clean(context); c != "" {
		parts = append(parts, "ctx "+c)
	}
	return " " + strings.Join(parts, " · ") + " "
}

// rowProjectName is the name of the project an agent row belongs to, "" when
// it belongs to none.
func (m *State) rowProjectName(row Row) string {
	id := row.ProjectID
	if id == "" && row.Session != nil {
		if g := m.agents.Groups[row.Session.ID]; g.Found {
			id = g.ProjectID
		}
	}
	if id == "" {
		return ""
	}
	return m.projectNameOf(id)
}

// rowBranch is the git branch of an agent Arbor started in a worktree of its
// own, "" for any other agent.
func (m *State) rowBranch(row Row) string {
	if _, info := m.branchNodeFor(row.Key); !info.Outside {
		return info.Branch
	}
	return ""
}

// ---- one set of letters for every Arbor window ----
//
// The idea in plain words: two windows used to hand out letters each in the
// order it first saw the agents, so one agent could be F in one window and K
// in the other, and a letter learned in one window showed another agent in
// the other (a polish pass). The letters are kept in one file in
// the Arbor home instead: a window takes the letters the file gives, hands a
// new agent the first letter free in both, and writes back what it changed.
// Two windows that hand out a letter at the same moment settle on the file's
// answer at their next sync.

// labelsFile is the file every window keeps the letters in ("" when there is
// no Arbor home, as in tests of the view alone).
func (m *State) labelsFile() string {
	ws := m.host.Workspace()
	if ws == nil || ws.Home() == "" {
		return ""
	}
	return filepath.Join(ws.Home(), "labels.json")
}

// sharedLabelsOf reads the file: identity -> label (nil when it can't be
// read).
func sharedLabelsOf(path string) map[string]string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var f struct {
		Labels map[string]string `json:"labels"`
	}
	if json.Unmarshal(data, &f) != nil {
		return nil
	}
	return f.Labels
}

// readSharedLabels takes in the file's letters when it changed since this
// window last read or wrote it (its time or its size).
func (m *State) readSharedLabels() {
	l, path := &m.labels, m.labelsFile()
	if path == "" {
		return
	}
	info, err := os.Stat(path)
	if err != nil || l.shared != nil && info.ModTime().Equal(l.sharedMod) && info.Size() == l.sharedSize {
		return
	}
	shared := sharedLabelsOf(path)
	l.sharedMod, l.sharedSize = info.ModTime(), info.Size()
	takeShared(l.byKey, shared)
	l.shared = maps.Clone(shared)
}

// takeShared gives every agent the file letters its letter (local is this
// window's identity -> label): an agent that held one of those letters here
// for another identity gives it up, and gets another at the next hand-out.
func takeShared(local, shared map[string]string) {
	holder := map[string]string{}
	for id, label := range local {
		holder[label] = id
	}
	ids := make([]string, 0, len(shared))
	for id := range shared {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		label := shared[id]
		if local[id] == label {
			continue
		}
		if other, ok := holder[label]; ok && other != id {
			delete(local, other)
		}
		if old, ok := local[id]; ok && holder[old] == id {
			delete(holder, old)
		}
		local[id], holder[label] = label, id
	}
}

// writeSharedLabels writes back what this window changed since it last read
// or wrote the file, onto what the file says now (so another window's new
// letters are kept, and the file never gives one letter to two agents).
func (m *State) writeSharedLabels() {
	l, path := &m.labels, m.labelsFile()
	if path == "" || m.desk == nil || m.desk.ReadOnly || maps.Equal(l.byKey, l.shared) {
		return // arbor report (a read-only desk) never writes; with no tmux there is nothing to jump to
	}
	now, ok := writeSharedFile(path, l.shared, l.byKey)
	if !ok {
		return // another window is writing it: the next sync tries again
	}
	// What the file says now is what this window goes on from: a letter
	// another window gave meanwhile is taken in at once.
	takeShared(l.byKey, now)
	l.shared = maps.Clone(now)
	if info, err := os.Stat(path); err == nil {
		l.sharedMod, l.sharedSize = info.ModTime(), info.Size()
	}
}

// mergeShared is the file after this window's changes: now is what the file
// says, before what it said when this window last read or wrote it, local
// this window's letters. Identities this window freed go; identities it
// lettered or re-lettered get its letter, which no other identity keeps. A
// letter the file gave another identity since (another window's hand-out at
// the same moment) wins over this window's: this window takes it in after.
func mergeShared(now, before, local map[string]string) map[string]string {
	out := maps.Clone(now)
	if out == nil {
		out = map[string]string{}
	}
	for id := range before {
		if _, kept := local[id]; !kept {
			delete(out, id) // freed here
		}
	}
	holder := map[string]string{}
	for id, label := range out {
		holder[label] = id
	}
	ids := make([]string, 0, len(local))
	for id := range local {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		label := local[id]
		if before[id] == label {
			continue // not changed here
		}
		if other, ok := holder[label]; ok && other != id && now[other] == label && before[other] != label {
			continue // another window gave that letter to another agent meanwhile: theirs stands
		}
		if other, ok := holder[label]; ok && other != id {
			delete(out, other)
		}
		if old, ok := out[id]; ok && holder[old] == id {
			delete(holder, old)
		}
		out[id], holder[label] = label, id
	}
	return out
}

// writeSharedFile reads the labels file, merges this window's changes into it
// (mergeShared) and writes it back, all under the file's lock, so two windows
// writing at once never lose each other's letters. ok is
// false when another window holds the lock or the file can't be written:
// nothing changed.
func writeSharedFile(path string, before, local map[string]string) (map[string]string, bool) {
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, false
	}
	defer lock.Close()
	got := false
	for try := 0; try < 5 && !got; try++ {
		if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil {
			got = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !got {
		return nil, false
	}
	defer func() { _ = syscall.Flock(int(lock.Fd()), syscall.LOCK_UN) }()
	now := mergeShared(sharedLabelsOf(path), before, local) // read again, inside the lock
	data, err := json.MarshalIndent(struct {
		Labels map[string]string `json:"labels"`
	}{now}, "", "  ")
	if err != nil {
		return nil, false
	}
	tmp := path + ".tmp" + strconv.Itoa(os.Getpid())
	if os.WriteFile(tmp, append(data, '\n'), 0o644) != nil || os.Rename(tmp, path) != nil {
		_ = os.Remove(tmp)
		return nil, false
	}
	return now, true
}
