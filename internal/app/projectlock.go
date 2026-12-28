package app

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file keeps the open project's saved tree (session.json) safe between
// Arbor windows, with the same project open in more than one of them.
//
// The idea in plain words: a window never keeps the project to itself.
// Instead each piece of handling that may read or change the tree takes the
// project's file lock for that one message (Update), first takes in whatever
// another window saved since this window last read or wrote the file, then
// runs, saves under the lock it holds, and lets go before Update returns. A
// change and its save are one step no other window can get between, and every
// handler starts from what is on disk.
//
// When the lock can't be had within a few hundred milliseconds (another
// window is stuck, or an older Arbor build that keeps the lock for as long as
// it has the project open has it), the project is "held elsewhere" for that
// message: nothing that changes the project or its agents starts (the key and
// command choke points below, and the poll's node sync and follow-up work in
// host_agents.go), while moving, showing an agent, switching project and
// quitting still work. A result whose real-world half already happened (an
// agent was started, stopped, restored) is never handled without the lock: it
// waits, in order, behind the ones already waiting (waitForLock) until the
// lock is free, so it is never done and then left unsaved. At quit Arbor waits
// longer for the lock to record them, and says what it could not record.

// projectLockWait is how long one piece of handling waits for the open
// project's lock before it treats the project as held elsewhere.
var projectLockWait = 300 * time.Millisecond

// heldRetryAfter is how long a result that needs the lock waits before it is
// handled again.
var heldRetryAfter = time.Second

// projectHold is the open project's lock as this window has it.
type projectHold struct {
	lock *workspace.Lock // held for the message being handled; nil between messages
	id   string          // the project lock is for
	// elsewhere: the message being handled could not have the lock, so it
	// runs as "held elsewhere" (it changes nothing). Cleared after each message.
	elsewhere bool
	// missed: the last try failed. Until a try works, background messages try
	// once without waiting and keys wait only briefly, except one key in every
	// heldFullTryEvery (fullTryAt), so a long hold elsewhere (an older Arbor
	// keeps the lock while it has the project open) does not stall the screen
	// on every key and timer.
	missed    bool
	fullTryAt time.Time
	why       error // why the last try failed, when it was not another window
	// waiting holds the results that wait for the lock, oldest first
	// (waitForLock); ticking says a retry tick is on its way.
	waiting []heldResult
	ticking bool
}

// heldResult is a message that waits for the lock. project is the project
// that was open when it came: it is handled only while that project is open
// (its node ids are that project's), and waits meanwhile. A routed result
// (an answer of the agentops engine or a step of :close, msgProject) names its
// own project instead, and is handled in that project's store whether it is
// open or not (stores.go).
type heldResult struct {
	msg     tea.Msg
	project string
	routed  bool
}

// heldBriefWait is how long a key waits for the lock while the project is
// known to be held elsewhere, and heldFullTryEvery how often a key waits the
// whole projectLockWait then.
var (
	heldBriefWait    = 20 * time.Millisecond
	heldFullTryEvery = 5 * time.Second
)

// quitLockWait is how long the quit waits for the lock, to record the
// results that still wait and to save.
var quitLockWait = 2 * time.Second

// diskMark is what the session file held when this window last read or wrote
// it.
//
// The stamp is a SHA-256 of the file's bytes, not its modification time: a
// file time can't tell two saves within the same tick apart (some file
// systems keep whole seconds), and every save replaces the file by renaming a
// new one over it, so an inode number can come back too. Equal bytes are the
// only proof the file still holds what this window knows. The file is small,
// and it is read once per message that takes the lock.
type diskMark struct {
	known  bool // false: never read; the next look takes the file in
	absent bool // there was no file
	sum    [sha256.Size]byte
	// ids are the nodes the file held: a node of this window's tree that is
	// not among them was never saved (a crew worker, a found agent's mirror)
	// and is kept through a reload; one that is among them and is gone from a
	// newer file was removed by another window.
	ids map[string]bool
}

// heldRetryMsg is the moment to try the waiting results again.
type heldRetryMsg struct{}

// treeFreeMsg reports whether a message never reads or changes the tree, so
// it is handled without the lock: the timers that only redraw or look at
// files outside the project (the spinner, kitty's theme file, the jump
// request, the end of a trusted size), a new window size, the mouse (it only
// scrolls) and a text input's cursor blink.
func treeFreeMsg(msg tea.Msg) bool {
	switch msg.(type) {
	case nil: // a command that had nothing to say
		return true
	case spinner.TickMsg, themeTickMsg, waitTickMsg, oneSettleMsg, tea.WindowSizeMsg, tea.MouseMsg:
		return true
	case logoLookMsg, logoSentMsg:
		return true
	case setupMovesMsg: // a pass over arbor setup's moves: notes a start in this window's journal, changes no tree (setupmoves.go)
		return true
	case ownCmdMsg: // a person's own command ended: a notice and a log line, no tree (owncmds.go)
		return true
	}
	return isInputMsg(msg)
}

// heldHandles reports whether a message is handled even while the project is
// held elsewhere: a key (the key and command choke points refuse what would
// change something), the poll and its timer (the node sync and the follow-up
// work are skipped), and the reads that only show an agent (its last output,
// its diff). Every other message may record something an
// action already did, so it waits for the lock instead.
func heldHandles(msg tea.Msg) bool {
	switch msg.(type) {
	case tea.KeyMsg, agentsview.ClaudePollMsg, agentsview.ClaudeTickMsg, agentsview.PollWaitMsg,
		agentsview.PreviewMsg, agentsview.DiffMsg:
		return true
	}
	return false
}

// lockOpen takes the open project's lock, waiting up to wait, and brings the
// tree up to date with the file. It is false when the lock can't be had; the
// tree is then still brought up to date (reading needs no lock: every save
// renames a whole new file into place). One project's lock at a time: a lock
// on another project is given back first.
func (m *Model) lockOpen(wait time.Duration) bool {
	if m.hold.lock != nil {
		if m.hold.id == m.project.ID {
			return true
		}
		m.unlockOpen()
	}
	lock, err := m.ws.LockProject(m.project.ID, wait)
	if err != nil {
		m.hold.missed, m.hold.why = true, nil
		if wait >= projectLockWait {
			m.hold.fullTryAt = time.Now().Add(heldFullTryEvery)
		}
		if !errors.Is(err, workspace.ErrLocked) {
			m.hold.why = err
		}
		m.refreshTree()
		return false
	}
	m.hold.lock, m.hold.id, m.hold.missed, m.hold.why = lock, m.project.ID, false, nil
	m.refreshTree()
	return true
}

// unlockOpen gives the lock back. Safe when none is held.
func (m *Model) unlockOpen() {
	m.hold.lock.Release()
	m.hold.lock, m.hold.id = nil, ""
}

// lockWait is how long a message waits for the lock: the whole
// projectLockWait normally; while the project is known to be held elsewhere,
// nothing for a background message and a moment for a key, except a key every
// heldFullTryEvery, which waits the whole time again.
func (m *Model) lockWait(msg tea.Msg) time.Duration {
	if !m.hold.missed {
		return projectLockWait
	}
	if _, key := msg.(tea.KeyMsg); !key {
		return 0
	}
	if now := time.Now(); !now.Before(m.hold.fullTryAt) {
		m.hold.fullTryAt = now.Add(heldFullTryEvery)
		return projectLockWait
	}
	return heldBriefWait
}

// waitForLock keeps a message that needs the lock behind the ones already
// waiting, and makes sure a retry comes.
func (m *Model) waitForLock(msg tea.Msg) tea.Cmd {
	w := heldResult{msg: msg, project: m.project.ID}
	if p := msgProject(msg); p != "" { // a result that names its own project: it is handled there, open or not
		w.project, w.routed = p, true
	}
	m.hold.waiting = append(m.hold.waiting, w)
	return m.retryTick()
}

// retryTick is the next try of the waiting results, unless one is coming.
func (m *Model) retryTick() tea.Cmd {
	if m.hold.ticking || !m.waitingHere() {
		return nil
	}
	m.hold.ticking = true
	return tea.Tick(heldRetryAfter, func(time.Time) tea.Msg { return heldRetryMsg{} })
}

// waitingHere reports whether a result waits that can be handled now: one of
// the open project, or one routed to its own project.
func (m *Model) waitingHere() bool {
	for _, w := range m.hold.waiting {
		if w.project == m.project.ID || w.routed {
			return true
		}
	}
	return false
}

// drainWaiting handles the open project's waiting results, oldest first,
// with the lock held. A result of another project waits until that project is
// open again.
func (m *Model) drainWaiting() []tea.Cmd {
	var cmds []tea.Cmd
	for i := 0; i < len(m.hold.waiting); {
		w := m.hold.waiting[i]
		if w.project != m.project.ID {
			i++
			continue
		}
		m.hold.waiting = append(m.hold.waiting[:i], m.hold.waiting[i+1:]...)
		_, cmd := m.handle(w.msg)
		cmds = append(cmds, cmd)
	}
	return cmds
}

// heldNote is the lasting status line while results that record a change
// wait for the lock, "" when none does.
func (m *Model) heldNote() string {
	n := m.waitingChanges()
	if n == 0 {
		return ""
	}
	return common.Plural(n, "change") + " Arbor made wait to be recorded: another Arbor window is changing the project right now"
}

// waitingChanges counts the waiting results that record something an action
// did (recordsChange); a view's own read that waits is not counted.
func (m *Model) waitingChanges() int {
	n := 0
	for _, w := range m.hold.waiting {
		if recordsChange(w.msg) {
			n++
		}
	}
	return n
}

// recordsChange reports whether a message records in the tree something an
// action already did: every answer of the agentops engine (a fold, ship, pause,
// stop, delete, restart or restore), a start's answer, and the steps of
// :close, the autopilot and the tmux sweep. The watches of a new
// conversation (closeWatchedMsg, agentops.OnlyTells) record nothing: they
// only tell.
func recordsChange(msg tea.Msg) bool {
	switch msg.(type) {
	case agentsview.AgentStartedMsg, closeStoppedMsg, closeStartedMsg, autopilotMsg, sweepMsg:
		return true
	}
	return reflect.TypeOf(msg).PkgPath() == reflect.TypeOf(agentops.State{}).PkgPath() && !agentops.OnlyTells(msg)
}

// heldWhy says in plain words why the project can't be changed now.
func (m *Model) heldWhy() string {
	if m.hold.why != nil {
		return "Could not lock " + m.project.Name + " (" + common.CleanLine(m.hold.why.Error(), 80) + ")"
	}
	return "Another Arbor window is changing " + m.project.Name
}

// heldRefuse says that what was asked did nothing because the project is held
// elsewhere, and what still works.
func (m *Model) heldRefuse(what string) {
	m.notice = m.heldWhy() + ", so " + what + " did nothing. Moving, showing an agent, switching project and quitting still work"
}

// heldKeys are the keys that change nothing on the list: moving, the key
// list, the ":" and "/" lines (the palette refuses its words itself), next
// up, the flip, folding a heading (z and its second key), the inbox, and q.
// Enter and the agents' letters show an agent.
var heldKeys = map[string]bool{
	"up": true, "down": true, "j": true, "k": true, "g": true, "G": true, "ctrl+d": true, "ctrl+u": true,
	"ctrl+f": true, "ctrl+b": true, "{": true, "}": true,
	"pgup": true, "pgdown": true, "home": true, "end": true, "shift+up": true, "shift+down": true,
	"enter": true, "esc": true, "?": true, ":": true, "/": true, "n": true, "N": true,
	nextUpKey: true, flipKey: true, "z": true, "tab": true, "q": true,
	homeOpenKey: true, // Home only shows what there is; its places are guarded one by one (home.go)
}

// heldKeyRefused is the key choke point: while the project is held
// elsewhere, only keys that change nothing get through. In a question, a
// panel, a picker, the reply box or Settings only Esc does (it closes them);
// in the inbox moving and Tab do too. What is typed into a text box always
// reaches it (typesInto); the Enter that sends it is refused. A box for an
// agent on another computer takes every key, since it changes nothing here. It
// reports whether the key was refused.
func (m *Model) heldKeyRefused(msg tea.KeyMsg) bool {
	if !m.hold.elsewhere {
		return false
	}
	key := msg.String()
	switch {
	case m.switcherOpen(), m.helpOpen, m.line.open(), m.agents.FoldPrefixPending(), m.motion.chordEnd(key):
		return false // picking a project, the key list, a typed line, the second key of z or g
	case m.anyHolds(ofRemote), m.typesInto(msg):
		return false
	case m.agents.LabelWaiting() != "" && ui.IsLabelKey(key):
		return false // the second letter of a label
	case m.one.overlay == ovSearch && (m.search.typing || searchReadKeys[key]):
		return false
	case (m.one.overlay == ovHome || m.one.overlay == ovGuide) && homeReadKeys[key]:
		// Home's and the Guide's own moving and reading keys; a place Enter
		// opens is refused there if it would change anything (home.go). Any
		// other key (",", say) meets the checks below, as in any panel.
		return false
	case m.tv.RestorePending(), key == "R" && (!m.heldBusy() || m.one.overlay == ovHome):
		// R and its question (also on Home, which says "R restores them"): each project's agents are restored under that
		// project's own lock (stores.go inProject), so only the projects held
		// elsewhere are refused, each with its reason.
		return false
	case m.keysElsewhere(key):
		// It acts in another project, under that project's own lock (keysIn
		// says why when that one is held too).
		return false
	case m.heldBusy():
		if key == "esc" || m.inboxShowing() && (key == "tab" || key == "j" || key == "k" || key == "up" || key == "down") {
			return false
		}
	case heldKeys[key] || (key >= "0" && key <= "9" && len(key) == 1) || ui.IsLabelKey(key) || ui.IsLabelPrefix(key):
		return false
	}
	m.heldRefuse(key)
	m.motion.clear()
	return true
}

// keysElsewhere reports whether a key acts in a project that is not open: an
// answer to a question or pane about an agent of another project, or d, b,
// u, P or w on an agent row of another project.
func (m *Model) keysElsewhere(key string) bool {
	if m.tv.StopPending() || m.tv.ConfirmOpen() {
		p := m.tv.FlowProject()
		return p != "" && p != m.project.ID
	}
	switch {
	case m.heldBusy():
		return false
	case key == "d", key == "b", key == "u", key == "P", key == "w":
		row, ok := m.agents.CursorRow()
		return ok && m.rowElsewhere(row)
	}
	return false
}

func (m *Model) rowElsewhere(row agentsview.Row) bool {
	return oneIsAgent(row) && m.rowProject(row) != m.project.ID
}

var heldBoxes = openBoxes.with(holdInbox).without(holdDiffKeys)

// heldBusy reports whether something that takes answers is open: a question,
// a panel, a picker, the reply box, a review, Settings or the inbox.
func (m *Model) heldBusy() bool { return m.anyHolds(heldBoxes) }

// heldWords are the palette words that run while the project is held
// elsewhere (the command choke point, runPalette).
var heldWords = map[string]bool{"project": true, "quit": true, "home": true, "guide": true, "search": true}

// closeElsewhere reports whether the palette word is :close on an agent row of
// another project: it works in that project, under that project's own lock,
// so the open project being held elsewhere is no reason to refuse it.
func (m *Model) closeElsewhere(word string) bool {
	row, ok := m.agents.CursorRow()
	return word == "close" && ok && m.rowElsewhere(row)
}

// refreshTree takes in what another window saved since this window last read
// or wrote the session file. Nothing happens when the file holds the same
// bytes. A file that can't be read leaves the tree as it is, with a lasting
// note.
func (m *Model) refreshTree() {
	fresh, mark, err := freshOf(m.projectStore)
	if err != nil {
		m.saveNotice = err.Error()
		return
	}
	if fresh == nil {
		return
	}
	m.takeFresh(fresh)
	m.disk = mark
}

// freshOf reads a store's session file: the tree it holds when that is not
// what this window last read or wrote (nil when it is, or there is no file),
// with the mark to keep once the tree is taken in. The error is in plain
// words.
func freshOf(s *projectStore) (*tree.TreeState, diskMark, error) {
	data, err := os.ReadFile(s.savePath)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		// Nothing saved yet (or the file went away): nothing to take in.
		s.disk.known, s.disk.absent = true, true
		return nil, diskMark{}, nil
	case err != nil:
		return nil, diskMark{}, errors.New("Could not read the saved session again: " + err.Error())
	}
	sum := sha256.Sum256(data)
	if s.disk.known && !s.disk.absent && s.disk.sum == sum {
		return nil, diskMark{}, nil
	}
	fresh, err := tree.Load(s.savePath)
	if err != nil {
		return nil, diskMark{}, errors.New("The saved session changed on disk and can't be read, so the last one read stays: " + err.Error())
	}
	ids := map[string]bool{}
	for id := range fresh.Nodes {
		ids[id] = true
	}
	return fresh, diskMark{known: true, sum: sum, ids: ids}, nil
}

// treeIDs are the ids of a tree's nodes.
func treeIDs(t *tree.Manager) map[string]bool {
	ids := map[string]bool{}
	for id := range t.State().Nodes {
		ids[id] = true
	}
	return ids
}

// saveTree writes the tree to its session file under the project's lock:
// the one held for the message being handled, or, outside one (a save from a
// test, or on quit), the lock taken for this save only, after taking in what
// another window saved. It refuses when the lock can't be had.
func (m *Model) saveTree() error {
	if m.hold.lock == nil || m.hold.id != m.project.ID {
		if !m.lockOpen(projectLockWait) {
			return errors.New(m.heldWhy())
		}
		defer m.unlockOpen()
	}
	if err := tree.Save(m.savePath, m.tree.State()); err != nil {
		return err
	}
	markWritten(m.projectStore)
	return nil
}

// markWritten keeps the mark of the file this window just wrote for a store
// (under the lock, so it is exactly what was written).
func markWritten(s *projectStore) {
	data, err := os.ReadFile(s.savePath)
	var saved struct {
		Nodes map[string]json.RawMessage `json:"nodes"`
	}
	if err != nil || json.Unmarshal(data, &saved) != nil {
		// Unknown: the next look reads it again. The ids known so far stay, so
		// a node another window removes meanwhile is still seen as removed.
		s.disk = diskMark{ids: s.disk.ids}
		return
	}
	ids := map[string]bool{}
	for id := range saved.Nodes {
		ids[id] = true
	}
	s.disk = diskMark{known: true, sum: sha256.Sum256(data), ids: ids}
}

// drainOnQuit is drainWaiting, set in init: a direct call would make the
// palette's word list (quit, then this) refer to itself while it is built.
var drainOnQuit func(*Model)

func init() { drainOnQuit = func(m *Model) { m.drainWaiting() } }

// saveOnQuit is the last save, through the same locked path. It waits
// longer for the lock (quitLockWait), records the open project's results that
// still wait first, and says what is left unrecorded.
func (m *Model) saveOnQuit() error {
	if m.hold.lock == nil || m.hold.id != m.project.ID {
		if m.lockOpen(quitLockWait) {
			defer m.unlockOpen()
		}
	}
	if m.hold.lock != nil {
		drainOnQuit(m) // their commands are not run: Arbor is quitting
	}
	if m.waitsForOthers() { // the results that wait for projects that are not open, each under its own lock
		held := m.hold.lock != nil
		m.unlockOpen() // one project's lock at a time: the open one's is taken back below
		m.budget = time.Now().Add(quitLockWait)
		m.drainOthers()
		if held {
			m.lockOpen(quitLockWait)
		}
	}
	var problems []string
	if m.hold.lock == nil {
		problems = append(problems, m.project.Name+" was not saved on quit ("+m.heldWhy()+"; each change was saved when it was made)")
	} else if err := m.saveTree(); err != nil {
		problems = append(problems, m.project.Name+" was not saved on quit: "+err.Error())
	}
	if n := m.waitingChanges(); n > 0 {
		problems = append(problems, common.Plural(n, "change")+" Arbor made could not be recorded, because another Arbor window held the project: "+
			"an agent started, stopped or restored then keeps running or stays stopped as it is, without Arbor's record of it, and the next Arbor lists such an agent as one it did not start")
	}
	if len(problems) == 0 {
		return nil
	}
	return errors.New(strings.Join(problems, "; "))
}

// takeFresh brings the open tree in line with fresh, the tree just read from
// the file, and then lets go of whatever pointed at a node that is gone.
func (m *Model) takeFresh(fresh *tree.TreeState) {
	cursorKey := agentops.NodeAgentKey(m.tree.Get(m.cursorID))
	chain := m.cursorChain()
	m.noteChanged(m.project.ID, m.tree.State(), fresh, m.disk.ids)
	gone, continued := mergeFresh(m.tree.State(), fresh, m.disk.ids)
	m.projectStore.book.NoteLeft(m.tree)
	m.trackStale()
	m.afterReload(gone, continued, cursorKey, chain)
}

// cursorChain is the cursor's node and its ancestors, nearest first.
func (m *Model) cursorChain() []string {
	var chain []string
	seen := map[string]bool{}
	for id := m.cursorID; id != "" && !seen[id]; {
		seen[id] = true
		n := m.tree.Get(id)
		if n == nil {
			if parent, ok := tree.GroupParent(id); ok {
				id = parent
				continue
			}
			break
		}
		chain = append(chain, id)
		id = n.ParentID
	}
	return chain
}

// afterReload is everything that remembers a node across messages, after a
// reload: the tree cursor stays on the same agent (found again by its key
// when its id now names another node), the agentops engine's questions, panes
// and marks about gone nodes are dropped (agentops.State.ForgetNodes), a
// :close forgets a node that is gone (its steps then say it did nothing to
// record), the branch question closes when its parent is gone, and the tmux
// names the agents hold are read again (agentsview RefreshNameClaims).
//
// continued are the gone nodes that are the same agent started again as a
// new conversation (continues): what this run saw of them is kept
// (agentops.Book.KeepSeen).
func (m *Model) afterReload(gone, continued map[string]bool, cursorKey string, chain []string) {
	if n := m.tree.Get(m.cursorID); n == nil || gone[m.cursorID] || cursorKey != "" && agentops.NodeAgentKey(n) != cursorKey {
		m.cursorID = m.tree.State().RootID
		found := false
		if cursorKey != "" {
			for _, n := range ui.AllNodes(m.tree) {
				if agentops.NodeAgentKey(n) == cursorKey {
					m.cursorID, found = n.ID, true
					break
				}
			}
		}
		for _, id := range chain {
			if found {
				break
			}
			if m.tree.Get(id) != nil && !gone[id] {
				m.cursorID, found = id, true
			}
		}
	}
	if len(gone) > 0 {
		put := m.projectStore.book.KeepSeen(continued)
		closed := m.tv.ForgetNodes(gone) // the engine of the keys works on the open project here
		put()
		m.closeForgetGone(m.project.ID, gone)
		if p := m.agents.Prompt(); m.agents.PromptOpen() && gone[p.ParentID] && (m.agents.BranchProject() == "" || m.agents.BranchProject() == m.project.ID) {
			m.closeClaudePrompt()
			closed = "the branch question"
		}
		if closed != "" {
			m.notice = "Another Arbor window changed that agent, so " + closed + " closed"
			m.runPaneClosed()
		}
	}
	m.agents.RefreshNameClaims()
}

// mergeFresh puts the saved nodes of fresh into st in place, keeping what
// only this window knows, and returns the ids of the nodes that are gone or
// now name another node. base is the set of nodes the file held when this
// window last read or wrote it.
//
//   - A saved node that is the same node it was (sameNode) keeps its pointer:
//     its saved fields come from the file, and what is never saved (the state
//     the poll saw, its row key) stays.
//   - A node of this window that the file held before and does not hold now
//     was removed by another window: it goes.
//   - A node the file never held (a crew worker, a review, a found agent's
//     mirror) stays under its parent, unless its parent is gone, or another
//     window saved the very same agent (then that node is the one, with the
//     state this window saw).
//   - Each node's children keep this window's order, with the new ones after.
func mergeFresh(st, fresh *tree.TreeState, base map[string]bool) (gone, continued map[string]bool) {
	old := st.Nodes
	oldKids := map[string][]string{}
	for id, n := range old {
		oldKids[id] = append([]string(nil), n.ChildrenIDs...)
	}
	gone, continued = map[string]bool{}, map[string]bool{}
	nodes := make(map[string]*tree.Node, len(fresh.Nodes))
	carried := map[string]bool{}
	byKey := map[string]string{} // a saved agent's row key -> its id
	for id, f := range fresh.Nodes {
		if k := agentops.NodeAgentKey(f); k != "" && (byKey[k] == "" || tracking.Current(f)) {
			byKey[k] = id
		}
		o := old[id]
		if o == nil || !sameNode(o, f) {
			if o != nil {
				gone[id] = true
				if continues(o, f) {
					continued[id] = true
				}
			}
			nodes[id] = f
			continue
		}
		carryLive(f, o)
		tracking.CopyRecord(o, f) // the file's node, read into the same node
		nodes[id] = o
		carried[id] = true
	}
	// The nodes the file never held, parents first.
	var mem []*tree.Node
	for id, o := range old {
		switch {
		case carried[id]: // the file's node, the same node
		case base[id] && fresh.Nodes[id] == nil:
			gone[id] = true // another window removed it
		case base[id]: // saved before, and its id names another node now (gone above)
		default:
			mem = append(mem, o)
		}
	}
	depth := func(n *tree.Node) int {
		d := 0
		for p := old[n.ParentID]; p != nil && d < len(old); p = old[p.ParentID] {
			d++
		}
		return d
	}
	sort.Slice(mem, func(i, j int) bool {
		if di, dj := depth(mem[i]), depth(mem[j]); di != dj {
			return di < dj
		}
		return mem[i].ID < mem[j].ID
	})
	moved := map[string]string{} // a node dropped for its saved twin -> the twin
	for _, o := range mem {
		if k := agentops.NodeAgentKey(o); k != "" && byKey[k] != "" && !earlierStart(nodes[byKey[k]], o) {
			twin := byKey[k] // another window saved this very agent
			if !carried[twin] {
				carryLive(nodes[twin], o)
				tracking.CarryReplaced(nodes[twin], o)
				carried[twin] = true
			}
			moved[o.ID], gone[o.ID] = twin, true
			continue
		}
		parent := o.ParentID
		if to, ok := moved[parent]; ok {
			parent = to // its parent went for its saved twin: it goes under the twin
		} else if gone[parent] {
			parent = "" // its parent is gone, or its id names another node now
		}
		if nodes[parent] == nil || nodes[o.ID] != nil {
			// Its parent is gone, or its id names a saved node now: the next
			// poll makes it again if it lives.
			gone[o.ID] = true
			continue
		}
		o.ParentID = parent
		nodes[o.ID] = o
	}
	// Children: this window's order first, then the file's, then the rest.
	under := map[string]map[string]bool{}
	for id, n := range nodes {
		if n.ParentID == "" {
			continue
		}
		if under[n.ParentID] == nil {
			under[n.ParentID] = map[string]bool{}
		}
		under[n.ParentID][id] = true
	}
	for id, n := range nodes {
		want := under[id]
		kids := []string{}
		seen := map[string]bool{}
		add := func(c string) {
			if want[c] && !seen[c] {
				seen[c] = true
				kids = append(kids, c)
			}
		}
		for _, c := range oldKids[id] {
			add(c)
		}
		if f := fresh.Nodes[id]; f != nil {
			for _, c := range f.ChildrenIDs {
				add(c)
			}
		}
		var rest []string
		for c := range want {
			if !seen[c] {
				rest = append(rest, c)
			}
		}
		sort.Strings(rest)
		n.ChildrenIDs = append(kids, rest...)
	}
	st.Nodes, st.RootID = nodes, fresh.RootID
	if nodes[st.ActiveNodeID] == nil {
		st.ActiveNodeID = fresh.ActiveNodeID
		if nodes[st.ActiveNodeID] == nil {
			st.ActiveNodeID = fresh.RootID
		}
	}
	return gone, continued
}

// sameNode reports whether a node of this window and a node of the file with
// the same id are the same node. Ids are positions ("1.3"), so a removed
// node's id can come back for another agent, and so can a tmux session name or
// a worktree folder: none of those alone proves anything. An agent is the same
// agent when
//   - its list id is the same and is not made from a name (a Claude session
//     id; "tmux:NAME" and a Codex agent's id are names), or
//   - its conversation (ResumeID) is the same, or
//   - the process Arbor recorded is the same: tmux session, pane and process
//     id together.
//
// When none holds (say another window restarted it, so all three changed),
// it counts as another node: this window's questions about it close, which is
// safe, and nothing is carried over to an agent it is not.
// continues reports whether the file's agent node f is the agent o of this
// window started again as a new conversation (a :close, or a fresh start of
// a restore, in another window): the conversation o knew is among f's
// earlier ones.
func continues(o, f *tree.Node) bool {
	return o.Type == tree.NodeAgent && f.Type == tree.NodeAgent && o.ResumeID != "" && slices.Contains(f.PrevResumeIDs, o.ResumeID)
}

func sameNode(o, f *tree.Node) bool {
	if o.Type != f.Type {
		return false
	}
	if o.Type != tree.NodeAgent {
		return true
	}
	byName := strings.HasPrefix(o.ClaudeID, "tmux:") || !tracking.BindsByProcess(o) // an id that is a tmux name (or of no program Arbor follows) names no one agent
	return o.ClaudeID != "" && o.ClaudeID == f.ClaudeID && !byName ||
		o.ResumeID != "" && o.ResumeID == f.ResumeID ||
		o.Process.TmuxSession != "" && o.Process.TmuxSession == f.Process.TmuxSession && o.Process.TmuxPane == f.Process.TmuxPane && o.Process.TmuxPID == f.Process.TmuxPID
}

func earlierStart(f, o *tree.Node) bool {
	return !tracking.Current(f) && f.Process.TmuxPID > 1 && o.Process.TmuxPID > 1 && f.Process.TmuxPID != o.Process.TmuxPID
}

// carryLive gives a node read from the file what this window knows of it and
// never saves: the state the poll saw, the row key (only while the id is the
// same, or while the file's record is the very start this window still knows
// by its starting row; another id gets its own key), the outside agent's branch and the
// parent-merge look. A live agent keeps the status the poll gave it; an ended
// or folded one (or one another window ended) keeps the file's.
func carryLive(dst, src *tree.Node) {
	dst.ClaudeState = src.ClaudeState
	if dst.ClaudeID == src.ClaudeID || tracking.StartingKeyStays(src, dst) {
		dst.LiveKey = src.LiveKey
	}
	dst.OutsideBranch, dst.MergedByParent, dst.MergeSeq = src.OutsideBranch, src.MergedByParent, src.MergeSeq
	live := func(s tree.NodeStatus) bool { return s != tree.StatusKilled && s != tree.StatusFolded }
	if dst.Type == tree.NodeAgent && live(dst.Status) && live(src.Status) {
		dst.Status = src.Status
	}
}

// logSeen writes a daily-log line about what the poll saw in the open
// project (logSeenIn).
func (m *Model) logSeen(text string) { m.logSeenIn(m.projectStore, text) }

// logSeenIn writes a daily-log line about what the poll saw in a project, in
// only one of the windows (every window syncs every project): the one that
// holds the project's log lock (workspace.LockProjectLog), taken here when it
// is free and given back when this window quits. When the lock can't be made
// at all the line is written anyway.
func (m *Model) logSeenIn(s *projectStore, text string) {
	if s.logRole == nil {
		lock, err := m.ws.LockProjectLog(s.proj.ID)
		if errors.Is(err, workspace.ErrLocked) {
			return // another window writes these lines
		}
		if err == nil {
			s.logRole = lock
		}
	}
	_ = m.logEventIn(s.proj.Name, text)
}

// releaseLogRole gives every project's daily-log lock back.
func (m *Model) releaseLogRole() {
	for _, s := range m.stores {
		s.logRole.Release()
		s.logRole = nil
	}
	if s := m.projectStore; s != nil {
		s.logRole.Release()
		s.logRole = nil
	}
}
