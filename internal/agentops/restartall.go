package agentops

import (
	"context"
	"errors"
	"fmt"
	"os"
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
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// This file is :restart, in the palette (restart every idle agent so it
// picks up new Claude Code settings and keeps its conversation).
//
// The idea in plain words: Claude Code reads its settings when it starts. To
// make a running agent notice a change you have to stop it and start it again,
// and w already does that safely for one agent (pause, then resume with
// claude --resume in the same folder). :restart does the same for every agent
// that is idle, one after another, after one question that lists exactly who it
// will touch and who it leaves alone and why. Nothing is committed (a pause
// commits, a restart has no reason to: the folders and branches are not
// touched at all).
//
// It never restarts an agent that is working, one that needs you, one on a
// startup question, a paused one, a crew worker (it belongs to its lead), a
// Codex agent, a lead whose crew workers are still running (they live inside
// its process; a worker that ended on a BLOCKED report is not running), one
// with a command still running in the background (a dev server, a long
// build: it would die with the agent), or the agent in the tmux session Arbor
// itself runs in. It also leaves alone an agent whose
// conversation has no transcript in its folder (a fresh agent has an id
// before Claude Code writes anything): claude --resume could not bring it
// back, so stopping it would only end it.

// restartItem is one agent :restart will restart, with what the stop needs.
type restartItem struct {
	Row RestartRow
	// ProjectID is the project whose tree holds NodeID: the agent is restarted
	// there (restartFrom), whichever project is open.
	ProjectID string
	NodeID    string // its node in that project's tree, "" when it has none
	Own       bool   // Arbor started it (stopped like a pause); false: found running in tmux
	Session   string // own: the recorded tmux session, pane and pane process
	Pane      string
	PanePID   int
	Dir       string        // the folder it is started again in
	Name      string        // the tmux name the new agent gets
	Launch    RestartLaunch // outside: how it was launched, kept
	// LaunchRefused says its launch can't be carried over (restartItemFor's
	// refusal is LaunchOf's): an idle agent :restart counts as not restarted.
	LaunchRefused bool
	// Skip is whether Arbor started this very agent with the permission
	// prompts skipped, from its own node (own agents only).
	Skip bool
	Left tracking.Left
}

// restartSkip is an agent :restart leaves alone, with the reason.
type restartSkip struct {
	Name, Project, Why string
	// Unknown says the agent's program is one Arbor does not know: the
	// "for example" of a skip names another agent's reason first (example).
	Unknown bool
}

// example is the skipped agent a "for example" names: the first of a
// program Arbor knows, else the first.
func (run *restartRun) example() restartSkip {
	for _, s := range run.Skipped {
		if !s.Unknown {
			return s
		}
	}
	return run.Skipped[0]
}

// restartFail is an agent that was not restarted.
type restartFail struct{ Name, Why string }

// restartRun is the plan, and later the progress.
type restartRun struct {
	Passing  bool
	Items    []restartItem
	Skipped  []restartSkip
	Workers  int // crew workers left alone (one line in the pane, not one each)
	Next     int // the item being restarted
	CameBack []tracking.Left
	Done     []string
	Failed   []restartFail
	// Elsewhere are the agents that came back under another name, with why
	// ("z4 as z4-2 (the shell left in its pane is busy)").
	Elsewhere []string
	// LeftRunning are the idle agents not restarted because another copy of
	// their conversation runs (otherCopyWhy): the last line counts them as not
	// restarted and names them.
	LeftRunning []string
	// Refused are the idle agents not restarted because what they were
	// started with can't be carried over (a flag Arbor controls, their own
	// --settings): counted as not restarted and named, with the reason.
	Refused []restartFail
	// Scope is the project the run covers when :restart was given on its
	// heading (BeginRestartProject), "" for every project.
	Scope  string
	Others []restartOther
	ByHand []string
	Unsure []string
}

type restartOther struct {
	Name, Why string
	Planned   bool
}

const (
	restartingElsewhere = BeingBroughtBackElsewhere
	restartedElsewhere  = "was already brought back in another window"
)

func otherSkipWhy(why string) string {
	if why == restartingElsewhere {
		return "being brought back in another window"
	}
	return "already brought back in another window"
}

func (r *restartRun) otherWords() string {
	parts := make([]string, len(r.Others))
	for i, o := range r.Others {
		parts[i] = common.CleanLine(o.Name, 30) + " " + o.Why
	}
	return strings.Join(parts, "; ")
}

func (m *State) claimedElsewhere(conv string) bool {
	if conv == "" {
		return false
	}
	b := m.book()
	return b.startClaims[conv] == nil && b.restoreClaims[conv] == nil && m.host.StartClaimed(conv)
}

func (m *State) recordOfConversation(conv string) *tree.Node {
	if conv == "" {
		return nil
	}
	var found *tree.Node
	for _, n := range m.host.Tree().State().Nodes {
		if n.Type != tree.NodeAgent || n.ResumeID != conv || n.Status == tree.StatusKilled || n.Status == tree.StatusFolded {
			continue
		}
		if found != nil {
			return nil
		}
		found = n
	}
	return found
}

func recordMovedOn(n *tree.Node, conv string, pid int) bool {
	if n.Paused || n.StoppedByRestart || n.Outside || conv == "" || n.ResumeID != conv || pid <= 1 {
		return false
	}
	return n.Process.TmuxPID > 1 && n.Process.TmuxPID != pid && n.Process.AgentPID != pid
}

// of is " of PROJECT" for a run scoped to one project, "" for every project.
func (r *restartRun) of() string {
	if r.Scope == "" {
		return ""
	}
	return " of " + common.CleanLine(r.Scope, 30)
}

// restartStepMsg is the answer of restarting one agent.
type restartStepMsg struct {
	Index   int
	Project string // the project of the agent (MsgProject): the answer is recorded there
	Stopped bool   // the old process is gone
	// Pane is where the new process runs: session, pane and process, with
	// the process's identity (Host.Identifier).
	Pane tracking.Pane
	Err  error
	// ClaimKey is the start claim given back with this answer (startclaim.go).
	ClaimKey string
	Told     bool
	// Report is the report the start gave the agent
	// (tmuxdesk.WithReportSink), zero when it gave none.
	Report tmuxdesk.Report
	// WasState and WasStatus are the agent's state before the step held it
	// as paused: an agent that was not stopped gets them back.
	WasState  string
	WasStatus tree.NodeStatus
	Unsure    string
	Noted     string
}

// How long a restart waits for the old process to let go of its conversation
// before it starts the new one (a var so tests can shorten it).
var (
	restartRetryFor   = 20 * time.Second
	restartRetryEvery = 400 * time.Millisecond
)

// ---- the plan ----

const RestartWorking = "working right now"

// planRestart sorts the listed agents into those it will restart and those it
// skips (with a reason).
func (m *State) planRestart(rows []RestartRow, withoutCommands ...bool) *restartRun {
	run := &restartRun{}
	skip := func(r RestartRow, why string) {
		run.Skipped = append(run.Skipped, restartSkip{Name: r.Name, Project: r.Project, Why: why, Unknown: !programs.ByRuntime(r.Runtime).Known()})
	}
	for _, r := range rows {
		if !r.Worker && !r.NodeRow {
			r = m.CurrentProcess(r) // a row still showing the process a start replaced is the agent as it runs now
		}
		convWhy := ""
		if k := programs.ByRuntime(r.Runtime); !r.Worker && !r.NodeRow && k.Allows(programs.Restart) && !k.Learns(programs.ConversationListed) {
			r, convWhy = m.restartConversation(r)
		}
		clears := tmuxdesk.StopClears(programs.ByRuntime(r.Runtime), r.NotIdle)
		switch k := programs.ByRuntime(r.Runtime); {
		case r.Worker:
			run.Workers++
		case !r.NodeRow && m.belowShellWhy(m.nodeOfRow(r)) != "":
			skip(r, m.belowShellWhy(m.nodeOfRow(r)))
		case !k.Allows(programs.Restart) && !k.Allows(programs.Pause):
			skip(r, k.Rule(programs.Restart).Reason) // a program Arbor can neither restart nor resume
		case !r.NodeRow && !k.Allows(programs.Restart):
			skip(r, "a "+k.Name+" agent")
		case r.NodeRow && r.State == "paused":
			skip(r, "paused already (w resumes it)")
		case r.NodeRow:
			skip(r, r.State)
		case convWhy != "" && r.SessionID == "" && k.Learns(programs.ConversationNamed):
			skip(r, convWhy)
		case r.OwnHost:
			skip(r, "it runs in the tmux session Arbor is in, and a restart would start it under that session's name (start it in a session of its own, or with c)")
		case r.Startup:
			skip(r, "waiting on a startup question")
		case r.State == justRestarted:
			skip(r, "just restarted, try again in a moment")
		case r.State == "starting": // a "starting" row (agentsview StartingState): Arbor started it, and no poll has listed it yet
			skip(r, "still starting, try again in a moment")
		case r.State == "not finished starting": // ... for longer than a start takes (agentsview StartLateState): it may wait on a prompt
			skip(r, "has not finished starting; Enter opens it to see why")
		case r.State == "working":
			skip(r, RestartWorking)
		case clears && r.Ends:
			skip(r, r.NotIdle+"; if you changed your login or plan, :restart "+common.CleanLine(r.Name, 30)+" first, or wait until the limit resets")
		case r.NotIdle != "" && !clears:
			skip(r, r.NotIdle)
		case r.State == "needs-you" && !clears:
			skip(r, "waiting for you")
		case r.State == "" && !k.Learns(programs.ConversationNamed):
			skip(r, "not idle as far as Arbor can tell: it has not read its screen as idle yet")
		case r.State != "idle" && r.State != "" && !clears:
			skip(r, "not idle ("+common.CleanLine(r.State, 30)+")")
		case restartCrewWhy(r) != "":
			skip(r, restartCrewWhy(r))
		case convWhy != "":
			skip(r, convWhy)
		case r.SessionID == "" || r.TmuxName == "":
			skip(r, "Arbor can't find its session id yet")
			run.Passing = r.TmuxName != ""
		case m.leavesByHand && r.Outside:
			run.ByHand = append(run.ByHand, r.Name)
		default:
			if m.claimedElsewhere(r.SessionID) {
				run.Others = append(run.Others, restartOther{Name: r.Name, Why: restartingElsewhere})
				skip(r, otherSkipWhy(restartingElsewhere))
				continue
			}
			it, why := m.restartItemFor(r)
			if why != "" {
				if n := m.recordOfConversation(r.SessionID); n != nil && recordMovedOn(n, r.SessionID, r.PID) {
					run.Others = append(run.Others, restartOther{Name: r.Name, Why: restartedElsewhere})
					skip(r, otherSkipWhy(restartedElsewhere))
					continue
				}
			}
			if why == "" && it.NodeID != "" && m.book().stopping[it.NodeID] {
				why = "being paused right now"
			}
			if why == "" && it.NodeID != "" {
				why = m.startAgainRefusal(m.host.Tree().Get(it.NodeID))
			}
			if why == "" {
				if why = m.otherCopyWhy(r); why != "" {
					run.LeftRunning = append(run.LeftRunning, r.Name)
				}
			}
			if why == "" && programs.ByRuntime(r.Runtime).Learns(programs.ConversationListed) && !conversationSaved(r.SessionID, it.Dir) {
				why = "no saved transcript yet, so it can't be resumed" // short: :close and p say it on one bottom line
			}
			if why == "" && !slices.Contains(withoutCommands, true) {
				why = m.restartBackgroundWhy(r)
			}
			if why != "" {
				if it.LaunchRefused {
					run.Refused = append(run.Refused, restartFail{Name: r.Name, Why: why})
				}
				skip(r, why)
				continue
			}
			run.Items = append(run.Items, it)
		}
	}
	return run
}

// nodeOfRow is the record of a listed agent: the one the tracking rule binds
// to its listing (Claude Code), or the one record of the project known by
// its row key (a program tracked by its row key), the running one when paused
// ones share the key (tracking.RowRecord). nil when none, or more than one, is.
func (m *State) nodeOfRow(r RestartRow) *tree.Node {
	if tracking.ListsByProcess(r.Runtime) {
		return m.ClaudeNodeFor(r.ListID)
	}
	return tracking.RowRecord(m.agentNodes(), r.Key)
}

// restartConversation fills in the conversation of a listed agent whose
// program does not list it (conversationOf), or says why it can't be
// restarted.
func (m *State) restartConversation(r RestartRow) (RestartRow, string) {
	n := m.nodeOfRow(r)
	switch {
	case n == nil || n.Outside:
		return r, "Arbor has no record of this " + programs.ByRuntime(r.Runtime).Name + " agent in " + common.CleanLine(m.host.Project().Name, 30)
	case n.Paused || n.StoppedByRestart:
		return r, ""
	case namedUnknown(n) != "":
		return r, namedUnknown(n)
	case n.Process.TmuxSession == "" || n.Process.TmuxPane == "":
		return r, notInTmux + "stop it"
	}
	read := m.conversationNow
	if r.Ends {
		read = m.conversationToEnd
	}
	id, why := read(n)
	if why != "" {
		r.SessionID, _ = m.conversationKept(n)
		return r, why
	}
	r.SessionID = id
	return r, ""
}

// otherCopyWhy is the reason an agent is left alone because another process
// runs its conversation too (a claude --resume of it in another terminal), or
// "". Stopping it would be for nothing: the conversation can't be started
// again while that copy runs, so the agent would only stay stopped.
func (m *State) otherCopyWhy(r RestartRow) string {
	if r.SessionID == "" {
		return ""
	}
	for _, s := range m.host.AgentSessions() {
		if s.SessionID == r.SessionID && s.PID > 1 && s.PID != r.PID && s.ID != r.ListID && !listedProcessGone(s.PID) {
			return "another copy of its conversation runs in process " + strconv.Itoa(s.PID) + ", so it could not be started again"
		}
	}
	return ""
}

// conversationSaved reports whether Claude Code has saved the conversation id
// for an agent working in dir: its transcript is in the folder's own session
// folder (~/.claude/projects/<folder slug>/<id>.jsonl). Without it claude
// --resume can't continue the conversation. Tests replace it.
var conversationSaved = realConversationSaved

// realConversationSaved is conversationSaved itself.
func realConversationSaved(id, dir string) bool {
	home, err := os.UserHomeDir()
	if err != nil || home == "" || id == "" || dir == "" || strings.ContainsAny(id, "/\\") {
		return false
	}
	_, err = os.Stat(claudecode.TranscriptPath(home, crew.Slug(realOrClean(dir)), id))
	return err == nil
}

// restartCrewWhy is the reason a lead is left alone because of its workers, or
// "". LiveWorkers counts running workers only (agentsview.workerRunning). A
// crew Arbor could not read counts too: the workers may be running.
func restartCrewWhy(r RestartRow) string {
	switch {
	case r.LiveWorkers > 0:
		return common.Plural(r.LiveWorkers, "worker") + " still running"
	case r.CrewUnreadable:
		return "Arbor can't read its workers"
	}
	return ""
}

// restartBackgroundWhy is the reason an agent is left alone because a command
// it started is still running in the background (it would die with the
// agent), or "". When Arbor can't tell, the agent is left alone too.
func (m *State) restartBackgroundWhy(r RestartRow) string {
	r = m.CurrentProcess(r)
	return m.backgroundWhy(r.PID)
}

func (m *State) backgroundWhy(pid int) string {
	if pid <= 1 {
		return "Arbor can't check its background commands"
	}
	names, why := m.host.BackgroundCommands(pid)
	switch {
	case why != "":
		return "Arbor can't check its background commands"
	case len(names) == 0:
		return ""
	}
	shown := names
	if len(shown) > 3 {
		shown = shown[:3]
	}
	list := strings.Join(shown, ", ")
	if len(names) > 3 {
		list += ", ..."
	}
	if len(names) == 1 {
		return "a background command is still running (" + list + ")"
	}
	return common.Plural(len(names), "background command") + " are still running (" + list + ")"
}

type ModeReader interface {
	ModeAgain(id, dir string, skip bool, permission string) (bool, string)
}

type ModeTimer interface {
	ModeAt(id, dir string) time.Time
}

type IdentityReader interface {
	IdentityGone(role string, k programs.Kind) bool
	IdentityMode(role string) string
}

func (m *State) LeftOut(n *tree.Node, name string) tracking.Left {
	return m.leftOutIn(n, name, n.ResumeID, agentFolder(n))
}

func (m *State) leftOutIn(n *tree.Node, name, id, dir string) tracking.Left {
	mode := func(skip bool, permission string) (bool, string) {
		if k, ok := m.host.(ModeReader); ok {
			return k.ModeAgain(id, dir, skip, permission)
		}
		return skip, permission
	}
	modeAt := func() time.Time {
		if k, ok := m.host.(ModeTimer); ok {
			return k.ModeAt(id, dir)
		}
		return time.Time{}
	}
	kept := func() bool {
		ws := m.host.Workspace()
		if ws == nil {
			return false
		}
		_, ok := ws.KeptIdentityOf(id)
		return ok
	}
	gone := func(role string, k programs.Kind) bool {
		r, ok := m.host.(IdentityReader)
		return ok && r.IdentityGone(role, k)
	}
	named := func(role string) string {
		if r, ok := m.host.(IdentityReader); ok {
			return r.IdentityMode(role)
		}
		return ""
	}
	return tracking.LeftOut(n, name, tracking.Again{PromptKept: kept, IdentityGone: gone, IdentityMode: named, Mode: mode, ModeAt: modeAt})
}

type ModeKeeper interface {
	WithoutStraySkip(l RestartLaunch) RestartLaunch
}

// restartItemFor applies the checks w makes before it stops one agent, and
// returns what the stop needs or the reason it is refused.
func (m *State) restartItemFor(r RestartRow) (restartItem, string) {
	r = m.CurrentProcess(r)
	it := restartItem{Row: r, Name: r.Name}
	if r.Outside {
		// An agent Arbor did not start: the process must still be the one Arbor
		// adopted, alone in its conversation, and idle (w's own checks).
		probe := tracking.Probe(r.PID, r.ProcStart)
		if why := m.host.OutsideForkRefusal(probe); why != "" {
			return it, common.CleanLine(why, 100)
		}
		if why := m.host.OutsideStopRefusal(probe); why != "" {
			return it, common.CleanLine(why, 100)
		}
		if r.Cwd == "" || r.PID <= 1 || r.ProcStart == "" {
			return it, "Arbor can't confirm which process this is"
		}
		launch, why := m.host.LaunchOf(r.PID, r.ProcStart)
		if why != "" {
			it.LaunchRefused = true
			return it, why
		}
		if k, ok := m.host.(ModeKeeper); ok {
			launch = k.WithoutStraySkip(launch)
		}
		it.Launch, it.Dir, it.Name = launch, r.Cwd, firstNonEmpty(r.TmuxName, r.Name)
		if n := m.ClaudeNodeFor(r.ListID); n != nil && n.Outside {
			it.NodeID = n.ID
		}
		return it, ""
	}
	// An agent Arbor started: its node (in its project's tree, which the
	// engine works on now) holds the record of its tmux session, pane and
	// process.
	n := m.nodeOfRow(r)
	if n != nil && (n.Paused || n.StoppedByRestart) {
		// The listing of the process a pause or p of its record stopped
		// (tracking Index.Stopped): the record holds it as paused.
		it.NodeID = n.ID
		if m.book().stopping[n.ID] {
			return it, "being paused right now"
		}
		return it, "it was just stopped; w brings it back"
	}
	if n != nil && tracking.IdentityUnknown(n) || n == nil && m.host.TrackIndex().Undecided(r.ListID) {
		// Its record was written while ps could not read its process, or the
		// rule can't tell this listing's process yet: a poll reads it first.
		return it, tracking.UnknownIdentityWords
	}
	if n == nil {
		if id := m.stoppingNodeOf(r); id != "" {
			// Held as paused while a stop of it is on its way (a paused record
			// binds no process): the row is that agent, still listed.
			it.NodeID = id
			return it, "being paused right now"
		}
	}
	if n == nil || n.Outside {
		return it, "Arbor started it, but has no record of it in " + common.CleanLine(m.host.Project().Name, 30)
	}
	if info, ok := n.BranchInfo(); n.Type == tree.NodeAgent && (!ok || info.Worktree == "") {
		return m.restartInFolder(it, r, n)
	}
	plan, why := m.planOwn(n, true)
	if why != "" {
		return it, common.CleanLine(why, 100)
	}
	if plan.Session == "" || plan.Pane == "" || plan.PID <= 0 {
		return it, notInTmux + "stop it"
	}
	if r.Pane != plan.Pane || !sameFolder(realOrClean(r.Cwd), realOrClean(plan.Worktree)) {
		return it, "Arbor can't confirm which running agent this is (its tmux pane or folder doesn't match what Arbor recorded)"
	}
	it.Own, it.NodeID, it.Session, it.Pane, it.PanePID, it.Dir = true, n.ID, plan.Session, plan.Pane, plan.PID, plan.Worktree
	m.leaves(&it, n)
	it.Name = firstNonEmpty(plan.Session, strings.TrimPrefix(plan.Branch, "arbor/"))
	return it, ""
}

// CurrentProcess is the row as the agent runs now: a row that is still the
// process a :restart, :close or w of its record just replaced (the next poll
// lists the new one) stands for the record's new process (case "close right after restart" in agent-tracking.md),
// and the row of a program listed by its row key gets the process its record
// holds in that pane.
func (m *State) CurrentProcess(r RestartRow) RestartRow {
	if !tracking.ListsByProcess(r.Runtime) {
		if n := m.nodeOfRow(r); n != nil && r.PID <= 1 && r.Pane != "" && r.Pane == n.Process.TmuxPane && hasProcess(n) && !n.Outside {
			r.PID = n.Process.TmuxPID
		}
		return r
	}
	if n := m.ClaudeNodeFor(r.ListID); n != nil && !n.Outside && !n.Paused && !n.StoppedByRestart && n.Process.ReplacedPID > 1 && n.Process.ReplacedPID == r.PID {
		r.Outside, r.Pane, r.PID, r.ProcStart = false, n.Process.TmuxPane, n.Process.TmuxPID, n.Process.ClaudeStart
		r.TmuxName = firstNonEmpty(n.Process.TmuxSession, r.TmuxName)
		r.SessionID = n.ResumeID // a :close's new conversation: the id it gave (else "" until the poll reads it)
		// Its state is the replaced process's, read before the start: the
		// new one may be working already. Not idle until a poll reads it.
		r.State = justRestarted
	}
	return r
}

// justRestarted is the state of a row CurrentProcess moved onto the process
// a start just put in its place, until a poll lists that process.
const justRestarted = "just restarted"

// stoppingNodeOf is the node a stop is on its way for whose recorded
// process is the row's (its pane and pid), "" for none.
func (m *State) stoppingNodeOf(r RestartRow) string {
	if r.PID <= 1 || r.Pane == "" {
		return ""
	}
	for id := range m.book().stopping {
		if n := m.host.Tree().Get(id); n != nil && n.Process.TmuxPane == r.Pane && n.Process.TmuxPID == r.PID {
			return id
		}
	}
	return ""
}

// restartInFolder is restartItemFor for an agent Arbor started in the project
// folder itself, with no worktree of its own. A pause needs a worktree (it
// commits its work first); a restart commits nothing and touches no folder, so
// it only needs to be sure which running agent this is: the tmux session, pane
// and process Arbor recorded, and the folder it works in, must all match.
func (m *State) restartInFolder(it restartItem, r RestartRow, n *tree.Node) (restartItem, string) {
	proj := m.host.Project()
	dir := firstNonEmpty(n.ClaudeCwd, "")
	switch {
	case proj.IsPersonal() || !filepath.IsAbs(proj.Path):
		return it, "This needs a project folder"
	case n.Status == tree.StatusFolded:
		return it, "This agent is already folded"
	case n.Process.TmuxSession == "" || n.Process.TmuxPane == "" || n.Process.TmuxPID <= 0:
		return it, notInTmux + "stop it"
	case dir == "" || !filepath.IsAbs(dir):
		return it, "Arbor doesn't know which folder it works in"
	case r.Pane != n.Process.TmuxPane || !sameFolder(realOrClean(r.Cwd), realOrClean(dir)):
		return it, "Arbor can't confirm which running agent this is (its tmux pane or folder doesn't match what Arbor recorded)"
	}
	it.Own, it.NodeID, it.Session, it.Pane, it.PanePID, it.Dir = true, n.ID, n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID, dir
	it.Name = n.Process.TmuxSession
	m.leaves(&it, n)
	return it, ""
}

func (m *State) leaves(it *restartItem, n *tree.Node) {
	it.Left = m.leftOutIn(n, common.CleanLine(it.Row.Name, 30), it.Row.SessionID, it.Dir)
	it.Skip = n.SkipPermissions && !it.Left.Barred
}

// BeginRestartAll is :restart: it works out who can be restarted and asks.
func (m *State) BeginRestartAll() tea.Cmd { return m.beginRestartAll(true) }

func (m *State) beginRestartAll(leaveByHand bool) tea.Cmd {
	if m.fold != nil {
		m.host.SetNotice("A pane is already open")
		return nil
	}
	if m.newStartUnderWay() {
		m.host.SetNotice("Nothing was restarted: " + startUnderWay)
		return nil
	}
	rows := withListedLeads(m.host.RestartRows())
	if m.listNotReadFor(rows) {
		m.host.SetNotice(agentListNotRead)
		return nil
	}
	run := m.planRestartMany(rows, leaveByHand)
	if len(run.Items) == 0 {
		m.host.SetNotice("No agent can be restarted right now" + run.noneDetail())
		return nil
	}
	m.fold = &agentFold{Phase: foldReady, Mode: modeRestartAll, Restart: run}
	m.host.SetNotice(m.restartHint())
	return nil
}

// ---- the pane ----

func (m *State) restartHint() string {
	f := m.fold
	run := f.Restart
	if f.Phase == foldWorking {
		return fmt.Sprintf("Restarting %d of %d...", min(run.Next+1, len(run.Items)), len(run.Items))
	}
	left := ""
	if len(run.LeftRunning) > 0 {
		left = "; " + run.leftRunningWords("stays", "stay")
	}
	if len(run.Refused) > 0 {
		left += "; " + run.refusedWords("is left alone", "are left alone")
	}
	if len(run.ByHand) > 0 {
		left += "; " + run.byHandWords()
	}
	if lost := run.leftWords(); lost != "" {
		left += "; " + lost
	}
	return "Restart " + common.Plural(len(run.Items), "idle agent") + run.of() + "? y/n (each keeps its conversation" + left + "; " +
		agentNames(run.itemNames()) + ")"
}

func (r *restartRun) itemNames() []string {
	names := make([]string, len(r.Items))
	for i, it := range r.Items {
		names[i] = it.Row.Name
	}
	return names
}

func (r *restartRun) leftWords() string {
	var all []tracking.Left
	for _, it := range r.Items {
		all = append(all, it.Left)
	}
	return tracking.LeftList(all)
}

func (r *restartRun) noneDetail() string {
	detail := ""
	switch {
	case len(r.Skipped) > 0:
		ex := r.example()
		detail = " (" + common.Plural(len(r.Skipped), "agent") + " skipped, for example " + ex.Name + ": " + ex.Why + ")"
	case r.Workers > 0:
		detail = " (" + common.Plural(r.Workers, "crew worker") + " belong to their leads)"
	case len(r.ByHand) > 0:
		return " (" + r.byHandWords() + ")"
	}
	if len(r.ByHand) > 0 {
		detail += "; " + r.byHandWords()
	}
	return detail
}

func (r *restartRun) byHandWords() string {
	one := "it"
	if len(r.ByHand) > 1 {
		one = "one"
	}
	return strconv.Itoa(len(r.ByHand)) + " left out: started by hand, :restart NAME takes " + one
}

// refusedWords names the agents whose launch can't be carried over, each
// with its reason, with the verb for one or for several.
func (r *restartRun) refusedWords(one, several string) string {
	parts := make([]string, len(r.Refused))
	for i, f := range r.Refused {
		parts[i] = common.CleanLine(f.Name, 30) + " (" + common.CleanLine(f.Why, 120) + ")"
	}
	s := strings.Join(parts, ", ")
	switch {
	case len(parts) == 1 && one != "":
		s += " " + one
	case len(parts) > 1 && several != "":
		s += " " + several
	}
	return s
}

// leftRunningWords names the agents left running because another copy of
// their conversation is open, with the verb for one or for several:
// "fa stays running: another copy of its conversation is open".
func (r *restartRun) leftRunningWords(one, several string) string {
	names := make([]string, len(r.LeftRunning))
	for i, n := range r.LeftRunning {
		names[i] = common.CleanLine(n, 30)
	}
	if len(names) == 1 {
		return names[0] + " " + one + " running: another copy of its conversation is open"
	}
	return strings.Join(names, ", ") + " " + several + " running: other copies of their conversations are open"
}

// restartHow is the question's account of what a restart does, naming how
// each program among the items continues its conversation (its row's resume
// words; Claude Code's is its --resume flag).
func restartHow(items []restartItem) string {
	var ways []string
	settings := "Claude Code settings"
	for _, it := range items {
		k := programs.ByRuntime(it.Row.Runtime)
		way := k.Program + " --resume"
		if l := k.Launch(); !k.Learns(programs.ConversationListed) && len(l.Resume) > 0 {
			way = k.Program + " " + l.Resume[0]
			settings = "settings"
		}
		if !slices.Contains(ways, way) {
			ways = append(ways, way)
		}
	}
	if len(ways) == 0 {
		ways = []string{programs.ByRuntime("").Program + " --resume"}
	}
	return "Each one is stopped and started again with " + strings.Join(ways, " or ") + " in its own folder, under its own name, " +
		"continuing its own conversation, one after another. Nothing is committed and no folder or branch is touched. " +
		"Use it to make agents pick up new " + settings + ".\n\n"
}

// restartView draws the pane.
func (m *State) restartView() string {
	run := m.fold.Restart
	working := m.fold.Phase == foldWorking
	var b strings.Builder
	if working {
		b.WriteString("Restarting " + common.Plural(len(run.Items), "agent") + run.of() + "\n\n")
	} else {
		b.WriteString("Restart " + common.Plural(len(run.Items), "idle agent") + run.of() + "?\n\n")
		b.WriteString(restartHow(run.Items))
	}
	b.WriteString("Will restart:\n")
	for i, it := range run.Items {
		mark := ""
		if !it.Own {
			mark = " [not started by Arbor]"
		}
		status, wayOut := "", it.Left.WayOut(common.CleanLine(it.Row.Name, 40))
		if tmuxdesk.StopClears(programs.ByRuntime(it.Row.Runtime), it.Row.NotIdle) {
			status = "; its usage limit notice will be dismissed"
		}
		if working {
			status, wayOut = "  "+run.status(i), ""
		}
		b.WriteString("  " + common.CleanLine(it.Row.Name, 40) + " (" + common.CleanLine(it.Row.Project, 30) + ")" + mark + it.Left.Words() + wayOut + status + "\n")
	}
	if len(run.ByHand) > 0 {
		b.WriteString("\nLeft out (started by hand; :restart NAME takes one): " + agentNames(run.ByHand) + "\n")
	}
	if len(run.Skipped) > 0 || run.Workers > 0 {
		b.WriteString("\nSkipped:\n")
		if run.Workers > 0 {
			b.WriteString("  " + common.Plural(run.Workers, "crew worker") + ": they belong to their leads\n")
		}
		for _, s := range run.Skipped {
			b.WriteString("  " + common.CleanLine(s.Name, 40) + " (" + common.CleanLine(s.Project, 30) + "): " + s.Why + "\n")
		}
	}
	if working {
		b.WriteString("\nWorking, one at a time...")
	} else {
		b.WriteString("\ny restarts   n cancels")
	}
	return b.String()
}

// status is how one item stands during the run.
func (r *restartRun) status(i int) string {
	for _, o := range r.Others {
		if o.Planned && o.Name == r.Items[i].Row.Name && i < r.Next {
			return otherSkipWhy(o.Why)
		}
	}
	for _, f := range r.Failed {
		if f.Name == r.Items[i].Row.Name && i < r.Next {
			return "failed: " + common.CleanLine(f.Why, 80)
		}
	}
	switch {
	case i < r.Next:
		return "restarted"
	case i == r.Next:
		return "restarting..."
	}
	return "waiting"
}

// restartKey takes a key while the :restart pane is open.
func (m *State) restartKey(msg tea.KeyMsg) tea.Cmd {
	f := m.fold
	key := msg.String()
	if f.Phase == foldWorking {
		m.host.SetNotice("Still restarting; the agents already done are fine, the rest follow one at a time")
		return nil
	}
	switch key {
	case "n", "esc":
		m.closeFold()
		m.host.SetNotice("Nothing was restarted")
	case "y":
		if m.newStartUnderWay() {
			m.host.SetNotice("Nothing was stopped: " + startUnderWay)
			return nil
		}
		f.Phase = foldWorking
		f.Restart.Next = 0
		return m.restartFrom(0)
	}
	return nil
}

// ---- one agent at a time ----

// restartStep starts restarting item i. The agent's node is held as paused
// for the few seconds between its stop and its start, so a poll that does not
// list it can't take it for an ended agent (a pause does the same).
func (m *State) restartStep(i int) tea.Cmd {
	run := m.fold.Restart
	it := run.Items[i]
	run.Next = i
	m.host.SetNotice(fmt.Sprintf("Restarting %s (%d of %d)...", it.Row.Name, i+1, len(run.Items)))
	wasState, wasStatus, noted := "", tree.StatusIdle, ""
	if n := m.host.Tree().Get(it.NodeID); n != nil {
		wasState, wasStatus = n.ClaudeState, n.Status
		moveTo(n, it.Row.SessionID)
		if !it.Own && n.ClaudeCwd == "" {
			n.ClaudeCwd = it.Row.Cwd
		}
		var err error
		if noted, err = m.noteStop(n, stopNoteOf(stopToRestart, it)); err != nil {
			out := restartStepMsg{Index: i, Project: m.host.Project().ID, ClaimKey: it.Row.SessionID, WasState: wasState, WasStatus: wasStatus, Err: err}
			return func() tea.Msg { return out }
		}
		n.Paused = true
		m.notePaused(n)
		_ = m.host.Tree().SetClaudeState(n.ID, "paused", tree.StatusIdle)
		m.host.Persist()
	}
	host, project, identify := m.host, m.host.Project().ID, m.host.Identifier()
	node := m.host.Tree().Get(it.NodeID)
	reported, oldReport := reports(node), ""
	if reported {
		oldReport = node.ReportAs
	}
	var handover *tree.Handover
	if node != nil {
		handover = node.Handover
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 4*foldTimeout)
		defer cancel()
		out := restartStepMsg{Index: i, Project: project, ClaimKey: it.Row.SessionID, WasState: wasState, WasStatus: wasStatus, Noted: noted}
		ctx = tmuxdesk.WithReportSink(tracking.StartAgainContext(ctx, it.Left), &out.Report)
		ctx = tracking.WithHandover(ctx, handover, &out.Told)
		if reported {
			ctx = tmuxdesk.WithOldReport(tmuxdesk.WithReported(ctx, it.Row.SessionID), oldReport)
		}
		if out.Err = checkStarts(host); out.Err != nil {
			return out
		}
		if out.Err = restartStop(ctx, host, it); out.Err != nil {
			return out
		}
		out.Stopped = true
		start := time.Now()
		for {
			if why, _ := codexAlreadyRuns(ctx, it.Row.Runtime, it.Row.SessionID); why != "" {
				out.Err = tmuxdesk.NothingStarted(errors.New(why))
				if time.Since(start) > restartRetryFor || ctx.Err() != nil {
					return out
				}
				time.Sleep(restartRetryEvery)
				continue
			}
			if it.Own {
				out.Pane.Session, out.Pane.ID, out.Pane.First.PID, out.Err = host.ResumeAgent(ctx, programs.ByRuntime(it.Row.Runtime).Runtime, it.Row.SessionID, it.Dir, it.Name, it.Skip)
			} else {
				out.Pane.Session, out.Pane.ID, out.Pane.First.PID, out.Err = host.ResumeKeeping(ctx, it.Row.SessionID, it.Dir, it.Name, it.Launch)
			}
			// The old process may still be letting go of its conversation.
			if out.Err == nil && out.Pane.First.PID > 1 {
				out.Pane.First.Start, out.Pane.Server = identify(ctx, out.Pane.First.PID)
			}
			if p, runs := tmuxdesk.LatePane(out.Err); runs {
				out.Pane = tracking.Pane{Session: p.Session, ID: p.Pane, First: tracking.Proc{PID: p.PID}}
				if out.Pane.First.Start, out.Pane.Server = identify(ctx, p.PID); out.Pane.First.Start != "" {
					out.Err = nil
				}
			}
			if out.Err == nil || !errors.Is(out.Err, tmuxdesk.ErrConversationRuns) ||
				time.Since(start) > restartRetryFor || ctx.Err() != nil {
				if out.Err == nil && out.Pane.First.PID > 1 {
					why, unsure := resumeEndedAtOnce(ctx, identify, out.Pane.First.PID, out.Pane.First.Start, startedGone(host))
					if why != "" {
						out.Err = tmuxdesk.NothingStarted(errors.New(why))
					}
					out.Unsure = unsure
				}
				return out
			}
			time.Sleep(restartRetryEvery)
		}
	}
}

// restartStop is the stop step of a restart: the agent's process ends and
// nothing is started. An agent Arbor started is put back from beside Arbor
// first and stopped only when its tmux session, pane and process are the ones
// recorded; one Arbor did not start is stopped only when its process is the
// one recorded.
func restartStop(ctx context.Context, host Host, it restartItem) error {
	if !it.Own {
		return host.OutsideStop(ctx, it.Row.PID, it.Row.ProcStart)
	}
	// A pane shown beside Arbor sits in Arbor's session: put it back first.
	if err := host.PutBackShown(ctx, it.Pane); err != nil {
		var w interface{ IsWarning() bool }
		if !asWarning(err, &w) {
			return fmt.Errorf("could not put the agent back from beside Arbor (%s)", common.CleanLine(err.Error(), 80))
		}
	}
	stop, err := stopOwnAgent(ctx, host, it.Row.Runtime, it.Session, it.Pane, it.PanePID, true)
	if err != nil {
		return err
	}
	if stopResultOf(stop) != stopStopped {
		return fmt.Errorf("the agent Arbor started %s", common.CleanLine(stop, 100))
	}
	return nil
}

// ---- one agent, stopped and not started again ----
//
// The inbox's p on an idle specialist (internal/app/inbox_requests.go) stops
// that one agent the way :restart stops it, with the same plan and the same
// refusals, and does not start it again: its node is left as an agent stopped
// by a restart, so w (or R) brings it back with its conversation.

// stopOneMsg is the answer of StopLikeRestart's stop.
type stopOneMsg struct {
	NodeID, Name string
	Project      string // the project whose tree holds the node (MsgProject)
	Err          error
	// WasState and WasStatus are the agent's state before p held it as
	// paused: an agent that was not stopped gets them back.
	WasState  string
	WasStatus tree.NodeStatus
	Noted     string
	Note      stopNote
	Answer    *Answer
}

// StopLikeRestart stops the listed agent with this row key the way :restart
// stops one, after the same checks (an agent that is not idle, a lead with
// running workers, one with a background command, one that can't be resumed
// later ... is refused, with :restart's reason as the notice). The engine
// works on the agent's own project (the shell sees to it). Its node then shows
// as stopped by a restart.
func (m *State) StopLikeRestart(key string) tea.Cmd { return m.stopLikeRestart(key, false) }

func (m *State) StopToStartAgain(key string) tea.Cmd { return m.stopLikeRestart(key, true) }

func (m *State) stopLikeRestart(key string, again bool) tea.Cmd {
	found, ok := m.restartRowWith(key)
	var asked []RestartRow
	if ok {
		asked = []RestartRow{found}
	}
	if m.listNotReadFor(asked) {
		m.refuse(notPaused(agentListNotRead))
		return nil
	}
	if again && m.newStartUnderWay() {
		m.refuse(notPaused(startUnderWay))
		return nil
	}
	row := &found
	if !ok {
		m.refuse(notPaused("That agent is not on the list any more"))
		return nil
	}
	row.Ends = again
	name := common.CleanLine(row.Name, common.MaxTitleRunes)
	run := m.planRestart([]RestartRow{*row})
	switch {
	case run.Workers > 0:
		m.refuse(notPausedNamed("", name+" is a crew worker, which belongs to its lead"))
		return nil
	case len(run.Skipped) > 0:
		m.refuse(notPausedNamed(name, run.Skipped[0].Why))
		return nil
	case len(run.Items) != 1:
		m.refuse(notPausedNamed("", "Arbor can't stop "+name+" right now"))
		return nil
	}
	it := run.Items[0]
	n := m.host.Tree().Get(it.NodeID)
	if n == nil {
		m.refuse(notPausedNamed("", "Arbor has no record of "+name+" in "+common.CleanLine(m.host.Project().Name, 30)))
		return nil
	}
	if why := m.paneOn(n.ID); why != "" {
		m.refuse(notPausedNamed(name, why))
		return nil
	}
	if m.book().stopping == nil {
		m.book().stopping = map[string]bool{}
	}
	m.book().stopping[n.ID] = true // until its answer: p again and :restart leave it alone
	// Held as paused while it stops, so a poll that no longer lists it can't
	// take it for an ended agent (the restart does the same).
	why := stopLike
	if again {
		why = stopToClose
	}
	wasState, wasStatus, note := n.ClaudeState, n.Status, stopNoteOf(why, it)
	moveTo(n, it.Row.SessionID)
	if n.ClaudeCwd == "" {
		n.ClaudeCwd = it.Dir
	}
	noted, err := m.noteStop(n, note)
	if err != nil {
		out := stopOneMsg{NodeID: n.ID, Name: row.Name, Project: m.host.Project().ID, Err: err, WasState: wasState, WasStatus: wasStatus, Answer: m.asked}
		return func() tea.Msg { return out }
	}
	n.Paused = true
	m.notePaused(n)
	tracking.Stopped(n) // its listing is the paused row's while the stop is on its way (tracking Index.Stopped)
	_ = m.host.Tree().SetClaudeState(n.ID, "paused", tree.StatusIdle)
	m.host.Persist()
	m.host.SetNotice("Pausing " + name + "...")
	host, id, listed, project, answer := m.host, n.ID, row.Name, m.host.Project().ID, m.asked
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 4*foldTimeout)
		defer cancel()
		var err error
		if again {
			err = checkStarts(host)
		}
		if err == nil {
			err = restartStop(ctx, host, it)
		}
		return stopOneMsg{NodeID: id, Name: listed, Project: project, Err: err, WasState: wasState, WasStatus: wasStatus, Noted: noted, Note: note, Answer: answer}
	}
}

// paneOn says why a stop of the agent node id, in the project the engine
// works on now, must wait for the open pane: a :restart run (it may restart
// that agent) or a pane about that very agent. "" when nothing open is about
// it: a pane about another agent, in this project or another, is no reason.
func (m *State) paneOn(id string) string {
	switch f := m.fold; {
	case f == nil:
		return ""
	case f.Restart != nil:
		return ":restart is under way"
	case f.Plan.Project == m.host.Project().ID && (f.Plan.ChildID == id || f.Plan.ParentID == id):
		return "a pane about it is open"
	}
	return ""
}

// handleStopOne takes the answer: a stopped agent's node is marked stopped by
// a restart (w restores it); one that was not stopped goes back as it was.
func (m *State) handleStopOne(msg stopOneMsg) {
	startsAgain := false
	defer func() {
		if !startsAgain {
			m.stopAnswered(msg.Noted)
		}
	}()
	if !m.book().stopping[msg.NodeID] {
		return // not a stop this Arbor is waiting for: never over another's result
	}
	delete(m.book().stopping, msg.NodeID)
	t := m.host.Tree()
	n := t.Get(msg.NodeID)
	if msg.Err != nil {
		if n != nil {
			n.Paused = false
			delete(m.book().pausedAt, n.ID)
			tracking.ForgetReplaced(n) // not stopped: its process is its own again
			_ = t.SetClaudeState(n.ID, msg.WasState, msg.WasStatus)
			m.host.Persist()
		}
		m.tell(msg.Answer, notPausedNamed(common.CleanLine(msg.Name, common.MaxTitleRunes), common.CleanLine(msg.Err.Error(), 100)))
		m.host.LogEvent("Agent " + common.Quoted(msg.Name) + ": pause refused (" + common.CleanLine(msg.Err.Error(), 100) + ")")
		return
	}
	switch {
	case n != nil && n.Outside:
		// An agent Arbor did not start: the change a restart makes when it
		// stopped one and could not start it again. It stays paused, and w
		// resumes it.
		m.pauseOutside(n, firstNonEmpty(msg.Note.Session, n.Process.TmuxSession), tracking.NotedLaunch(msg.Note))
		m.host.Persist()
	case n != nil:
		m.stoppedAsRestart(n)
		m.host.Persist()
	}
	startsAgain = n != nil && msg.Note.For == stopToClose && m.stopStandsUntilStart(msg.Noted)
	m.tell(msg.Answer, Outcome{Kind: WasPaused, Reason: "Paused " + common.CleanLine(msg.Name, common.MaxTitleRunes) + "; its conversation is kept, w brings it back"})
	m.host.LogEvent("Agent " + common.Quoted(msg.Name) + " paused (stopped as a restart would; w restores it)")
}

// asWarning reports whether err (or one it wraps) is only a warning.
func asWarning(err error, target *interface{ IsWarning() bool }) bool {
	for e := err; e != nil; {
		if w, ok := e.(interface{ IsWarning() bool }); ok && w.IsWarning() {
			*target = w
			return true
		}
		u, ok := e.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		e = u.Unwrap()
	}
	return false
}

func (m *State) handleRestartStep(msg restartStepMsg) tea.Cmd {
	defer m.releaseStart(msg.ClaimKey) // after the answer is written, under the project's lock (startclaim.go)
	defer m.stopAnswered(msg.Noted)
	f := m.fold
	if f == nil || f.Mode != modeRestartAll || f.Restart == nil || msg.Index != f.Restart.Next {
		return nil
	}
	run := f.Restart
	it := run.Items[msg.Index]
	if it.ProjectID != m.host.Project().ID {
		return nil // never recorded in another project's tree (node ids repeat across projects)
	}
	t := m.host.Tree()
	n := t.Get(it.NodeID)
	switch {
	case msg.Err == nil:
		run.Done = append(run.Done, it.Row.Name)
		if why := m.host.StartNote(msg.Pane.Session); why != "" && it.Own {
			run.Elsewhere = append(run.Elsewhere, common.CleanLine(it.Row.Name, 30)+" as "+common.CleanLine(msg.Pane.Session, 30)+" ("+why+")")
		}
		if n != nil {
			spec := m.restartedSpec(it, n) // what it was started with, before the node changes
			n.Paused, n.StoppedByRestart = false, false
			m.startAnswered(n, nil)
			if n.Outside { // now an agent Arbor started
				tracking.Unadopt(n)
				n.Kept = true
				tracking.KeepLaunched(n, launchedBy(it.Launch, ""))
				adoptedAsked(n, it.Row.TmuxName)
			}
			n.SkipPermissions = n.SkipPermissions && !it.Left.Barred
			tracking.WriteProcess(n, tracking.Written{Pane: msg.Pane, At: time.Now()}) // a new process
			m.noteOwnStart(n)
			tracking.Replacing(n, tracking.Proc{PID: it.Row.PID, Start: it.Row.ProcStart}) // the row's process, listed until the next poll
			keepContinued(n, it.Row.SessionID)
			tracking.HandoverMoved(n, msg.Told, it.Row.SessionID)
			m.takeReport(n, msg.Report)
			if msg.Pane.Session != "" {
				startedAs(n, msg.Pane.Session) // restore.go
			}
			_ = t.SetClaudeState(n.ID, "", tree.StatusIdle)
			// Arbor started it in this run: its "starting" row, its skip and
			// identity under the name it runs as now, and never "outside".
			m.host.NoteRestarted(spec, RestoreResult{Pane: msg.Pane})
			m.host.Persist()
			it.Left = saidModel(it.Left, n)
		}
		m.host.LogEvent("Agent " + common.Quoted(it.Row.Name) + " restarted in " + it.Dir + it.Left.Words())
		run.CameBack = append(run.CameBack, it.Left)
		if msg.Unsure != "" {
			m.host.LogEvent("Agent " + common.Quoted(it.Row.Name) + ": " + msg.Unsure)
		}
	case !msg.Stopped:
		// Nothing was stopped: it keeps running as it was.
		run.Failed = append(run.Failed, restartFail{it.Row.Name, "not stopped: " + common.CleanLine(msg.Err.Error(), 100)})
		if n != nil {
			n.Paused = false
			m.startAnswered(n, nil)
			_ = t.SetClaudeState(n.ID, msg.WasState, msg.WasStatus)
			m.host.Persist()
		}
		m.host.LogEvent("Agent " + common.Quoted(it.Row.Name) + ": restart refused (" + common.CleanLine(msg.Err.Error(), 100) + ")")
	default:
		// Stopped, but not started again: it stays paused, and w resumes it.
		if _, runs := tmuxdesk.RunsIn(msg.Err); runs {
			run.Done = append(run.Done, it.Row.Name)
		} else if startSaysItself(msg.Err) {
			run.Unsure = append(run.Unsure, common.CleanLine(it.Row.Name, 30))
		} else {
			run.Failed = append(run.Failed, restartFail{it.Row.Name, restartNotStartedWhy(msg.Err)})
		}
		if n != nil {
			if n.Outside { // the same change w makes when it stops an adopted agent
				m.pauseOutside(n, it.Row.TmuxName, launchedBy(it.Launch, ""))
			}
			n.Paused = true
			m.startAnswered(n, msg.Err)
			m.takeReport(n, msg.Report)
			_ = t.SetClaudeState(n.ID, "paused", tree.StatusIdle)
			m.host.Persist()
		}
		if startSaysItself(msg.Err) {
			m.host.LogEvent("Agent " + common.Quoted(it.Row.Name) + " stopped by :restart; " + common.CleanLine(msg.Err.Error(), 200))
		} else {
			m.host.LogEvent("Agent " + common.Quoted(it.Row.Name) + " stopped by :restart but not started again (" + common.CleanLine(msg.Err.Error(), 100) + ")")
		}
	}
	run.Next++
	return m.restartFrom(run.Next)
}

func restartNotStartedWhy(err error) string {
	why := "stopped but did not start again (" + common.CleanLine(err.Error(), 100) + ")"
	if tmuxdesk.StartedNothing(err) {
		return why + "; w resumes it"
	}
	return why + ", as far as Arbor can tell; it may have started anyway, so look at its row: w resumes it only if it shows paused"
}

// adoptedAsked writes the asked name of an agent Arbor takes over (tree.Node
// AskedName), once: the tmux session it ran in until now. The owner chose
// that name, or tmux gave it to the owner's own start; Arbor added nothing to
// it, so a later start keeps it whole, and drops only a clash suffix Arbor's
// own start adds to it (exp started again as exp-2 goes back to exp).
func adoptedAsked(n *tree.Node, session string) {
	if n.AskedName == "" && session != "" {
		n.AskedName = session
	}
}

// restartedSpec is what a restarted agent was started with, for the Agents
// view's record of the agents Arbor started this run (Host.NoteRestarted): an
// agent Arbor started keeps what its node recorded; an adopted one the flags it
// was launched with.
func (m *State) restartedSpec(it restartItem, n *tree.Node) RestoreSpec {
	spec := RestoreSpec{Runtime: programs.ByRuntime(n.AgentRuntime).Runtime, ID: it.Row.SessionID, Dir: it.Dir, Name: it.Name,
		ProjectID: firstNonEmpty(it.Row.ProjectID, m.host.Project().ID), OldPane: it.Pane}
	if it.Own {
		// Skip is the node's (noteResumed says why).
		spec.Model, spec.Skip = n.AgentModel, n.SkipPermissions && !it.Left.Barred
		spec.Role, spec.Effort, spec.Permission, spec.Flags = n.AgentRole, n.AgentEffort, n.AgentPermission, n.AgentFlags
		spec.OwnerName, spec.AskedName, spec.PromptFile = n.AgentName, n.AskedName, n.AgentPromptFile
		spec.ModelFrom = n.ModelFrom
		return spec
	}
	l := launchedBy(it.Launch, "")
	spec.OwnerName = l.Name // the --name the owner gave it by hand
	spec.AskedName = firstNonEmpty(n.AskedName, it.Row.TmuxName)
	spec.Model, spec.Skip, spec.Permission, spec.Effort, spec.PromptFile = l.Model, it.Launch.Skip, l.Permission, l.Effort, l.PromptFile
	spec.Flags = l.Flags // carried over as its extra flags, kept for the next start
	return spec
}

// finalNotice says how it went.
func (r *restartRun) finalNotice() string {
	// The same agents the question counted (Items); the ones left running for
	// another copy of their conversation are named after them.
	planned := 0
	for _, o := range r.Others {
		if o.Planned {
			planned++
		}
	}
	total := len(r.Items) + len(r.Refused) - planned
	if total == 0 && len(r.Others) > 0 {
		return "Nothing restarted here: " + r.otherWords()
	}
	s := fmt.Sprintf("Restarted %d of %d agents", len(r.Done), total)
	if len(r.Refused) == 0 && len(r.Done) == total {
		s = "Restarted " + common.Plural(len(r.Done), "agent") // all of them: "Restarted 1 agent", "Restarted 3 agents"
	}
	if len(r.Elsewhere) > 0 {
		s += ", " + strings.Join(r.Elsewhere, ", ")
	}
	switch {
	case len(r.Failed) == 0 && len(r.Done) == 1:
		s += ", continuing its own conversation"
	case len(r.Failed) == 0 && len(r.Done) > 1:
		s += ", each continuing its own conversation"
	}
	if lost := tracking.LeftList(r.CameBack); lost != "" {
		s += "; " + lost
	}
	if len(r.LeftRunning) > 0 {
		s += "; " + r.leftRunningWords("left", "left")
	}
	if len(r.Others) > 0 {
		s += "; " + r.otherWords()
	}
	if len(r.Refused) > 0 {
		s += "; not restarted: " + r.refusedWords("", "")
	}
	if len(r.ByHand) > 0 {
		s += "; " + r.byHandWords()
	}
	if len(r.Unsure) > 0 {
		s += "; Arbor can't tell yet whether " + strings.Join(r.Unsure, ", ") + " started again (tmux did not answer in time): it says so once it knows"
	}
	if len(r.Failed) == 0 {
		return s
	}
	var parts []string
	for _, f := range r.Failed {
		parts = append(parts, f.Name+" ("+f.Why+")")
	}
	return s + ". Failed: " + strings.Join(parts, "; ")
}
