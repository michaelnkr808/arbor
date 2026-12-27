package agentops

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/michaelnkr808/arbor/internal/agycli"
	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/musecli"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// conversationOf is the conversation a later start of the agent of record n
// (w, :restart, R) continues, or why Arbor can't tell which it is. Its
// record keeps it once learned, the way its program's row says it is learned
// (programs.Conversation): from the program's own list of its sessions
// (Claude Code), from what the agent's own process reported (Codex started
// with Arbor's report, reportedConversation), or from the program's own
// files in a worktree of the agent's own (Codex started without it,
// learnConversations), or in any folder from the lock that names the agent's
// own process (Muse Code, heldConversation). It is never guessed.
func (m *State) conversationOf(n *tree.Node) (id, why string) {
	if why := m.followsEnded(n); why != "" {
		return "", why
	}
	if reports(n) {
		if id := m.reportedConversation(n); id != "" {
			return id, ""
		}
		if _, ok := m.newestReport(n); ok {
			k := programs.ByRuntime(n.AgentRuntime)
			return "", "Arbor can't find a " + k.Name + " conversation of this agent's own: " + k.Name + " has not reported one yet, or keeps none for it in this agent's folder, so Arbor will not resume one"
		}
		return "", "Arbor doesn't know which " + programs.ByRuntime(n.AgentRuntime).Name + " conversation it is in yet: the agent tells Arbor once it has finished its first turn"
	}
	if why := tracking.SharedFolderRefusal(n); why != "" {
		return "", why
	}
	if why := namedUnknown(n); why != "" {
		return "", why
	}
	if n.ResumeID != "" {
		return n.ResumeID, ""
	}
	k := programs.ByRuntime(n.AgentRuntime)
	if !k.Learns(programs.ConversationOwnFolder) {
		return "", "Arbor has no conversation id for it"
	}
	if sharesFolder(n) {
		return "", cantTell(k, "it never saw a session that only this agent's own process had open") + openItYourself(n)
	}
	if m.book().threads[n.ID] > 1 {
		return "", "more than one " + k.Name + " conversation ran in its worktree, and Arbor can't tell which one is this agent's" + openItYourself(n)
	}
	if k.IsAntigravity() {
		return "", "Arbor doesn't know which Antigravity conversation it is in: Antigravity has named none for its worktree since it started, or an older Arbor made its record" + openItYourself(n)
	}
	if k.IsMuse() {
		return "", "Arbor doesn't know which Muse Code session it is in: no session of Muse Code's names the agent's own process in its worktree since it started, or an older Arbor made its record" + openItYourself(n)
	}
	return "", "Arbor doesn't know which " + k.Name + " conversation it is in: none was seen in its worktree since it started (" + k.Name + " writes one after the first message), or an older Arbor made its record" + openItYourself(n)
}

func (m *State) conversationsOnDisk(n *tree.Node) (ids []string, since time.Time, mayBe string, read bool, err error) {
	k := programs.ByRuntime(n.AgentRuntime)
	if k.IsClaudeCode() || k.Learns(programs.ConversationNamed) || n.ResumeID != "" {
		return nil, time.Time{}, "", false, nil
	}
	if reports(n) {
		if _, ok := m.newestReport(n); ok {
			return nil, time.Time{}, "", false, nil
		}
	} else if !k.Learns(programs.ConversationOwnFolder) {
		return nil, time.Time{}, "", false, nil
	}
	since = tracking.ParseStart(n.Process.PaneStart)
	dir := agentFolder(n)
	if since.IsZero() || dir == "" {
		return nil, time.Time{}, "", false, nil
	}
	if k.IsMuse() {
		ids, err = museBegan(dir, since, n.PrevResumeIDs)
		return ids, since, "", err == nil, err
	}
	if k.IsAntigravity() {
		if ids, err = agyBegan(dir, since, m.knownConversations()); err == nil && len(ids) == 0 {
			mayBe = m.agyUnlisted(since)
		}
		return ids, since, mayBe, err == nil, err
	}
	threads, err := codexBegan(since)
	if err != nil {
		return nil, since, "", false, err
	}
	for _, t := range threads {
		if t.In(dir) && !slices.Contains(ids, t.ID) && !slices.Contains(n.PrevResumeIDs, t.ID) {
			ids = append(ids, t.ID)
		}
	}
	return ids, since, "", true, nil
}

func (m *State) knownConversations() []string {
	var ids []string
	for _, e := range m.host.ProjectEngines() {
		for _, n := range e.agentNodes() {
			ids = append(append(ids, n.PrevResumeIDs...), n.ResumeID)
		}
	}
	return ids
}

func (m *State) conversationFromDisk(n *tree.Node, why string) (id, since, mayBe, stillWhy string, fresh bool) {
	ids, began, mayBe, read, err := m.conversationsOnDisk(n)
	k := programs.ByRuntime(n.AgentRuntime)
	switch {
	case err != nil:
		return "", "", "", "Arbor couldn't read " + k.Name + "'s sessions for this agent: " + common.CleanLine(err.Error(), 160), false
	case !read:
		if reports(n) && n.ResumeID == "" {
			if _, ok := m.newestReport(n); !ok {
				return "", "", "", "Arbor can't tell whether a " + k.Name + " conversation of its began: its record doesn't say when it started, so Arbor will not guess one", false
			}
		}
		return "", "", "", why, false
	case len(ids) == 0:
		return "", "", mayBe, "", true
	case len(ids) > 1:
		return "", "", "", "more than one " + k.Name + " conversation began in its folder since it started, and Arbor can't tell which one is this agent's" + openItYourself(n), false
	case !ownWorktree(n):
		return "", "", "", "a " + k.Name + " conversation began in its folder since it started, but other agents can work there too, so Arbor can't tell whether it is this agent's" + openItYourself(n), false
	}
	if k.IsMuse() {
		if w := museRefusal(ids[0], n.WorktreePath, n.Process.TmuxPID); w != "" {
			return "", "", "", w, false
		}
	}
	return ids[0], began.UTC().Format(time.RFC3339Nano), "", "", false
}

// conversationNow is conversationOf for a start about to continue it (:restart
// before it stops the agent, R): a conversation learned from the program's
// own files must still be there, and still the only one that began in the
// agent's worktree since the tmux session it was learned in began
// (standing); otherwise Arbor can no longer tell which is the agent's and
// continues none.
func (m *State) conversationNow(n *tree.Node) (id, why string) {
	if id, why = m.conversationKept(n); why != "" || !runsNow(n) {
		return id, why
	}
	return m.conversationOnScreen(n, id)
}

func (m *State) conversationToEnd(n *tree.Node) (id, why string) {
	if id, why = m.conversationNow(n); why != "" {
		return m.conversationKept(n)
	}
	return id, ""
}

func (m *State) conversationKept(n *tree.Node) (id, why string) {
	if why := m.followsEnded(n); why != "" {
		return "", why
	}
	k := programs.ByRuntime(n.AgentRuntime)
	if sharesFolder(n) {
		return m.heldConversation(n)
	}
	id, why = m.conversationOf(n)
	if why == "" && reports(n) {
		if !codexKept(id, agentFolder(n)) {
			return "", codexcli.Missing.Refusal(k.Name, id)
		}
		return id, ""
	}
	if why != "" || !k.Learns(programs.ConversationOwnFolder) {
		return id, why
	}
	if k.IsMuse() {
		if why := museRefusal(id, n.WorktreePath, n.Process.TmuxPID); why != "" {
			return "", why
		}
		return id, ""
	}
	stands, wayOut := standing(n, id)
	if why := stands.Refusal(k.Name, id); why != "" {
		if stands == codexcli.NotAlone && runsNow(n) {
			why += wayOut
		}
		return "", why
	}
	return id, ""
}

// standing is how the conversation id of record n stands among the
// conversations that began in its worktree since the tmux session it was
// learned in began (tree.Node.ResumeSince; every one of the worktree's when
// the record does not say), leaving out the ones :close ended for it
// (tree.Node.PrevResumeIDs). wayOut is what puts id back when another ran
// there since, "" when nothing does.
func standing(n *tree.Node, id string) (stands codexcli.Standing, wayOut string) {
	if programs.ByRuntime(n.AgentRuntime).IsAntigravity() {
		return agyStanding(id, n.WorktreePath), agyWayOut
	}
	since, _ := time.Parse(time.RFC3339Nano, n.ResumeSince)
	return codexStanding(id, n.WorktreePath, since, n.PrevResumeIDs), ""
}

// reports reports whether the agent of record n tells Arbor its own
// conversation: its program reports it (programs.ConversationReported) and
// its last start gave it a report (tree.Node.ReportAs).
func reports(n *tree.Node) bool {
	return n != nil && n.ReportAs != "" && programs.ByRuntime(n.AgentRuntime).Learns(programs.ConversationReported)
}

// agentFolder is the folder the agent of record n works in, as a start
// again uses it.
func agentFolder(n *tree.Node) string { return firstNonEmpty(n.ClaudeCwd, n.WorktreePath) }

// reportedConversation is the conversation the agent of record n is in by
// its own process's word: the newest its last start's report holds
// (workspace.TurnReportsOf) that Codex keeps as a conversation of the
// person's in the agent's folder (codexAgentConversation; Codex reports its
// own threads too, a title or a sub-agent, after the agent's turn), else the
// one its record kept from an earlier report (tree.Node.ResumeReported). ""
// when it has reported none.
func (m *State) reportedConversation(n *tree.Node) string {
	if !reports(n) {
		return ""
	}
	if ws := m.host.Workspace(); ws != nil {
		var reported []codexcli.Reported
		for _, r := range ws.TurnReportsOf(n.ReportAs) {
			if codexcli.ThreadIDShaped(r.Thread) {
				reported = append(reported, codexcli.Reported{ID: r.Thread, At: r.At})
			}
		}
		if id := codexAgentConversation(reported, agentFolder(n)); id != "" {
			at := func(thread string) int {
				return slices.IndexFunc(reported, func(r codexcli.Reported) bool { return r.ID == thread })
			}
			if had := at(n.ResumeID); n.ResumeReported && had >= 0 && had < at(id) {
				return n.ResumeID
			}
			if moved, err := time.Parse(time.RFC3339Nano, n.ResumeSince); err == nil && n.ResumeReported && reported[at(id)].At.Before(moved) {
				return n.ResumeID
			}
			return id
		}
	}
	if n.ResumeReported {
		return n.ResumeID
	}
	return ""
}

// newestReport is the latest report the file of record n's last start
// holds, when it has one.
func (m *State) newestReport(n *tree.Node) (workspace.TurnReport, bool) {
	ws := m.host.Workspace()
	if ws == nil || !reports(n) {
		return workspace.TurnReport{}, false
	}
	recent := ws.TurnReportsOf(n.ReportAs)
	if len(recent) == 0 {
		return workspace.TurnReport{}, false
	}
	return recent[0], true
}

// followReport keeps on the record n of a listed agent the report its start
// in this window gave that very process (e.StartedReport, tmuxdesk.Report).
// A start that could give none (its person's own setting, or a report that
// could not be set up) leaves the record with none: nothing reports to the
// old one any more, so the agent is again one that does not report. A report
// a later start replaced is removed, so nothing can report under it again.
// It returns true when the record changed.
func (m *State) followReport(n *tree.Node, e AgentEntry) bool {
	return m.takeReport(n, e.StartedReport)
}

// takeReport keeps on record n the report r a start of its agent gave it,
// with the old report's file removed, when it is not the one the record
// keeps. A start that gave its agent none (r.Missing, r.Own) leaves the
// record with none. The zero Report (no word of a start) changes nothing.
// It returns true when the record changed.
func (m *State) takeReport(n *tree.Node, r tmuxdesk.Report) bool {
	if !programs.ByRuntime(n.AgentRuntime).Learns(programs.ConversationReported) || r == (tmuxdesk.Report{}) {
		return false
	}
	if r.Name == n.ReportAs && r.Own == n.ReportOwn && r.Unread == n.ReportUnread && (r.Name != "" || !n.ResumeReported) {
		return false
	}
	m.dropReportOf(n)
	n.ReportAs, n.ReportOwn, n.ReportUnread = r.Name, r.Own, r.Unread
	if r.Name == "" {
		n.ResumeReported = false
	}
	return true
}

// dropReportOf removes the file of record n's report when another start, a
// delete or a forget leaves it unused (workspace.DropTurnReport).
func (m *State) dropReportOf(n *tree.Node) {
	if n.ReportAs == "" {
		return
	}
	if ws := m.host.Workspace(); ws != nil {
		ws.DropTurnReport(n.ReportAs)
	}
}

// LostReportWords end the event line of an agent whose record lost its
// report: what it means and what the person can do.
const LostReportWords = " lost the report of its Codex conversation (a start of it that did not finish, or Arbor quit meanwhile): in a folder other agents share, w, :restart and R can't tell which conversation is its; continue it by hand with codex resume, or give it a worktree of its own"

// learnReported keeps on record n of a listed agent the conversation its
// process last reported, when that is new. A record whose report's file is
// gone (a later start removed it, WithOldReport) is left with no report: its
// running process reports to another or none. It returns true when the
// record changed.
func (m *State) learnReported(n *tree.Node) bool {
	if reports(n) {
		if ws := m.host.Workspace(); ws != nil && !ws.HasTurnReport(n.ReportAs) {
			n.ReportAs, n.ResumeReported = "", false
			m.host.LogEvent("Agent " + common.Quoted(agentName(n)) + LostReportWords)
			return true
		}
	}
	newest, ok := m.newestReport(n)
	b := m.book()
	if ok {
		if n.ResumeReported && n.ResumeID == newest.Thread {
			return false
		}
		if was, seen := b.reportsJudged[n.ID]; seen && was.at.Equal(newest.At) && (was.found || time.Since(was.looked) < codexcli.LookAgain) {
			return false
		}
	}
	id := m.reportedConversation(n)
	if ok && (id == newest.Thread || time.Since(newest.At) > codexcli.ReportSettle) {
		if b.reportsJudged == nil {
			b.reportsJudged = map[string]judgedReport{}
		}
		b.reportsJudged[n.ID] = judgedReport{at: newest.At, looked: time.Now(), found: id == newest.Thread}
	}
	if id == "" || n.ResumeReported && n.ResumeID == id {
		return false
	}
	n.ResumeID, n.ResumeSince, n.ResumeReported = id, "", true
	delete(m.book().threads, n.ID)
	m.host.LogEvent("Agent " + common.Quoted(agentName(n)) + ": its " + programs.ByRuntime(n.AgentRuntime).Name + " conversation is " + id + " (the agent reported it)")
	return true
}

// keepContinued records on n that a start again continued conversation id
// (w, :restart, R), for a program that reports its conversation: its new
// process is in that one, by Arbor's own start, until it reports another
// (tree.Node.ResumeReported).
func keepContinued(n *tree.Node, id string) {
	if id == "" || !reports(n) {
		return
	}
	n.ResumeID, n.ResumeSince, n.ResumeReported = id, "", true
}

// codexAgentConversation is codexcli.AgentConversation in Codex's own
// folder.
var codexAgentConversation = func(reported []codexcli.Reported, dir string) string {
	return codexcli.AgentConversation(codexHomeNow(), dir, reported)
}

// codexKept is codexcli.Kept in Codex's own folder.
var codexKept = func(id, dir string) bool {
	return codexcli.Kept(codexHomeNow(), id, dir)
}

// codexHomeNow is Codex's own folder.
func codexHomeNow() string {
	home, _ := os.UserHomeDir()
	return codexcli.Home(home)
}

// codexStanding is codexcli.StandingOf in Codex's own folder.
var codexStanding = func(id, dir string, since time.Time, ended []string) codexcli.Standing {
	return codexcli.StandingOf(codexHomeNow(), id, dir, since, ended...)
}

// agyHomeNow is Antigravity's own folder.
func agyHomeNow() string {
	home, _ := os.UserHomeDir()
	return agycli.Home(home)
}

// agyFresh is agycli.Fresh in Antigravity's own folder.
var agyFresh = func(dir string, since time.Time, ended []string) string {
	return agycli.Fresh(agyHomeNow(), dir, since, ended)
}

var agyBegan = func(dir string, since time.Time, ended []string) ([]string, error) {
	return agycli.Began(agyHomeNow(), dir, since, ended)
}

func (m *State) agyUnlisted(since time.Time) string {
	const most = 5
	ids := agycli.Unlisted(agyHomeNow(), since, m.knownConversations())
	if len(ids) == 0 {
		return ""
	}
	more := ""
	if len(ids) > most {
		ids, more = ids[:most], " and "+strconv.Itoa(len(ids)-most)+" more"
	}
	return "; Antigravity wrote these conversations since the agent had started and lists them for no folder, so one may be its own: " + strings.Join(ids, ", ") + more + " (agy --conversation ID in the agent's folder opens one)"
}

// agyOwns is agycli.Owns in Antigravity's own folder.
var agyOwns = func(procs []agycli.Proc, dir string, pane int, id string) bool {
	return agycli.Owns(procs, agyHomeNow(), dir, pane, id)
}

// agyProcesses is agycli.Processes: the running Antigravity processes.
var agyProcesses = func() ([]agycli.Proc, error) {
	return agycli.Processes(context.Background())
}

func museDataNow() string {
	home, _ := os.UserHomeDir()
	return musecli.DataDir(home)
}

func sharesFolder(n *tree.Node) bool {
	return programs.ByRuntime(n.AgentRuntime).Learns(programs.ConversationHeld) && !ownWorktree(n)
}

func runsNow(n *tree.Node) bool { return !n.Paused && !n.StoppedByRestart && n.Process.TmuxPID > 1 }

func cantTell(k programs.Kind, why string) string {
	return "Arbor can't tell which " + k.Name + " session is this agent's: " + why + ", so it will not guess one"
}

func openItYourself(n *tree.Node) string {
	k := programs.ByRuntime(n.AgentRuntime)
	words := k.Launch().Resume
	at := slices.Index(words, programs.WordID)
	if at < 0 || runsNow(n) {
		return ""
	}
	return ". To go on in it yourself, run " + strings.Join(slices.Concat([]string{k.Program}, words[:at]), " ") + " <id> in its folder"
}

func (m *State) heldConversation(n *tree.Node) (id, why string) {
	k := programs.ByRuntime(n.AgentRuntime)
	others := m.conversationsOfOthers(n)
	if runsNow(n) {
		id, why = readMuseLocks(n.Process.TmuxPID).Held(agentFolder(n), n.Process.TmuxPID, n.PrevResumeIDs)
		if why == "" && slices.Contains(others, id) {
			why = "another agent's record has session " + id + " too"
		}
		if why != "" {
			return "", cantTell(k, why)
		}
		return id, ""
	}
	if id, why = m.conversationOf(n); why != "" {
		return "", why
	}
	if slices.Contains(others, id) {
		return "", cantTell(k, "another agent's record has session "+id+" too") + openItYourself(n)
	}
	began := tracking.ParseStart(n.Process.PaneStart)
	left, err := musecli.ReadLocksSince(museDataNow(), began).Left(n.Process.TmuxPID, began)
	if err != nil {
		return "", cantTell(k, "it couldn't read "+k.Name+"'s session locks ("+common.CleanLine(err.Error(), 160)+")") + openItYourself(n)
	}
	for _, l := range left {
		if l != id && !slices.Contains(n.PrevResumeIDs, l) && !slices.Contains(others, l) {
			return "", cantTell(k, "its last process had session "+l+" open, and its record names "+id) + openItYourself(n)
		}
	}
	if why := museRefusal(id, agentFolder(n), 0); why != "" {
		return "", why
	}
	return id, ""
}

func (m *State) conversationsOfOthers(n *tree.Node) []string {
	var ids []string
	project := m.host.Project().ID
	for _, e := range m.host.ProjectEngines() {
		same := e.host.Project().ID == project
		for _, o := range e.agentNodes() {
			if o.ResumeID != "" && o.Status != tree.StatusKilled && o.Status != tree.StatusFolded && !(same && o.ID == n.ID) {
				ids = append(ids, o.ResumeID)
			}
		}
	}
	return ids
}

var readMuseLocks = func(pids ...int) musecli.Locks {
	return musecli.ReadLocks(museDataNow(), pids...)
}

var museNames = func(id string, pid int) bool {
	return musecli.Names(museDataNow(), id, pid)
}

var museLearned = func(dir string, since time.Time, ended []string, pane int) string {
	return musecli.Learned(museDataNow(), dir, since, ended, pane, musecli.Host())
}

var museBegan = func(dir string, since time.Time, ended []string) ([]string, error) {
	return musecli.Began(museDataNow(), dir, since, ended)
}

var codexBegan = func(since time.Time) ([]codexcli.Thread, error) {
	return codexcli.BeganChecked(codexHomeNow(), since)
}

var museRefusal = func(id, dir string, own int) string {
	return musecli.Refusal(museDataNow(), id, dir, own, musecli.Host())
}

// agyStanding is agycli.StandingOf in Antigravity's own folder.
var agyStanding = func(id, dir string) codexcli.Standing {
	return agycli.StandingOf(agyHomeNow(), id, dir)
}

// codexThreadsBegan is codexcli.Began in Codex's own folder: one walk of its
// thread files.
var codexThreadsBegan = func(since time.Time) []codexcli.Thread {
	return codexcli.Began(codexHomeNow(), since)
}

// pollRead is the last read of Codex's thread files: the poll it was made
// for, the folder and the start time it read from. Another project's sync of
// that poll uses it when it reaches back far enough (threadsOfPoll).
var pollRead struct {
	mu      sync.Mutex
	polled  time.Time
	home    string
	since   time.Time
	threads []codexcli.Thread
}

// threadsOfPoll reads Codex's thread files that began at or after since, once
// for the poll made at polledAt: a later project's sync of the same poll gets
// the same read, as long as it needs nothing older.
func threadsOfPoll(polledAt, since time.Time) []codexcli.Thread {
	home := codexHomeNow()
	pollRead.mu.Lock()
	defer pollRead.mu.Unlock()
	if !polledAt.IsZero() && pollRead.polled.Equal(polledAt) && pollRead.home == home && !pollRead.since.After(since) {
		return pollRead.threads
	}
	threads := codexThreadsBegan(since)
	pollRead.polled, pollRead.home, pollRead.since, pollRead.threads = polledAt, home, since, threads
	return threads
}

// earliestSession is when the earliest tmux session of a listed Codex agent
// began: what a poll's read of Codex's thread files starts from, whichever
// project asks.
func earliestSession(entries []AgentEntry) time.Time {
	var at time.Time
	for _, e := range entries {
		if programs.ByRuntime(e.Runtime).IsCodex() && !e.SessionBegan.IsZero() && (at.IsZero() || e.SessionBegan.Before(at)) {
			at = e.SessionBegan
		}
	}
	return at
}

// learner is a record that may learn its conversation this poll, the folder
// it learns it in and when its tmux session began.
type learner struct {
	n     *tree.Node
	dir   string
	since time.Time
	held  bool
}

// conversationLearner says whether the record n of a listed agent may learn
// its conversation from its program's own files (programs.ConversationOwnFolder)
// this poll: it has none yet, it runs in the tmux session its record names,
// in a worktree of its own, and no other agent of the poll works there
// (shared), or its program's lock names the process that has a session open
// (programs.ConversationHeld). Otherwise the count of conversations seen for
// it is dropped.
func (m *State) conversationLearner(n *tree.Node, e AgentEntry, shared bool) (learner, bool) {
	k := programs.ByRuntime(n.AgentRuntime)
	if n.Type != tree.NodeAgent || n.Outside || n.Paused || n.StoppedByRestart || !k.Learns(programs.ConversationOwnFolder) ||
		n.Process.TmuxSession == "" || n.Process.TmuxSession != e.TmuxName {
		return learner{}, false
	}
	if sharesFolder(n) {
		dir := agentFolder(n)
		return learner{n: n, dir: dir, held: true}, runsNow(n) && !museNames(n.ResumeID, n.Process.TmuxPID) && sameFolder(dir, e.Worktree)
	}
	if k.Learns(programs.ConversationHeld) && n.ResumeID != "" && ownWorktree(n) && sameFolder(n.WorktreePath, e.Worktree) {
		return learner{n: n, dir: n.WorktreePath, held: true}, runsNow(n) && !museNames(n.ResumeID, n.Process.TmuxPID)
	}
	if n.ResumeID != "" || reports(n) || e.SessionBegan.IsZero() || !ownWorktree(n) || !sameFolder(n.WorktreePath, e.Worktree) || shared {
		delete(m.book().threads, n.ID)
		return learner{}, false
	}
	return learner{n: n, dir: n.WorktreePath, since: e.SessionBegan}, true
}

// learnConversations keeps on each learner's record the one conversation its
// program's files show in its worktree since its tmux session began, and when
// that session began, leaving out the ones :close ended for it
// (tree.Node.PrevResumeIDs): a close starts a new conversation in the same
// worktree, often in the same tmux session. With more than one it keeps
// none: Arbor never guesses. An Antigravity learner keeps the conversation
// Antigravity's own list names as its worktree's last one, only when that
// list and that conversation were written since its session began, the
// agent's own Antigravity process (its pane's) holds that conversation's
// file open, and no other Antigravity process works in its worktree
// (agycli.Fresh, agycli.Owns; the processes are read at most once per
// poll, and only for a learner whose worktree has a fresh entry).
// Codex's files are read once per poll (threadsOfPoll, from the earliest
// such session of this project's listed agents, all), again for another
// project of the poll only when its earliest session is earlier, and only
// when there is a Codex learner. It returns true when a record changed.
func (m *State) learnConversations(ls []learner, polledAt time.Time, all []AgentEntry) bool {
	if len(ls) == 0 {
		return false
	}
	var threads []codexcli.Thread
	readsCodex := func(l learner) bool {
		k := programs.ByRuntime(l.n.AgentRuntime)
		return !k.IsAntigravity() && !k.IsMuse()
	}
	if slices.ContainsFunc(ls, readsCodex) {
		since := earliestSession(all)
		for _, l := range ls {
			if readsCodex(l) && (since.IsZero() || l.since.Before(since)) {
				since = l.since
			}
		}
		threads = threadsOfPoll(polledAt, since)
	}
	b := m.book()
	if b.threads == nil {
		b.threads = map[string]int{}
	}
	changed := false
	var procs []agycli.Proc
	probed, probeFailed := false, false
	var locks *musecli.Locks
	for _, l := range ls {
		var ids []string
		if l.held {
			if locks == nil {
				var pids []int
				for _, o := range ls {
					if o.held {
						pids = append(pids, o.n.Process.TmuxPID)
					}
				}
				read := readMuseLocks(pids...)
				locks = &read
			}
			if id, _ := locks.Held(l.dir, l.n.Process.TmuxPID, l.n.PrevResumeIDs); id != "" && id != l.n.ResumeID {
				ids = []string{id}
			}
		} else if programs.ByRuntime(l.n.AgentRuntime).IsMuse() {
			if id := museLearned(l.dir, l.since, l.n.PrevResumeIDs, l.n.Process.TmuxPID); id != "" {
				ids = []string{id}
			}
		} else if programs.ByRuntime(l.n.AgentRuntime).IsAntigravity() {
			id := agyFresh(l.dir, l.since, l.n.PrevResumeIDs)
			if id != "" && !probed {
				var err error
				procs, err = agyProcesses()
				probed, probeFailed = true, err != nil
			}
			if id != "" && !probeFailed && agyOwns(procs, l.dir, l.n.Process.TmuxPID, id) {
				ids = []string{id}
			}
		} else {
			ids = slices.DeleteFunc(codexcli.In(threads, l.dir, l.since), func(id string) bool { return slices.Contains(l.n.PrevResumeIDs, id) })
		}
		b.threads[l.n.ID] = len(ids)
		if len(ids) != 1 {
			continue
		}
		l.n.ResumeID, l.n.ResumeSince = ids[0], ""
		if !l.held {
			l.n.ResumeSince = l.since.UTC().Format(time.RFC3339Nano)
		}
		k := programs.ByRuntime(l.n.AgentRuntime)
		m.host.LogEvent("Agent " + common.Quoted(agentName(l.n)) + ": its " + k.Name + " conversation is " + l.n.ResumeID)
		changed = true
	}
	return changed
}

// sharedFolders counts the listed agents in each folder.
func sharedFolders(entries []AgentEntry) map[string]int {
	out := map[string]int{}
	for _, e := range entries {
		if e.Worktree != "" && !e.Worker {
			out[filepath.Clean(e.Worktree)]++
		}
	}
	return out
}

func namedUnknown(n *tree.Node) string {
	k := programs.ByRuntime(n.AgentRuntime)
	if !k.Learns(programs.ConversationNamed) || tmuxdesk.NamedSessionID(k, n.ResumeID) {
		return ""
	}
	return tracking.NamedUnknown(n)
}
