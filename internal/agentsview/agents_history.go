package agentsview

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is the agent history.
//
// The idea in plain words: when an agent finishes or its session ends, Arbor
// writes one short line about it to a file for the day, and the Agents view
// ends with a folded "Recent" group that lists today's lines. It is a
// logbook, so you can answer "what did the crew do today?" without having
// watched. The line holds names and counts only: never the agent's screen,
// never a review's findings, only the title of the review's verdict.
//
// It is one more listener on the finish events (see the fan-out in notify.go).
// The listener runs inside Update, so it only gathers what the model already
// knows. By the time an agent has ended the model may have forgotten it, so
// after every message the facts about each agent are remembered (flushHistory),
// and the listener looks an agent up in the facts from before the poll.
// Anything that needs git or the disk (branch, changed files, the append)
// runs in a command that answers with a historyDoneMsg.

// RecentKey is the project key of the Recent group. Project ids are never
// empty-looking-with-a-NUL, and "" is already Other, so this is its own key.
const RecentKey = "\x00recent"

// maxRecent is how many of today's records the Recent group lists.
const maxRecent = 20

// historyTimeout bounds the git call that counts the changed files.
const historyTimeout = 10 * time.Second

// HistoryMaxFiles is the changed-file count at which the list stops
// (claudecode.Changes cuts it there), so a count this big is shown as "500+".
const HistoryMaxFiles = 500

// agentFacts is what the model knew about one agent at the last poll.
type agentFacts struct {
	SessionID    string // the Claude session id, "" for a Codex agent
	Name         string
	ProjectID    string
	ProjectName  string
	Runtime      string
	Started      time.Time
	Dir          string // the worktree if it has one, else the folder it works in
	InWorktree   bool
	Background   bool // a session Arbor can manage: tmux or Codex
	Working      bool // it was working at that poll (a new life starts when it is)
	Conversation string
	Process      string
	PaneOnly     bool
	Pane         string
}

// VerdictKey says which review a verdict line belongs to: a worktree folder
// and the branch the review looked at.
type VerdictKey struct{ Dir, Branch string }

// PendingEnd is an agent that left the list and may only have been missed by
// a poll. It is written as vanished after MissesToRemove polls without it.
type PendingEnd struct {
	facts agentFacts
	poll  int // the poll count when it was first missed
}

// historyState is everything the history remembers. All of it is memory; the
// records themselves live in <home>/history.
type historyState struct {
	Known           map[string]agentFacts // by tmux session (else name), as of the start of the last poll
	Verdicts        map[VerdictKey]string // a short review line, by folder and branch, until a record uses it
	VerdictRV       any                   // the review the verdict was last taken from (the shell's token for it)
	Ends            map[string]PendingEnd // agents missing from the list, waiting to be believed
	Recorded        map[string]bool       // agents that have a record since they last worked
	RecordedProcess map[string]string
	WorkingSeen     map[string]time.Time
	LastPolls       int       // the poll count at the last flush
	Pending         []tea.Cmd // started at the end of Update
	Today           []workspace.HistoryRecord
	Day             string // the day `today` was read for
	Open            bool   // the Recent group is unfolded (it starts folded)
}

// HistoryDoneMsg is the answer to the command that finished a record: the
// branch and file count are filled in and the record is on disk (err says if
// it was not). dir is the folder the review lines were looked up by.
type HistoryDoneMsg struct {
	Rec workspace.HistoryRecord
	Dir string
	Err error
}

func (m *State) HistoryNow() time.Time {
	if m.agents.Now != nil {
		return m.agents.Now()
	}
	return time.Now()
}

// ---- remembering ----

// rememberHistory is called at the start of every poll, before the new answer
// replaces the lists: it keeps the facts about the agents as they were, so an
// agent that has left the list can still be described. An agent seen working
// starts a new life: it may get a record again.
func (m *State) rememberHistory() {
	h := &m.history
	now := m.collectFacts()
	m.notePaneEnds(now)
	h.Known = now
	for key, f := range h.Known {
		if f.Working {
			h.workedUntil(key, m.HistoryNow())
		}
	}
}

// collectFacts is the facts about every agent the model lists right now,
// by tmux session (the agent's name when it has none).
func (m *State) collectFacts() map[string]agentFacts {
	facts := map[string]agentFacts{}
	claude := m.claudeTmuxNames()
	for _, s := range m.agents.Sessions {
		tmux := m.tmuxNameOf(s.ID)
		f := agentFacts{
			SessionID: s.ID, Conversation: s.SessionID, Process: processOf(s.PID, s.Started), Name: m.agentName(s), ProjectName: "Other", Runtime: runtimeClaude,
			Started: s.Started, Dir: s.Cwd, Background: tmux != "",
			Working: s.State == claudecode.StateWorking,
		}
		if g := m.agents.Groups[s.ID]; g.Found {
			f.ProjectID, f.ProjectName = g.ProjectID, g.ProjectName
		}
		if wt := m.worktreeFor(s, m.recordNode(f.ProjectID, s.ID)); wt != "" {
			f.Dir, f.InWorktree = wt, true
		}
		facts[firstNonEmpty(tmux, f.Name)] = f
	}
	for _, p := range m.agents.CodexPanes {
		if claude[p.Name] {
			continue
		}
		f := agentFacts{
			Name: common.CleanLine(p.Name, common.MaxTitleRunes), ProjectName: "Other", Runtime: runtimeCodex,
			Started: p.Created, Dir: p.Path, Background: true, Working: p.State == CodexWorking, Process: tmuxLifeOf(p.Created), Pane: p.PaneID,
		}
		if p.Found {
			f.ProjectID, f.ProjectName = p.ProjectID, p.ProjectName
		}
		if i := strings.Index(p.Path, workerMarker); i >= 0 {
			if name, _, _ := strings.Cut(p.Path[i+len(workerMarker):], "/"); name != "" {
				f.Dir, f.InWorktree = p.Path[:i+len(workerMarker)]+name, true
			}
		}
		facts[p.Name] = f
	}
	for _, list := range []struct {
		panes   []CodexPane
		runtime string
	}{{m.agents.OpenCodePanes, programs.ByID(programs.IDOpenCode).Runtime}, {m.agents.BasicPanes, ""}} {
		for _, p := range list.panes {
			if claude[p.Name] {
				continue
			}
			f := agentFacts{
				Name: common.CleanLine(p.Name, common.MaxTitleRunes), ProjectName: "Other", Runtime: firstNonEmpty(p.Runtime, list.runtime),
				Started: p.Created, Dir: p.Path, Background: true, Process: tmuxLifeOf(p.Created), PaneOnly: true, Pane: p.PaneID,
				Working: countsScreen(programs.ByRuntime(p.Runtime)) && p.State == CodexWorking,
			}
			if p.Found {
				f.ProjectID, f.ProjectName = p.ProjectID, p.ProjectName
			}
			facts[p.Name] = f
		}
	}
	return facts
}

func (m *State) notePaneEnds(now map[string]agentFacts) {
	h := &m.history
	for key, f := range h.Known {
		if _, still := now[key]; still || !f.PaneOnly || h.recorded(key, f) || movedPane(now, f) {
			continue
		}
		if _, waiting := h.Ends[key]; waiting {
			continue
		}
		if h.Ends == nil {
			h.Ends = map[string]PendingEnd{}
		}
		h.Ends[key] = PendingEnd{facts: f, poll: m.agents.Polls}
	}
}

func movedPane(now map[string]agentFacts, f agentFacts) bool {
	if f.Pane == "" {
		return false
	}
	for _, g := range now {
		if g.Pane == f.Pane {
			return true
		}
	}
	return false
}

func (h *historyState) recorded(key string, f agentFacts) bool {
	if !h.Recorded[key] {
		return false
	}
	was := h.RecordedProcess[key]
	return was == "" || f.Process == "" || was == f.Process
}

func processOf(pid int, started time.Time) string {
	if pid <= 0 || started.IsZero() {
		return ""
	}
	return "pid " + strconv.Itoa(pid) + " " + strconv.FormatInt(started.UnixMilli(), 10)
}

func tmuxLifeOf(created time.Time) string {
	if created.IsZero() {
		return ""
	}
	return "tmux " + strconv.FormatInt(created.UnixNano(), 10)
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// CaptureVerdict keeps one short line about the review that is on screen:
// the role's name, and how many findings when the result is structured. No
// line of the findings is ever kept. Only a review of a worker's worktree is
// kept, by folder and branch, and each review is looked at once.
func (m *State) CaptureVerdict() {
	v, ok := m.host.ReviewVerdict()
	h := &m.history
	if !ok || h.VerdictRV == v.Token {
		return
	}
	h.VerdictRV = v.Token
	if !strings.Contains(v.Dir, workerMarker) {
		return
	}
	if h.Verdicts == nil {
		h.Verdicts = map[VerdictKey]string{}
	}
	h.Verdicts[VerdictKey{v.Dir, v.Branch}] = VerdictText(v.Role, v.Findings)
}

// VerdictText is "Reviewer ran", or "Reviewer: 3 findings" when the result is
// structured (a JSON list of findings, or an object with a "findings" list).
func VerdictText(role, findings string) string {
	role = common.CleanLine(role, 40)
	if role == "" {
		role = "Reviewer"
	}
	var list []json.RawMessage
	var obj struct {
		Findings []json.RawMessage `json:"findings"`
	}
	text := []byte(strings.TrimSpace(findings))
	switch {
	case json.Unmarshal(text, &list) == nil && list != nil:
		return role + ": " + common.Plural(len(list), "finding")
	case json.Unmarshal(text, &obj) == nil && obj.Findings != nil:
		return role + ": " + common.Plural(len(obj.Findings), "finding")
	}
	return role + " ran"
}

// FlushHistory runs at the end of every Update (model.go). It reads today's
// records when the day changes, believes (or drops) the agents that were
// missing from the list once per poll, and starts the queued commands.
func (m *State) FlushHistory() tea.Cmd {
	h := &m.history
	m.CaptureVerdict()
	if day := m.HistoryNow().Format(workspace.DayLayout); day != h.Day {
		h.Day = day
		h.Today, _ = m.host.Workspace().ReadHistory(day) // a damaged file is simply an empty list
	}
	if polls := m.agents.Polls; polls != h.LastPolls {
		h.LastPolls = polls
		m.settleEnds()
	}
	if len(h.Pending) == 0 {
		return nil
	}
	cmds := h.Pending
	h.Pending = nil
	return tea.Batch(cmds...)
}

// settleEnds goes through the agents that were missing from the list: one
// that is back is dropped (the poll only hiccupped); one missing for
// MissesToRemove polls in a row is believed and written as vanished.
func (m *State) settleEnds() {
	h := &m.history
	if len(h.Ends) == 0 {
		return
	}
	now := m.collectFacts()
	for key, p := range h.Ends {
		switch _, back := now[key]; {
		case back || movedPane(now, p.facts):
			delete(h.Ends, key)
		case m.agents.Polls-p.poll+1 >= MissesToRemove:
			how := m.endedHow(p.facts)
			if how == workspace.EndedVanished {
				// A restart (or a tmux server that died while Arbor ran) did not
				// end the agent in the history's sense: the Tree keeps it as
				// "stopped by restart" for R to bring back.
				stopped, undecided := m.restartVerdictFor(p.facts)
				if undecided {
					continue // the Tree has not decided yet: ask again next poll
				}
				if stopped {
					delete(h.Ends, key)
					continue
				}
			}
			delete(h.Ends, key)
			m.writeRecord(key, p.facts, how)
		}
	}
}

// restartVerdictFor says whether the Tree counts a vanished agent as stopped
// by a restart. stopped is true when its node is marked so (agentops
// restore.go decides, from the process: the history must not write "vanished"
// for what R can restore). undecided is true while the node is one that rule
// could still mark (an Arbor-started tmux agent with a conversation to resume,
// not paused, folded, ended or stopped by you) but is not marked yet, which
// happens when ps gave no clean answer: the Tree then waits, and so does the
// history. When the Tree decides the agent really ended it drops the node, and
// the record is written as before.
func (m *State) restartVerdictFor(f agentFacts) (stopped, undecided bool) {
	if f.SessionID == "" {
		return false, false
	}
	n := m.recordNode(f.ProjectID, f.SessionID)
	switch {
	case n == nil:
		return false, false
	case n.StoppedByRestart:
		return true, false
	case !tracking.BindsByProcess(n) || n.Outside || !programs.ByRuntime(n.AgentRuntime).Allows(programs.BringBack):
		return false, false
	case n.Process.TmuxSession == "" || n.Process.TmuxPID <= 0 || n.ResumeID == "":
		return false, false
	case n.Paused || n.EndedByYou || n.Status == tree.StatusFolded || n.Status == tree.StatusKilled:
		return false, false
	}
	return false, true
}

// recordNode is the live Claude node of a session id in the tree of project
// (its own), else in any other listed project's tree, nil when none has one.
func (m *State) recordNode(project, id string) *tree.Node {
	if n := m.host.ClaudeNodeIn(project, id); n != nil {
		return n
	}
	for _, p := range m.host.ProjectTrees() {
		if n := m.host.ClaudeNodeIn(p.ID, id); n != nil {
			return n
		}
	}
	return nil
}

// endedHow is how a session that is no longer listed ended: it vanished.
func (m *State) endedHow(f agentFacts) string {
	return workspace.EndedVanished
}

// ---- the listener ----

// HistoryListener writes a record for each agent that finished or ended, at
// most one per life of the agent (see writeRecord).
func (m *State) HistoryListener(events []common.AgentEvent) {
	m.CaptureVerdict()
	var now map[string]agentFacts
	for i, ev := range events {
		if ev.Kind != common.EventFinished && ev.Kind != common.EventEnded && ev.Kind != common.EventFailed {
			continue
		}
		if now == nil {
			now = m.collectFacts()
		}
		key := firstNonEmpty(ev.Tmux, ev.Name)
		f, listed := now[key]
		if listed && ev.Moved {
			continue
		}
		if !listed {
			var ok bool
			if f, ok = m.history.Known[key]; !ok {
				f = agentFacts{Name: ev.Name, ProjectName: "Other", Background: ev.Tmux != ""}
			}
		}
		if !f.Background {
			continue // one of the owner's own terminals: Arbor keeps no record of those
		}
		if slices.ContainsFunc(events[i+1:], func(later common.AgentEvent) bool { return later.Key == ev.Key && !later.Ended.IsZero() }) {
			continue
		}
		if !ev.Ended.IsZero() {
			m.history.workedUntil(key, ev.Ended)
		}
		switch {
		case ev.Kind == common.EventFinished:
			m.writeRecord(key, f, workspace.EndedFinished)
		case ev.Kind == common.EventFailed:
			m.writeRecord(key, f, workspace.EndedFailed) // the list said it failed: the failure, not a vanish
		case listed:
			m.writeRecord(key, f, m.endedHow(f)) // listed as stopped: no hiccup
		case !m.history.recorded(key, f):
			// Gone from the list: wait to be sure (settleEnds).
			if m.history.Ends == nil {
				m.history.Ends = map[string]PendingEnd{}
			}
			m.history.Ends[key] = PendingEnd{facts: f, poll: m.agents.Polls}
		}
	}
}

func (h *historyState) workedUntil(key string, at time.Time) {
	delete(h.Recorded, key)
	delete(h.RecordedProcess, key)
	if h.WorkingSeen == nil {
		h.WorkingSeen = map[string]time.Time{}
	}
	h.WorkingSeen[key] = at
}

// writeRecord queues the record of one agent, unless it already has one for
// this life: a finish writes it, and a later end (or vanish) of the same agent
// is skipped until the agent is seen working again.
func (m *State) writeRecord(key string, f agentFacts, how string) {
	h := &m.history
	if m.readOnly || h.recorded(key, f) { // a headless report (headless.go) writes no history
		return
	}
	if how == workspace.EndedVanished && m.pausedAgent(key, f) {
		delete(h.Ends, key)
		return
	}
	if h.Recorded == nil {
		h.Recorded = map[string]bool{}
	}
	h.Recorded[key] = true
	if h.RecordedProcess == nil {
		h.RecordedProcess = map[string]string{}
	}
	h.RecordedProcess[key] = f.Process
	delete(h.Ends, key)
	rec := workspace.HistoryRecord{
		Name: f.Name, Conversation: f.Conversation, ProjectID: f.ProjectID, Project: f.ProjectName, Runtime: f.Runtime,
		Started: f.Started, Ended: m.HistoryNow(), HowItEnded: how,
	}
	if f.Background {
		rec.Tmux = key
	}
	candidates := map[string]string{} // review lines for this folder, by branch
	for k, v := range h.Verdicts {
		if f.InWorktree && k.Dir == f.Dir {
			candidates[k.Branch] = v
		}
	}
	ctx := m.agents.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	h.Pending = append(h.Pending, finishRecord(ctx, m.host.Workspace(), rec, h.WorkingSeen[key], f.Dir, f.InWorktree, candidates))
}

// finishRecord is the command that fills in the branch, the number of changed
// files and the review line (only for an agent in a worktree), then appends
// the record.
func finishRecord(ctx context.Context, ws *workspace.Workspace, rec workspace.HistoryRecord, since time.Time, dir string, inWorktree bool, verdicts map[string]string) tea.Cmd {
	return func() tea.Msg {
		if inWorktree {
			rec.Branch = WorktreeBranch(dir)
			rec.Verdict = verdicts[rec.Branch]
			ctx, cancel := context.WithTimeout(ctx, historyTimeout)
			defer cancel()
			if changes, err := claudecode.Changes(ctx, dir, ""); err == nil {
				rec.Files = len(changes)
			} else {
				rec.Files = -1
			}
		}
		_, err := ws.AppendHistoryOnce(rec, since)
		return HistoryDoneMsg{Rec: rec, Dir: dir, Err: err}
	}
}

// HandleHistoryDone adds the finished record to today's list, and forgets the
// review lines of that folder: a record has used them.
func (m *State) HandleHistoryDone(msg HistoryDoneMsg) {
	if msg.Err != nil {
		m.host.SetNotice("Could not save the agent history: " + common.CleanLine(msg.Err.Error(), 120))
	}
	h := &m.history
	for k := range h.Verdicts {
		if k.Dir == msg.Dir {
			delete(h.Verdicts, k)
		}
	}
	if msg.Rec.Ended.Format(workspace.DayLayout) != h.Day {
		return
	}
	h.Today = append([]workspace.HistoryRecord{msg.Rec}, h.Today...)
}

// ---- the Recent group ----

// RecordKeys are the row keys of the records: when each ended and what it was
// called, plus a count so two agents with the same name that ended at the
// same moment do not share a key.
func RecordKeys(recs []workspace.HistoryRecord) []string {
	seen := map[string]int{}
	keys := make([]string, len(recs))
	for i, r := range recs {
		base := "recent:" + strconv.FormatInt(r.Ended.UnixNano(), 10) + ":" + r.Name
		keys[i] = base + ":" + strconv.Itoa(seen[base])
		seen[base]++
	}
	return keys
}

func (m *State) recentEnded(listed map[string][]Row) ([]workspace.HistoryRecord, []string) {
	alive := m.aliveAgents(listed)
	lives := m.agentLives(alive)
	all := RecordKeys(m.history.Today)
	seen := map[string]bool{}
	var recs []workspace.HistoryRecord
	var keys []string
	for i, r := range m.history.Today {
		who := firstNonEmpty(lives(r), recordAgent(r))
		if who != "" && (seen[who] || alive[who]) {
			continue
		}
		seen[who] = true
		recs, keys = append(recs, r), append(keys, all[i])
		if len(recs) == maxRecent {
			break
		}
	}
	return recs, keys
}

func (m *State) agentLives(alive map[string]bool) func(workspace.HistoryRecord) string {
	type life struct {
		key, project string
		n            *tree.Node
	}
	lives := map[string][]life{}
	for _, p := range m.host.ProjectTrees() {
		for _, n := range ui.AllNodes(p.Tree) {
			if n.Type != tree.NodeAgent || n.Process.TmuxSession == "" {
				continue
			}
			l := life{key: "record\x00" + p.ID + "\x00" + n.ID, project: p.ID, n: n}
			if tracking.Current(n) {
				alive[l.key] = true
			}
			lives[n.Process.TmuxSession] = append(lives[n.Process.TmuxSession], l)
		}
	}
	return func(r workspace.HistoryRecord) string {
		for _, l := range lives[r.Tmux] {
			if (r.ProjectID == "" || l.project == r.ProjectID) && tracking.WasIn(l.n, r.Tmux, r.Ended) {
				return l.key
			}
		}
		return ""
	}
}

func recordAgent(r workspace.HistoryRecord) string {
	switch {
	case r.Conversation != "":
		return conversationKey(r.Conversation)
	case r.Tmux != "" && !r.Started.IsZero():
		return lifeKey(r.ProjectID, r.Tmux, r.Started)
	}
	return ""
}

func conversationKey(id string) string { return "conversation\x00" + id }

func lifeKey(projectID, tmux string, started time.Time) string {
	return "life\x00" + projectID + "\x00" + tmux + "\x00" + strconv.FormatInt(started.UnixNano(), 10)
}

func (m *State) aliveAgents(listed map[string][]Row) map[string]bool {
	alive := map[string]bool{}
	for project, rows := range listed {
		for _, r := range rows {
			if r.Head || r.Header || r.WorkersGroup || r.FinishedGroup || r.Remote != nil || r.Key == "" {
				continue
			}
			if r.TmuxName != "" && !r.Since.IsZero() {
				alive[lifeKey(project, r.TmuxName, r.Since)] = true
			}
			if r.Session != nil && r.Session.SessionID != "" {
				alive[conversationKey(r.Session.SessionID)] = true
			}
			t, node := m.treeOf(project), r.NodeID
			if r.Session == nil {
				node = m.rowAgent(r).node
			}
			if t == nil || node == "" {
				continue
			}
			if n := t.Get(node); n != nil {
				for _, c := range append([]string{n.ResumeID}, n.PrevResumeIDs...) {
					if c != "" {
						alive[conversationKey(c)] = true
					}
				}
			}
		}
	}
	return alive
}

// recentBlock is the Recent group at the end of the Agents list: a heading
// that starts folded, then today's agents that ended, newest first (at most
// maxRecent), each with its project. It is left out when none has ended
// today. listed is every project's rows, folded or not. honorFolds false lays
// it open (like the project blocks).
func (m *State) recentBlock(listed map[string][]Row, honorFolds bool) []Row {
	recs, keys := m.recentEnded(listed)
	if len(recs) == 0 {
		return nil
	}
	open := m.history.Open || !honorFolds
	mark := MarkFolded
	if open {
		mark = MarkOpen
	}
	head := Row{Head: true, ProjectID: RecentKey, Key: "head:" + RecentKey}
	head.AgentRow = ui.AgentRow{Header: true, Name: "Recent", Fold: mark, Summary: "today · " + strconv.Itoa(len(recs)), ShortSummary: strconv.Itoa(len(recs))}
	rows := []Row{head}
	if !open {
		return rows
	}
	for i, r := range recs {
		row := Row{Key: keys[i], ProjectID: RecentKey, Rank: RankOther, RecentRuntime: r.Runtime, RecentProject: r.Project}
		row.AgentRow = ui.AgentRow{Name: r.Name, State: r.HowItEnded, Age: common.ShortAge(r.Ended), Dim: true}
		rows = append(rows, row)
	}
	return rows
}

func (m *State) pausedAgent(key string, f agentFacts) bool {
	if f.SessionID != "" {
		if n := m.recordNode(f.ProjectID, f.SessionID); n != nil && (n.Paused || n.StoppedByRestart) {
			return true
		}
	}
	if key == "" {
		return false
	}
	for _, p := range m.host.ProjectTrees() {
		if f.ProjectID != "" && p.ID != f.ProjectID {
			continue
		}
		for _, n := range ui.AllNodes(p.Tree) {
			if n.Type.IsAgent() && (n.Paused || n.StoppedByRestart) && n.Process.TmuxSession == key {
				return true
			}
		}
	}
	return false
}

func HowItEndedWords(how string) string {
	switch how {
	case workspace.EndedFinished:
		return "it finished its work"
	case workspace.EndedStopped:
		return "you stopped it from Arbor"
	case workspace.EndedVanished:
		return "its program closed"
	case workspace.EndedFailed:
		return "it ended with an error"
	}
	return how
}

// recordFor finds the record a Recent row stands for.
func (m *State) recordFor(key string) (workspace.HistoryRecord, bool) {
	for i, k := range RecordKeys(m.history.Today) {
		if k == key {
			return m.history.Today[i], true
		}
	}
	return workspace.HistoryRecord{}, false
}

// recentDetail is the right pane for a Recent row: the record in words.
func (m *State) recentDetail(row Row, width, height int) string {
	r, ok := m.recordFor(row.Key)
	if !ok {
		return ui.RenderEmptyDetail("That record is no longer listed.", width, height)
	}
	d := ui.InfoDetail{Title: r.Name}
	add := func(label, value string) {
		if value != "" {
			d.Fields = append(d.Fields, ui.InfoField{Label: label, Value: value})
		}
	}
	add("Project", r.Project)
	add("Runtime", r.Runtime)
	add("Ended", HowItEndedWords(r.HowItEnded))
	add("Branch", r.Branch)
	switch {
	case r.Branch == "":
	case r.Files < 0:
		add("Files changed", "could not be counted")
	case r.Files >= HistoryMaxFiles:
		add("Files changed", strconv.Itoa(HistoryMaxFiles)+"+")
	default:
		add("Files changed", strconv.Itoa(r.Files))
	}
	add("Review", r.Verdict)
	if !r.Started.IsZero() && r.Ended.After(r.Started) {
		add("Ran for", common.Plural(max(1, int(r.Ended.Sub(r.Started).Minutes())), "minute"))
	}
	d.Hint = "A finished agent. Arbor keeps names and counts only, never its screen. zc folds Recent."
	return ui.RenderInfoDetail(d, width, height)
}

// agentsEnterRecord is enter on a Recent row. The record is already in the
// right pane, so enter only says so.
func (m *State) agentsEnterRecord() {
	m.host.SetNotice("That agent has finished; its record is on the right")
}
