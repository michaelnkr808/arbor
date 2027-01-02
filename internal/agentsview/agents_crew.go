package agentsview

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// This file is leads and their workers.
//
// The idea in plain words: a Claude Code session that hands work to subagents
// is a lead. Claude Code leaves small files about each worker on disk (see
// internal/crew), so Arbor can list the workers under their lead, say which
// are still running, and notice when one reports BLOCKED with a question. A
// blocked worker means its lead is waiting for you to answer, so the lead
// counts as "needs you" like any other agent that is waiting.
//
// Reading the files happens in the poll command (readCrews), never in Update
// or View: the result arrives in ClaudePollMsg and the rest of this file only
// looks at memory. Nothing from a transcript is written to disk.
//
// Workers can't be messaged directly. Answering means typing into the lead,
// which a later task adds; for now Enter on a worker jumps to its lead.

// workerHint is the right pane's line on a worker.
const workerHint = "answer it in the lead (Enter jumps there)"

// reportTrack is what Arbor remembers about one BLOCKED report, in memory only.
type reportTrack struct {
	Told bool // the notification for this report was queued (or was skipped as old news)
	Seen bool // you jumped to the lead after the report: it stops counting as waiting
}

// ---- reading, in the poll command ----

// crewReaderNow gives the poll the crew reader, made on first use. It is nil
// when there is no home folder to look in.
func (m *State) crewReaderNow() *crew.Reader {
	if m.crewReader == nil {
		home := m.host.UserHome()
		if home == "" {
			return nil
		}
		m.crewReader = crew.NewReader(home)
	}
	return m.crewReader
}

// readCrews fills in the crews of a poll's sessions. It runs in the poll
// command, so it may read files. The version of Claude Code is only asked for
// (once per run) when some lead's files could not be read.
func readCrews(ctx context.Context, msg *ClaudePollMsg, reader *crew.Reader, client *claudecode.Client, askVersion bool) {
	if reader == nil {
		return
	}
	msg.Crews = map[string]crew.Lead{}
	unreadable := false
	for _, s := range msg.Sessions {
		lead := reader.Lead(s.SessionID, s.Cwd)
		if !lead.IsLead() {
			continue
		}
		endDeadHelpers(&lead, s.SessionID, msg.Sessions, msg.Starts)
		msg.Crews[s.ID] = lead
		unreadable = unreadable || lead.Err != nil
	}
	msg.CrewsRead = true
	reader.Sweep() // forget the files of leads that are gone
	if askVersion && unreadable && client != nil {
		msg.Version, _ = client.Version(ctx) // unknown stays empty and is left out of the note
		msg.VersionAsked = true
	}
}

const startClockSlack = 2 * time.Second

func endDeadHelpers(lead *crew.Lead, conversation string, sessions []claudecode.Session, starts map[string]string) {
	var earliest time.Time
	for _, s := range sessions {
		if s.SessionID != conversation || s.PID <= 0 {
			continue
		}
		start := tracking.ParseStart(starts[s.ID])
		if start.IsZero() {
			return
		}
		if earliest.IsZero() || start.Before(earliest) {
			earliest = start
		}
	}
	lead.EndUnfinished(func(active time.Time) bool {
		return earliest.IsZero() || active.Before(earliest.Add(-startClockSlack))
	})
}

// takeInCrews keeps what the poll found about the crews.
func (m *State) takeInCrews(msg ClaudePollMsg) {
	a := &m.agents
	if msg.CrewsRead {
		a.Crews = msg.Crews
	}
	if msg.VersionAsked {
		a.VersionTried, a.CrewVersion = true, msg.Version
	}
}

// ---- blocked workers ----

func reportKey(leadID string, w crew.Worker) string { return leadID + "/" + w.ID + "/" + w.Report.ID }

// workerName is what a worker is called: its description.
func workerName(w crew.Worker) string {
	if w.Description != "" {
		return w.Description
	}
	return "agent " + w.ID
}

// blockedWords is the lead's state while a worker is blocked.
func blockedWords(w crew.Worker) string {
	return "needs you (" + common.CleanLine(workerName(w), 30) + " blocked)"
}

// leadEnded is true for a lead that is finished, stopped or failed: nobody can
// answer a question in it, so its workers' reports never count as waiting.
func leadEnded(s claudecode.State) bool {
	return s == claudecode.StateDone || s == claudecode.StateStopped || s == claudecode.StateFailed
}

// canBlockLead is true for a worker the lead itself started (depth 1, or no
// depth given). A worker started by another worker is listed, but only its
// own parent could answer it, so it never makes the lead need you.
func canBlockLead(w crew.Worker) bool { return w.SpawnDepth <= 1 }

// reportOpen is true when the worker's report is BLOCKED and still counts as
// waiting for you. It counts until one of three things: the worker goes on
// working (its report is then gone from the files), the lead finishes a turn
// after the report reached it (w.Handled, read from the lead's transcript: the
// lead has answered the worker or passed the question on in its own reply,
// and then it is the lead's own state that says whether it needs you), or you
// jump to the lead (it is then "seen"). Because Handled comes from the files,
// a report the lead had already answered before Arbor started does not count
// either. Another worker's report does not clear it.
func (m *State) reportOpen(leadID string, w crew.Worker) bool {
	if w.Report.Status != crew.ReportBlocked || !canBlockLead(w) || w.Handled {
		return false
	}
	if t := m.agents.CrewReports[reportKey(leadID, w)]; t != nil && t.Seen {
		return false
	}
	s := m.sessionByID(leadID)
	return s != nil && !leadEnded(s.State)
}

// openBlocked is the first worker of the lead whose BLOCKED report is still
// waiting for you.
func (m *State) openBlocked(leadID string) (crew.Worker, bool) {
	for _, w := range m.agents.Crews[leadID].Workers {
		if m.reportOpen(leadID, w) {
			return w, true
		}
	}
	return crew.Worker{}, false
}

// markSeen is called when you jump to a lead: the blocked reports of its
// workers are then seen and stop counting (the worker rows still say BLOCKED).
func (m *State) markSeen(leadID string) {
	a := &m.agents
	for _, w := range a.Crews[leadID].Workers {
		if w.Report.Status != crew.ReportBlocked {
			continue
		}
		if a.CrewReports == nil {
			a.CrewReports = map[string]*reportTrack{}
		}
		key := reportKey(leadID, w)
		if a.CrewReports[key] == nil {
			a.CrewReports[key] = &reportTrack{Told: true}
		}
		a.CrewReports[key].Seen = true
	}
}

// crewEvents follows the BLOCKED reports after a poll. It returns one
// needs-you event for each report not seen before, so a report is announced
// once however long it stays. The first poll that reads the crews says
// nothing: reports that were already there when Arbor opened are old news.
// Reports of workers that went on working are forgotten. The workers stay
// folded: the lead's line says how many need you.
func (m *State) crewEvents() []common.AgentEvent {
	a := &m.agents
	if a.CrewReports == nil {
		a.CrewReports = map[string]*reportTrack{}
	}
	live := map[string]bool{}
	var events []common.AgentEvent
	for _, s := range a.Sessions {
		for _, w := range a.Crews[s.ID].Workers {
			if w.Report.Status != crew.ReportBlocked || !canBlockLead(w) {
				continue
			}
			key := reportKey(s.ID, w)
			live[key] = true
			t := a.CrewReports[key]
			if t == nil {
				// Old news: found when Arbor started, or on a lead that has ended.
				t = &reportTrack{Told: !a.CrewBaseline || leadEnded(s.State)}
				a.CrewReports[key] = t
			}
			if t.Told {
				continue
			}
			t.Told = true
			name := m.agentName(s)
			events = append(events, common.AgentEvent{
				Kind:   common.EventBlocked,          // a needs-you bell (notify.go), "blocked" for the hooks (hooks.go)
				Text:   name + " " + blockedWords(w), // names only: never the question
				Name:   name,
				Tmux:   m.tmuxNameOf(s.ID),
				Key:    programs.ClaudeKey(s.ID),
				Worker: workerName(w),
			})
		}
	}
	for key := range a.CrewReports {
		if !live[key] {
			delete(a.CrewReports, key)
		}
	}
	a.CrewBaseline = true
	return events
}

// ---- rows ----

// withoutWorkers is the rows that are not a lead's workers.
func withoutWorkers(rows []Row) []Row {
	var out []Row
	for _, r := range rows {
		if !r.Worker && !r.WorkersGroup && !r.FinishedGroup {
			out = append(out, r)
		}
	}
	return out
}

// nestCrews puts each lead's workers right under its row, folded into one
// line. rows are one project's rows, already sorted.
func (m *State) nestCrews(rows []Row) []Row {
	var out []Row
	for _, r := range rows {
		var lead crew.Lead
		ok := false
		if r.Session != nil {
			lead = m.agents.Crews[r.Session.ID]
			ok = lead.IsLead()
		}
		if !ok {
			out = append(out, r)
			continue
		}
		out = append(out, r)
		if lead.Err != nil {
			out = append(out, Row{AgentRow: ui.AgentRow{Header: true, Dim: true, Name: "↳ " + m.crewErrorText()}})
		} else {
			out = append(out, m.crewRows(r, lead)...)
		}
	}
	return out
}

// crewRows are what stands under a lead: one line for its live workers ("3
// workers · 1 needs you"), and the worker rows themselves while that line is
// open. The Tree's lookup (openAll) lists every worker and no line.
func (m *State) crewRows(leadRow Row, lead crew.Lead) []Row {
	if len(lead.Workers) == 0 {
		return nil
	}
	all := m.workerRows(leadRow, lead)
	if m.agents.openAll {
		return all
	}
	var live, finished []Row
	for _, r := range all {
		if !m.workerIsFinished(lead, r.WorkerID) {
			live = append(live, r)
		} else {
			finished = append(finished, r)
		}
	}
	open := m.crewOpen(leadRow.Key, leadRow.Session.ID)
	mark := MarkFolded
	if open {
		mark = MarkOpen
	}
	needs := 0
	for _, r := range live {
		if r.Warn && r.Rank == RankNeedsYou {
			needs++
		}
	}
	text := common.Plural(len(live), "worker")
	if len(live) == 0 {
		text = common.Plural(len(lead.Workers), "worker") + " · all " + overWord(lead)
	}
	if needs > 0 {
		text += " · " + strconv.Itoa(needs) + " needs you"
	}
	line := Row{
		Key: workersKey(leadRow.Key), WorkersGroup: true, Rank: RankOther,
		LeadKey: leadRow.Key, LeadID: leadRow.Session.ID,
		AgentRow: ui.AgentRow{Name: mark + " " + text, Indent: "  ↳ ", Dim: needs == 0},
	}
	out := []Row{line}
	if open {
		out = append(out, live...)
		out = append(out, m.foldFinished(leadRow, lead, finished)...)
	}
	return out
}

func overWord(lead crew.Lead) string {
	for _, w := range lead.Workers {
		if w.Unfinished {
			return "ended"
		}
	}
	return "finished"
}

// workersKey is the row key of a lead's "N workers" line.
func workersKey(leadKey string) string { return "workers:" + leadKey }

// workerIsFinished says whether the lead's worker with this id is over.
func (m *State) workerIsFinished(lead crew.Lead, id string) bool {
	for _, w := range lead.Workers {
		if w.ID == id {
			return workerFinished(w)
		}
	}
	return false
}

// crewOpen says whether a lead's workers are shown: only when the user opened
// the line. A worker that needs you is counted on the line, not shown.
func (m *State) crewOpen(leadKey, leadID string) bool {
	if m.agents.openAll { // the Tree lists every worker (treeRows)
		return true
	}
	return m.agents.CrewOpen[leadKey]
}

// workerRows are a lead's workers as rows, in the saved order (order.go), else
// in the order the lead's crew lists them: a worker keeps its place whatever
// it is doing.
func (m *State) workerRows(leadRow Row, lead crew.Lead) []Row {
	var rows []Row
	for _, w := range lead.Workers {
		rows = append(rows, m.workerRow(leadRow, w))
	}
	OrdersOf(m).placeWorkers(leadRow.ProjectID, rows, func(r Row) bool { return m.workerIsFinished(lead, r.WorkerID) })
	return rows
}

// workerFinished says whether a worker is over: it reported DONE (or some
// other final report), or it has no report and has ended. A BLOCKED worker is
// never finished: it is waiting for someone.
func workerFinished(w crew.Worker) bool {
	switch w.Report.Status {
	case crew.ReportBlocked:
		return false
	case crew.ReportDone, crew.ReportOther:
		return true
	case crew.ReportNone:
		// no report: the meta file says whether it has ended
	}
	return w.Finished
}

// workerRunning says whether a worker is a process that is still going: its
// meta.json does not say it ended, and it gave no final report. That is not
// the same as !workerFinished. A BLOCKED worker is "not finished" (it waits for
// someone, and its row asks for you), but it has ended: it sits in its
// transcript, and stopping its lead kills nothing. Everything that asks "would
// a process die with the lead" (:close, :restart, d, the autopilot's wait)
// counts running workers; what shows a worker to the owner (the workers line,
// "needs you") keeps using workerFinished and the report.
func workerRunning(w crew.Worker) bool {
	switch w.Report.Status {
	case crew.ReportDone, crew.ReportOther:
		return false
	case crew.ReportBlocked, crew.ReportNone:
		// the meta file says whether it has ended
	}
	return !w.Finished
}

// foldFinished puts a lead's finished workers away behind one row, "N
// finished". Running, BLOCKED and needs-you workers keep their
// own rows. The row stands where the first finished worker was, and when it
// is open the finished workers follow it. The Tree's lookup (openAll) lists
// every worker, so it never sees the row.
func (m *State) foldFinished(leadRow Row, lead crew.Lead, rows []Row) []Row {
	if m.agents.openAll {
		return rows
	}
	finished := map[string]bool{}
	for _, w := range lead.Workers {
		if workerFinished(w) {
			finished[w.ID] = true
		}
	}
	var shown, held []Row
	groupAt := -1
	for _, r := range rows {
		if !finished[r.WorkerID] {
			shown = append(shown, r)
			continue
		}
		if groupAt < 0 {
			groupAt = len(shown)
		}
		held = append(held, r)
	}
	if len(held) == 0 {
		return rows
	}
	open := m.agents.FinishedOpen[leadRow.Key]
	mark := MarkFolded
	if open {
		mark = MarkOpen
	}
	group := Row{
		Key: "finished:" + leadRow.Key, FinishedGroup: true, Rank: RankOther,
		LeadKey: leadRow.Key, LeadID: leadRow.Session.ID,
		AgentRow: ui.AgentRow{Name: mark + " " + strconv.Itoa(len(held)) + " " + overWord(lead), Indent: "  ↳ ", Dim: true},
	}
	out := append([]Row{}, shown[:groupAt]...)
	out = append(out, group)
	if open {
		out = append(out, held...)
	}
	return append(out, shown[groupAt:]...)
}

// setFinishedOpen opens or closes a lead's finished row. The cursor stays on
// the row (a finished worker the cursor was on is put away with it).
func (m *State) setFinishedOpen(row Row, open bool) {
	if m.agents.FinishedOpen == nil {
		m.agents.FinishedOpen = map[string]bool{}
	}
	m.agents.FinishedOpen[row.LeadKey] = open
	m.PointAgentsAt(row.Key)
}

// setWorkersOpen opens or closes a lead's "N workers" line. The cursor stays
// on the line.
func (m *State) setWorkersOpen(row Row, open bool) {
	if m.agents.CrewOpen == nil {
		m.agents.CrewOpen = map[string]bool{}
	}
	m.agents.CrewOpen[row.LeadKey] = open
	m.PointAgentsAt(row.Key)
}

// workerRow is one worker: its description, type and branch, and its state.
func (m *State) workerRow(leadRow Row, w crew.Worker) Row {
	leadID := leadRow.Session.ID
	row := Row{
		Key: "worker:" + leadID + ":" + w.ID, Worker: true, Rank: RankOther,
		LeadKey: leadRow.Key, LeadID: leadID, WorkerID: w.ID,
		Worktree: m.workerWorktree(w), // the folder Arbor already lists for it, if any
	}
	// The indent is drawn by the list itself: its one-line cleaning would
	// strip leading spaces from the name. A deeper worker is indented further.
	indent := "  ↳ "
	if w.SpawnDepth > 1 {
		indent = "    ↳ "
	}
	row.AgentRow = ui.AgentRow{Name: workerName(w), Indent: indent, Title: workerTitle(w), State: workerWords(w)}
	switch w.Report.Status {
	case crew.ReportBlocked:
		if m.reportOpen(leadID, w) {
			row.Warn, row.Rank = true, RankNeedsYou
		}
	case crew.ReportNone:
		if !w.Finished {
			row.Rank = RankWorking
		}
	case crew.ReportDone, crew.ReportOther:
		// finished: stays last
	}
	return row
}

const endedUnfinishedWords = "ended without finishing"

// workerWords is a worker's state in words.
func workerWords(w crew.Worker) string {
	switch w.Report.Status {
	case crew.ReportBlocked:
		return "BLOCKED"
	case crew.ReportDone:
		return "DONE"
	case crew.ReportOther:
		return "finished"
	case crew.ReportNone:
		// no report: the meta file says whether it has ended
	}
	if w.Unfinished {
		return endedUnfinishedWords
	}
	if w.Stopped {
		return "stopped"
	}
	if w.Finished {
		return "finished"
	}
	return "running"
}

// workerTitle is the faint text after a worker's name: its type and branch.
func workerTitle(w crew.Worker) string {
	var parts []string
	if w.AgentType != "" {
		parts = append(parts, w.AgentType)
	}
	if w.WorktreeBranch != "" {
		parts = append(parts, w.WorktreeBranch)
	}
	return strings.Join(parts, " · ")
}

// workerWorktree is the worker-worktree folder Arbor already lists for this
// worker, matched by the folder Claude Code recorded or by the agent id in the
// folder's name; "" when there is none.
func (m *State) workerWorktree(w crew.Worker) string {
	for _, list := range m.agents.Worktrees {
		for _, wt := range list {
			if workerClaims(w, wt.Dir) {
				return wt.Dir
			}
		}
	}
	return ""
}

// workerClaims reports whether dir is the worker's worktree folder: the folder
// Claude Code recorded, or the one named after its agent id.
func workerClaims(w crew.Worker, dir string) bool {
	sameDir := w.WorktreePath != "" && filepath.Clean(dir) == filepath.Clean(w.WorktreePath)
	sameID := w.ID != "" && filepath.Base(dir) == "agent-"+w.ID
	return sameDir || sameID
}

// claimedWorktrees are the worker folders that belong to a listed worker, so
// the project's own list of worker folders skips them.
func (m *State) claimedWorktrees() map[string]bool {
	claimed := map[string]bool{}
	for _, lead := range m.agents.Crews {
		for _, w := range lead.Workers {
			if dir := m.workerWorktree(w); dir != "" {
				claimed[dir] = true
			}
		}
	}
	return claimed
}

// ---- folding ----

// foldCrew is the z keys on a lead, its "N workers" line or one of its
// workers: they fold that lead's workers (o opens, c closes, a toggles). It returns false for any
// other row, which the project folding then handles.
func (m *State) foldCrew(op string, row Row) bool {
	var leadKey, leadID string
	switch {
	case isRemoteFoldLine(row): // another machine's lead's line: only this computer's fold changes
		m.foldRemoteLine(row, op)
		return true
	case row.Remote != nil && row.Remote.Lead != "" && !row.Head: // another machine's lead or one of its workers
		return m.foldRemoteCrew(op, row)
	case row.Remote != nil: // any other remote row: the machine folds (agentsFold)
		return false
	case row.FinishedGroup: // the "N finished" row: o opens it, c closes it, a flips it
		open := m.agents.FinishedOpen[row.LeadKey]
		switch op {
		case "o":
			open = true
		case "c":
			open = false
		default:
			open = !open
		}
		m.setFinishedOpen(row, open)
		return true
	case row.Worker || row.WorkersGroup:
		leadKey, leadID = row.LeadKey, row.LeadID
	case row.Session != nil && len(m.agents.Crews[row.Session.ID].Workers) > 0:
		leadKey, leadID = row.Key, row.Session.ID
	default:
		return false
	}
	a := &m.agents
	open := m.crewOpen(leadKey, leadID)
	switch op {
	case "o":
		open = true
	case "c":
		open = false
	default:
		open = !open
	}
	if (op == "c" || op == "a") && !m.crewOpen(leadKey, leadID) {
		return false // the workers are closed already: the key folds the project instead
	}
	if a.CrewOpen == nil {
		a.CrewOpen = map[string]bool{}
	}
	a.CrewOpen[leadKey] = open
	switch {
	case !open && row.Worker:
		m.PointAgentsAt(workersKey(leadKey)) // the worker the cursor was on is hidden now
	case !open && row.WorkersGroup:
		m.PointAgentsAt(row.Key)
	case !open:
		m.PointAgentsAt(leadKey)
	}
	return true
}

// agentsEnterWorker is enter on a worker: the worker has no pane of its own,
// so the cursor goes to its lead and the lead's enter does the jumping.
func (m *State) agentsEnterWorker(row Row) tea.Cmd {
	m.PointAgentsAt(row.LeadKey)
	if cur, ok := m.CursorRow(); !ok || cur.Key != row.LeadKey {
		m.host.SetNotice("The lead of that worker is not listed any more")
		return nil
	}
	return m.agentsEnter()
}

// ---- the right pane ----

// crewErrorText is the note shown when a lead's files can't be read.
func (m *State) crewErrorText() string {
	text := "can't read this lead's workers"
	if v := m.agents.CrewVersion; v != "" {
		text += " (Claude Code " + common.CleanLine(v, 20) + ")"
	}
	return text
}

// workerDetail is the right pane on a worker: its state, its question if it
// is blocked, and where to answer.
func (m *State) workerDetail(row Row) ui.ClaudeDetail {
	d := ui.ClaudeDetail{Name: common.CleanLine(row.Name, 120), State: row.State, Hint: workerHint}
	var w crew.Worker
	found := false
	for _, cand := range m.agents.Crews[row.LeadID].Workers {
		if cand.ID == row.WorkerID {
			w, found = cand, true
		}
	}
	if !found {
		d.Hint = "That worker is not listed any more."
		return d
	}
	d.Name, d.State, d.Title = workerName(w), workerWords(w), workerTitle(w)
	d.Project = "Other"
	if g := m.agents.Groups[row.LeadID]; g.Found {
		d.Project = g.ProjectName
	}
	d.Worktree = common.CleanLine(firstText(row.Worktree, w.WorktreePath), 200)
	notes := []string{}
	if lead := m.sessionByID(row.LeadID); lead != nil {
		notes = append(notes, "Lead: "+m.agentName(*lead))
	}
	// The Agents view's R reviews a worker's branch.
	reviewHint := func(text string) string {
		if row.Worktree == "" {
			return ""
		}
		return text
	}
	if row.Worktree != "" { // a folder Arbor lists: what a worktree row showed
		notes = append(notes, m.worktreeChanges(row.Worktree))
		d.Hint = reviewHint(":review reviews this branch against main with a review identity. ") + "Enter jumps to the lead."
	} else {
		d.Hint = "Workers can't be messaged. Enter jumps to the lead."
	}
	if w.Report.Status == crew.ReportBlocked { // shown even after the lead went back to work: it is what the worker said
		d.Reason = firstText(w.Report.Question, "it blocked without a question")
		d.Hint = workerHint + "; r types a reply into the lead" // the way to answer it
		if hint := reviewHint(":review reviews this branch."); hint != "" {
			d.Hint += ". " + hint
		}
	}
	if lines := m.ReplyLines(); len(lines) > 0 { // the open reply box
		notes = append(notes, lines...)
	}
	d.ActionNote = strings.Join(notes, "\n")
	return d
}

// worktreeChanges says how many files changed in a worker's worktree, as the
// worktree row did.
func (m *State) worktreeChanges(dir string) string {
	for _, list := range m.agents.Worktrees {
		for _, wt := range list {
			if wt.Dir == dir {
				if wt.Known {
					return common.Plural(wt.Changed, "changed file")
				}
				return "changes unknown"
			}
		}
	}
	return "changes unknown"
}

// crewReplyKey is r on a BLOCKED worker row: it opens the reply box bound to
// the lead, so what you type goes into the lead's pane prefixed "Re <worker
// description>: ". The answering feature does the checks and
// the typing. The bool is false for any other key or row, and while the reply
// box is open (it has the keyboard then). Only r is taken here: the answer
// mode key (A) and the digits are left to the answering code.
func (m *State) crewReplyKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	if msg.String() != "r" || m.ReplyOpen() || m.agents.Answer.Mode.On {
		return nil, false
	}
	row, ok := m.CursorRow()
	if !ok || !row.Worker {
		return nil, false
	}
	for _, w := range m.agents.Crews[row.LeadID].Workers {
		if w.ID == row.WorkerID {
			if w.Report.Status != crew.ReportBlocked {
				said := "Only a blocked worker can be answered: r on a BLOCKED row"
				for _, k := range slices.Backward(m.agents.Answer.allKept()) {
					if k.LeadID == row.LeadID && k.Prefix == workerPrefix(workerName(w)) {
						said += ". " + m.keptSays(k)
						break
					}
				}
				m.host.SetNotice(said)
				return nil, true
			}
			return m.BeginReplyToLead(row.LeadID, workerName(w)), true
		}
	}
	return nil, true
}

// addCrewNotes adds what the crew says to a lead's right pane: the blocked
// worker, or why its workers can't be shown.
func (m *State) addCrewNotes(d *ui.ClaudeDetail, leadID string) {
	if m.agents.Crews[leadID].Err != nil {
		d.ActionNote = strings.TrimSpace(d.ActionNote + "\n" + m.crewErrorText())
	}
	if w, blocked := m.openBlocked(leadID); blocked && d.Reason == "" {
		d.Reason = blockedWords(w)
		if w.Report.Question != "" {
			d.Reason += ": " + w.Report.Question
		}
	}
}

// firstText is the first of the strings that is not empty.
func firstText(texts ...string) string {
	for _, t := range texts {
		if t != "" {
			return t
		}
	}
	return ""
}
