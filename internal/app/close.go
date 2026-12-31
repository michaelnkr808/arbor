package app

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is :close: an agent ends a stretch of work and starts again as a
// new conversation.
//
// The idea in plain words: the owner ends a stretch of work by having the
// agent wrap up (save its notes, commit, and a lead updates its brief) and
// then /clear. The agent can't run /clear itself, so Arbor does both in one
// go: :close on any Claude or Codex agent Arbor started (the lead, a
// specialist or a plain agent) types the wrap-up (the owner's own /close
// command when there is one, else Arbor's own wrap-up message,
// close_message.go; a Codex agent always gets Arbor's, close_codex.go), waits until
// the agent was seen working on it and is idle again, then stops it the
// way :restart stops an agent and starts it again as a NEW conversation (not
// --resume) with the same name, identity, folder and position lines. A
// project's lead then gets one first message telling it to read its brief, the
// team file and the decisions log, and where its old conversation is; any
// other agent gets nothing typed and comes back clean. Nothing important is
// lost: the old transcript stays on disk untouched, and the node records its
// id (PrevResumeIDs), so claude --resume can bring it back by hand.
//
// The refusals are :restart's (agentops.RestartRefusal: an agent that is not
// idle, one with running workers or a background command, one that could not
// be resumed later ...), plus another machine's row, an agent Arbor did not
// start, and an agent an autopilot run owns. Both typed messages go through
// the checked path (leadSend): an idle agent at an empty input box, never
// clearing the box.
//
// The wait: the wrap-up must be seen working (or asking the owner) within
// closeSeenWait, or the close stops and restarts nothing (an owner's /close
// may not be a command there). After that the agent has closeWait of its own
// time to finish and be idle; the time it spends needing the owner (the
// wrap-up asking whether to commit on main, say) does not count, and the
// bottom line says it waits for the owner. A deadline that runs out (on its own timer, whether or
// not polls work) restarts nothing; :close off, or Esc with nothing else
// open, cancels while Arbor waits.
//
// A close holds its agent: before anything is typed it claims it in the claim
// file (workspace.CloseClaimFile, every window's), so another window's :close,
// the stale-brief nudge and :autopilot leave it alone; right before the stop
// and right before the first message it looks again whether an autopilot run
// owns the agent by now, and stops there if one does. The first message goes
// only into a new conversation nobody has written to yet.

// The owner's own /close command, when they have one, is what :close types;
// Arbor installs none. Before anything is typed, :close looks for it where
// Claude Code finds a plain /close: a skill named close or a command file
// close.md (commands may sit in subfolders) in the user's Claude Code folder
// ($CLAUDE_CONFIG_DIR, else ~/.claude), or in the .claude folder of the
// agent's folder or of a folder above it. A plugin's close is not counted:
// Claude Code names it /<plugin>:close, and :close types /close. Without one,
// :close pastes Arbor's own wrap-up message instead (closeRitualFor).

// closeCommandFound reports whether the agent in dir can run /close (dir ""
// looks in the user's Claude Code folder only). The tests of this package
// stand it in (main_test.go).
var closeCommandFound = HasCloseCommand

// HasCloseCommand reports whether Claude Code, run in dir by the user whose
// home is userHome, has a plain /close command (claudecode.HasCloseCommand).
func HasCloseCommand(userHome, dir string) bool { return claudecode.HasCloseCommand(userHome, dir) }

// closePhase is where a close is.
type closePhase int

const (
	closeNone     closePhase = iota
	closeConfirm             // the y/n question is up
	closeTyping              // the wrap-up is being typed
	closeWaiting             // waiting for /close to run and the agent to be idle again
	closeStopping            // the stop :restart makes runs
	closeStarting            // the new conversation is being started
	closeGreeting            // a lead's new conversation runs; its first message waits for an idle, empty box
)

// CloseText is what :close types into an agent whose owner has a /close
// command of their own.
const CloseText = "/close"

// The waits (vars so tests can shorten them).
var (
	closeSeenWait  = 2 * time.Minute  // for the agent to be seen working on /close
	closeWait      = 30 * time.Minute // for /close to finish and the agent to be idle; time needing the owner does not count
	closeGreetWait = 10 * time.Minute // for a lead's new conversation's input box
	closeRetry     = 20 * time.Second // between two tries at the first message
	// typingLockWait is how long a command waits for the typing lock
	// (workspace.TypingLock) that :close, the stale-brief nudge and an
	// autopilot start hold while they check claims and type.
	typingLockWait = 20 * time.Second
	// closeTypeWait is how long a close waits in all for the typing lock,
	// trying again every closeTypeRetry, before it gives up with nothing
	// typed: several closes started together queue on the one lock.
	closeTypeWait  = 2 * time.Minute
	closeTypeRetry = 2 * time.Second
)

// closeState is the one close this window runs.
type closeState struct {
	atWork                     bool
	phase                      closePhase
	key, name, projectID, node string // the row key, the agent's (tmux) name, its project, its node id
	// label is the agent's name as the list shows it (the row's name), which
	// every line the owner reads uses (shown); name is its tmux name, which
	// the start and the record use. They differ when the agent runs under
	// name-2 but its conversation is named after it.
	label              string
	stop               *agentops.Answer
	dir, oldID, listID string // its folder, its conversation, its listing id
	// outside is how an agent Arbor did not start was launched (nil for
	// one Arbor started): its new conversation is started with the same
	// model, permissions, effort, flags and settings, and its record says so
	// from then on.
	outside   *closeOutside
	far       bool
	left      tracking.Left
	role      string
	picking   *identityPick
	ending    string
	first     *agentsview.FirstMessage
	lead      bool   // the project's lead: its new conversation gets a first message
	briefPath string // a lead's brief
	// ritual is what the close types: the owner's /close or Arbor's
	// wrap-up (closeRitualFor).
	ritual closeRitual
	target autopilot.Target
	// seen: the agent was seen working (or needing the owner) since "/close"
	// was typed. startBy is the end of that first, short wait; until the end
	// of the agent's own time; ownerSince when it started needing the owner
	// (zero when it does not: the deadline does not run meanwhile); lastSeen
	// the last poll that listed it.
	seen                       bool
	startBy, until, ownerSince time.Time
	lastSeen                   time.Time
	busy                       bool // a command of the close runs
	// typeBy is when a close whose typing waits for the typing lock gives
	// up (closeTypeWait after y).
	typeBy time.Time
	// handed: a project's close claimed the agent before this close began
	// (the claim must still be its own when it types).
	handed                      bool
	lastTry                     time.Time // the first message's last failed try
	newName, newPane, decisions string
	newPID                      int
	saidLeft                    bool
	// transcript is the agent's conversation and offset its size right before
	// "/close" went in: /close's closing summary must come after it. readSize
	// is its size at the last look (-1 before one), prose that the agent went
	// idle on a message that is not the summary (a question in plain words:
	// it waits for the owner, as needs-you does).
	transcript       string
	offset, readSize int64
	prose            bool
	// said is the close's own notice of the moment ("Typed /close ..."): it
	// is cleared once the agent waits for the owner, so the bottom line can
	// say so (a notice is drawn before it).
	said string
	// cancel stops the typing command (Esc or :close off while it types).
	cancel context.CancelFunc
	// claimKey and token are its claim in the claim file (every window's),
	// claimUntil when that claim runs out (it is renewed while the wait
	// goes on), and gen the wait's number (a timer of an earlier wait does
	// nothing).
	claimKey, token string
	claimUntil      time.Time
	gen             int
	renewing        bool // a renewal of the claim runs (its command)
	pick            closePick
	pickOffset      int64
	pickEntry       workspace.CloseJournalEntry
	forget          bool
	started         bool
	maybeSent       bool
	pid             int
	procStart       string
	askPane         string
}

// The close's messages.
type (
	// Every message carries the token of the close it belongs to: a late one
	// from a close that ended does nothing to a newer one.
	closeTypedMsg struct {
		token, name string
		offset      int64 // the transcript's size right before "/close" went in
		err         error
		lockBusy    bool // the typing lock stayed taken: nothing was claimed or typed
		atWork      bool
	}
	// closeSummaryMsg is a look at the transcript: done when the last message
	// after "/close" is /close's closing summary.
	// The steps that lead to the agent's record carry its project
	// (msgProject): they are handled in that project's store, open or not.
	closeSummaryMsg struct {
		token   string
		project string
		size    int64
		done    bool
		said    string
	}
	closeStoppedMsg struct {
		token   string
		project string
		inner   tea.Msg
	}
	closeStartedMsg struct {
		token   string
		project string
		st      tmuxdesk.Started
		id      string // the new conversation's id Arbor gave it, "" for none
		// start and server are the new process's identity (Identifier).
		start, server string
		decisions     string
		err           error
		// codex is what a Codex agent's start gave (closeStartCodexCmd), nil
		// for a Claude agent.
		codex *agentsview.CodexFresh
		// agy is what an Antigravity agent's start gave (closeStartAgyCmd).
		agy           *agentsview.AntigravityFresh
		skip          bool
		hadSkip       bool
		hadPermission string
		permission    string
		first         *agentsview.FirstMessage
		cut, told     string
	}
	// closeWatchedMsg is the watch of a new conversation's start a moment
	// after closeStarted recorded it (closeWatch): err says it ended right
	// after it started. Then it comes back every agentops.EndedRowStep
	// (waited counts the time) until the polls decided the row.
	closeWatchedMsg struct {
		token, project string
		node           string // the agent's node
		name           string // as the close showed it
		pid            int    // the new process
		newID          string // the conversation the start gave it
		lead           bool   // a lead's close: its first message was to follow
		err            error
		waited         time.Duration
	}
	closeGreetedMsg struct {
		token  string
		err    error
		owned  bool // an autopilot run owns the new conversation: nothing typed
		lost   bool // the close's claim was lost: nothing typed
		spoken bool // the new conversation already has a message from the owner: nothing typed
	}
	// closeTimeoutMsg is a wait's timer: it ends that wait whether or not
	// polls work (or sets itself again when the wait was moved on).
	closeTimeoutMsg struct {
		token string
		gen   int
	}
	// closeRenewedMsg is the claim's renewal (closeRenewClaim): until is
	// the claim's new end when err is nil.
	closeRenewedMsg struct {
		token string
		until time.Time
		err   error
	}
	// closeReleaseFailedMsg says a claim could not be given back even after
	// a few tries; it runs out by itself at until.
	closeReleaseFailedMsg struct {
		name  string
		until time.Time
		err   error
	}
)

// closeTimer starts a wait's timer. Tests replace it (no test waits 30
// minutes) and deliver the message themselves.
var closeTimer = func(d time.Duration, msg tea.Msg) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg { return msg })
}

// closeClaimLease is how long a claim holds an agent unless it is renewed.
// It is short on purpose: the window's keeper renews it every 30 seconds
// (close_keeper.go) and gives it back on every way out it can catch
// (close_quit.go); a window that dies without a word (kill -9, a crash), or
// is suspended, frees its agents for every other window within the lease.
var closeClaimLease = 90 * time.Second

// closeClaimFor is how long a claim (or its renewal) holds an agent.
func closeClaimFor() time.Duration { return closeClaimLease }

// closeClaimEnds is the end of another window's claim with this key, said
// for a refusal ("; it clears by 15:04 if that window is gone"), "" when the
// claim file does not hold it.
func (m *Model) closeClaimEnds(key string) string {
	claims, err := m.ws.CloseClaims(time.Now())
	if c, ok := claims[key]; err == nil && ok {
		return closeClearsBy(c.Until)
	}
	return ""
}

// closeClearsBy is how a refusal says when a claim runs out.
func closeClearsBy(until time.Time) string {
	return " (it clears by " + until.Local().Format("15:04") + " if that window is gone)"
}

// autopilotOwnsAgent says whether an autopilot run (of any window) owns the
// agent in this tmux session or pane; an unreadable file counts as owning.
func autopilotOwnsAgent(ws *workspace.Workspace, session, pane string) bool {
	st, err := (autopilot.Store{Home: ws.Home()}).Load()
	if err != nil {
		return true
	}
	return st.Active() && ((pane != "" && st.Target.Pane == pane) || (session != "" && workspace.SameAgentName(st.Target.Session, session)))
}

// closeBriefHint is what the owner is told to do for a lead that got no first
// message: never empty brackets, so a brief with no known path says so.
func closeBriefHint(path string) string {
	if path == "" {
		return "tell it to read its project's brief (Arbor has no path for it; :brief opens it)"
	}
	return "tell it to read its brief (" + path + ")"
}

// closeOwnedHere reports whether a close of this window holds the agent of
// this row key (":close off" answers for it), not another window's claim.
func (m *Model) closeOwnedHere(key string) bool {
	k := m.closeHoldOnRow(key).kind
	return k == closeHeldByRun || k == closeHeldByQueue
}

// closeClear ends the close and stops its typing; the command it returns
// gives its claim back. The claim file's lock may be held by another window
// (up to three seconds), so that wait never runs on the screen thread.
func (m *Model) closeClear(r *closeState) tea.Cmd {
	if r.cancel != nil {
		r.cancel() // a typing command (or a renewal) still running stops and gives back a claim it wrote
	}
	first := r.first
	var release tea.Cmd
	if r.token != "" {
		k := m.keeper()
		k.drop(r.claimKey, r.token)
		k.givingBack(r.token)
		ws, key, token, name, until, keep, maybe := m.ws, r.claimKey, r.token, r.shown(), r.claimUntil, m.closeJournalKeep(r), r.maybeSent
		release = func() tea.Msg {
			first.Settle()
			if keep {
				_ = ws.UpdateCloseJournal(key, token, func(e *workspace.CloseJournalEntry) { e.Told, e.MaybeSent = true, e.MaybeSent || maybe })
			} else {
				_ = ws.DropCloseJournal(key, token)
			}
			if err := releaseClaim(ws, key, token); err != nil {
				k.giveBackFailed(token)
				return closeReleaseFailedMsg{name: name, until: until, err: err}
			}
			return nil
		}
	}
	*r = closeState{}
	return release
}

// The tries at giving a claim back (vars so tests can shorten them).
var (
	closeReleaseTries   = 3
	closeReleasePause   = 500 * time.Millisecond
	closeGiveBackBudget = 6 * time.Second
)

// releaseClaim gives a close's claim back, trying again a few times when the
// claim file can't be changed (another window holds its lock, or the file
// can't be read). It runs in a command.
func releaseClaim(ws *workspace.Workspace, key, token string) error {
	var err error
	for try := 0; try < closeReleaseTries; try++ {
		if try > 0 {
			time.Sleep(closeReleasePause)
		}
		if err = ws.ReleaseClose(key, token, time.Now()); err == nil {
			return nil
		}
	}
	return err
}

// closeOutside is what :close carries over from an agent Arbor did not start.
type closeOutside struct {
	launch agentsview.RestartLaunch
	flags  string // its words as extra flags (RestartLaunch.FreshWords), JoinFlags form
	role   string
}

// closeStop is the stop :restart makes, on one agent (StopLikeRestart).
// Tests wrap it.
var closeStop = func(m *Model, key string) tea.Cmd { return m.tv.StopToStartAgain(key) }

// closeWatch watches the process :close started (pid, its start time start,
// given conversation id id) a moment, as a w resume is watched
// (agentops.WatchFreshStart): an error says it ended right after it started.
// Tests that stand in for closeStart turn it off.
var closeWatch = func(identify func(context.Context, int) (string, string), pid int, start, id string) error {
	if id == "" {
		return nil
	}
	return agentops.WatchFreshStart(context.Background(), identify, pid, start)
}

// closeStart starts the stopped agent again as a new conversation
// (agentsview.StartFreshAs) whose id Arbor gives (claude --session-id id), with
// the permission prompts skipped when its record says it was started that way
// (as R and w do). Tests replace it: no test starts a real Claude.
var closeStart = func(m *Model) func(ctx context.Context, dir, name string, skip bool, id string) (tmuxdesk.Started, error) {
	return m.agents.StartFreshAs
}

// CloseFirstText is the first message of a lead's new conversation.
func CloseFirstText(briefPath, decisions, transcript string) string {
	if transcript == "" {
		transcript = "(not known)"
	}
	return "You were closed by Arbor. Read your brief (" + briefPath + ") and the team file, then the decisions log if there is one (" +
		decisions + "), and carry on. Your previous conversation is at " + transcript + " if you need a detail."
}

// closeCommand is ":close" (on the agent under the cursor) and ":close off".
func (m *Model) closeCommand(arg string) tea.Cmd {
	r := &m.closing
	if closeOff(arg) {
		return m.closeCancel()
	}
	if b := m.closeAll; b != nil {
		m.notice = "The close of " + common.CleanLine(b.project, 30) + "'s agents is under way (" + m.closeWayOut("stops starting more") + ")"
		return nil
	}
	if r.phase != closeNone {
		m.notice = "A close of " + r.shown() + " is under way (" + m.closeWayOut("cancels it while it waits") + ")"
		return nil
	}
	if arg = strings.TrimSpace(arg); arg == "" {
		if row, ok := m.headingUnderCursor(); ok {
			if why := m.agents.CursorJumped(":close"); why != "" { // the heading took the cursor a moment ago
				m.notice = why
				return nil
			}
			return m.closeProjectCommand(row) // the whole project (close_project.go)
		}
	} else {
		// ":close NAME" picks the agent by its name, in any project; the
		// cursor goes to its row, so the question and the wait follow it.
		key, why := m.agentNamed(arg, "close")
		if why != "" {
			m.notice = why
			return nil
		}
		if m.agents.InFoldedProject(key) {
			m.notice = "Not closed: " + common.CleanLine(arg, 40) + "'s row is hidden (its project is folded): open the project on the list, then :close " + common.CleanLine(arg, 40)
			return nil
		}
		if !m.agents.PointAtAgent(key) {
			m.notice = "Not closed: " + common.CleanLine(arg, 40) + " is not on the list any more"
			return nil
		}
	}
	row, ok := m.agents.CursorRow()
	if !ok || !oneIsAgent(row) {
		m.notice = "Put the cursor on an agent first (:close works on an agent Arbor started), or type its name: :close NAME"
		return nil
	}
	if why := m.agents.CursorJumped(":close"); why != "" { // the start row was picked again a moment ago
		m.notice = why
		return nil
	}
	return m.closeRowAsk(row)
}

func (m *Model) closeRowAsk(row agentsview.Row) tea.Cmd {
	name := common.CleanLine(row.Name, common.MaxTitleRunes)
	switch {
	case row.Remote != nil:
		m.notice = "That works on " + common.CleanLine(row.Remote.Machine, 30) + " itself."
		return nil
	}
	if row.ProjectID == agentsview.RecentKey { // a line of the agent history: that agent ended
		m.notice = name + " has ended (Recent keeps a line about it), so :close did nothing"
		return nil
	}
	if row.ProjectID == "" {
		m.notice = "Not closed: " + name + " is in no project. Press a on it to add its folder as a project, then :close"
		return nil
	}
	if why := m.agents.StartingWhy(row, ":close"); why != "" { // Arbor started it and no poll has listed it yet
		m.notice = why
		return nil
	}
	lead := m.agents.IsLead(row)
	project := m.rowProject(row) // the agent's own project: the close works and records there
	var cmd tea.Cmd
	if why := m.keysIn(project, func() { cmd = m.closeAsk(row, project, name, lead) }); why != "" {
		m.notice = "Not closed: " + why
	}
	return cmd
}

// closeAsk is the rest of ":close": the checks that read the agent's record,
// with the engine of the keys working on its project, then the question.
func (m *Model) closeAsk(row agentsview.Row, project, name string, lead bool) tea.Cmd {
	st, why := m.closeCheck(row.Key, project, name, lead, "")
	if why != "" {
		m.notice = why
		return nil
	}
	m.closing = st
	return nil
}

// closeCheck is every check of a single :close on the agent with this row
// key, run with the engine of the keys working on its project: the close it
// would start (its question up), or the refusal in the words the bottom line
// shows. A project's :close (close_project.go) runs the same checks for each
// of its agents.
func (m *Model) closeCheck(key, project, name string, lead bool, token string, workingToo ...bool) (closeState, string) {
	var rr *agentsview.RestartRow
	for _, x := range m.agents.RestartRows() {
		if x.Key == key {
			rr = &x
			break
		}
	}
	if rr == nil {
		return closeState{}, "That agent is not on the list any more"
	}
	// Right after a :restart the row may still be the process it replaced:
	// the close types into and checks the agent as it runs now.
	cur := m.tv.CurrentProcess(agentops.RestartRow(*rr))
	rr.Outside, rr.Pane, rr.PID, rr.ProcStart, rr.TmuxName, rr.SessionID = cur.Outside, cur.Pane, cur.PID, cur.ProcStart, cur.TmuxName, cur.SessionID
	k := programs.ByRuntime(rr.Runtime)
	if !k.Allows(programs.Close) {
		return closeState{}, "Not closed: " + name + ": " + k.Rule(programs.Close).Reason
	}
	if why := m.tv.BelowShellWhy(rr.Key); why != "" {
		return closeState{}, "Not closed: " + name + ": " + why
	}
	if k.IsCodex() && m.agents.OnStartupPrompt(rr.TmuxName) {
		return closeState{}, "Not closed: " + name + ": waiting on a startup question"
	}
	var record *tree.Node
	if rr.NodeRow {
		return closeState{}, "Not closed: " + name + ": " + closeAtRestWhy(rr.State)
	}
	if closesByWrapUp(k) {
		n, id, why := m.tv.RowConversation(rr.Key)
		if rest := closeRecordAtRest(n); rest != "" {
			why = rest
		}
		if why != "" {
			return closeState{}, "Not closed: " + name + ": " + why
		}
		record, rr.SessionID = n, id
	}
	claimKey := workspace.CloseKey(rr.ProjectID, agentSeriesName(*rr, m.askedNameOf(*rr)))
	pick, pickAt, entry, err := m.closePickFor(claimKey, rr.SessionID, token)
	if err != nil {
		return closeState{}, "Not closed: " + name + ": " + err.Error()
	}
	if pick == pickNone && entry.MaybeSent && entry.OldID == rr.SessionID {
		target, why := closeUsable(*rr, m.agents.OwnPane())
		if why != "" {
			return closeState{}, "Not closed: " + why
		}
		ritual := closeRitualOf(entry)
		ritual.setProgram(k)
		return closeState{phase: closeConfirm, forget: true, key: rr.Key, name: leadName(*rr), label: name, projectID: project,
			oldID: rr.SessionID, listID: rr.ListID, lead: lead, claimKey: claimKey, pickEntry: entry, ritual: ritual,
			target: target, pid: rr.PID, procStart: rr.ProcStart, askPane: rr.Pane}, ""
	}
	busy, atWork := pick == pickWait && (rr.State == "working" || rr.State == "needs-you"), false
	if why := m.tv.RestartRefusal(rr.Key); why == agentops.RestartWorking && slices.Contains(workingToo, true) && !busy {
		if why := m.tv.RestartRefusalOnceIdle(rr.Key); why != "" {
			return closeState{}, "Not closed: " + name + ": " + why
		}
		busy, atWork = true, true
	} else if why != "" && !busy {
		return closeState{}, "Not closed: " + name + ": " + why
	}
	if why := agentsview.ElsewhereWhy(rr.Elsewhere); why != "" && pick == pickNone {
		return closeState{}, "Not closed: " + name + ": " + why
	}
	own, dir, ok := m.tv.RestartOwn(rr.Key)
	if busy {
		own, dir, ok = !rr.Outside, rr.Cwd, rr.Cwd != ""
	}
	var outside *closeOutside
	switch {
	case ok && !own && rr.Outside:
		// An agent Arbor did not start: closed only when its whole launch can
		// be carried over to the new conversation (the :restart rules).
		l, why := m.agents.LaunchOf(rr.PID, rr.ProcStart)
		role := ""
		if why == "" && l.PromptFile != "" {
			if r, ok := m.agents.OwnPromptRole(rr.ProjectID, rr.TmuxName, l.PromptFile); ok {
				l.PromptFile, role = "", r
			}
		}
		var words []string
		if why == "" {
			words, why = l.FreshWords(m.userHome)
		}
		if why != "" {
			return closeState{}, "Not closed: " + name + ": " + common.CleanLine(why, 160)
		}
		outside = &closeOutside{launch: l, flags: tmuxdesk.JoinFlags(words), role: role}
	case !ok || !own || rr.Outside:
		return closeState{}, "Not closed: Arbor did not start " + name + ", so it can't start it again under the same name and identity"
	}
	var briefPath string
	if lead {
		briefPath = m.ws.BriefPath(rr.ProjectID)
	}
	ritual, known := closeRitualFor(k, k.IsClaudeCode() && closeCommandFound(m.userHome, dir), lead, briefPath)
	if !known {
		return closeState{}, "Not closed: " + name + ": " + k.Rule(programs.Close).Reason
	}
	if pick.pickUp() {
		ritual = closeRitualOf(entry)
		ritual.setProgram(k)
	} else if !ritual.command && utf8.RuneCountInString(ritual.text) > ritual.max() {
		if ritual.codex {
			return closeState{}, "Not closed: " + name + ": Arbor's wrap-up for it would be longer than " + k.Name + " shows as typed in its box, since its brief's path is so long; nothing was typed"
		}
		return closeState{}, "Not closed: " + name + ": Arbor's wrap-up for it would be longer than one paste may be, since its brief's path is so long; nothing was typed (a /close command of your own works instead)"
	}
	transcript := ""
	if ritual.codex && !ritual.agy && !ritual.oc && !ritual.gk && !ritual.muse {
		if transcript = closeCodexFile(m.userHome, rr.SessionID, dir); transcript == "" {
			return closeState{}, "Not closed: " + name + ": Arbor can't find Codex's file of its conversation " + rr.SessionID + " in " + common.CleanLine(dir, 60) + ", so it could not tell when the wrap-up is done; nothing was typed"
		}
	}
	target, why := closeUsable(*rr, m.agents.OwnPane())
	if why != "" {
		return closeState{}, "Not closed: " + why
	}
	if st, err := (autopilot.Store{Home: m.ws.Home()}).Load(); err != nil {
		return closeState{}, "Not closed: the autopilot's file can't be read, so Arbor can't tell whether a run owns " + name
	} else if st.Active() && (st.Target.Pane == target.Pane || workspace.SameAgentName(st.Target.Session, target.Session)) {
		return closeState{}, "Not closed: an autopilot run owns " + name + " (:autopilot off first)"
	}
	if m.closeSendFor(ritual) == nil {
		return closeState{}, "tmux can't be used from this window, so Arbor can't type into " + name
	}
	if snap := m.closeClaimsRead(); snap.err != nil {
		return closeState{}, "Not closed: " + name + ": " + m.closeUnreadWhy(snap.err) // it may be another window's agent: no guessing "free"
	} else if c, held := snap.claims[claimKey]; held && (token == "" || c.Token != token) { // token: a project's close claimed it already
		return closeState{}, "Not closed: " + name + " is being closed in another window" + closeClearsBy(c.Until)
	}
	n := record
	if n == nil {
		n = m.tv.ClaudeNodeFor(rr.ListID)
	}
	if n == nil {
		return closeState{}, "Not closed: Arbor has no record of " + name + " in " + m.keyStore().proj.Name
	}
	left := tracking.Left{}
	if outside == nil {
		left = m.closeLeftNow(&closeState{oldID: rr.SessionID, dir: dir}, n, name, m.closeModeOf(rr.SessionID, dir))
	}
	r := closeState{phase: closeConfirm, key: rr.Key, name: leadName(*rr), label: name, projectID: project, node: n.ID, left: left,
		dir: dir, oldID: rr.SessionID, listID: rr.ListID, target: target, lead: lead, claimKey: claimKey, outside: outside,
		pick: pick, pickOffset: pickAt, pickEntry: entry, pid: rr.PID, procStart: rr.ProcStart, askPane: rr.Pane,
		briefPath: briefPath, ritual: ritual, transcript: transcript, atWork: atWork}
	return r, ""
}

func (m *Model) closeModelSaid(r *closeState, n *tree.Node) string {
	r.left.Model, n.ModelWas = n.ModelWas, ""
	if it := m.closeItemOf(r); it != nil {
		it.left.Name, it.left.Model = r.shown(), r.left.Model
	}
	return tracking.Left{Model: r.left.Model}.Words()
}

// leftWhy is what was wrong with the shell a restart left in the agent's
// pane (tmuxdesk.Started.LeftWhy), "is busy" when it does not say.
func leftWhy(st tmuxdesk.Started) string {
	if st.LeftWhy != "" {
		return st.LeftWhy
	}
	return "is busy"
}

// shown is the agent's name for the owner: the list's, else its tmux name.
func (r *closeState) shown() string {
	if r.label != "" {
		return r.label
	}
	return common.CleanLine(r.name, 30)
}

// closePrompt is the question on the bottom line, "" when none is up.
func (m *Model) closePrompt() string {
	if m.quitAsk {
		return m.quitFitted(m.quitRows())
	}
	if m.closing.phase != closeConfirm {
		return ""
	}
	c := m.closing.ritual
	if m.closing.forget {
		after := "then :close it again"
		if c.command {
			after += "; a /close you type there is no longer picked up"
		}
		return m.closing.shown() + ": " + closeMaybeError{c}.Error() + ". y: it was not sent, so forget that (" + after + "); n or Esc leaves it as it is"
	}
	name := m.closing.shown()
	if m.askedYou(m.closing.key) {
		name += " (" + askedYouWords + ")"
	}
	if p := m.closing.picking; p != nil {
		return "Identity for " + m.closing.shown() + ": " + common.CleanLine(p.names[p.at], 40) + fmt.Sprintf(" (%d of %d)", p.at+1, len(p.names)) + ". j/k the next one, Enter takes it, Esc goes back"
	}
	asking, first := m.closing.left.NewlyAsking(), ""
	asking.Identity = m.closing.left.Identity
	left := asking.Words()
	if asking.Identity != "" {
		first, left = m.closing.shown()+" comes back"+left+" (i gives it another). ", ""
	}
	if m.closing.role != "" {
		left = " with the identity " + common.CleanLine(m.closing.role, 40) + left
	}
	switch m.closing.pick {
	case pickStop:
		return first + "Close " + name + "? " + c.Its() + " finished before Arbor quit: Arbor stops it and starts it again as a new conversation, without typing " + c.shown() + " again" + left + ". y/n"
	case pickWait:
		return first + "Close " + name + "? " + c.Its() + " from before Arbor quit has not finished: Arbor waits for it, then starts it again as a new conversation" + left + ". y/n"
	case pickStale:
		was, again := closeRitualOf(m.closing.pickEntry), ""
		if was.command == c.command {
			again = " again"
		}
		return first + "Close " + name + "? " + was.Its() + " from before Arbor quit finished, but it has worked since: Arbor runs " + c.shown() + again + ", then starts it again as a new conversation" + left + ". y/n"
	case pickNone:
	}
	return first + "Close " + name + "? It runs " + c.shown() + ", then starts again as a new conversation" + left + ". y/n"
}

const askedYouWords = "it asked you something"

// closeLine is the bottom line while a close runs, "" when none does.
func (m *Model) closeLine() string {
	if b := m.closeAll; b != nil && !b.confirm {
		return m.closeAllLine()
	}
	r := &m.closing
	name, what := r.shown(), r.ritual.shown()
	switch r.phase {
	case closeTyping:
		return "Closing " + name + ": typing " + what + "..."
	case closeWaiting:
		if !r.ownerSince.IsZero() {
			return "Closing " + name + ": " + what + " waits for you in " + name + "; Arbor waits too (the deadline does not run meanwhile) · " + m.closeWayOut("cancels")
		}
		if !r.seen {
			return "Closing " + name + ": waiting for " + what + " to start, until " + r.startBy.Local().Format("15:04") + " · " + m.closeWayOut("cancels")
		}
		return "Closing " + name + ": waiting for " + what + " to finish and " + name + " to be idle again, until " + r.until.Local().Format("15:04") + " · " + m.closeWayOut("cancels")
	case closeStopping, closeStarting:
		return "Closing " + name + ": starting it again as a new conversation..."
	case closeGreeting:
		return "Closing " + name + ": waiting for its new conversation's input box to type the first message"
	case closeNone, closeConfirm:
	}
	return ""
}

// closeKey takes the keys a close asks for: every key while the question is
// up (y goes on, i picks an identity, any other key is no), and Esc while it waits for /close.
// The bool is true when the key was used.
func (m *Model) closeKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	if m.quitAsk { // q while closes are under way (close_quit.go)
		return m.quitAnswer(msg), true
	}
	switch m.closing.phase {
	case closeConfirm:
		if m.closing.picking != nil {
			switch msg.String() {
			case "enter", "y":
				m.closePicked(&m.closing)
			case "esc", "n", "q":
				m.closing.picking = nil
			default:
				m.closing.picking.move(msg.String())
			}
			return nil, true
		}
		if msg.String() == "i" && !m.closing.forget {
			m.closePickIdentity(&m.closing)
			return nil, true
		}
		if msg.String() == "y" {
			if m.closing.forget {
				return m.closeForget(&m.closing), true
			}
			if why := m.closeChangedWhy(&m.closing); why != "" {
				name := m.closing.shown()
				release := m.closeClear(&m.closing)
				m.notice = "Not closed: " + name + " changed since the question (" + why + "); nothing was typed or stopped: :close it again to see where it stands"
				return release, true
			}
			return m.closeType(&m.closing), true
		}
		release := m.closeClear(&m.closing)
		m.notice = "Not closed"
		return release, true
	case closeTyping, closeWaiting:
		if msg.String() == "esc" && m.closeEscFree() {
			return m.closeCancel(), true
		}
	case closeNone:
		// A project's close while it runs: Esc stops starting more.
		if b := m.closeAll; b != nil && !b.confirm && !b.stopped && msg.String() == "esc" && m.closeEscFree() {
			return m.closeAllStop(), true
		}
	case closeStopping, closeStarting, closeGreeting:
	}
	return nil, false
}

var keepsEsc = boxesAndPanels.without(holdPipeline, holdFoldPane)

// closeEscFree reports whether Esc has nothing else to close: no panel, key
// list, picker, palette or other typed line, reply box, question or diff is
// open (each of those keeps its Esc). :close off always cancels.
func (m *Model) closeEscFree() bool {
	return !m.one.record && !m.anyHolds(keepsEsc) && !m.closeBehindPage()
}

func (m *Model) closeBehindPage() bool { return m.closing.far && m.one.overlay != ovNone }

func (m *Model) closeUnderWay() bool { return m.closing.phase != closeNone || m.closeAll != nil }

func closeOff(arg string) bool { return strings.EqualFold(strings.TrimSpace(arg), "off") }

func (m *Model) closeWayOut(does string) string {
	switch {
	case m.helpOpen:
		return "once the key list is closed, :close off " + does
	case m.closeEscFree():
		return "Esc or :close off " + does
	}
	return ":close off " + does
}

// closeCancel is Esc and :close off: before the stop nothing is restarted
// (a /close already typed runs on in the agent); once the stop runs it is
// too late.
func (m *Model) closeCancel() tea.Cmd {
	r := &m.closing
	name := r.shown()
	var release tea.Cmd
	switch r.phase {
	case closeNone:
		if m.closeAll != nil {
			return m.closeAllStop()
		}
		m.notice = "No close is under way"
	case closeConfirm, closeTyping, closeWaiting:
		if r.phase != closeConfirm {
			_ = m.closeLog(r, "Close of "+common.Quoted(r.shown())+" cancelled; nothing was restarted")
		}
		release = m.closeClear(r)
		m.notice = "Close of " + name + " cancelled; nothing was restarted"
	case closeStopping, closeStarting:
		m.notice = "Too late to cancel: " + name + " is being started again"
	case closeGreeting:
		release = m.closeClear(r)
		m.notice = "Arbor will not type " + name + "'s first message; tell it to read its brief"
	}
	return release
}

// closeType is y: claim the agent, then type the wrap-up (closeRitual)
// through the checked path, in a command. Both run under the typing lock
// every window holds while it checks claims and types (the stale-brief
// nudge, an autopilot start), so nothing comes between the check and the
// typing. Esc or :close
// off stops the command before Enter; a claim it wrote after a cancel is
// given back by the command itself.
func (m *Model) closeType(r *closeState) tea.Cmd {
	if m.closeSendFor(r.ritual) == nil {
		release := m.closeClear(r)
		m.notice = "tmux can't be used from this window, so nothing was typed"
		return release
	}
	r.phase = closeTyping
	if r.token == "" { // a project's close hands its claim's token on
		r.token = newCloseToken()
	}
	r.claimUntil = time.Now().Add(closeClaimFor())
	if !r.ritual.codex {
		r.transcript = closeTranscript(m.userHome, r.dir, r.oldID)
	}
	r.typeBy = m.oneNow().Add(closeTypeWait)
	return m.closeTypeTry(r)
}

// closeTypeTry is one try at the typing of closeType. When the typing lock
// stays taken (another window types, or another close of this window: a
// project's close starts several at once) the close keeps waiting and tries
// again a little later (closeTypedMsg.lockBusy), until typeBy.
func (m *Model) closeTypeTry(r *closeState) tea.Cmd {
	send, text := m.closeSendFor(r.ritual), r.ritual.text
	if send == nil {
		release := m.closeClear(r)
		m.notice = "tmux can't be used from this window, so nothing was typed"
		return release
	}
	r.busy = true
	r.claimUntil = time.Now().Add(closeClaimFor()) // each try claims for a whole lease
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	target, ws, key, token, until, name, transcript := r.target, m.ws, r.claimKey, r.token, r.claimUntil, r.shown(), r.transcript
	mustHold, lost := r.handed, m.closeLostCheck()
	pick, pickAt, pickWas, entry := r.pick, r.pickOffset, r.pickEntry, workspace.CloseJournalEntry{Token: r.token, Project: r.projectID, Node: r.node, Name: r.name, Label: r.label, Dir: r.dir,
		OldID: r.oldID, Transcript: r.transcript, Stage: workspace.CloseTyping, Lead: r.lead, Outside: r.outside != nil, WrapUp: !r.ritual.command, At: time.Now()}
	if pick.pickUp() {
		entry.Offset, entry.Stage, entry.At = pickWas.Offset, workspace.CloseWaiting, pickWas.At
	}
	return func() tea.Msg {
		msg := closeTypedMsg{token: token, name: name}
		lock, err := ws.TypingLock(typingLockWait)
		if err != nil {
			// Nothing was claimed or typed yet: when the lock is only busy
			// (another close or window types), the close tries again.
			msg.err, msg.lockBusy = err, workspace.IsTypingBusy(err)
			return msg
		}
		defer lock.Release()
		if msg.err = ctx.Err(); msg.err != nil {
			return msg // cancelled before the claim
		}
		if !pick.pickUp() {
			if msg.err = ws.CanNoteStart(); msg.err != nil {
				return msg
			}
		}
		if mustHold && lost(key, token) { // a claim held since y, lost meanwhile: nothing is typed
			msg.err = errClaimLost
			return msg
		}
		// The agent is claimed for this close, in every window, before
		// anything is typed; an autopilot run that owns it by now wins.
		if msg.err = ws.ClaimClose(key, workspace.CloseClaim{Token: token, Session: target.Session, Pane: target.Pane, Until: until}, time.Now()); msg.err != nil {
			return msg
		}
		sending := false
		defer func() {
			if ctx.Err() != nil { // cancelled meanwhile: the window let go of this close, so its claim goes back here
				if pick.pickUp() {
					_ = ws.UpdateCloseJournal(key, token, func(e *workspace.CloseJournalEntry) { e.Told = true })
				} else if !sending {
					_ = ws.DropCloseJournal(key, token)
				}
				_ = releaseClaim(ws, key, token) // one that still fails runs out by itself (until)
			}
		}()
		if msg.err = ctx.Err(); msg.err != nil {
			return msg
		}
		if autopilotOwnsAgent(ws, target.Session, target.Pane) {
			msg.err = errAutopilotOwns
			return msg
		}
		if !pick.pickUp() {
			msg.err = closeTypeGuard(ws, key, token, target.SessionID)
		} else {
			msg.err = closePickStill(ws, key, target.SessionID, pickWas, pick)
		}
		if msg.err != nil {
			return msg
		}
		msg.offset = fileSize(transcript)
		if pick.pickUp() {
			msg.offset = pickAt
		} else {
			entry.Offset = msg.offset
		}
		if err := ws.PutCloseJournal(key, entry); err != nil {
			msg.err = errors.New("Arbor could not note the close in its home: " + err.Error())
			return msg
		}
		if pick.pickUp() {
			return msg
		}
		sendCtx, cancelSend := context.WithTimeout(ctx, 30*time.Second)
		defer cancelSend()
		sending = true
		msg.err = send(sendCtx, target, text)
		msg.atWork = closeAtWorkErr(msg.err) && ws.DropCloseJournal(key, token) == nil
		return msg
	}
}

// closeTokens numbers the closes of this process: two closes started in the
// same instant (a project's close starts several in one go) never share a
// token.
var closeTokens atomic.Uint64

// newCloseToken is a close's token: this process, the time, and the close's
// number.
func newCloseToken() string {
	return strconv.Itoa(os.Getpid()) + "-" + strconv.FormatInt(time.Now().UnixNano(), 36) + "-" + strconv.FormatUint(closeTokens.Add(1), 36)
}

// fileSize is a file's size, 0 when it can't be read.
func fileSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}

// closeSend is the checked path for "/close": the lead sender's (leadSend)
// command path (autopilotSender.SendCommand, tmuxdesk.Desk.SlashCommand),
// which types only a command of tmuxdesk's fixed list. nil without a desk
// that may type. Tests put their own in leadSendFn.
func (m *Model) closeSend() func(ctx context.Context, t autopilot.Target, command string) error {
	if m.leadSendFn != nil {
		return m.leadSendFn
	}
	if m.leadSend() == nil || m.autopilot.sender == nil {
		return nil
	}
	return m.autopilot.sender.SendCommand
}

// closeSendFor is the checked path for what the close types: closeSend for
// the owner's /close, leadSend (one paste, then Enter) for Arbor's wrap-up.
// nil without a desk that may type.
func (m *Model) closeSendFor(c closeRitual) func(ctx context.Context, t autopilot.Target, text string) error {
	if c.agy {
		return m.closeAgySend()
	}
	if c.muse {
		return m.closeMuseSend()
	}
	if c.oc {
		return m.closeOpenCodeSend()
	}
	if c.gk {
		return m.closeGrokSend()
	}
	if c.codex {
		return m.closeCodexSend()
	}
	if c.command {
		return m.closeSend()
	}
	return m.leadSend()
}

// errAutopilotOwns means an autopilot run owns the agent now.
var errAutopilotOwns = errors.New("an autopilot run owns it now (:autopilot off first)")

// errCloseRan means a close that a quit cut short has already typed into
// this conversation; closeRanError names what it typed.
var errCloseRan error = closeRanError{closeRitual{text: CloseText, command: true}}

type closeRanError struct{ c closeRitual }

func (e closeRanError) Error() string {
	return e.c.its() + " from before Arbor quit has run there, so Arbor does not type it again (:close it again to pick that close up)"
}

func (e closeRanError) Is(target error) bool { return target == errCloseRan }

// closeUpdate takes the close's messages, each in the close it belongs to (by
// its token; a single :close or one agent of a project's close), then lets a
// project's close move on. The bool is false for any other message.
func (m *Model) closeUpdate(msg tea.Msg) (tea.Cmd, bool) {
	r := m.closeOfMsg(msg)
	var cmd tea.Cmd
	used := false
	cmd = m.closeOn(r, func() tea.Cmd {
		var c tea.Cmd
		c, used = m.closeUpdateOne(r, msg)
		return c
	})
	if !used {
		return nil, false
	}
	return closeCmds(cmd, m.closeAllStep()), true
}

// closeUpdateOne is closeUpdate for the close r (a blank one when the
// message belongs to no close under way: every step below then sees a token
// that is not its own and does nothing).
func (m *Model) closeUpdateOne(r *closeState, msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case leadKeepMsg:
		m.handleLeadKeep(msg)
		return nil, true
	case closeLeftMsg:
		m.closeLeftTake(msg)
		return nil, true
	case closeCutMsg:
		return m.closeCutTake(msg), true
	case closeForgotMsg:
		return m.closeForgot(msg), true
	case closeTypedMsg:
		if msg.token != r.token || r.phase != closeTyping {
			// A close that ended meanwhile (cancelled): its command gave its
			// claim back. Only "/close" left in a box is still worth a word.
			if r.phase == closeNone && (errors.Is(msg.err, errCommandLeft) || errors.Is(msg.err, errCommandMenuLeft)) {
				name := common.CleanLine(msg.name, 30)
				m.notice = closeLeftWhy(name, "/close", msg.err, "/close was left in "+name+"'s input box without Enter; clear the box (or send it yourself)")
			}
			return nil, true
		}
		r.busy = false
		name, what := r.shown(), r.ritual.shown()
		if msg.lockBusy && m.oneNow().Before(r.typeBy) {
			// Another close (or window) is typing: wait for it and try again.
			r.cancel = nil
			r.gen++
			return closeTimer(closeTypeRetry, closeTimeoutMsg{token: r.token, gen: r.gen}), true
		}
		switch {
		case errors.Is(msg.err, workspace.ErrCloseClaimed):
			r.token = "" // the claim is the other window's
			ends := m.closeClaimEnds(r.claimKey)
			release := m.closeClear(r)
			m.notice = "Not closed: " + name + " is being closed in another window" + ends
			return release, true
		case errors.Is(msg.err, errClaimLost):
			return m.closeTakenOver(r, "typing "+what), true
		case workspace.CantNoteStart(msg.err):
			release := m.closeClear(r)
			m.notice = "Not closed: " + name + ": " + msg.err.Error() + ", so nothing was typed"
			return release, true
		case errors.Is(msg.err, errAutopilotOwns):
			release := m.closeClear(r)
			m.notice = "Not closed: " + name + ": " + msg.err.Error() + "; nothing was typed"
			return release, true
		case errors.Is(msg.err, errCloseRan), errors.Is(msg.err, errCloseMaybe), errors.Is(msg.err, errCloseChanged), errors.As(msg.err, new(closeJournalErr)):
			release := m.closeClear(r)
			m.notice = "Not closed: " + name + ": " + msg.err.Error()
			return release, true
		case errors.Is(msg.err, errCommandMenuLeft):
			_ = m.closeLog(r, "Close of "+common.Quoted(r.shown())+" stopped: Claude's command menu did not put /close first; /close was left in its box without Enter")
			release := m.closeClear(r)
			m.notice = "Not closed: Claude's command menu in " + name + " does not put /close first, so Arbor did not press Enter; /close is left in its input box: clear it (is /close a command there?)"
			return release, true
		case errors.Is(msg.err, errCommandLeft):
			_ = m.closeLog(r, "Close of "+common.Quoted(r.shown())+" stopped: "+closeLeftWhy("the agent", "/close", msg.err, "/close was left in its box without Enter"))
			release := m.closeClear(r)
			m.notice = "Not closed: /close was left in " + name + "'s input box without Enter (the screen changed after it went in); send it yourself or clear the box. Arbor restarts nothing"
			if why := closeLeftWhy(name, "/close", msg.err, ""); why != "" {
				why += ". Arbor restarts nothing"
				m.notice = "Not closed: " + why
			}
			return release, true
		case errors.Is(msg.err, tmuxdesk.ErrPaneEnded):
			ended := "ended while " + what + " went in, and its pane is gone: nothing is running there"
			_ = m.closeLog(r, "Close of "+common.Quoted(r.shown())+" stopped: the agent "+ended)
			r.maybeSent = true
			release := m.closeClear(r)
			m.notice = "Not closed: " + name + ": the agent " + ended + "; " + closeStartsNew
			return release, true
		case errors.Is(msg.err, autopilot.ErrMaybeSent) && closePastedUnseen(msg.err):
			went := r.ritual.went()
			_ = m.closeLog(r, "Close of "+common.Quoted(r.shown())+" stopped: "+closeLeftWhy("the agent", what, msg.err, what+" was "+went+", but Arbor could not see it in its box, so Enter was not pressed"))
			r.maybeSent = true
			release := m.closeClear(r)
			m.notice = "Not closed: " + what + " was " + went + " into " + name + "'s input box, but Arbor could not see it there, so it did not press Enter. Look at " + name + "'s pane (send it yourself or clear the box) before you close it again; Arbor restarts nothing"
			if why := closeLeftWhy(name, what, msg.err, ""); why != "" {
				why += ". Arbor restarts nothing"
				m.notice = "Not closed: " + why
			}
			return release, true
		case errors.Is(msg.err, autopilot.ErrMaybeSent):
			_ = m.closeLog(r, "Close of "+common.Quoted(r.shown())+" stopped: "+what+" may have been typed, and "+closeMaybeWhy(msg.err))
			r.maybeSent = true
			release := m.closeClear(r)
			m.notice = "Not closed: " + what + " may have been typed into " + name + ", and " + closeMaybeWhy(msg.err) + ". Look at " + name + "'s pane before you close it again; Arbor types nothing more and restarts nothing"
			return release, true
		case !r.ritual.command && errors.Is(msg.err, errPasteLeft) && !errors.Is(msg.err, errBoxHeld):
			_ = m.closeLog(r, "Close of "+common.Quoted(r.shown())+" stopped: "+what+" was left in its box without Enter")
			release := m.closeClear(r)
			m.notice = "Not closed: " + what + " was left in " + name + "'s input box without Enter (the screen changed after it went in); send it yourself or clear the box. Arbor restarts nothing"
			return release, true
		case msg.lockBusy && !time.Now().Before(r.claimUntil):
			// The try began under a lock lasting till claimUntil, and the
			// message comes after it: Arbor was not running meanwhile.
			release := m.closeClear(r)
			m.notice = "Not closed: " + name + ": " + closeRanOutWhy() + " before " + what + " was typed; nothing was typed, try again"
			return release, true
		case msg.atWork && m.closeTurnAgain(r):
			return nil, true
		case msg.err != nil:
			if it := m.closeItemOf(r); it != nil && closeBoxHeldErr(msg.err) {
				it.boxText = true
			}
			release := m.closeClear(r)
			if why := agentsview.ElsewhereWhy(msg.err); why != "" {
				m.notice = "Not closed: " + name + ": " + why
				return release, true
			}
			why := common.CleanLine(msg.err.Error(), 120)
			if closeNeverSettles(why) {
				m.notice = "Not closed: " + name + ": " + why
				return release, true
			}
			m.notice = "Not closed: Arbor typed nothing into " + name + " (" + why + "); try again when it is idle with an empty box"
			if strings.Contains(why, tmuxdesk.OpenCodeTooNarrow) {
				m.notice += " in a wider pane"
			}
			return release, true
		}
		m.keeper().hold(r.claimKey, workspace.CloseClaim{Token: r.token, Session: r.target.Session, Pane: r.target.Pane, Until: r.claimUntil})
		if r.pick.pickUp() {
			return m.closePickedUp(r), true
		}
		now := m.oneNow()
		r.offset, r.readSize, r.prose, r.cancel = msg.offset, -1, false, nil
		r.phase, r.seen, r.ownerSince = closeWaiting, false, time.Time{}
		r.startBy, r.until, r.lastSeen = now.Add(closeSeenWait), now.Add(closeWait), now
		r.gen++
		_ = m.closeLog(r, "Close of "+common.Quoted(r.shown())+": typed "+what)
		m.notice = "Typed " + what + " into " + name + "; Arbor starts it again as a new conversation once " + what + " is done and it is idle (" + m.closeWayOut("cancels") + ")"
		r.said = m.notice
		return closeTimer(closeSeenWait, closeTimeoutMsg{token: r.token, gen: r.gen}), true
	case closeAllClaimedMsg:
		return m.closeAllClaimed(msg), true
	case closeReleaseFailedMsg:
		m.notice = "Could not give back the close claim on " + common.CleanLine(msg.name, 30) + " (" + common.CleanLine(msg.err.Error(), 100) +
			"); it clears by itself when it expires at " + msg.until.Local().Format("15:04")
		return nil, true
	case closeRenewedMsg:
		if msg.token != r.token || r.token == "" {
			return nil, true
		}
		r.renewing = false
		if r.cancel != nil {
			r.cancel() // the renewal is done; nothing else of the close uses it now
			r.cancel = nil
		}
		switch {
		case msg.err == nil:
			r.claimUntil = msg.until
			session, pane := r.claimHolds()
			m.keeper().hold(r.claimKey, workspace.CloseClaim{Token: r.token, Session: session, Pane: pane, Until: msg.until})
		case errors.Is(msg.err, workspace.ErrCloseClaimed):
			m.keeper().markLost(r.claimKey, r.token) // the close stops at its next look
		}
		return nil, true
	case closeTimeoutMsg:
		if msg.gen != r.gen {
			return nil, true
		}
		switch r.phase {
		case closeWaiting:
			if expired, release := m.closeExpired(r, true); expired {
				return release, true
			}
			return closeTimer(m.closeNextCheck(r), closeTimeoutMsg{token: r.token, gen: r.gen}), true
		case closeGreeting:
			return m.closeTimedOut(r, ""), true
		case closeTyping:
			if !r.busy { // the pause after a try that found the typing lock taken
				return m.closeTypeTry(r), true
			}
		case closeNone, closeConfirm, closeStopping, closeStarting:
		}
		return nil, true
	case closeSummaryMsg:
		if msg.token != r.token || r.phase != closeWaiting {
			return nil, true
		}
		r.busy = false
		r.seen = r.seen || msg.done
		if msg.done && m.closeHeldUp(r) {
			return nil, true
		}
		r.readSize = msg.size
		if msg.done {
			r.ending = msg.said
			return m.closeStopNow(r), true
		}
		if r.seen && !r.prose {
			// Idle on something else than the summary: /close asked a
			// question in plain words and waits for the owner.
			r.prose = true
			if r.ownerSince.IsZero() {
				r.ownerSince = m.oneNow()
			}
			m.closeShowWait(r)
		}
		return nil, true
	case closeStoppedMsg:
		cmd, _ := m.tv.Update(msg.inner)
		if msg.token != r.token {
			return cmd, true
		}
		return tea.Batch(cmd, m.closeStopped(r)), true
	case closeStartedMsg:
		if msg.token != r.token {
			return nil, true
		}
		return m.closeStarted(r, msg), true
	case closeWatchedMsg:
		return m.closeWatched(r, msg), true
	case closeGreetedMsg:
		if msg.token != r.token || r.phase != closeGreeting {
			return nil, true
		}
		r.busy = false
		name := r.shown()
		switch {
		case msg.lost:
			return m.closeTakenOver(r, "typing its first message"), true
		case msg.owned:
			_ = m.closeLog(r, "Close of "+common.Quoted(r.shown())+": an autopilot run owns the new conversation, so its first message was not typed")
			release := m.closeClear(r)
			m.notice = "Closed " + name + ", but an autopilot run owns it now, so Arbor did not type its first message"
			return release, true
		case msg.spoken || errors.Is(msg.err, errInputNotEmpty):
			path := r.briefPath // closeClear forgets it
			release := m.closeClear(r)
			m.notice = "Closed " + name + "; you have talked to it already, so Arbor did not type its first message: " + closeBriefHint(path)
			return release, true
		}
		if msg.err != nil {
			r.lastTry = m.oneNow()
			if errors.Is(msg.err, errPasteLeft) && !r.saidLeft {
				r.saidLeft = true
				m.notice = closeLeftWhy(name, "Arbor's first message", msg.err, "Arbor's first message for "+name+" was left in its input box without Enter; send it yourself or clear the box")
			}
			return nil, true
		}
		_ = m.closeLog(r, "Close of "+common.Quoted(r.shown())+": its first message was typed")
		said := tracking.Left{Model: r.left.Model}.Words()
		release := m.closeClear(r)
		m.notice = "Closed " + name + ": it starts again from its brief" + said
		return release, true
	}
	return nil, false
}

// closeExpired ends the wait for /close when one of its deadlines has run
// out, and reports whether it did. byTimer: the timer asks, so a wait that
// needs the owner but has not been listed for closeWait (polls fail) ends
// too.
func (m *Model) closeExpired(r *closeState, byTimer bool) (bool, tea.Cmd) {
	now := m.oneNow()
	switch {
	case !r.seen && now.After(r.startBy):
		return true, m.closeTimedOut(r, "unseen")
	case r.ownerSince.IsZero() && now.After(r.until) && r.ritual.oc:
		return true, m.closeTimedOut(r, "oc")
	case r.ownerSince.IsZero() && now.After(r.until) && r.ritual.gk:
		return true, m.closeTimedOut(r, "gk")
	case r.ownerSince.IsZero() && now.After(r.until):
		return true, m.closeTimedOut(r, "")
	case byTimer && !r.ownerSince.IsZero() && now.Sub(r.lastSeen) > closeWait:
		return true, m.closeTimedOut(r, "unlisted")
	}
	return false, nil
}

// closeNextCheck is when the wait's timer should look again: at the nearest
// deadline that runs (at least a second from now).
func (m *Model) closeNextCheck(r *closeState) time.Duration {
	now := m.oneNow()
	next := r.lastSeen.Add(closeWait + time.Second) // needing the owner, with no poll since
	if r.ownerSince.IsZero() {
		next = r.until.Add(time.Second)
	}
	if !r.seen && r.startBy.Add(time.Second).Before(next) {
		next = r.startBy.Add(time.Second)
	}
	return max(next.Sub(now), time.Second)
}

// closeRow is the agent's row now, as :restart lists it.
// When the key is gone (asked right after a :restart, the row was the
// process it replaced; the poll lists the new one under a new key), the row
// is the one the agent's record is bound to now (the tracking rule), and
// the close follows its key from then on.
func (m *Model) closeRow(r *closeState) (agentsview.RestartRow, bool) {
	rows := m.agents.RestartRows()
	for _, x := range rows {
		if x.Key == r.key {
			return x, true
		}
	}
	if r.node != "" {
		for _, x := range rows {
			if n := m.trackedNode(r.projectID, x.ListID); x.ListID != "" && n != nil && n.ID == r.node {
				r.key, r.listID = x.Key, x.ListID
				return x, true
			}
		}
	}
	return agentsview.RestartRow{}, false
}

func (m *Model) closeUnread(r *closeState) bool {
	row, ok := m.closeRow(r)
	return ok && row.Unread
}

func (m *Model) closeHeldUp(r *closeState) bool {
	if m.agents.StartBusy() {
		m.notice = "Closing " + r.shown() + ": " + r.ritual.shown() + " is done; it is stopped once the agent that is starting now has started"
		r.said = m.notice
		return true
	}
	return m.closeUnread(r)
}

// closeAuto lets a poll move a close on (closePollTick). Tests that drive the
// steps one by one turn it off and call closeAfterPoll.
var closeAuto = true

// closePollTick is closeAfterPoll after a successful agents poll.
func (m *Model) closePollTick() tea.Cmd {
	look := closeCmds(m.closeCutLook(), m.closeLeftLook())
	if !closeAuto {
		return look
	}
	return closeCmds(look, m.closeAfterPoll())
}

// closeAfterPoll runs after every successful agents poll: the waits look
// again (the agent working on /close, needing the owner, idle again; the
// new conversation's box).
func (m *Model) closeAfterPoll() tea.Cmd {
	var cmds []tea.Cmd
	for _, r := range m.closeRuns() {
		cmds = append(cmds, m.closeOn(r, func() tea.Cmd { return m.closeAfterPollOne(r) }))
	}
	return closeCmds(append(cmds, m.closeAllStep())...)
}

// closeAfterFailedList is closeAfterPoll after a poll whose Claude Code list
// failed: only the closes of Codex agents, whose states that poll read from
// their screens, move on, and a project's close with them. A Claude agent's
// close waits for a list that worked.
func (m *Model) closeAfterFailedList() tea.Cmd {
	if !closeAuto {
		return nil
	}
	var cmds []tea.Cmd
	for _, r := range m.closeRuns() {
		if r.ritual.codex {
			cmds = append(cmds, m.closeOn(r, func() tea.Cmd { return m.closeAfterPollOne(r) }))
		}
	}
	return closeCmds(append(cmds, m.closeAllStep())...)
}

// closeAfterPollOne is closeAfterPoll for one close under way.
func (m *Model) closeAfterPollOne(r *closeState) tea.Cmd {
	now := m.oneNow()
	name := r.shown()
	if r.phase != closeTyping && r.phase != closeConfirm && m.keeper().isLost(r.token) {
		return m.closeTakenOver(r, "its next step") // the keeper found its claim taken or run out
	}
	switch r.phase {
	case closeWaiting:
		if r.busy {
			return nil
		}
		row, listed := m.closeRow(r)
		idle := listed && row.State == "idle" && row.NotIdle == "" && !row.Unread && row.LiveWorkers == 0 && !row.Startup
		if r.ritual.oc || r.ritual.gk {
			idle = listed && (row.State == "idle" || row.State == "") && row.NotIdle == "" && !row.Unread && row.LiveWorkers == 0 && !row.Startup
		}
		if listed {
			r.lastSeen = now
			switch row.State {
			case "working":
				r.seen, r.prose = true, false // at work again (the owner answered)
			case "needs-you":
				r.seen = true
				if r.ownerSince.IsZero() {
					r.ownerSince = now
				}
				m.closeShowWait(r)
			}
			if owner := row.State == "needs-you" || (r.prose && (idle || row.State == "idle" || row.Unread)); !owner && !r.ownerSince.IsZero() {
				// The owner answered: the time it waited for them does not count.
				r.until = r.until.Add(now.Sub(r.ownerSince))
				r.ownerSince = time.Time{}
			}
		}
		if expired, release := m.closeExpired(r, false); expired {
			return release
		}
		renew := m.closeRenewClaim(r)
		if !idle {
			return renew
		}
		// Idle: done only when the last message since "/close" is its
		// closing summary (a question asked in plain words also ends idle).
		r.busy = true
		if r.ritual.agy {
			return tea.Batch(renew, m.closeAgySummaryCmd(r))
		}
		if r.ritual.muse {
			return tea.Batch(renew, m.closeMuseSummaryCmd(r))
		}
		if r.ritual.oc {
			return tea.Batch(renew, m.closeOpenCodeSummaryCmd(r))
		}
		if r.ritual.gk {
			return tea.Batch(renew, m.closeGrokSummaryCmd(r))
		}
		path, offset, last, token, project := r.transcript, r.offset, r.readSize, r.token, r.projectID
		return tea.Batch(renew, func() tea.Msg {
			size, done := closeSummaryIn(path, offset, last)
			msg := closeSummaryMsg{token: token, project: project, size: size, done: done}
			if done {
				msg.said = closeEndingIn(path, offset)
			}
			return msg
		})
	case closeGreeting:
		if now.After(r.until) {
			return m.closeTimedOut(r, "")
		}
		renew := m.closeRenewClaim(r)
		if r.busy || (!r.lastTry.IsZero() && now.Sub(r.lastTry) < closeRetry) {
			return renew
		}
		var target autopilot.Target
		found, sessionID := false, ""
		for _, x := range m.agents.RestartRows() {
			if x.TmuxName != r.newName || x.Pane != r.newPane {
				continue
			}
			if x.State == "working" || x.State == "needs-you" {
				// The owner talked to it already (or it is busy with something
				// of its own): the first message would land in the middle.
				path := r.briefPath
				release := m.closeClear(r)
				m.notice = "Closed " + name + "; it is busy already, so Arbor did not type its first message: " + closeBriefHint(path)
				return tea.Batch(renew, release)
			}
			if t, why := autopilotUsable(x, m.agents.OwnPane()); why == "" && x.State == "idle" && !m.agents.Inner().TokensWait[x.Key] && !m.askedYou(x.Key) {
				target, found, sessionID = t, true, x.SessionID
			}
		}
		send := m.leadSend()
		if !found || send == nil {
			return renew
		}
		r.busy = true
		text := CloseFirstText(r.briefPath, r.decisions, closeTranscript(m.userHome, r.dir, r.oldID))
		first := r.first
		ws, newTranscript, token, key, lost := m.ws, closeTranscript(m.userHome, r.dir, sessionID), r.token, r.claimKey, m.closeLostCheck()
		return tea.Batch(renew, func() tea.Msg {
			// Right before typing: the claim is still this window's, no
			// autopilot run owns it, and nobody has written to the new
			// conversation yet.
			if lost(key, token) {
				return closeGreetedMsg{token: token, lost: true}
			}
			if autopilotOwnsAgent(ws, target.Session, target.Pane) {
				return closeGreetedMsg{token: token, owned: true}
			}
			if sessionID != "" && transcriptHasUserTurn(newTranscript) {
				return closeGreetedMsg{token: token, spoken: true}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			return closeGreetedMsg{token: token, err: send(first.Before(ctx), target, text)}
		})
	case closeStopping, closeStarting:
		return m.closeRenewClaim(r) // the claim holds through the stop and the start too
	case closeNone, closeConfirm, closeTyping:
	}
	return nil
}

// closeShowWait clears the close's own notice once the agent waits for the
// owner, so the bottom line shows "/close waits for you" (a notice is drawn
// in its place); any other notice stays.
func (m *Model) closeShowWait(r *closeState) {
	if r.said != "" && m.notice == r.said {
		m.notice = ""
	}
}

// closeRenewClaim writes the claim again at once when the claim file no
// longer holds it before its end (a damaged file was moved aside, in this
// window or another), or when a lead started again needs its claim to name
// its new pane, in a command (the claim file's lock may be held by another
// window). The keeper renews it every closeKeepEvery otherwise. A close that
// ends meanwhile cancels it, and a claim it wrote after that is given back by
// the command itself, as the typing command does.
func (m *Model) closeRenewClaim(r *closeState) tea.Cmd {
	if r.token == "" || r.renewing || !m.closeClaimDue(r) {
		return nil
	}
	r.renewing = true
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	ws, key, token, until := m.ws, r.claimKey, r.token, time.Now().Add(closeClaimFor())
	session, pane := r.claimHolds()
	claim := workspace.CloseClaim{Token: token, Session: session, Pane: pane, Until: until}
	name, k := r.shown(), m.keeper()
	return func() tea.Msg {
		err := ws.ClaimClose(key, claim, time.Now())
		if err == nil && ctx.Err() != nil { // the close ended meanwhile: its claim goes back here
			if rerr := releaseClaim(ws, key, token); rerr != nil {
				k.giveBackFailed(token)
				return closeReleaseFailedMsg{name: name, until: until, err: rerr}
			}
		}
		return closeRenewedMsg{token: token, until: until, err: err}
	}
}

// closeClaimDue reports whether the claim is to be written again at once
// (the keeper renews it otherwise, close_keeper.go): the claim file does not
// hold it before its end (a damaged file was moved aside; or can't be read:
// the write moves a damaged file aside), or it still names a lead's old pane.
// A claim another window holds, or one that ran out, is not written again:
// it is lost (closeClaimLost).
func (m *Model) closeClaimDue(r *closeState) bool {
	if m.closeClaimLost(r) {
		return false
	}
	claims, err := m.ws.CloseClaims(time.Now())
	if err != nil {
		return true
	}
	c, held := claims[r.claimKey]
	session, pane := r.claimHolds()
	return !held || c.Pane != pane || c.Session != session // a lead started again: its claim names its new pane
}

// claimHolds is the tmux session and pane the close's claim names: the
// agent's, or, once a lead was started again, its new conversation's (so
// other windows see the claim on the agent as it runs now).
func (r *closeState) claimHolds() (session, pane string) {
	if r.newPane != "" {
		if r.newName != "" {
			return r.newName, r.newPane
		}
		return r.target.Session, r.newPane
	}
	return r.target.Session, r.target.Pane
}

// closeStopNow stops the agent the way :restart stops one. A refusal ends the
// close with :restart's reason; nothing was stopped.
func (m *Model) closeStopNow(r *closeState) tea.Cmd {
	if m.closeClaimLost(r) {
		return m.closeTakenOver(r, "the stop")
	}
	if autopilotOwnsAgent(m.ws, r.target.Session, r.target.Pane) {
		_ = m.closeLog(r, "Close of "+common.Quoted(r.shown())+" stopped: an autopilot run owns it now; nothing was restarted")
		name := r.shown()
		release := m.closeClear(r)
		m.notice = "Close of " + name + " stopped: an autopilot run owns it now; nothing was restarted"
		return release
	}
	r.phase = closeStopping
	var cmd tea.Cmd
	locked := m.keysIn(r.projectID, func() { r.stop = m.tv.Answering(func() { cmd = closeStop(m, r.key) }) }) // in the agent's own project
	if cmd == nil {
		why := m.closeStopWhy(r)
		if locked != "" {
			why = r.shown() + ": " + locked
		}
		_ = m.closeLog(r, "Close of "+common.Quoted(r.shown())+" refused ("+common.CleanLine(why, 100)+"); nothing was restarted")
		release := m.closeClear(r)
		m.notice = "Not closed: " + why
		return release
	}
	m.notice = "Closing " + r.shown() + ": " + r.ritual.shown() + " is done; stopping it..."
	token, project, ws, key := r.token, r.projectID, m.ws, r.claimKey
	return func() tea.Msg {
		_ = ws.StageCloseJournal(key, token, workspace.CloseStopping, "")
		return closeStoppedMsg{token: token, project: project, inner: cmd()}
	}
}

func (m *Model) closeStopWhy(r *closeState) string {
	if o := r.stop.Outcome(); o.Kind != agentops.NoOutcome {
		return o.WhyFor("")
	}
	return m.notice
}

// closeStopped runs once the stop's answer was taken in by the Tree, in the
// agent's project (msgProject): an agent it stopped is held as paused under
// its tmux name and started again as a new conversation, in a command.
func (m *Model) closeStopped(r *closeState) tea.Cmd {
	if r.phase != closeStopping {
		return nil
	}
	t := m.keyStore().tree
	n := t.Get(r.node)
	// An agent Arbor did not start comes back from the stop as one Arbor
	// started, paused (agentops handleStopOne); one Arbor started as stopped
	// by a restart.
	stopped := n != nil && (n.StoppedByRestart || (r.outside != nil && !n.Outside && n.Paused))
	if !stopped {
		why := m.closeStopWhy(r)
		release := m.closeClear(r)
		m.notice = "Not closed: " + why
		return release
	}
	if n.ResumeID != "" {
		r.oldID = n.ResumeID
	}
	if how := m.closeLostHow(r); how != lostNone {
		// Stopped, but the claim is lost: this window does not start it.
		cmd := m.closeTakenOver(r, "starting it again")
		if how == lostOther {
			// Another window's close holds it now: w is refused there until
			// that close ends, and that close starts it again.
			m.notice += "; it is stopped, and the other window's close has it now"
		} else {
			m.notice += "; it is stopped and nobody holds it: w brings its old conversation back"
		}
		return cmd
	}
	if o := r.outside; o != nil {
		// From now on it is Arbor's: its record holds what its command line
		// held, which the new start reads (agentsview giveRoleBack, by name).
		kept := m.agents.WithoutStraySkip(o.launch)
		n.AgentModel, n.SkipPermissions, n.AgentPermission = o.launch.Model, kept.Skip, kept.Permission
		n.AgentEffort, n.AgentFlags, n.AgentPromptFile = o.launch.Effort(), o.flags, ""
		n.LaunchLost, n.LaunchGone = "", ""
		if o.role != "" {
			n.AgentRole = o.role
		}
		tracking.Holding(n, r.name)
		n.AgentName = tracking.OwnerName(o.launch.Args) // its own --name, given again at every later start
		if n.AskedName == "" {
			// The tmux session it ran in until now: the owner's name, which
			// Arbor added nothing to (agentops adoptedAsked says why).
			n.AskedName = r.name
		}
	}
	m.closeTakeIdentity(r, n)
	if r.ritual.codex {
		r.left = m.closeLeftNow(r, n, r.shown(), nil)
	}
	// Held as paused under its tmux name while it starts, so a poll that
	// lists the new process ties it to this node (as a restart's start does).
	n.StoppedByRestart, n.Paused = false, true
	tracking.Stopped(n) // its old process, still listed a moment, is this paused row's (tracking Index.Stopped)
	if r.ritual.codex {
		closeKeyAs(n, r.name)
	} else {
		n.LiveKey, n.ClaudeID = "tmux:"+r.name, "tmux:"+r.name
	}
	_ = t.SetClaudeState(n.ID, "paused", tree.StatusIdle)
	m.persistKeys()
	r.phase = closeStarting
	m.notice = "Closing " + r.shown() + ": starting it again as a new conversation..."
	if r.ritual.agy {
		return m.closeStartAgyCmd(r, n)
	}
	if r.ritual.muse {
		return m.closeStartMuseCmd(r, n)
	}
	if r.ritual.oc {
		return m.closeStartOpenCodeCmd(r)
	}
	if r.ritual.gk {
		return m.closeStartGrokCmd(r)
	}
	if r.ritual.codex {
		return m.closeStartCodexCmd(r, n)
	}
	// The agent's record (session.json) keeps whether its permission prompts
	// were skipped: it holds after Arbor was quit and opened again, when this
	// run has no start record of the agent.
	start, dir, name, lead, token, project, skip := closeStart(m), r.dir, r.name, r.lead, r.token, r.projectID, n.SkipPermissions
	identify := m.agents.Identifier()
	// The new conversation's id is Arbor's own, so its record knows it from
	// the start: until a look at the agents listed it, a reboot would leave
	// the record with no conversation to restore, and no restart row. With no
	// id (no randomness to be had) Claude Code picks one, as before.
	id, _ := tmuxdesk.NewSessionID()
	ws, key := m.ws, r.claimKey
	brief, transcript := r.briefPath, closeTranscript(m.userHome, r.dir, r.oldID)
	recorded, oldID, permission, leaving := m.agents.RecordedMode, r.oldID, n.AgentPermission, m.closeLeftNow(r, n, name, m.closeModeOf(r.oldID, r.dir))
	handover := m.closeHandover(r, transcript)
	return func() tea.Msg {
		_ = ws.StageCloseJournal(key, token, workspace.CloseStarting, id)
		mode := recorded(oldID, dir)
		skip, permission := agentsview.ModeFlags(mode, skip, permission)
		hadSkip, hadPermission := skip, permission
		if leaving.Barred {
			skip, permission = tracking.AskingMode(skip, permission, leaving.Mode)
		}
		ctx, decisions := agentsview.WithKeptMode(tracking.StartAgainContext(context.Background(), leaving), mode), ""
		var first *agentsview.FirstMessage
		if lead {
			decisions = newestDecisionsLog(dir)
			first = agentsview.NewFirstMessage(CloseFirstText(brief, decisions, transcript))
			first.OnNote = func() {
				_ = ws.UpdateCloseJournal(key, token, func(e *workspace.CloseJournalEntry) { e.Lead = false })
			}
			ctx = agentsview.WithFirstMessage(ctx, first)
		}
		ctx = agentsview.WithHandover(ctx, handover())
		told := agentsview.ToldIn(ctx)
		if lead {
			told = CloseFirstText(brief, decisions, transcript)
		}
		st, err := start(ctx, dir, name, skip, id)
		var pstart, server string
		if err == nil {
			pstart, server = identify(context.Background(), st.PID)
		}
		return closeStartedMsg{token: token, project: project, st: st, id: id, start: pstart, server: server, decisions: decisions, err: err, skip: skip, permission: permission, hadSkip: hadSkip, hadPermission: hadPermission, first: first, told: told}
	}
}

// closeStarted takes the new conversation's start in, in the agent's project
// (msgProject): the node follows the new process and keeps the old
// conversation's id; a lead's first message
// waits for the new input box, any other agent is done. A start that failed
// leaves the node as a restart left it, so w brings the old conversation
// back.
func (m *Model) closeStarted(r *closeState, msg closeStartedMsg) tea.Cmd {
	if r.phase != closeStarting {
		return nil
	}
	name := r.shown()
	t := m.keyStore().tree
	n := t.Get(r.node)
	if session, runs := tmuxdesk.RunsIn(msg.err); runs || tmuxdesk.StartUnsure(msg.err) {
		if n != nil {
			n.Paused, n.StoppedByRestart, n.EndUnseen = false, true, false
			tracking.KeepHandover(n, msg.id, msg.told)
			_ = t.SetClaudeState(n.ID, "", tree.StatusIdle)
			m.persistKeys()
		}
		why := common.CleanLine(msg.err.Error(), 200)
		_ = m.closeLog(r, "Close of "+common.Quoted(name)+": stopped, and of its new conversation: "+why)
		if runs && tmuxdesk.StartUnsure(msg.err) {
			m.closeMarkClosed(r)
		}
		release := m.closeClear(r)
		m.notice = "Close of " + name + ": it was stopped, and of its new conversation: " + why
		if runs && tmuxdesk.StartUnsure(msg.err) {
			m.notice = "Closed " + name + ": its new conversation runs in tmux session " + common.CleanLine(session, 30) + ", though tmux did not say so in time; its row follows it in a moment"
		}
		return release
	}
	if msg.err != nil {
		if n != nil {
			n.Paused, n.StoppedByRestart, n.EndUnseen = false, true, false
			_ = t.SetClaudeState(n.ID, "", tree.StatusIdle)
			m.persistKeys()
		}
		_ = m.closeLog(r, "Close of "+common.Quoted(r.shown())+": stopped, but the new conversation did not start ("+common.CleanLine(msg.err.Error(), 100)+")")
		release := m.closeClear(r)
		m.notice = "Close of " + name + ": it was stopped, but the new conversation did not start (" + common.CleanLine(msg.err.Error(), 100) + "); w brings its old conversation back"
		return release
	}
	st := msg.st
	r.started = true
	if n != nil {
		tracking.KeepHandover(n, st.SessionID, msg.told)
	}
	m.closeMarkClosed(r) // a project's close counts it closed (close_project.go)
	if r.ritual.agy {
		return m.closeStartedAgy(r, msg)
	}
	if r.ritual.muse {
		return m.closeStartedMuse(r, msg)
	}
	if r.ritual.oc {
		return m.closeStartedOpenCode(r, msg)
	}
	if r.ritual.gk {
		return m.closeStartedGrok(r, msg)
	}
	if r.ritual.codex {
		return m.closeStartedCodex(r, msg)
	}
	// The first start that asked claude's help (once per run) logs its answer.
	if note := tmuxdesk.TakeSessionIDNote(); note != "" {
		_ = m.closeLog(r, note)
	}
	id := st.SessionID // "" when claude does not take --session-id (tmuxdesk.Desk.KnowsSessionID)
	left := ""
	var watch tea.Cmd
	if n != nil {
		n.Paused, n.StoppedByRestart = false, false
		r.left = m.closeLeftNow(r, n, name, func(bool, string) (bool, string) { return msg.hadSkip, msg.hadPermission })
		left = r.left.Words()
		if it := m.closeItemOf(r); it != nil {
			it.left = r.left
		}
		n.SkipPermissions, n.AgentPermission = msg.skip, msg.permission
		if r.oldID != "" && !slices.Contains(n.PrevResumeIDs, r.oldID) {
			n.PrevResumeIDs = append(n.PrevResumeIDs, r.oldID)
		}
		if id != "" {
			// Watched a moment (closeWatched): the watch only tells the
			// owner if it ended right after it started; the record stays.
			watch = m.closeWatchCmd(closeWatchedMsg{token: r.token, project: r.projectID, node: n.ID, name: name, pid: st.PID,
				newID: id, lead: r.lead}, msg.start)
			if it := m.closeItemOf(r); it != nil {
				it.watching = true // a project's close waits for the answer (close_project.go)
			}
		}
		// The new conversation's id: Arbor's own when it gave one (GivenID
		// says Arbor gave it), known at once, so a reboot before the next poll
		// still has it to restore; else it comes with the next poll.
		n.ResumeID = id
		if id != "" {
			n.GivenID = id
		}
		tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Server: msg.server, Session: st.Name, ID: st.Pane, First: tracking.Proc{PID: st.PID, Start: msg.start}}, At: time.Now()})
		n.LiveKey, n.ClaudeID = "tmux:"+st.Name, "tmux:"+st.Name
		_ = t.SetClaudeState(n.ID, "", tree.StatusIdle)
		m.agents.NoteRestarted(agentsview.RestoreSpec{Runtime: tree.RuntimeClaude, Dir: r.dir, Name: r.name, Model: n.AgentModel, Skip: n.SkipPermissions,
			Role: n.AgentRole, Effort: n.AgentEffort, Permission: n.AgentPermission, Flags: n.AgentFlags, OwnerName: n.AgentName, AskedName: n.AskedName, ProjectID: r.projectID},
			agentsview.Restored{Name: st.Name, Pane: st.Pane, PID: st.PID})
		left = m.closeModelSaid(r, n) + left
		m.persistKeys()
	}
	line := "Agent " + common.Quoted(r.shown()) + " closed: started again as a new conversation" + left
	if r.oldID != "" {
		line += "; its old conversation " + r.oldID + " stays on disk (claude --resume " + r.oldID + " in " + r.dir + ")"
	}
	if st.Note != "" { // a wrapper shell left in its pane was busy (tmuxdesk.RestoreRecorded)
		line += "; " + st.Note + " (" + st.Name + ")"
	}
	_ = m.closeLog(r, line+closeToldWords(r))
	if !r.lead {
		wayOut := r.left.WayOut(name)
		release := m.closeClear(r)
		m.notice = "Closed " + name + ": it starts again as a new conversation" + left + wayOut
		if st.Note != "" {
			why := "the shell left in its pane " + leftWhy(st)
			if st.KeptOpen {
				why = "another pane keeps the tmux session " + common.CleanLine(st.Left, 30) + " open"
			}
			m.notice += ", as " + common.CleanLine(st.Name, 30) + " (" + why + ")"
		}
		return closeCmds(release, watch)
	}
	r.phase, r.until, r.busy, r.lastTry = closeGreeting, m.oneNow().Add(closeGreetWait), false, time.Time{}
	r.newName, r.newPane, r.newPID, r.decisions, r.first = st.Name, st.Pane, st.PID, msg.decisions, msg.first
	session, pane := r.claimHolds()
	m.keeper().hold(r.claimKey, workspace.CloseClaim{Token: r.token, Session: session, Pane: pane, Until: r.claimUntil}) // the keeper's claim names its new pane
	r.gen++
	m.notice = "Closing " + name + ": started as a new conversation" + left + "; its first message follows once its input box is ready"
	return closeCmds(closeTimer(closeGreetWait, closeTimeoutMsg{token: r.token, gen: r.gen}), watch)
}

// closeWatchCmd watches the new conversation's process a moment (closeWatch)
// after closeStarted recorded it and saved the record: the record is on the
// new conversation from the moment the start returned, and stays there
// whatever the watch finds. start is the process's start time.
func (m *Model) closeWatchCmd(msg closeWatchedMsg, start string) tea.Cmd {
	identify := m.agents.Identifier()
	return func() tea.Msg {
		msg.err = closeWatch(identify, msg.pid, start, msg.newID)
		return msg
	}
}

// closeWatched takes the watch's answer. It never changes the record: a new
// conversation that ended right after it started (the owner's /exit looks
// the same as a claude that could not start) stays the record's, and the
// poll decides its row as for any agent that ended. Once the row is decided
// (agentops.EndedRowOf), the notice says what is true then: that it ended,
// and the key that starts it again when its row is a stopped row. A lead's
// close waiting to type the first message stops waiting: there is nothing
// to type into. r is the close the message belongs to while it is still
// under way, else a blank one. Within a project's close the agent's item
// keeps the answer for the run's summary instead.
func (m *Model) closeWatched(r *closeState, msg closeWatchedMsg) tea.Cmd {
	it := m.closeItemByToken(msg.token)
	if msg.err == nil {
		if it != nil {
			it.watching = false
		}
		return nil
	}
	var release tea.Cmd
	so := ""
	if msg.lead {
		so = ", so its first message was not typed"
	}
	if msg.waited == 0 {
		_ = m.logEventIn(m.nameOfProject(msg.project), "Close of "+common.Quoted(msg.name)+": its new conversation "+msg.newID+" ended right after it started")
		if r != nil && r.token == msg.token && r.phase == closeGreeting {
			release = m.closeClear(r)
		}
	}
	row := agentops.EndedRowOf(m.keyStore().tree.Get(msg.node), msg.newID, msg.pid)
	if row == agentops.EndedRowWaits && msg.waited < agentops.EndedRowWait {
		if msg.waited == 0 && it == nil {
			m.notice = agentops.EndedNotice("Closed", msg.name, so, row)
		}
		msg.waited += agentops.EndedRowStep
		return closeCmds(release, agentops.EndedRowLater(msg))
	}
	if it != nil {
		it.watching, it.ended, it.endedStopped = false, row != agentops.EndedRowChanged, row == agentops.EndedRowStopped
		return release
	}
	// After the first look said it ended, only a stopped row adds something
	// (the key that starts it again): the same line is not set twice.
	if note := agentops.EndedNotice("Closed", msg.name, so, row); note != "" && (msg.waited == 0 || row == agentops.EndedRowStopped) {
		m.notice = note
	}
	return release
}

// closeTimedOut ends a wait whose time is up: the wait for /close restarts
// nothing, the first message's wait types nothing. why says which of the
// wait's deadlines ran out ("unseen": /close was never seen working;
// "unlisted": the agent waited for the owner but no poll listed it for the
// whole wait).
func (m *Model) closeTimedOut(r *closeState, why string) tea.Cmd {
	if m.closeClaimLost(r) {
		// Arbor was suspended (or stalled) past the lock's lease, or another
		// window took the agent: that is the reason, not the wait that
		// "ran out" meanwhile.
		return m.closeTakenOver(r, "its wait ended")
	}
	name, what, command := r.shown(), r.ritual.shown(), r.ritual.command
	project := m.nameOfProject(r.projectID) // the lines below are written after closeClear forgets it
	var release tea.Cmd
	switch r.phase {
	case closeWaiting:
		release = m.closeClear(r)
		switch why {
		case "unseen":
			_ = m.logEventIn(project, "Close of "+common.Quoted(name)+" stopped: it was never seen working on "+what+"; nothing was restarted")
			hint := ""
			if command {
				hint = " (is /close a command there?)"
			}
			m.notice = "Close of " + name + " stopped: it was not seen working on " + what + " in " + common.Plural(int(closeSeenWait.Minutes()), "minute") + hint + "; nothing was restarted"
		case "unlisted":
			_ = m.logEventIn(project, "Close of "+common.Quoted(r.shown())+" timed out: it was not listed while it waited for you; nothing was restarted")
			m.notice = "Close of " + name + " timed out: Arbor has not seen it listed for " + common.Plural(int(closeWait.Minutes()), "minute") + "; nothing was restarted"
		case "oc", "gk":
			who := "OpenCode"
			if why == "gk" {
				who = "Grok Build"
			}
			_ = m.logEventIn(project, "Close of "+common.Quoted(name)+" gave up waiting for the wrap-up; nothing was restarted")
			m.notice = "Close of " + name + " gave up waiting for the wrap-up: " + who + " did not finish its answer and go idle at an empty box in " + common.Plural(int(closeWait.Minutes()), "minute") + "; nothing was restarted and the agent was left as it was"
		default:
			_ = m.logEventIn(project, "Close of "+common.Quoted(name)+" timed out waiting for "+what+"; nothing was restarted")
			m.notice = "Close of " + name + " timed out: " + what + " did not finish, or it did not go idle, in " + common.Plural(int(closeWait.Minutes()), "minute") + "; nothing was restarted"
		}
	case closeGreeting:
		path := r.briefPath
		release = m.closeClear(r)
		m.notice = "Closed " + name + ", but Arbor could not type its first message in " + common.Plural(int(closeGreetWait.Minutes()), "minute") + "; " + closeBriefHint(path)
	case closeNone, closeConfirm, closeTyping, closeStopping, closeStarting:
	}
	return release
}

// transcriptHasUserTurn reports whether a Claude Code transcript holds a
// message from the user (a "user" line that is not Claude Code's own meta
// line). Only its first 1 MiB is read; a missing file has none.
func transcriptHasUserTurn(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	sc := bufio.NewScanner(io.LimitReader(f, 1<<20))
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if strings.Contains(line, `"type":"user"`) && !strings.Contains(line, `"isMeta":true`) {
			return true
		}
	}
	return false
}

// closeTranscript is where Claude Code keeps a conversation.
func closeTranscript(userHome, dir, id string) string {
	if id == "" {
		return "(not known)"
	}
	d := filepath.Clean(dir)
	if real, err := filepath.EvalSymlinks(d); err == nil {
		d = real
	}
	return claudecode.TranscriptPath(userHome, crew.Slug(d), id)
}

// newestDecisionsLog is the newest autopilot decisions log in dir's log
// folder, or the folder itself when it holds none.
func newestDecisionsLog(dir string) string {
	folder := filepath.Join(dir, autopilot.LogDir)
	logs, _ := filepath.Glob(filepath.Join(folder, "*-decisions.md"))
	if len(logs) == 0 {
		return folder
	}
	sort.Strings(logs) // dated names: the last is the newest
	return logs[len(logs)-1]
}

// closeSummaryLabels are the line labels of /close's closing summary (the
// owner's skill ends with a report of them); two or more at the start of
// lines of one message make it the summary.
var closeSummaryLabels = []string{"memory:", "brief:", "git:", "timeline:", "open loops:", "suggested:"}

// closeSummaryMax is how much of the transcript after "/close" is read at
// most (its end).
const closeSummaryMax = 4 << 20

// closeSummaryIn looks at the transcript after offset and reports its size
// and whether /close is done there: its closing summary came in a message of
// its own or an earlier one, and the last assistant text asks nothing. A
// size equal to last (the previous look) is not read again.
func closeSummaryIn(path string, offset, last int64) (size int64, done bool) {
	f, err := os.Open(path)
	if err != nil {
		return 0, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return 0, false
	}
	size = info.Size()
	if size == last || size <= offset {
		return size, false
	}
	from := max(offset, size-closeSummaryMax)
	rd := bufio.NewReader(io.NewSectionReader(f, from, size-from))
	lastText, summary, first := "", false, from != offset // a read that starts inside a line drops it
	for {
		line, err := rd.ReadBytes('\n')
		if len(line) > 0 && !first {
			if t, ok := assistantText(line); ok {
				lastText, summary = t, summary || closeSummary(t)
			}
		}
		first = false
		if err != nil {
			break
		}
	}
	// The skill may write its report in the same message as a question (live,
	// Claude Code 2.1: "Do you want it committed there, or on a new branch
	// first?" above "Memory: ... Git: waiting on your answer ..."): done only
	// when the report has come and the last message asks nothing.
	return size, summary && !asksQuestion(lastText)
}

// asksQuestion reports whether a message asks something: a "?" outside code
// (fenced blocks and `inline` code are left out).
func asksQuestion(text string) bool {
	inFence := false
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		parts := strings.Split(line, "`")
		for i := 0; i < len(parts); i += 2 { // the even parts are outside inline code
			if strings.Contains(parts[i], "?") {
				return true
			}
		}
	}
	return false
}

// assistantText is the text of one transcript line when it is an assistant
// message with text in it: a line of Claude Code's transcript, or of the
// file Codex keeps a conversation in (codexItem).
func assistantText(line []byte) (string, bool) {
	if role, text, ok := codexItem(line); ok {
		return text, role == "assistant" && strings.TrimSpace(text) != ""
	}
	if !strings.Contains(string(line), `"assistant"`) {
		return "", false
	}
	var entry struct {
		Type    string `json:"type"`
		Message struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &entry) != nil || entry.Type != "assistant" {
		return "", false
	}
	var s string
	if json.Unmarshal(entry.Message.Content, &s) == nil {
		return s, strings.TrimSpace(s) != ""
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(entry.Message.Content, &parts) != nil {
		return "", false
	}
	var b strings.Builder
	for _, p := range parts {
		if p.Type == "text" {
			b.WriteString(p.Text + "\n")
		}
	}
	return b.String(), strings.TrimSpace(b.String()) != ""
}

// closeSummary reports whether text is /close's closing summary: at least two
// of its labels start a line (markdown marks and list dashes ignored).
func closeSummary(text string) bool {
	found := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		t := strings.ToLower(strings.NewReplacer("*", "", "`", "", "_", "").Replace(line))
		t = strings.TrimLeft(t, " \t->#")
		for _, l := range closeSummaryLabels {
			if strings.HasPrefix(t, l) {
				found[l] = true
			}
		}
	}
	return len(found) >= 2
}

// closeLog writes a line of a :close to the daily log, under the project of
// the agent it closes.
func (m *Model) closeLog(r *closeState, text string) error {
	return m.logEventIn(m.nameOfProject(r.projectID), text)
}

func (c *closeState) QuestionOpen() bool { return c.phase == closeConfirm }
