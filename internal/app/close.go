package app

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is :close: an agent ends a stretch of work and starts again as a
// new conversation.
//
// The idea in plain words: the owner ends a stretch of work by typing /close
// (their own Claude Code skill: it updates memory, writes a timeline entry,
// commits, and a lead updates its brief) and then /clear. A skill can't run
// /clear, so Arbor does both in one go: :close on any Claude agent Arbor
// started (the lead, a specialist or a plain agent) types "/close", waits
// until the agent was seen working on it and is idle again, then stops it the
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
// The wait: "/close" must be seen working (or asking the owner) within
// closeSeenWait, or the close stops and restarts nothing (/close may not be a
// command there). After that the agent has closeWait of its own time to
// finish and be idle; the time it spends needing the owner (/close asking
// whether to commit on main, say) does not count, and the bottom line says it
// waits for the owner. A deadline that runs out (on its own timer, whether or
// not polls work) restarts nothing; :close off, or Esc with nothing else
// open, cancels while Arbor waits.
//
// A close holds its agent: before anything is typed it claims it in the claim
// file (workspace.CloseClaimFile, every window's), so another window's :close,
// the stale-brief nudge and :autopilot leave it alone; right before the stop
// and right before the first message it looks again whether an autopilot run
// owns the agent by now, and stops there if one does. The first message goes
// only into a new conversation nobody has written to yet.

// The /close command :close types is the owner's own Claude Code skill or
// command; Arbor does not ship one in Claude Code. Before anything is typed,
// :close looks for it where Claude Code finds a plain /close: a skill named
// close or a command file close.md (commands may sit in subfolders) in the
// user's Claude Code folder ($CLAUDE_CONFIG_DIR, else ~/.claude), or in the
// .claude folder of the agent's folder or of a folder above it. A plugin's
// close is not counted: Claude Code names it /<plugin>:close, and :close
// types /close. Without one, typing "/close" would only reach Claude Code as
// an unknown command and the close would wait in vain, so :close refuses and
// says what is missing.

// closeCommandFound reports whether the agent in dir can run /close (dir ""
// looks in the user's Claude Code folder only). The tests of this package
// stand it in (main_test.go); close_command_test.go puts the real one back.
var closeCommandFound = HasCloseCommand

// CloseExample is where an example /close skill lives in Arbor's source.
const CloseExample = "contrib/skills/close"

// closeCommandMissing is :close's refusal when no /close command is found.
func closeCommandMissing(name string) string {
	return "Not closed: " + name + " has no /close command; add a close skill to ~/.claude/skills (Arbor's " + CloseExample + " is one)"
}

// claudeConfigDir is the user's Claude Code folder: $CLAUDE_CONFIG_DIR when
// set (the agents Arbor starts inherit it), else ~/.claude. A variable so
// tests can point it elsewhere without touching the environment.
var claudeConfigDir = func(userHome string) string {
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return common.ExpandHome(d, userHome)
	}
	if userHome == "" {
		return ""
	}
	return filepath.Join(userHome, ".claude")
}

// HasCloseCommand reports whether Claude Code, run in dir by the user whose
// home is userHome, has a plain /close command: a skill named close
// (skills/close/SKILL.md, or a skill whose header says name: close) or a
// command file close.md under commands/ (in a subfolder too), in the user's
// Claude Code folder or in the .claude folder of dir or a folder above it.
func HasCloseCommand(userHome, dir string) bool {
	var roots []string
	if c := claudeConfigDir(userHome); c != "" {
		roots = append(roots, c)
	}
	if dir != "" {
		for d := filepath.Clean(dir); ; d = filepath.Dir(d) {
			roots = append(roots, filepath.Join(d, ".claude"))
			if filepath.Dir(d) == d {
				break
			}
		}
	}
	for _, root := range roots {
		if closeCommandIn(root) {
			return true
		}
	}
	return false
}

// closeCommandIn reports whether root (a .claude folder) holds a close skill
// or command.
func closeCommandIn(root string) bool {
	if isFile(filepath.Join(root, "skills", "close", "SKILL.md")) || closeCommandFile(filepath.Join(root, "commands")) {
		return true
	}
	skills, _ := filepath.Glob(filepath.Join(root, "skills", "*", "SKILL.md"))
	for _, s := range skills {
		if skillName(s) == "close" {
			return true
		}
	}
	return false
}

// closeCommandFile reports whether a commands folder holds close.md, at its
// top or in a subfolder (Claude Code names a command by its file, whatever
// folder it sits in). The walk stops after a few hundred entries.
func closeCommandFile(dir string) bool {
	if isFile(filepath.Join(dir, "close.md")) {
		return true
	}
	seen, found := 0, false
	_ = filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if seen++; seen > 500 {
			return fs.SkipAll
		}
		if !e.IsDir() && e.Name() == "close.md" && isFile(path) {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// skillName is the name: line of a SKILL.md header (only its first 4 KiB
// are read), "" when it has none.
func skillName(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	data, _ := io.ReadAll(io.LimitReader(f, 4<<10))
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return ""
	}
	for _, l := range lines[1:] {
		if strings.TrimSpace(l) == "---" {
			break
		}
		if k, v, ok := strings.Cut(l, ":"); ok && strings.TrimSpace(k) == "name" {
			return strings.Trim(strings.TrimSpace(v), "\"'")
		}
	}
	return ""
}

// closeHomeNote is Home's reminder when no agent could run /close: neither
// the user's Claude Code folder nor any project's folder has a /close
// command. "" when one has. The answer is kept for a while, since Home is
// drawn often.
func (m *Model) closeHomeNote() string {
	c := &closeNoteCache
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.home != m.userHome || time.Since(c.at) > 30*time.Second {
		c.home, c.at, c.found = m.userHome, time.Now(), anyCloseCommand(m.ws, m.userHome)
	}
	if c.found {
		return ""
	}
	return "No /close skill for your agents; :close needs one (" + CloseExample + ")"
}

// anyCloseCommand reports whether the user's Claude Code folder or the folder
// of any project Arbor knows has a /close command.
func anyCloseCommand(ws *workspace.Workspace, userHome string) bool {
	if closeCommandFound(userHome, "") {
		return true
	}
	if ws == nil {
		return false
	}
	projects, _ := ws.ListProjects()
	for _, p := range projects {
		if p.Path != "" && closeCommandFound("", p.Path) {
			return true
		}
	}
	return false
}

var closeNoteCache struct {
	mu    sync.Mutex
	home  string
	at    time.Time
	found bool
}

// closePhase is where a close is.
type closePhase int

const (
	closeNone     closePhase = iota
	closeConfirm             // the y/n question is up
	closeTyping              // "/close" is being typed
	closeWaiting             // waiting for /close to run and the agent to be idle again
	closeStopping            // the stop :restart makes runs
	closeStarting            // the new conversation is being started
	closeGreeting            // a lead's new conversation runs; its first message waits for an idle, empty box
)

// CloseText is what :close types into the agent.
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
)

// closeState is the one close this window runs.
type closeState struct {
	phase                      closePhase
	key, name, projectID, node string // the row key, the agent's (tmux) name, its project, its node id
	// label is the agent's name as the list shows it (the row's name), which
	// every line the owner reads uses (shown); name is its tmux name, which
	// the start and the record use. They differ when the agent runs under
	// name-2 but its conversation is named after it.
	label              string
	dir, oldID, listID string // its folder, its conversation, its listing id
	// outside is how an agent Arbor did not start was launched (nil for
	// one Arbor started): its new conversation is started with the same
	// model, permissions, effort, flags and settings, and its record says so
	// from then on.
	outside   *closeOutside
	lead      bool   // the project's lead: its new conversation gets a first message
	briefPath string // a lead's brief
	target    autopilot.Target
	// seen: the agent was seen working (or needing the owner) since "/close"
	// was typed. startBy is the end of that first, short wait; until the end
	// of the agent's own time; ownerSince when it started needing the owner
	// (zero when it does not: the deadline does not run meanwhile); lastSeen
	// the last poll that listed it.
	seen                        bool
	startBy, until, ownerSince  time.Time
	lastSeen                    time.Time
	busy                        bool      // a command of the close runs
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
}

// The close's messages.
type (
	// Every message carries the token of the close it belongs to: a late one
	// from a close that ended does nothing to a newer one.
	closeTypedMsg struct {
		token, name string
		offset      int64 // the transcript's size right before "/close" went in
		err         error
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
		// start and server are the new process's identity (Identifier).
		start, server string
		decisions     string
		err           error
	}
	closeGreetedMsg struct {
		token  string
		err    error
		owned  bool // an autopilot run owns the new conversation: nothing typed
		spoken bool // the new conversation already has a message from the owner: nothing typed
	}
	// closeTimeoutMsg is a wait's timer: it ends that wait whether or not
	// polls work (or sets itself again when the wait was moved on).
	closeTimeoutMsg struct{ gen int }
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

// closeClaimFor is how long a claim holds an agent: both waits, and a margin
// for the stop and the start. While the agent needs the owner it is renewed.
func closeClaimFor() time.Duration {
	return closeSeenWait + closeWait + closeGreetWait + 10*time.Minute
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

// closeHolds reports whether a close (this window's, or another's claim)
// holds the agent in this tmux session or pane: :autopilot refuses it.
func (m *Model) closeHolds(session, pane string) bool {
	r := &m.closing
	if r.phase != closeNone && r.phase != closeConfirm &&
		((pane != "" && (r.target.Pane == pane || r.newPane == pane)) || (session != "" && workspace.SameAgentName(r.name, session))) {
		return true
	}
	return m.ws.ClosingAgent(session, pane, time.Now())
}

// closeClear ends the close and stops its typing; the command it returns
// gives its claim back. The claim file's lock may be held by another window
// (up to three seconds), so that wait never runs on the screen thread.
func (m *Model) closeClear() tea.Cmd {
	r := &m.closing
	if r.cancel != nil {
		r.cancel() // a typing command (or a renewal) still running stops and gives back a claim it wrote
	}
	var release tea.Cmd
	if r.token != "" {
		ws, key, token, name, until := m.ws, r.claimKey, r.token, r.shown(), r.claimUntil
		release = func() tea.Msg {
			if err := releaseClaim(ws, key, token); err != nil {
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
	closeReleaseTries = 3
	closeReleasePause = 500 * time.Millisecond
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
}

// closeStop is the stop :restart makes, on one agent (StopLikeRestart).
// Tests wrap it.
var closeStop = func(m *Model, key string) tea.Cmd { return m.tv.StopLikeRestart(key) }

// closeStart starts the stopped agent again as a new conversation
// (agentsview.StartFresh), with the permission prompts skipped when its
// record says it was started that way (as R and w do). Tests replace it: no
// test starts a real Claude.
var closeStart = func(m *Model) func(ctx context.Context, dir, name string, skip bool) (tmuxdesk.Started, error) {
	return m.agents.StartFresh
}

// CloseFirstText is the first message of a lead's new conversation.
func CloseFirstText(briefPath, decisions, transcript string) string {
	return "You were closed by Arbor. Read your brief (" + briefPath + ") and the team file, then the decisions log if there is one (" +
		decisions + "), and carry on. Your previous conversation is at " + transcript + " if you need a detail."
}

// closeCommand is ":close" (on the agent under the cursor) and ":close off".
func (m *Model) closeCommand(arg string) tea.Cmd {
	r := &m.closing
	if strings.EqualFold(strings.TrimSpace(arg), "off") {
		return m.closeCancel()
	}
	if r.phase != closeNone {
		m.notice = "A close of " + r.shown() + " is under way (Esc or :close off cancels it while it waits)"
		return nil
	}
	if arg = strings.TrimSpace(arg); arg != "" {
		// ":close NAME" picks the agent by its name, in any project; the
		// cursor goes to its row, so the question and the wait follow it.
		key, why := m.agentNamed(arg, "close")
		if why != "" {
			m.notice = why
			return nil
		}
		if m.agents.PointAgentsAt(key); !m.cursorOn(key) {
			m.notice = "Not closed: " + common.CleanLine(arg, 40) + "'s row is hidden (its project is folded): open the project on the list, then :close " + common.CleanLine(arg, 40)
			return nil
		}
	}
	row, ok := m.agents.CursorRow()
	if !ok || !oneIsAgent(row) {
		m.notice = "Put the cursor on an agent first (:close works on a Claude agent Arbor started), or type its name: :close NAME"
		return nil
	}
	name := common.CleanLine(row.Name, common.MaxTitleRunes)
	switch {
	case row.Remote != nil:
		m.notice = "That works on " + common.CleanLine(row.Remote.Machine, 30) + " itself."
		return nil
	}
	if row.ProjectID == "" || row.ProjectID == agentsview.RecentKey {
		m.notice = "Not closed: " + name + " is in no project. Press a on it to add its folder as a project, then :close"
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
	r := &m.closing
	var rr *agentsview.RestartRow
	for _, x := range m.agents.RestartRows() {
		if x.Key == row.Key {
			rr = &x
			break
		}
	}
	if rr == nil {
		m.notice = "That agent is not on the list any more"
		return nil
	}
	// Right after a :restart the row may still be the process it replaced:
	// the close types into and checks the agent as it runs now.
	cur := m.tv.CurrentProcess(agentops.RestartRow(*rr))
	rr.Outside, rr.Pane, rr.PID, rr.ProcStart, rr.TmuxName, rr.SessionID = cur.Outside, cur.Pane, cur.PID, cur.ProcStart, cur.TmuxName, cur.SessionID
	if why := m.tv.RestartRefusal(rr.Key); why != "" {
		m.notice = "Not closed: " + name + ": " + why
		return nil
	}
	own, dir, ok := m.tv.RestartOwn(rr.Key)
	var outside *closeOutside
	switch {
	case ok && !own && rr.Outside:
		// An agent Arbor did not start: closed only when its whole launch can
		// be carried over to the new conversation (the :restart rules).
		l, why := m.agents.LaunchOf(rr.PID, rr.ProcStart)
		var words []string
		if why == "" {
			words, why = l.FreshWords(m.userHome)
		}
		if why != "" {
			m.notice = "Not closed: " + name + ": " + common.CleanLine(why, 160)
			return nil
		}
		outside = &closeOutside{launch: l, flags: tmuxdesk.JoinFlags(words)}
	case !ok || !own || rr.Outside:
		m.notice = "Not closed: Arbor did not start " + name + ", so it can't start it again under the same name and identity"
		return nil
	}
	if !closeCommandFound(m.userHome, dir) {
		m.notice = closeCommandMissing(name)
		return nil
	}
	target, why := autopilotUsable(*rr, m.agents.OwnPane())
	if why != "" {
		m.notice = "Not closed: " + why
		return nil
	}
	if st, err := (autopilot.Store{Home: m.ws.Home()}).Load(); err != nil {
		m.notice = "Not closed: the autopilot's file can't be read, so Arbor can't tell whether a run owns " + name
		return nil
	} else if st.Active() && (st.Target.Pane == target.Pane || workspace.SameAgentName(st.Target.Session, target.Session)) {
		m.notice = "Not closed: an autopilot run owns " + name + " (:autopilot off first)"
		return nil
	}
	if m.closeSend() == nil {
		m.notice = "tmux can't be used from this window, so Arbor can't type into " + name
		return nil
	}
	claimKey := workspace.CloseKey(rr.ProjectID, tmuxdesk.PlainName(leadName(*rr)))
	if claims, err := m.ws.CloseClaims(time.Now()); err == nil {
		if _, held := claims[claimKey]; held {
			m.notice = "Not closed: " + name + " is being closed in another window"
			return nil
		}
	}
	n := m.tv.ClaudeNodeFor(rr.ListID)
	if n == nil {
		m.notice = "Not closed: Arbor has no record of " + name + " in " + m.keyStore().proj.Name
		return nil
	}
	*r = closeState{phase: closeConfirm, key: rr.Key, name: leadName(*rr), label: name, projectID: project, node: n.ID,
		dir: dir, oldID: rr.SessionID, listID: rr.ListID, target: target, lead: lead, claimKey: claimKey, outside: outside}
	if lead {
		r.briefPath = m.ws.BriefPath(rr.ProjectID)
	}
	return nil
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

// closeBusyOn says, in plain words, that a :close is under way on the agent
// of this row key (another action on it is refused), "" when none is.
func (m *Model) closeBusyOn(key string) string {
	if r := &m.closing; r.phase != closeNone && r.key == key {
		return ":close of " + r.shown() + " is under way on that agent"
	}
	return ""
}

// closePrompt is the question on the bottom line, "" when none is up.
func (m *Model) closePrompt() string {
	if m.closing.phase != closeConfirm {
		return ""
	}
	return "Close " + m.closing.shown() + "? It runs /close, then starts again as a new conversation. y/n"
}

// closeLine is the bottom line while a close runs, "" when none does.
func (m *Model) closeLine() string {
	r := &m.closing
	name := r.shown()
	switch r.phase {
	case closeTyping:
		return "Closing " + name + ": typing /close..."
	case closeWaiting:
		if !r.ownerSince.IsZero() {
			return "Closing " + name + ": /close waits for you in " + name + "; Arbor waits too (the deadline does not run meanwhile) · Esc or :close off cancels"
		}
		if !r.seen {
			return "Closing " + name + ": waiting for /close to start, until " + r.startBy.Local().Format("15:04") + " · Esc or :close off cancels"
		}
		return "Closing " + name + ": waiting for /close to finish and " + name + " to be idle again, until " + r.until.Local().Format("15:04") + " · Esc or :close off cancels"
	case closeStopping, closeStarting:
		return "Closing " + name + ": starting it again as a new conversation..."
	case closeGreeting:
		return "Closing " + name + ": waiting for its new conversation's input box to type the first message"
	case closeNone, closeConfirm:
	}
	return ""
}

// closeKey takes the keys a close asks for: every key while the question is
// up (y goes on, any other key is no), and Esc while it waits for /close.
// The bool is true when the key was used.
func (m *Model) closeKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	switch m.closing.phase {
	case closeConfirm:
		if msg.String() == "y" {
			return m.closeType(), true
		}
		release := m.closeClear()
		m.notice = "Not closed"
		return release, true
	case closeTyping, closeWaiting:
		if msg.String() == "esc" && m.closeEscFree() {
			return m.closeCancel(), true
		}
	case closeNone, closeStopping, closeStarting, closeGreeting:
	}
	return nil, false
}

// closeEscFree reports whether Esc has nothing else to close: no panel, key
// list, picker, palette or other typed line, reply box, question or diff is
// open (each of those keeps its Esc). :close off always cancels.
func (m *Model) closeEscFree() bool {
	switch {
	case m.helpOpen, m.switcherOpen(), m.agentPickerOpen(), m.reviewPickerOpen(),
		m.oneOverlayOpen(), m.line.open(), m.agents.ReplyOpen(), m.claudePromptOpen(),
		m.tv.StopPending(), m.tv.ConfirmOpen(), m.tv.RestorePending(), m.agents.DiffShown(), m.one.record:
		return false
	}
	return true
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
		m.notice = "No close is under way"
	case closeConfirm, closeTyping, closeWaiting:
		if r.phase != closeConfirm {
			_ = m.closeLog("Close of " + common.Quoted(r.shown()) + " cancelled; nothing was restarted")
		}
		release = m.closeClear()
		m.notice = "Close of " + name + " cancelled; nothing was restarted"
	case closeStopping, closeStarting:
		m.notice = "Too late to cancel: " + name + " is being started again"
	case closeGreeting:
		release = m.closeClear()
		m.notice = "Arbor will not type " + name + "'s first message; tell it to read its brief"
	}
	return release
}

// closeType is y: claim the agent, then type "/close" through the checked
// path, in a command. Both run under the typing lock every window holds
// while it checks claims and types (the stale-brief nudge, an autopilot
// start), so nothing comes between the check and the typing. Esc or :close
// off stops the command before Enter; a claim it wrote after a cancel is
// given back by the command itself.
func (m *Model) closeType() tea.Cmd {
	r := &m.closing
	send := m.closeSend()
	if send == nil {
		release := m.closeClear()
		m.notice = "tmux can't be used from this window, so nothing was typed"
		return release
	}
	r.phase, r.busy = closeTyping, true
	r.token = strconv.Itoa(os.Getpid()) + "-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	r.claimUntil = time.Now().Add(closeClaimFor())
	r.transcript = closeTranscript(m.userHome, r.dir, r.oldID)
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	target, ws, key, token, until, name, transcript := r.target, m.ws, r.claimKey, r.token, r.claimUntil, r.shown(), r.transcript
	return func() tea.Msg {
		msg := closeTypedMsg{token: token, name: name}
		lock, err := ws.TypingLock(typingLockWait)
		if err != nil {
			msg.err = err
			return msg
		}
		defer lock.Release()
		if msg.err = ctx.Err(); msg.err != nil {
			return msg // cancelled before the claim
		}
		// The agent is claimed for this close, in every window, before
		// anything is typed; an autopilot run that owns it by now wins.
		if msg.err = ws.ClaimClose(key, workspace.CloseClaim{Token: token, Session: target.Session, Pane: target.Pane, Until: until}, time.Now()); msg.err != nil {
			return msg
		}
		defer func() {
			if ctx.Err() != nil { // cancelled meanwhile: the window let go of this close, so its claim goes back here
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
		msg.offset = fileSize(transcript)
		sendCtx, cancelSend := context.WithTimeout(ctx, 30*time.Second)
		defer cancelSend()
		msg.err = send(sendCtx, target, CloseText)
		return msg
	}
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

// errAutopilotOwns means an autopilot run owns the agent now.
var errAutopilotOwns = errors.New("an autopilot run owns it now (:autopilot off first)")

// closeUpdate takes the close's messages. The bool is false for any other.
func (m *Model) closeUpdate(msg tea.Msg) (tea.Cmd, bool) {
	r := &m.closing
	switch msg := msg.(type) {
	case leadKeepMsg:
		m.handleLeadKeep(msg)
		return nil, true
	case closeTypedMsg:
		if msg.token != r.token || r.phase != closeTyping {
			// A close that ended meanwhile (cancelled): its command gave its
			// claim back. Only "/close" left in a box is still worth a word.
			if r.phase == closeNone && (errors.Is(msg.err, errCommandLeft) || errors.Is(msg.err, errCommandMenuLeft)) {
				m.notice = "/close was left in " + common.CleanLine(msg.name, 30) + "'s input box without Enter; clear the box (or send it yourself)"
			}
			return nil, true
		}
		r.busy = false
		name := r.shown()
		switch {
		case errors.Is(msg.err, workspace.ErrCloseClaimed):
			r.token = "" // the claim is the other window's
			release := m.closeClear()
			m.notice = "Not closed: " + name + " is being closed in another window"
			return release, true
		case errors.Is(msg.err, errAutopilotOwns):
			release := m.closeClear()
			m.notice = "Not closed: " + name + ": " + msg.err.Error() + "; nothing was typed"
			return release, true
		case errors.Is(msg.err, errCommandMenuLeft):
			_ = m.closeLog("Close of " + common.Quoted(r.shown()) + " stopped: Claude's command menu did not put /close first; /close was left in its box without Enter")
			release := m.closeClear()
			m.notice = "Not closed: Claude's command menu in " + name + " does not put /close first, so Arbor did not press Enter; /close is left in its input box: clear it (is /close a command there?)"
			return release, true
		case errors.Is(msg.err, errCommandLeft):
			_ = m.closeLog("Close of " + common.Quoted(r.shown()) + " stopped: /close was left in its box without Enter")
			release := m.closeClear()
			m.notice = "Not closed: /close was left in " + name + "'s input box without Enter (the screen changed after it went in); send it yourself or clear the box. Arbor restarts nothing"
			return release, true
		case msg.err != nil:
			release := m.closeClear()
			m.notice = "Not closed: Arbor typed nothing into " + name + " (" + common.CleanLine(msg.err.Error(), 120) + "); try again when it is idle with an empty box"
			return release, true
		}
		now := m.oneNow()
		r.offset, r.readSize, r.prose, r.cancel = msg.offset, -1, false, nil
		r.phase, r.seen, r.ownerSince = closeWaiting, false, time.Time{}
		r.startBy, r.until, r.lastSeen = now.Add(closeSeenWait), now.Add(closeWait), now
		r.gen++
		_ = m.closeLog("Close of " + common.Quoted(r.shown()) + ": typed /close")
		m.notice = "Typed /close into " + name + "; Arbor starts it again as a new conversation once /close is done and it is idle (Esc or :close off cancels)"
		r.said = m.notice
		return closeTimer(closeSeenWait, closeTimeoutMsg{gen: r.gen}), true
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
		if msg.err == nil {
			r.claimUntil = msg.until
		}
		return nil, true
	case closeTimeoutMsg:
		if msg.gen != r.gen {
			return nil, true
		}
		switch r.phase {
		case closeWaiting:
			if expired, release := m.closeExpired(true); expired {
				return release, true
			}
			return closeTimer(m.closeNextCheck(), closeTimeoutMsg{gen: r.gen}), true
		case closeGreeting:
			return m.closeTimedOut(""), true
		case closeNone, closeConfirm, closeTyping, closeStopping, closeStarting:
		}
		return nil, true
	case closeSummaryMsg:
		if msg.token != r.token || r.phase != closeWaiting {
			return nil, true
		}
		r.busy, r.readSize = false, msg.size
		if msg.done {
			return m.closeStopNow(), true
		}
		if r.seen && !r.prose {
			// Idle on something else than the summary: /close asked a
			// question in plain words and waits for the owner.
			r.prose = true
			if r.ownerSince.IsZero() {
				r.ownerSince = m.oneNow()
			}
			m.closeShowWait()
		}
		return nil, true
	case closeStoppedMsg:
		cmd, _ := m.tv.Update(msg.inner)
		if msg.token != r.token {
			return cmd, true
		}
		return tea.Batch(cmd, m.closeStopped()), true
	case closeStartedMsg:
		if msg.token != r.token {
			return nil, true
		}
		return m.closeStarted(msg), true
	case closeGreetedMsg:
		if msg.token != r.token || r.phase != closeGreeting {
			return nil, true
		}
		r.busy = false
		name := r.shown()
		switch {
		case msg.owned:
			_ = m.closeLog("Close of " + common.Quoted(r.shown()) + ": an autopilot run owns the new conversation, so its first message was not typed")
			release := m.closeClear()
			m.notice = "Closed " + name + ", but an autopilot run owns it now, so Arbor did not type its first message"
			return release, true
		case msg.spoken || errors.Is(msg.err, errInputNotEmpty):
			release := m.closeClear()
			m.notice = "Closed " + name + "; you have talked to it already, so Arbor did not type its first message: tell it to read its brief (" + r.briefPath + ")"
			return release, true
		}
		if msg.err != nil {
			r.lastTry = m.oneNow()
			if errors.Is(msg.err, errPasteLeft) && !r.saidLeft {
				r.saidLeft = true
				m.notice = "Arbor's first message for " + name + " was left in its input box without Enter; send it yourself or clear the box"
			}
			return nil, true
		}
		_ = m.closeLog("Close of " + common.Quoted(r.shown()) + ": its first message was typed")
		release := m.closeClear()
		m.notice = "Closed " + name + ": it starts again from its brief"
		return release, true
	}
	return nil, false
}

// closeExpired ends the wait for /close when one of its deadlines has run
// out, and reports whether it did. byTimer: the timer asks, so a wait that
// needs the owner but has not been listed for closeWait (polls fail) ends
// too.
func (m *Model) closeExpired(byTimer bool) (bool, tea.Cmd) {
	r := &m.closing
	now := m.oneNow()
	switch {
	case !r.seen && now.After(r.startBy):
		return true, m.closeTimedOut("unseen")
	case r.ownerSince.IsZero() && now.After(r.until):
		return true, m.closeTimedOut("")
	case byTimer && !r.ownerSince.IsZero() && now.Sub(r.lastSeen) > closeWait:
		return true, m.closeTimedOut("unlisted")
	}
	return false, nil
}

// closeNextCheck is when the wait's timer should look again: at the nearest
// deadline that runs (at least a second from now).
func (m *Model) closeNextCheck() time.Duration {
	r := &m.closing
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
func (m *Model) closeRow() (agentsview.RestartRow, bool) {
	rows := m.agents.RestartRows()
	for _, x := range rows {
		if x.Key == m.closing.key {
			return x, true
		}
	}
	if r := &m.closing; r.node != "" {
		for _, x := range rows {
			if n := m.trackedNode(r.projectID, x.ListID); x.ListID != "" && n != nil && n.ID == r.node {
				r.key, r.listID = x.Key, x.ListID
				return x, true
			}
		}
	}
	return agentsview.RestartRow{}, false
}

// closeAuto lets a poll move a close on (closePollTick). Tests that drive the
// steps one by one turn it off and call closeAfterPoll.
var closeAuto = true

// closePollTick is closeAfterPoll after a successful agents poll.
func (m *Model) closePollTick() tea.Cmd {
	if !closeAuto {
		return nil
	}
	return m.closeAfterPoll()
}

// closeAfterPoll runs after every successful agents poll: the waits look
// again (the agent working on /close, needing the owner, idle again; the
// new conversation's box).
func (m *Model) closeAfterPoll() tea.Cmd {
	r := &m.closing
	now := m.oneNow()
	name := r.shown()
	switch r.phase {
	case closeWaiting:
		if r.busy {
			return nil
		}
		row, listed := m.closeRow()
		idle := listed && row.State == "idle" && row.LiveWorkers == 0 && !row.Startup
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
				m.closeShowWait()
			}
			if owner := row.State == "needs-you" || (r.prose && idle); !owner && !r.ownerSince.IsZero() {
				// The owner answered: the time it waited for them does not count.
				r.until = r.until.Add(now.Sub(r.ownerSince))
				r.ownerSince = time.Time{}
			}
		}
		if expired, release := m.closeExpired(false); expired {
			return release
		}
		renew := m.closeRenewClaim()
		if !idle {
			return renew
		}
		// Idle: done only when the last message since "/close" is its
		// closing summary (a question asked in plain words also ends idle).
		r.busy = true
		path, offset, last, token, project := r.transcript, r.offset, r.readSize, r.token, r.projectID
		return tea.Batch(renew, func() tea.Msg {
			size, done := closeSummaryIn(path, offset, last)
			return closeSummaryMsg{token: token, project: project, size: size, done: done}
		})
	case closeGreeting:
		if now.After(r.until) {
			return m.closeTimedOut("")
		}
		renew := m.closeRenewClaim()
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
				release := m.closeClear()
				m.notice = "Closed " + name + "; it is busy already, so Arbor did not type its first message: tell it to read its brief (" + path + ")"
				return tea.Batch(renew, release)
			}
			if t, why := autopilotUsable(x, m.agents.OwnPane()); why == "" && x.State == "idle" {
				target, found, sessionID = t, true, x.SessionID
			}
		}
		send := m.leadSend()
		if !found || send == nil {
			return renew
		}
		r.busy = true
		text := CloseFirstText(r.briefPath, r.decisions, closeTranscript(m.userHome, r.dir, r.oldID))
		ws, newTranscript, token := m.ws, closeTranscript(m.userHome, r.dir, sessionID), r.token
		return tea.Batch(renew, func() tea.Msg {
			// Right before typing: no autopilot run owns it, and nobody has
			// written to the new conversation yet.
			if autopilotOwnsAgent(ws, target.Session, target.Pane) {
				return closeGreetedMsg{token: token, owned: true}
			}
			if sessionID != "" && transcriptHasUserTurn(newTranscript) {
				return closeGreetedMsg{token: token, spoken: true}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			return closeGreetedMsg{token: token, err: send(ctx, target, text)}
		})
	case closeNone, closeConfirm, closeTyping, closeStopping, closeStarting:
	}
	return nil
}

// closeShowWait clears the close's own notice once the agent waits for the
// owner, so the bottom line shows "/close waits for you" (a notice is drawn
// in its place); any other notice stays.
func (m *Model) closeShowWait() {
	if r := &m.closing; r.said != "" && m.notice == r.said {
		m.notice = ""
	}
}

// closeRenewClaim keeps the claim ahead of the wait: once less than half of
// it is left (the wait was moved on while the agent needed the owner), or
// when the claim file no longer holds it (a damaged file was moved aside, in
// this window or another), it is claimed again for the whole time, in a
// command (the claim file's lock may be held by another window). A close that
// ends meanwhile cancels it, and a claim it wrote after that is given back by
// the command itself, as the typing command does.
func (m *Model) closeRenewClaim() tea.Cmd {
	r := &m.closing
	if r.token == "" || r.renewing || !m.closeClaimDue() {
		return nil
	}
	r.renewing = true
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	ws, key, token, until := m.ws, r.claimKey, r.token, time.Now().Add(closeClaimFor())
	claim := workspace.CloseClaim{Token: token, Session: r.target.Session, Pane: r.target.Pane, Until: until}
	name := r.shown()
	return func() tea.Msg {
		err := ws.ClaimClose(key, claim, time.Now())
		if err == nil && ctx.Err() != nil { // the close ended meanwhile: its claim goes back here
			if rerr := releaseClaim(ws, key, token); rerr != nil {
				return closeReleaseFailedMsg{name: name, until: until, err: rerr}
			}
		}
		return closeRenewedMsg{token: token, until: until, err: err}
	}
}

// closeClaimDue reports whether the claim is to be renewed: less than half of
// it is left, or the claim file does not hold it (or can't be read: the
// renewal moves a damaged file aside).
func (m *Model) closeClaimDue() bool {
	r := &m.closing
	if time.Until(r.claimUntil) <= closeClaimFor()/2 {
		return true
	}
	claims, err := m.ws.CloseClaims(time.Now())
	if err != nil {
		return true
	}
	_, held := claims[r.claimKey]
	return !held
}

// closeStopNow stops the agent the way :restart stops one. A refusal ends the
// close with :restart's reason; nothing was stopped.
func (m *Model) closeStopNow() tea.Cmd {
	r := &m.closing
	if autopilotOwnsAgent(m.ws, r.target.Session, r.target.Pane) {
		_ = m.closeLog("Close of " + common.Quoted(r.shown()) + " stopped: an autopilot run owns it now; nothing was restarted")
		name := r.shown()
		release := m.closeClear()
		m.notice = "Close of " + name + " stopped: an autopilot run owns it now; nothing was restarted"
		return release
	}
	r.phase = closeStopping
	var cmd tea.Cmd
	if why := m.keysIn(r.projectID, func() { cmd = closeStop(m, r.key) }); why != "" { // in the agent's own project
		m.notice = "Not paused: " + r.shown() + ": " + why
	}
	if cmd == nil {
		why := strings.TrimPrefix(m.notice, "Not paused: ")
		_ = m.closeLog("Close of " + common.Quoted(r.shown()) + " refused (" + common.CleanLine(why, 100) + "); nothing was restarted")
		release := m.closeClear()
		m.notice = "Not closed: " + why
		return release
	}
	m.notice = "Closing " + r.shown() + ": /close is done; stopping it..."
	token, project := r.token, r.projectID
	return func() tea.Msg { return closeStoppedMsg{token: token, project: project, inner: cmd()} }
}

// closeStopped runs once the stop's answer was taken in by the Tree, in the
// agent's project (msgProject): an agent it stopped is held as paused under
// its tmux name and started again as a new conversation, in a command.
func (m *Model) closeStopped() tea.Cmd {
	r := &m.closing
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
		why := strings.TrimPrefix(m.notice, "Not paused: ")
		release := m.closeClear()
		m.notice = "Not closed: " + why
		return release
	}
	if o := r.outside; o != nil {
		// From now on it is Arbor's: its record holds what its command line
		// held, which the new start reads (agentsview giveRoleBack, by name).
		n.AgentModel, n.SkipPermissions, n.AgentPermission = o.launch.Model, o.launch.Skip, o.launch.Permission
		n.AgentEffort, n.AgentFlags = o.launch.Effort(), o.flags
		tracking.Holding(n, r.name)
		n.AgentName = tracking.OwnerName(o.launch.Args) // its own --name, given again at every later start
	}
	// Held as paused under its tmux name while it starts, so a poll that
	// lists the new process ties it to this node (as a restart's start does).
	n.StoppedByRestart, n.Paused = false, true
	tracking.Stopped(n) // its old process, still listed a moment, is this paused row's (tracking Index.Stopped)
	n.LiveKey, n.ClaudeID = "tmux:"+r.name, "tmux:"+r.name
	_ = t.SetClaudeState(n.ID, "paused", tree.StatusIdle)
	m.persistKeys()
	r.phase = closeStarting
	m.notice = "Closing " + r.shown() + ": starting it again as a new conversation..."
	// The agent's record (session.json) keeps whether its permission prompts
	// were skipped: it holds after Arbor was quit and opened again, when this
	// run has no start record of the agent.
	start, dir, name, lead, token, project, skip := closeStart(m), r.dir, r.name, r.lead, r.token, r.projectID, n.SkipPermissions
	identify := m.agents.Identifier()
	return func() tea.Msg {
		st, err := start(context.Background(), dir, name, skip)
		var pstart, server string
		if err == nil {
			pstart, server = identify(context.Background(), st.PID)
		}
		decisions := ""
		if lead {
			decisions = newestDecisionsLog(dir)
		}
		return closeStartedMsg{token: token, project: project, st: st, start: pstart, server: server, decisions: decisions, err: err}
	}
}

// closeStarted takes the new conversation's start in, in the agent's project
// (msgProject): the node follows the new process and keeps the old
// conversation's id; a lead's first message
// waits for the new input box, any other agent is done. A start that failed
// leaves the node as a restart left it, so w brings the old conversation
// back.
func (m *Model) closeStarted(msg closeStartedMsg) tea.Cmd {
	r := &m.closing
	if r.phase != closeStarting {
		return nil
	}
	name := r.shown()
	t := m.keyStore().tree
	n := t.Get(r.node)
	if msg.err != nil {
		if n != nil {
			n.Paused, n.StoppedByRestart = false, true
			_ = t.SetClaudeState(n.ID, "", tree.StatusIdle)
			m.persistKeys()
		}
		_ = m.closeLog("Close of " + common.Quoted(r.shown()) + ": stopped, but the new conversation did not start (" + common.CleanLine(msg.err.Error(), 100) + ")")
		release := m.closeClear()
		m.notice = "Close of " + name + ": it was stopped, but the new conversation did not start (" + common.CleanLine(msg.err.Error(), 100) + "); w brings its old conversation back"
		return release
	}
	st := msg.st
	if n != nil {
		n.Paused, n.StoppedByRestart = false, false
		if r.oldID != "" && !slices.Contains(n.PrevResumeIDs, r.oldID) {
			n.PrevResumeIDs = append(n.PrevResumeIDs, r.oldID)
		}
		n.ResumeID = "" // the new conversation's id comes with the next poll
		tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Server: msg.server, Session: st.Name, ID: st.Pane, First: tracking.Proc{PID: st.PID, Start: msg.start}}, At: time.Now()})
		n.LiveKey, n.ClaudeID = "tmux:"+st.Name, "tmux:"+st.Name
		_ = t.SetClaudeState(n.ID, "", tree.StatusIdle)
		m.agents.NoteRestarted(agentsview.RestoreSpec{Runtime: tree.RuntimeClaude, Dir: r.dir, Name: r.name, Model: n.AgentModel, Skip: n.SkipPermissions,
			Role: n.AgentRole, Effort: n.AgentEffort, Permission: n.AgentPermission, Flags: n.AgentFlags, OwnerName: n.AgentName, ProjectID: r.projectID},
			agentsview.Restored{Name: st.Name, Pane: st.Pane, PID: st.PID})
		m.persistKeys()
	}
	line := "Agent " + common.Quoted(r.shown()) + " closed: started again as a new conversation"
	if r.oldID != "" {
		line += "; its old conversation " + r.oldID + " stays on disk (claude --resume " + r.oldID + " in " + r.dir + ")"
	}
	if st.Note != "" { // a wrapper shell left in its pane was busy (tmuxdesk.RestoreRecorded)
		line += "; " + st.Note + " (" + st.Name + ")"
	}
	_ = m.closeLog(line)
	if !r.lead {
		release := m.closeClear()
		m.notice = "Closed " + name + ": it starts again as a new conversation"
		if st.Note != "" {
			m.notice += ", as " + common.CleanLine(st.Name, 30) + " (the shell left in its pane " + leftWhy(st) + ")"
		}
		return release
	}
	r.phase, r.until, r.busy, r.lastTry = closeGreeting, m.oneNow().Add(closeGreetWait), false, time.Time{}
	r.newName, r.newPane, r.newPID, r.decisions = st.Name, st.Pane, st.PID, msg.decisions
	r.gen++
	m.notice = "Closing " + name + ": started as a new conversation; its first message follows once its input box is ready"
	return closeTimer(closeGreetWait, closeTimeoutMsg{gen: r.gen})
}

// closeTimedOut ends a wait whose time is up: the wait for /close restarts
// nothing, the first message's wait types nothing. why says which of the
// wait's deadlines ran out ("unseen": /close was never seen working;
// "unlisted": the agent waited for the owner but no poll listed it for the
// whole wait).
func (m *Model) closeTimedOut(why string) tea.Cmd {
	r := &m.closing
	name := r.shown()
	project := m.nameOfProject(r.projectID) // the lines below are written after closeClear forgets it
	var release tea.Cmd
	switch r.phase {
	case closeWaiting:
		release = m.closeClear()
		switch why {
		case "unseen":
			_ = m.logEventIn(project, "Close of "+common.Quoted(r.shown())+" stopped: it was never seen working on /close; nothing was restarted")
			m.notice = "Close of " + name + " stopped: it was not seen working on /close in " + common.Plural(int(closeSeenWait.Minutes()), "minute") + " (is /close a command there?); nothing was restarted"
		case "unlisted":
			_ = m.logEventIn(project, "Close of "+common.Quoted(r.shown())+" timed out: it was not listed while it waited for you; nothing was restarted")
			m.notice = "Close of " + name + " timed out: Arbor has not seen it listed for " + common.Plural(int(closeWait.Minutes()), "minute") + "; nothing was restarted"
		default:
			_ = m.logEventIn(project, "Close of "+common.Quoted(r.shown())+" timed out waiting for /close; nothing was restarted")
			m.notice = "Close of " + name + " timed out: /close did not finish, or it did not go idle, in " + common.Plural(int(closeWait.Minutes()), "minute") + "; nothing was restarted"
		}
	case closeGreeting:
		path := r.briefPath
		release = m.closeClear()
		m.notice = "Closed " + name + ", but Arbor could not type its first message in " + common.Plural(int(closeGreetWait.Minutes()), "minute") + "; tell it to read its brief (" + path + ")"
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
	return filepath.Join(userHome, ".claude", "projects", crew.Slug(d), id+".jsonl")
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
// message with text in it.
func assistantText(line []byte) (string, bool) {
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
func (m *Model) closeLog(text string) error {
	return m.logEventIn(m.nameOfProject(m.closing.projectID), text)
}
