package app

import (
	"errors"
	"maps"
	"os"
	"sort"
	"strconv"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file holds the saved agent records of every project Arbor lists, not
// only the open project's.
//
// The idea in plain words: each project keeps its agents' records in its own
// session file, and an agent's record must be written and followed whether
// its project is open or not (an agent started for another project, a restart
// that stopped agents in three projects). So Arbor keeps one store per listed
// project (Personal included): its tree, its session file and what the file
// held when this window last read or wrote it. The open project is just a
// pointer to one of them (Model embeds it), so m.tree still means the open
// project's tree. Each poll brings every project's agent nodes in line with
// the list (agentops SyncClaudeNodes, one engine per project bound to its own
// store), each project under its own lock, one at a time, the way step one
// (projectlock.go) does it for the open project: take the lock, take in what
// another window saved, change, save, let go.
//
// Why an engine per project rather than a project id threaded through every
// call: the engine's sync and restore code asks its Host for "the tree", "the
// project" and "save"; a Host bound to one store answers those for that
// project, so that code runs unchanged for every project. What the engine
// remembers by node id (the misses, the restores running, the agents seen
// alive, the stops) lives in the store (agentops.Book, misses), because node
// ids repeat across projects; the engine of the keys (m.tv) reads the Book of
// the store it works on (keyStore), so the two never disagree.

// projectStore is one listed project's saved tree and what this window keeps
// about it.
type projectStore struct {
	proj     workspace.Project
	tree     *tree.Manager
	savePath string
	// disk is what the session file held when this window last read or wrote
	// it (projectlock.go).
	disk diskMark
	// bad is why the session file could not be read: the project is left
	// alone (no sync, no restore, no switch to it) and says so when it is used.
	// The file is read again on each poll until it can be.
	bad error
	// engine is the poll's agentops engine for this project (its node sync and its
	// restores), bound to this store (storeHost). book and misses are what it
	// remembers by node id.
	engine *agentops.State
	book   agentops.Book
	misses map[string]int
	// lock is this project's lock while this window changes it, when it is not
	// the open project (whose lock is m.hold's). missed and why say the last
	// try failed, and why when it was not another window.
	lock   *workspace.Lock
	missed bool
	why    error
	// logRole is the right to write this project's poll lines (logSeenIn).
	logRole *workspace.Lock
	// cursor is the node a key of the engine of the keys is about in this
	// project while it is not open (the open project's is the Tree cursor):
	// the agent d, b, u, P or w was pressed on (pointKeysAt).
	cursor string
}

// newStore makes the store of a project from its tree (nil when the session
// file could not be read, with why in bad).
func (m *Model) newStore(p workspace.Project, t *tree.Manager, savePath string, bad error) *projectStore {
	s := &projectStore{proj: p, tree: t, savePath: savePath, bad: bad, misses: map[string]int{}, engine: &agentops.State{}}
	if t != nil {
		s.disk = diskMark{ids: treeIDs(t)} // read from the file: every node of it was saved
	}
	s.engine.Start(storeHost{treeHost{m}, s})
	s.engine.ProgramMissing = m.agents.ProgramMissing
	s.engine.StartAgainRefusal = m.agents.StartAgainRefusal
	return s
}

// loadStore reads a project's saved tree into a new store.
func (m *Model) loadStore(p workspace.Project) *projectStore {
	path := m.ws.SessionPath(p.ID)
	t, err := OpenTree(path)
	if err != nil {
		return m.newStore(p, nil, path, err)
	}
	return m.newStore(p, t, path, nil)
}

// loadStores makes the store of every listed project besides the open one
// (New runs it). A project whose file can't be read gets a store marked bad;
// the others never wait on it.
func (m *Model) loadStores() {
	m.stores = map[string]*projectStore{m.projectStore.proj.ID: m.projectStore}
	all, err := m.ws.ListProjects()
	if err != nil {
		return // the next poll's list adds them
	}
	for _, p := range all {
		if m.stores[p.ID] == nil {
			m.stores[p.ID] = m.loadStore(p)
		}
	}
	m.dropStartCopies()
}

func (m *Model) dropStartCopies() {
	deleted := 0
	for _, s := range m.usableStores() {
		lock, err := m.ws.LockProject(s.proj.ID, 0)
		if err != nil {
			continue
		}
		if s == m.projectStore {
			m.refreshTree()
		} else {
			m.refreshOther(s)
		}
		removed, err := tracking.DropStartCopies(s.tree, s.proj.ID, m.ws.Home(), m.ws.RestoreClaimed, func(text string) error { return m.logEventIn(s.proj.Name, text) })
		if err != nil {
			_ = m.logEventIn(s.proj.Name, "Duplicate agent records were left as they are: "+err.Error())
		}
		forgotten := m.dropDeleted(s)
		settled := m.settleReports(s)
		if removed > 0 || forgotten > 0 || settled {
			m.trackStale()
			if err := tree.Save(s.savePath, s.tree.State()); err != nil {
				if removed > 0 {
					_ = m.logEventIn(s.proj.Name, "The duplicate agent records just named are still there: the session file could not be saved ("+err.Error()+")")
				}
				if forgotten > 0 {
					_ = m.logEventIn(s.proj.Name, "The records of deleted agents just named are still there: the session file could not be saved ("+err.Error()+")")
				}
				s.disk = diskMark{ids: s.disk.ids}
				if s == m.projectStore {
					m.refreshTree()
				} else {
					m.refreshOther(s)
				}
			} else {
				markWritten(s)
				deleted += forgotten
			}
		}
		lock.Release()
	}
	m.pruneTurnReports()
	switch {
	case deleted == 1:
		m.notice = "Removed the leftover record of 1 agent deleted with d; a copy is in " + tracking.RemovedRecordsFile + " in Arbor's home"
	case deleted > 1:
		m.notice = "Removed the leftover records of " + strconv.Itoa(deleted) + " agents deleted with d; a copy of each is in " + tracking.RemovedRecordsFile + " in Arbor's home"
	}
}

// settleReports leaves every record of s that may still use its report
// (reportInUse) whose report's file is gone with no report (a start again
// that ran removes the old file, so a record still naming it was never told
// of the new one: Arbor quit before its answer). It reports whether a record
// changed.
func (m *Model) settleReports(s *projectStore) bool {
	changed := false
	for _, n := range s.tree.State().Nodes {
		if reportInUse(n) && !m.ws.HasTurnReport(n.ReportAs) {
			n.ReportAs, n.ResumeReported, changed = "", false, true
			name := n.Process.TmuxSession
			if name == "" {
				name = n.Title
			}
			_ = m.logEventIn(s.proj.Name, "Agent "+common.Quoted(name)+agentops.LostReportWords)
		}
	}
	return changed
}

// turnReportGrace is how old a report file no record names must be before it
// is removed: a start writes its file before its record learns the name.
const turnReportGrace = time.Hour

// pruneTurnReports removes the report files no record of any project uses
// (workspace.PruneTurnReports): one a record still names is kept unless the
// record is folded or deleted. With any project's records unreadable it
// removes nothing.
func (m *Model) pruneTurnReports() {
	keep, begun, ok := m.reportsInUse()
	if m.prunesLater = ok && begun; !ok || begun {
		return
	}
	m.ws.PruneTurnReports(keep, time.Now().Add(-turnReportGrace))
}

func (m *Model) pruneOwnEvents() {
	if m.eventsPruned {
		return
	}
	agents, known := m.agents.OwnEventAgents()
	if !known {
		return
	}
	m.eventsPruned = true
	m.ws.PruneOwnEvents(agents, time.Now().Add(-turnReportGrace))
}

func (m *Model) pruneAfterPoll() {
	m.pruneOwnEvents()
	if !m.prunesLater {
		return
	}
	given, known := m.agents.ReportsGiven()
	keep, _, ok := m.reportsInUse()
	if !known || !ok {
		return
	}
	m.prunesLater = false
	maps.Copy(keep, given)
	m.ws.PruneTurnReports(keep, time.Now().Add(-turnReportGrace))
}

func (m *Model) reportsInUse() (keep map[string]bool, begun, ok bool) {
	keep = map[string]bool{}
	for _, s := range m.stores {
		if s.bad != nil || s.tree == nil {
			return nil, false, false
		}
		for _, n := range s.tree.State().Nodes {
			if reportInUse(n) {
				keep[n.ReportAs] = true
			}
			begun = begun || n.Type == tree.NodeAgent && n.Process.TmuxPID > 1 && programs.ByRuntime(n.AgentRuntime).Learns(programs.ConversationReported)
		}
	}
	return keep, begun, true
}

// reportInUse reports whether record n names a report it may still use: one
// folded or ended by the person is never started again from it.
func reportInUse(n *tree.Node) bool {
	return n.ReportAs != "" && n.Status != tree.StatusFolded && !n.EndedByYou
}

func (m *Model) dropDeleted(s *projectStore) int {
	saved, err := os.ReadFile(s.savePath)
	if err != nil {
		return 0
	}
	n, err := tracking.DropDeleted(s.tree, saved, s.proj.ID, m.ws.Home(), m.ws.RestoreClaimed, func(text string) error { return m.logEventIn(s.proj.Name, text) })
	if err != nil {
		_ = m.logEventIn(s.proj.Name, "The records of deleted agents were left as they are: "+err.Error())
	}
	return n
}

// listStores brings the stores in line with the project list a poll read: a
// project added since gets a store, a removed one's store is dropped (not the
// open one's, nor one with a restore or a stop still running), a renamed one
// takes its new name, and a store whose file could not be read is read again.
func (m *Model) listStores() {
	listed, ok := m.agents.ProjectsListed()
	if !ok {
		return // the list could not be read: keep what there is
	}
	for id, p := range listed {
		s := m.stores[id]
		switch {
		case s == nil:
			m.stores[id] = m.loadStore(p)
		case s.bad != nil && s != m.projectStore:
			if fresh := m.loadStore(p); fresh.bad == nil {
				s.tree, s.bad, s.disk = fresh.tree, nil, fresh.disk
			} else {
				s.bad = fresh.bad
			}
			s.proj = p
		default:
			s.proj.Name, s.proj.Path = p.Name, p.Path
		}
	}
	for id, s := range m.stores {
		if _, still := listed[id]; still || s == m.projectStore || id == workspace.PersonalID || m.storeBusy(id) {
			continue
		}
		s.logRole.Release()
		delete(m.stores, id)
	}
}

// storeBusy reports whether a flow still records its answers in project id:
// a restore or a stop (its Book), a question, pane or :restart run of the
// engine of the keys (agentops Holds), or a :close. Its store is kept
// meanwhile, even when the project leaves the list.
func (m *Model) storeBusy(id string) bool {
	if s := m.stores[id]; s != nil && s.book.Busy() {
		return true
	}
	return m.tv.Holds(id) || m.closeInProject(id)
}

// otherStores are the stores of the projects that are not open, by name.
func (m *Model) otherStores() []*projectStore {
	var out []*projectStore
	for _, s := range m.stores {
		if s != m.projectStore {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].proj.Name != out[j].proj.Name {
			return out[i].proj.Name < out[j].proj.Name
		}
		return out[i].proj.ID < out[j].proj.ID
	})
	return out
}

// usableStores are the open project's store and then the others whose file
// could be read.
func (m *Model) usableStores() []*projectStore {
	out := []*projectStore{m.projectStore}
	for _, s := range m.otherStores() {
		if s.bad == nil {
			out = append(out, s)
		}
	}
	return out
}

// badWhy says in plain words why a project's records can't be used.
func badWhy(s *projectStore) string {
	return "the saved session of " + s.proj.Name + " can't be read (" + common.CleanLine(s.bad.Error(), 120) + ")"
}

// ---- one project at a time, under its lock ----

// otherWait is how long this message may still wait for another project's
// lock: what is left of its one projectLockWait (budget, set as Update
// starts, so the waits of several projects never add up), and nothing for a
// project known to be held elsewhere.
func (m *Model) otherWait(s *projectStore) time.Duration {
	if s.missed {
		return 0
	}
	return max(0, time.Until(m.budget))
}

// lockOther takes a project's lock that is not the open one, waiting up to
// wait, and brings its tree up to date with its file. It is false when the
// lock can't be had (the tree is still brought up to date: reading needs no
// lock). The open project's lock is never held meanwhile (inProject and the
// callers after Update's own lock make sure).
func (m *Model) lockOther(s *projectStore, wait time.Duration) bool {
	lock, err := m.ws.LockProject(s.proj.ID, wait)
	if err != nil {
		s.missed, s.why = true, nil
		if !errors.Is(err, workspace.ErrLocked) {
			s.why = err
		}
		m.refreshOther(s)
		return false
	}
	s.lock, s.missed, s.why = lock, false, nil
	m.refreshOther(s)
	return true
}

// unlockOther gives a project's lock back. Safe when none is held.
func (m *Model) unlockOther(s *projectStore) {
	s.lock.Release()
	s.lock = nil
}

// heldWhyOf says in plain words why a project is known to be held by another
// window right now (the last try at its lock failed), "" when it is not.
func (m *Model) heldWhyOf(id string) string {
	if id == m.project.ID {
		if m.hold.elsewhere || m.hold.missed {
			return m.heldWhy()
		}
		return ""
	}
	if s := m.stores[id]; s != nil && s.missed {
		return otherHeldWhy(s)
	}
	return ""
}

// otherHeldWhy says in plain words why a project that is not open can't be
// changed now.
func otherHeldWhy(s *projectStore) string {
	if s.why != nil {
		return "Could not lock " + s.proj.Name + " (" + common.CleanLine(s.why.Error(), 80) + ")"
	}
	return "Another Arbor window is changing " + s.proj.Name
}

// inProject runs fn on a project's store with that project's lock held and
// its tree up to date, and returns "" when it ran or in plain words why not.
// One project's lock at a time: inside the handling of a message the open
// project's tree is saved and its lock given back first, and taken again
// afterwards (when it can't be had, the rest of the message runs as held
// elsewhere, as after a switch).
func (m *Model) inProject(id string, fn func(s *projectStore)) string {
	s := m.storeOf(id)
	switch {
	case s == nil:
		return "Arbor doesn't list that project any more"
	case s.bad != nil:
		return badWhy(s)
	case s == m.projectStore:
		switch {
		case m.hold.elsewhere:
			return m.heldWhy()
		case m.hold.lock != nil:
			fn(s)
			return ""
		case !m.lockOpen(projectLockWait):
			return m.heldWhy()
		}
		defer m.unlockOpen()
		fn(s)
		return ""
	}
	if s.lock != nil { // already held for the message being handled (updateOther)
		fn(s)
		return ""
	}
	if m.hold.lock != nil {
		m.persist() // what this message changed so far is saved under the lock it took
		m.unlockOpen()
		defer func() { m.hold.elsewhere = !m.lockOpen(max(time.Until(m.budget), heldBriefWait)) }()
	}
	if !m.lockOther(s, m.otherWait(s)) {
		return otherHeldWhy(s)
	}
	defer m.unlockOther(s)
	fn(s)
	return ""
}

// storeOf is the store of a listed project, read now for a project added
// since the last poll read the list; nil when Arbor does not list it.
func (m *Model) storeOf(id string) *projectStore {
	if s := m.stores[id]; s != nil {
		return s
	}
	if p, ok, err := m.ws.ProjectByID(id); err == nil && ok {
		s := m.loadStore(p)
		m.stores[id] = s
		return s
	}
	return nil
}

// ---- the project the keys act in ----
//
// A key, a question or an answer about an agent acts in that agent's own
// project, open or not: the engine of the keys (tv) is pointed at that
// project's store for the length of it (its Host answers for that store:
// treeHost.at), under that project's lock. The open project is never changed
// for it: no "Switched to project", no "last opened", the header stays.

// keyStore is the store the engine of the keys works on now: the one a key,
// question or answer is about (keysIn), the open project's otherwise.
func (m *Model) keyStore() *projectStore {
	if m.keysAt != nil {
		return m.keysAt
	}
	return m.projectStore
}

// keysIn runs fn with the engine of the keys working on project id, under that
// project's lock and with its tree up to date with its file (inProject). It
// returns "" when fn ran, or in plain words why not.
func (m *Model) keysIn(id string, fn func()) string {
	return m.inProject(id, func(s *projectStore) {
		prev := m.keysAt
		m.keysAt = s
		defer func() { m.keysAt = prev }()
		fn()
	})
}

// keysLook runs fn with the engine of the keys looking at project id, without
// its lock: for drawing a question or a pane, which only reads. The open
// project's is used when id is "" or has no usable store.
func (m *Model) keysLook(id string, fn func()) {
	prev := m.keysAt
	if s := m.stores[id]; id != "" && s != nil && s.bad == nil {
		m.keysAt = s
	}
	defer func() { m.keysAt = prev }()
	fn()
}

// rowProject is the project a key on an agent row works in: the project of
// the agent's record, else the one the tracking tables give it (agentsview
// RowProject: an agent filed under another project with m keeps its keys in
// its own), else the row's own; for a row in no project (Other) or a Recent
// record, the window's own project, whose records hold what Arbor keeps about
// such an agent (an outside agent it stopped, say). :close refuses those rows
// instead.
func (m *Model) rowProject(row agentsview.Row) string {
	if id := m.agents.RowProject(row); id != "" && id != agentsview.RecentKey {
		return id
	}
	return m.project.ID
}

// cursorProject is the project a command with no agent works in: the one the
// Agents cursor is in (a project's heading or any row under it). ok is false
// when the cursor is on nothing that belongs to a project: no project shows
// as "open", so none is taken by default.
func (m *Model) cursorProject() (workspace.Project, bool) {
	row, ok := m.agents.CursorRow()
	if !ok || row.Remote != nil || row.ProjectID == "" || row.ProjectID == agentsview.RecentKey {
		return workspace.Project{}, false
	}
	if row.ProjectID == m.project.ID {
		return m.project, true
	}
	if s := m.stores[row.ProjectID]; s != nil {
		return s.proj, true
	}
	if p, ok, err := m.ws.ProjectByID(row.ProjectID); err == nil && ok {
		return p, true
	}
	return workspace.Project{}, false
}

// pointKeysAt points the engine of the keys at a node of the project it works
// on: the Tree cursor in the open project, the store's own cursor in another.
// It reports whether the node is the one under it now.
func (m *Model) pointKeysAt(id string) bool {
	s := m.keyStore()
	if s != m.projectStore {
		s.cursor = id
		return s.tree.Get(id) != nil
	}
	m.pointCursorAt(id)
	return m.cursorNode().ID == id
}

// persistKeys saves the tree of the project the engine of the keys works on.
func (m *Model) persistKeys() { storeHost{treeHost{m}, m.keyStore()}.Persist() }

// saveOther writes a project's tree that is not open to its session file,
// under its lock: the one held for this piece of work, or, outside one, the
// lock taken for this save only.
func (m *Model) saveOther(s *projectStore) error {
	if s.lock == nil {
		if m.hold.lock != nil || !m.lockOther(s, projectLockWait) {
			return errors.New(otherHeldWhy(s))
		}
		defer m.unlockOther(s)
	}
	if err := tree.Save(s.savePath, s.tree.State()); err != nil {
		return err
	}
	markWritten(s)
	return nil
}

// refreshOther takes in what another window saved to a project's session
// file that is not open. What its engines remember about a node that is gone
// is dropped: a question, pane or restore question of the engine of the keys
// about one of them closes (as for the open project, afterReload).
func (m *Model) refreshOther(s *projectStore) {
	fresh, mark, err := freshOf(s)
	if err != nil || fresh == nil {
		return // unchanged, or unreadable for now: the last tree read stays
	}
	m.noteChanged(s.proj.ID, s.tree.State(), fresh, s.disk.ids)
	gone, continued := mergeFresh(s.tree.State(), fresh, s.disk.ids)
	s.book.NoteLeft(s.tree)
	m.trackStale()
	s.disk = mark
	if len(gone) == 0 {
		return
	}
	if gone[s.cursor] {
		s.cursor = ""
	}
	put := s.book.KeepSeen(continued) // an agent another window started again (afterReload)
	s.engine.ForgetNodes(gone)
	m.forgetGone(s, gone)
	put()
}

// forgetGone closes what a flow of the keys keeps about nodes of s that are
// gone (another window removed them, or their id names another agent now),
// and says so: the engine's question or pane about one (ForgetNodes), a
// :close's node, and the branch question of one.
func (m *Model) forgetGone(s *projectStore, gone map[string]bool) {
	closed := ""
	m.keysLook(s.proj.ID, func() { closed = m.tv.ForgetNodes(gone) })
	m.closeForgetGone(s.proj.ID, gone)
	if p := m.agents.Prompt(); m.agents.PromptOpen() && m.agents.BranchProject() == s.proj.ID && gone[p.ParentID] {
		m.closeClaudePrompt()
		closed = "the branch question"
	}
	if closed != "" {
		m.notice = "Another Arbor window changed an agent of " + s.proj.Name + ", so " + closed + " closed"
		m.runPaneClosed()
	}
}

// ---- the poll ----

// syncAll is the poll's node sync (agentsHost.SyncNodes): the open project's
// at once, under the lock this message holds (skipped while it is held
// elsewhere), and every other project's once that lock is given back
// (syncOthers, from Update). The agents are filed by project once, for all.
func (m *Model) syncAll(polledAt time.Time) {
	m.trackBaseline()
	m.trackStale()
	m.keptChanged(polledAt)
	m.repairMisfiled() // before the sync: the record is then matched in its own project (tracking.go)
	m.syncEntries = map[string][]agentops.AgentEntry{}
	for id, es := range m.agents.TreeEntriesByProject() {
		for _, e := range es {
			m.syncEntries[id] = append(m.syncEntries[id], agentops.AgentEntry(e))
		}
	}
	if !m.hold.elsewhere {
		m.projectStore.engine.SyncClaudeNodes(polledAt)
	}
	m.syncAt, m.syncPending = polledAt, true
}

// syncOthers runs the poll's node sync of every project that is not open,
// each under its own lock, one at a time, after Update gave the open
// project's lock back. A project held elsewhere is skipped (the next poll
// does it); the others carry on. A quiet poll reads each session file once
// (to see whether another window changed it) and takes and gives back each
// lock once; it writes nothing.
func (m *Model) syncOthers() {
	if !m.syncPending {
		return
	}
	m.syncPending = false
	defer func() { m.syncEntries = nil }()
	m.listStores()
	for _, s := range m.otherStores() {
		if s.bad != nil || !m.lockOther(s, m.otherWait(s)) {
			continue
		}
		// The Index reads every project's records as they are now: this
		// store may have just been loaded, or read again from its file under
		// the lock, and the stores synced before it may have changed theirs.
		m.trackStale()
		s.engine.SyncClaudeNodes(m.syncAt)
		m.unlockOther(s)
	}
	m.pruneAfterPoll()
}

// entriesOf is a project's agents as the Agents view files them: the ones
// the poll's sync filed once for every project, or read now.
func (m *Model) entriesOf(id string) []agentops.AgentEntry {
	if m.syncEntries != nil {
		return m.syncEntries[id]
	}
	var out []agentops.AgentEntry
	for _, e := range m.agents.TreeEntriesByProject()[id] {
		out = append(out, agentops.AgentEntry(e))
	}
	return out
}

// addMissIn counts a poll that did not list the agent of a node of s (by its
// miss key), and returns the count. An agent Arbor started that sits on a
// startup question has no conversation to list yet: that is no miss.
func (m *Model) addMissIn(s *projectStore, id string) int {
	if m.agents.OnStartupPromptNode(s.tree, id) { // id is the node's (misses are counted by record)
		delete(s.misses, id)
		return 0
	}
	s.misses[id]++
	return s.misses[id]
}

// projectEngines is the poll's engine of every project whose tree can be
// used, the open project's first (R restores in all of them).
func (m *Model) projectEngines() []*agentops.State {
	var out []*agentops.State
	for _, s := range m.usableStores() {
		out = append(out, s.engine)
	}
	return out
}

// projectTrees is every usable project's tree, the open project's first, each
// marked when another window is known to hold it right now (heldWhyOf).
func (m *Model) projectTrees() []agentsview.ProjectTree {
	var out []agentsview.ProjectTree
	for _, s := range m.usableStores() {
		held := m.heldWhyOf(s.proj.ID) != ""
		p := agentsview.ProjectTree{ID: s.proj.ID, Name: s.proj.Name, Tree: s.tree, Held: held}
		if !held {
			p.Undecided = agentops.UndecidedNodes(&s.book, s.tree, agentsview.MissesToRemove)
		}
		out = append(out, p)
	}
	return out
}

// checkFoldMerges is the poll's look at whether a parent merged a child it was
// asked to merge (agentops CheckFoldMerges), in every project whose tree can
// be used, not only the open one: u on any project's agent finishes a fold
// its parent merged. Each look's answer names its project and is recorded
// there (MsgProject). The look only reads the tree, so no lock is taken.
func (m *Model) checkFoldMerges() tea.Cmd {
	var cmds []tea.Cmd
	for _, s := range m.usableStores() {
		if m.heldWhyOf(s.proj.ID) != "" {
			continue // held elsewhere: the next poll looks again
		}
		m.keysLook(s.proj.ID, func() { cmds = append(cmds, m.tv.CheckFoldMerges()) })
	}
	return tea.Batch(cmds...)
}

// claudeNodeIn is the record of a project's tree the listed session id is
// bound to (the tracking rule, one Index for every project), nil for none.
func (m *Model) claudeNodeIn(projectID, id string) *tree.Node {
	return m.trackedNode(projectID, id) // the one tracking rule (tracking.go)
}

// restoringNames is the tmux names of the agents being restored right now in
// every project: the tmux sweep leaves those sessions alone.
func (m *Model) restoringNames() map[string]bool {
	names := map[string]bool{}
	for _, s := range m.usableStores() {
		for name := range s.engine.RestoringNames() {
			names[name] = true
		}
	}
	return names
}

// nameOfProject is a project's name by id: the open project's for "".
func (m *Model) nameOfProject(id string) string {
	if s := m.stores[id]; s != nil && id != "" {
		return s.proj.Name
	}
	if id == "" || id == m.project.ID {
		return m.project.Name
	}
	return m.projectNameOf(id)
}

// projectNameOf is the project's name from the workspace's list, or its id.
func (m *Model) projectNameOf(id string) string {
	if p, ok, err := m.ws.ProjectByID(id); err == nil && ok && p.Name != "" {
		return p.Name
	}
	return id
}

// ---- one record per agent ----

// ---- results that belong to one project ----

// msgProject is the project a result belongs to, "" for any other message:
// an answer of the agentops engine (agentops.MsgProject) and the steps of a :close
// that record in its agent's tree.
func msgProject(msg tea.Msg) string {
	switch msg := msg.(type) {
	case closeSummaryMsg:
		return msg.project
	case closeStoppedMsg:
		return msg.project
	case closeStartedMsg:
		return msg.project
	case closeWatchedMsg:
		return msg.project
	}
	return agentops.MsgProject(msg)
}

// otherOf reports whether a message is a result of a project that is not
// open: it is handled in that project's store (updateOther), never in the
// open one. s is nil when Arbor does not list that project any more.
func (m *Model) otherOf(msg tea.Msg) (s *projectStore, other bool) {
	id := msgProject(msg)
	if id == "" || id == m.project.ID {
		return nil, false
	}
	return m.storeOf(id), true
}

// updateOther handles a result in its own project's store, under that
// project's lock, after the results of that project that waited before it.
// Without the lock it waits, in order, like any result (waitForLock).
func (m *Model) updateOther(s *projectStore, msg tea.Msg) tea.Cmd {
	switch {
	case s == nil:
		if cmd, step := m.tv.RefuseStep(msg, "Arbor doesn't list its project any more"); step {
			return cmd
		}
		m.notice = "A result for a project Arbor no longer lists was not recorded"
		return nil
	case s.bad != nil:
		if cmd, step := m.tv.RefuseStep(msg, badWhy(s)); step {
			return cmd
		}
		m.notice = "A result for " + s.proj.Name + " could not be recorded: " + badWhy(s)
		return nil
	}
	if !m.lockOther(s, m.otherWait(s)) {
		// A step that has done nothing yet (:restart's next agent) is skipped
		// with the reason; a result waits for the lock, in order.
		if cmd, step := m.tv.RefuseStep(msg, otherHeldWhy(s)); step {
			return cmd
		}
		m.hold.waiting = append(m.hold.waiting, heldResult{msg: msg, project: s.proj.ID, routed: true})
		return m.retryTick()
	}
	defer m.unlockOther(s)
	cmds := m.drainIn(s)
	cmds = append(cmds, m.updateIn(s, msg))
	return tea.Batch(append(cmds, m.agentsAfterUpdate())...)
}

// updateIn handles a result of project s (not open, its lock held) with the
// engine of the keys working on s: a :close's step, or an answer of the tree
// engine (a restore's of any project's engine is recorded the same way:
// every engine of a project shares its tree and Book).
func (m *Model) updateIn(s *projectStore, msg tea.Msg) tea.Cmd {
	prev := m.keysAt
	m.keysAt = s
	defer func() { m.keysAt = prev }()
	if cmd, ok := m.closeUpdate(msg); ok {
		return cmd
	}
	cmd, _ := m.tv.Update(msg)
	return cmd
}

// drainIn handles the results that wait for project s (not open), oldest
// first, with its lock held.
func (m *Model) drainIn(s *projectStore) []tea.Cmd {
	var cmds []tea.Cmd
	for i := 0; i < len(m.hold.waiting); {
		w := m.hold.waiting[i]
		if !w.routed || w.project != s.proj.ID {
			i++
			continue
		}
		m.hold.waiting = append(m.hold.waiting[:i], m.hold.waiting[i+1:]...)
		cmds = append(cmds, m.updateIn(s, w.msg))
	}
	return cmds
}

// drainOthers tries the results that wait for projects that are not open,
// one project at a time.
func (m *Model) drainOthers() []tea.Cmd {
	var cmds []tea.Cmd
	for _, s := range m.otherStores() {
		if !m.waitsFor(s.proj.ID) || s.bad != nil || !m.lockOther(s, m.otherWait(s)) {
			continue
		}
		cmds = append(cmds, m.drainIn(s)...)
		m.unlockOther(s)
	}
	return cmds
}

// waitsForOthers reports whether a result routed to a project that is not
// open waits.
func (m *Model) waitsForOthers() bool {
	for _, w := range m.hold.waiting {
		if w.routed && w.project != m.project.ID {
			return true
		}
	}
	return false
}

// waitsFor reports whether a result routed to project id waits.
func (m *Model) waitsFor(id string) bool {
	for _, w := range m.hold.waiting {
		if w.routed && w.project == id {
			return true
		}
	}
	return false
}

// ---- the Host of a project's poll engine ----

// storeHost is the Model as the poll's engine of one project sees it: the
// shell's treeHost, answering for that project's store (its tree, its
// project, its save, its log, its misses and its Book).
type storeHost struct {
	treeHost
	s *projectStore
}

// open reports whether the store is the open project's.
func (h storeHost) open() bool { return h.m.projectStore == h.s }

func (h storeHost) Project() workspace.Project { return h.s.proj }
func (h storeHost) Tree() *tree.Manager        { return h.s.tree }
func (h storeHost) Book() *agentops.Book       { return &h.s.book }
func (h storeHost) LogEvent(text string) error { return h.m.logEventIn(h.s.proj.Name, text) }
func (h storeHost) LogSeen(text string)        { h.m.logSeenIn(h.s, text) }
func (h storeHost) ForgetMiss(id string)       { delete(h.s.misses, id) }
func (h storeHost) AddMiss(id string) int      { return h.m.addMissIn(h.s, id) }

// WaitsToBeRecorded is whether the agent Arbor just started under that tmux
// name waits for its project's lock to have its whole record written
// (agentsview recordWorktreeStart); TrackIndex is the one tracking rule over
// every project (tracking.go). Together they keep one record per agent
// across projects.
func (h storeHost) WaitsToBeRecorded(tmuxName string) bool {
	return h.m.agents.WaitsToBeRecorded(tmuxName)
}
func (h storeHost) TrackIndex() *tracking.Index { return h.m.trackIndex() }

// TrackedNode is the record of this store's project a listed session is
// bound to by the tracking rule (tracking.go).
func (h storeHost) TrackedNode(id string) *tree.Node { return h.m.trackedNode(h.s.proj.ID, id) }

// CursorNode is the node under the tree cursor in the open project; in
// another project the node a key is about (pointKeysAt), else its root.
func (h storeHost) CursorNode() *tree.Node {
	if h.open() {
		return h.m.cursorNode()
	}
	if n := h.s.tree.Get(h.s.cursor); n != nil {
		return n
	}
	return h.s.tree.Get(h.s.tree.State().RootID)
}

func (h storeHost) SetCursor(id string) {
	if h.open() {
		h.m.cursorID = id
		return
	}
	h.s.cursor = id
}

// Persist saves the project's session file under its lock.
func (h storeHost) Persist() {
	h.m.trackStale() // a record was written (tracking.go)
	if h.open() {
		h.m.persist()
		return
	}
	if err := h.m.saveOther(h.s); err != nil {
		h.m.saveNotice = "Save failed for " + h.s.proj.Name + ": " + err.Error()
	}
}

// ProjectAgents lists the project's agents as the Agents view files them.
func (h storeHost) ProjectAgents() []agentops.AgentEntry { return h.m.entriesOf(h.s.proj.ID) }

// RestartedProcessOf finds the live process a stale record of this project
// runs as now.
func (h storeHost) RestartedProcessOf(n *tree.Node) (agentops.LiveProcess, bool) {
	p, ok := h.m.agents.RestartedProcessOf(h.s.proj.ID, n)
	return agentops.LiveProcess(p), ok
}
