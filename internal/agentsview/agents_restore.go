package agentsview

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// This file is the Agents view's part of bringing agents back after a restart
// (the agent actions' part is agentops/restore.go).
//
// The idea in plain words: the Tree decides which agents a restart stopped
// and asks before restoring them, but what Arbor knows about processes, tmux
// and Claude's conversation files lives here. So every poll also reads the
// start time of each agent process the tree recorded (one ps call), a row is
// drawn for each agent stopped by a restart, the bottom line says how many
// there are, and the restore itself (checks, then claude --resume in tmux)
// runs here.

// StoppedByRestartWords is the state word of an agent stopped by a restart.
const StoppedByRestartWords = "stopped by restart"

const UnseenWords = "state unknown"

const LookingWords = "looking"

func IsLookingRow(row Row) bool { return row.NodeID != "" && row.State == LookingWords }

func LookingWhy(row Row, what string) string {
	if !IsLookingRow(row) {
		return ""
	}
	return common.CleanLine(firstText(row.Name, row.TmuxName), 30) + ": Arbor is still looking for this agent, so " + what + " did nothing; try again in a moment"
}

// restoreState is what the poll read for restores, and whether the bottom
// line's "N agents stopped by a restart" was answered. All memory only.
type restoreState struct {
	starts    map[string]string // each listed terminal session's process start, by list id
	pidStarts map[int]string    // start times of the recorded agent processes still running
	exact     map[int]claudecode.ExactStart
	repairs   map[string]repairFound // stale records the last poll found the new process of, by repairKey (project and node id)
	tried     map[string]time.Time   // candidates that were refused, and when (agents_repair.go)
	asked     map[int]bool           // the recorded pids the last poll read cleanly (nil: ps gave no clean answer)
	server    string                 // the tmux server the last poll saw ("" when none ran)
	serverOK  bool                   // tmux answered which server runs
	quiet     bool                   // R was answered this run: the line is not shown again
	fn        restorer               // tests stand in for tmux here; nil in the app
	names     tracking.Names         // the name table: which records of every listed project hold which tmux names
	unknown   unknownProcs           // the processes of records whose identity is unknown (the autopilot's hard stop reads it)
}

// RefreshNameClaims reads every listed project's agent records again into
// the name table (tracking.Names: which records hold or keep which tmux
// names). It runs at the end of every message a window handles
// (AfterUpdate) but the theme and jump-request timers, on every poll and when
// a project is opened (internal/app/host_tree.go).
func (m *State) RefreshNameClaims() {
	b := tracking.NameBook{}
	unknown := map[string]bool{}
	for _, p := range m.host.ProjectTrees() {
		for _, n := range p.Tree.State().Nodes {
			b.Add(p.ID, n)
			if tracking.IdentityUnknown(n) {
				unknown[procKey(n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID)] = true
			}
		}
	}
	m.agents.restore.names.Set(b)
	m.agents.restore.unknown.setTo(unknown)
}

// unknownProcs are the processes (tmux session, pane and pid) of the records
// whose identity Arbor could not read yet (tracking.IdentityUnknown), read on
// the screen thread and asked from the autopilot runner's goroutine.
type unknownProcs struct {
	mu  sync.Mutex
	set map[string]bool
}

func procKey(session, pane string, pid int) string {
	return session + "\x00" + pane + "\x00" + strconv.Itoa(pid)
}

func (u *unknownProcs) setTo(set map[string]bool) {
	u.mu.Lock()
	u.set = set
	u.mu.Unlock()
}

func (u *unknownProcs) has(session, pane string, pid int) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.set[procKey(session, pane, pid)]
}

// nameFreer is the check every start makes before it takes a tmux name
// (case "name kept by a restart row" in agent-tracking.md): the name table of this window with what every
// project's session file says now (another window's records), read when the
// start asks. It reads nothing of the model, so a start's goroutine may call
// it. A start again of an agent under its own name (again) may take a name
// one record holds, its own; a new agent only a name no record holds. When a
// session file can't be read, which names are kept can't be told, and the
// name stays as asked: the start never waits on it. A name that is taken
// gives name-2, name-3, ... on the name itself (tracking.FreeName): never on
// a shape-cut "plain" name.
func (m *State) nameFreer() func(name string, again bool) string {
	f := m.nameFreerAsked()
	return func(name string, again bool) string {
		if again {
			return f(name, "", nameOwner{again: true})
		}
		return f(name, "", nameOwner{})
	}
}

type nameOwner struct {
	again, known bool
	project      string
	self         tracking.NameHolder
}

func startOwnerOf(project string, self tracking.NameHolder) nameOwner {
	return nameOwner{again: true, known: project != "", project: project, self: self}
}

// nameFreerAsked is nameFreer for a start again that knows its record's asked
// name (a taken name-2 asked as name gives name-3, not name-2-2); owner says
// whose record it is, and a holder in another project always counts.
func (m *State) nameFreerAsked() func(name, asked string, owner nameOwner) string {
	names, home := &m.agents.restore.names, ""
	if ws := m.host.Workspace(); ws != nil {
		home = ws.Home()
	}
	return func(name, asked string, owner nameOwner) string {
		book, sure := nameBook(names, home)
		if !sure || name == "" {
			return name
		}
		free := func(n string) bool { return book.Free(n, tracking.NameHolder{}) }
		switch {
		case owner.again && owner.known && owner.self != (tracking.NameHolder{}):
			free = func(n string) bool { return book.Free(n, owner.self) }
		case owner.again && owner.known:
			free = func(n string) bool {
				held := 0
				for _, h := range book[n] {
					if h.Project != owner.project {
						return false
					}
					held++
				}
				return held <= 1
			}
		case owner.again:
			free = book.FreeAgain
		}
		return tracking.FreeName(name, asked, free)
	}
}

// nameBook is the name table with every project's saved records merged in.
func nameBook(names *tracking.Names, home string) (tracking.NameBook, bool) {
	book := names.Book()
	saved, sure := tracking.SavedNames(home)
	book.Merge(saved)
	return book, sure
}

// freeName is the tmux name a new agent starts under: name itself, unless a
// record of any project holds or keeps it (a paused one, or one stopped by a
// restart that waits on its restart row), then the first name-N no record
// holds (nameFreer).
func (m *State) freeName(name string) string { return m.nameFreer()(name, false) }

// NameFree reports whether the record self may take name: no other record
// of any project holds or keeps it, and every session file could be read.
func (m *State) NameFree(name string, self tracking.NameHolder) bool {
	book, sure := nameBook(&m.agents.restore.names, m.host.Workspace().Home())
	return sure && book.Free(name, self)
}

// nameClaimed reports whether a record of any project but self holds or
// keeps name (or a session file can't be read, so it may be kept).
func (m *State) nameClaimed(name string, self tracking.NameHolder) bool {
	book, sure := nameBook(&m.agents.restore.names, m.host.Workspace().Home())
	return !sure || !book.Free(name, self)
}

// backToPlainName makes a start again of an agent that lives as name-2 only
// because the name it was asked to start under was taken go back to that
// name: Name becomes the asked name and Again the name it had, so
// tmuxdesk.Desk.RestoreRecorded tries the asked one first (only when no session
// has it) and the old one second. asked is the record's own
// (tree.Node.AskedName): the name is never cut by its shape, so digits the
// person or the lead put in it ("arb-97") stay, and a record saved before
// Arbor kept the asked name keeps its name as it is. The asked name is left
// alone too when another agent of any project holds or keeps it (a paused one,
// or one stopped by a restart whose leftover shell waits under it). self is
// the agent's own record (ownRecord): never a claim against it, under
// whatever name the name table or a session file last saw it.
func (m *State) backToPlainName(o *tmuxdesk.StartOptions, asked string, self tracking.NameHolder) {
	plain := tmuxdesk.ClashPlainName(o.Name, asked)
	switch {
	case plain == "":
	case m.nameClaimed(plain, self):
	default:
		o.Name, o.Again = plain, o.Name
	}
}

// ownRecord is the record of project's agent under tmux session name, read
// in one look at the records the last Update left: the name it was asked to
// start under (tree.Node.AskedName) and the record itself (project and node).
// The asked name is "" when that project has no such record or the project is
// not known: never another project's record of the same session name. The
// record is the zero holder then too, and when two records of the project
// share the session name, since either could be the agent's. It is for the
// starts again whose caller passes only a name through the host (w's
// ResumeAgent and ResumePaused, :close's StartFresh); a restore passes the
// node's own (RestoreSpec).
func (m *State) ownRecord(project, session string) (string, tracking.NameHolder) {
	if project == "" {
		return "", tracking.NameHolder{}
	}
	return m.roles.recordUnder(project, session)
}

// startAgain is how a stopped agent is started again (a restore, :restart, w
// on a paused agent): tmuxdesk.Desk.RestoreRecorded, so a leftover shell that
// holds its name is reused rather than the agent starting as name-2. Tests
// stand in with the start hook (SetBranchOps) or SetRestoreStart.
func (m *State) startAgain() restorer { return m.notedAgain(m.restoreStart()) }

func (m *State) restoreStart() restorer {
	if f := m.agents.startFn; f != nil {
		return func(ctx context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
			st, err := f(ctx, o)
			return st, false, err
		}
	}
	if f := m.agents.restore.fn; f != nil {
		return f
	}
	if m.desk == nil {
		return func(context.Context, tmuxdesk.StartOptions, int) (tmuxdesk.Started, bool, error) {
			return tmuxdesk.Started{}, false, tmuxdesk.ErrNotInstalled
		}
	}
	return m.desk.RestoreRecorded
}

// nameAsAgent gives opts the --name of a conversation started again: the
// agent's own name (opts.Name, settled by backToPlainName), never a title Claude
// Code made up or one the owner gave with /rename (a --name counts as a name the
// owner gave and would rename the row). A /rename lasts until the next start.
//
// An agent Arbor did not start keeps the --name the owner gave it (own,
// tree.Node.AgentName): that is its name, the one its row shows, so it is
// passed as it is instead.
func nameAsAgent(o *tmuxdesk.StartOptions, own string) {
	if own == "" {
		o.NameAsSession = true // tmuxdesk puts --name in once the session name is settled
		return
	}
	o.NameAsSession = false
	args := []string{"--name", own}
	for i := 0; i < len(o.Args); i++ {
		switch a := o.Args[i]; {
		case a == "--name" || a == "-n":
			i++ // the value goes with it
		case strings.HasPrefix(a, "--name="):
		default:
			args = append(args, a)
		}
	}
	o.Args = args
}

// restorer starts a restored agent in tmux (tmuxdesk.Desk.RestoreRecorded).
type restorer func(ctx context.Context, o tmuxdesk.StartOptions, oldPID int) (tmuxdesk.Started, bool, error)

// SetRestoreStart replaces the tmux step of a restore (tests).
func (m *State) SetRestoreStart(f func(ctx context.Context, o tmuxdesk.StartOptions, oldPID int) (tmuxdesk.Started, bool, error)) {
	m.agents.restore.fn = f
}

// take keeps what one successful poll read.
func (r *restoreState) take(msg ClaudePollMsg) {
	r.starts, r.pidStarts, r.exact = msg.Starts, msg.PIDStarts, msg.Exact
	if msg.RepairsRead { // a poll whose tmux read failed judges no record
		r.repairs, r.tried = msg.Repairs, msg.RepairTried
	} else {
		r.repairs = nil
	}
	r.server, r.serverOK = msg.Tmux.Server, msg.Tmux.Ok && msg.Tmux.ServerRead
	r.asked = nil
	if !msg.PIDsRead {
		return // ps gave no clean answer: nothing is known about any pid
	}
	r.asked = map[int]bool{}
	for _, pid := range msg.PIDsAsked {
		r.asked[pid] = true
	}
}

// TmuxServer is the tmux server the last poll saw (its start time and pid, ""
// when no server ran), and whether tmux answered that.
func (m *State) TmuxServer() (string, bool) {
	return m.agents.restore.server, m.agents.restore.serverOK
}

// ---- the poll's part ----

// recordedPIDs lists the agent processes every listed project's tree recorded
// for the agents Arbor started in tmux, for the poll to check (it runs in
// Update, before the poll's command): the stopped-by-a-restart verdict of
// every project reads the answer.
func (m *State) recordedPIDs() []int {
	m.RefreshNameClaims() // the same nodes, read on the screen thread for the starts again
	var pids []int
	seen := map[int]bool{}
	for _, p := range m.host.ProjectTrees() {
		for _, n := range p.Tree.State().Nodes {
			if n.Type != tree.NodeAgent || n.Outside || n.Process.TmuxSession == "" || n.Status == tree.StatusFolded {
				continue
			}
			// The pane's process, and the agent's claude when it is another
			// (a wrapped start): the poll's sync asks ps about the one the
			// record holds (agentops syncRecord).
			// The process a start or stop of it replaced, too: its listing
			// is the record's while ps proves it gone (tracking Index.Stopped).
			for _, pid := range []int{n.Process.TmuxPID, n.Process.AgentPID, n.Process.ReplacedPID} {
				if pid > 1 && !seen[pid] {
					seen[pid] = true
					pids = append(pids, pid)
				}
			}
		}
	}
	// A start of this run whose process's start time was not read right
	// after it (the Identifier gave up): the poll reads it, so the start
	// journal can still name its process (origin.go journalOf).
	for _, name := range m.agents.startedNames() {
		if st := m.agents.Started[name]; st.PID > 1 && st.Start == "" && !seen[st.PID] {
			seen[st.PID] = true
			pids = append(pids, st.PID)
		}
	}
	return pids
}

// cardStarts is each listed terminal session's process start time, read from
// its live card, by list id.
func cardStarts(sessions []claudecode.Session, cards map[int]claudecode.Card) map[string]string {
	out := map[string]string{}
	for _, s := range sessions {
		if c, ok := cards[s.PID]; ok && c.ProcStart != "" {
			out[s.ID] = c.ProcStart
		}
	}
	return out
}

// readStarts reads the start time of each pid that is running (one ps call).
// ps nil means the real one; tests give their own. asked is the pids ps gave a
// clean answer about, nil when it gave none (see processStarts); a pid not in
// it may not be judged gone.
func readStarts(ps claudecode.ProcStartFunc, pids []int) (starts map[int]string, asked map[int]bool) {
	if len(pids) == 0 {
		return nil, nil
	}
	return processStarts(ps, pids)
}

// answeredPIDs is the recorded pids ps was really asked about, in order: a pid
// it could not be asked about stays unknown (never "gone").
func answeredPIDs(recorded []int, asked map[int]bool) []int {
	var out []int
	for _, pid := range recorded {
		if asked[pid] {
			out = append(out, pid)
		}
	}
	return out
}

// processStarts reads the start times of pids, and which of them ps really
// answered about. A pid missing from the answer is only "not running" when ps
// was asked about it and worked, so Arbor's own pid is asked too, as a check:
// it always runs, and when it is missing the whole answer is untrustworthy
// (asked is nil). A pid ps could not be asked about (see
// claudecode.PSStartsAsked) is left out of asked: unknown, never gone. ps nil
// means the real one.
func processStarts(ps claudecode.ProcStartFunc, pids []int) (starts map[int]string, asked map[int]bool) {
	self := os.Getpid()
	all := append(slices.Clone(pids), self)
	starts = map[int]string{}
	if ps == nil {
		starts, asked = claudecode.PSStartsAsked(all)
	} else {
		asked = map[int]bool{}
		for _, pid := range all {
			asked[pid] = true
			if start, err := ps(pid); err == nil && start != "" {
				starts[pid] = start
			}
		}
	}
	if _, ok := starts[self]; !ok || !asked[self] {
		return map[int]string{}, nil
	}
	delete(starts, self)
	delete(asked, self)
	return starts, asked
}

// ownFacts fills in, for an agent Arbor started that is listed in a tmux pane,
// what the Tree matches its node by and saves for a restore: its process and
// start time, its conversation, folder, pane and the pane's first process.
func (m *State) ownFacts(e *TreeEntry, s claudecode.Session) {
	e.PID, e.ProcStart, e.SessionID, e.Cwd = s.PID, m.agents.restore.starts[s.ID], s.SessionID, s.Cwd
	e.Pane, e.PanePID = m.agents.TmuxPanes[s.ID], m.agents.PanePIDs[s.ID]
	e.PaneStart = m.agents.PaneStarts[e.PanePID]
}

// LiveProcess is a running agent process as a record holds it
// (agentops.LiveProcess, copied across by the shell).
type LiveProcess struct {
	Session string
	Pane    string
	PID     int
	Start   string
}

// RestartedProcessOf is the process an agent Arbor started runs as now, for a
// node of project projectID whose recorded process is gone, as the last poll
// found it (agents_repair.go): only while the node is still in the same
// conversation and on the same recorded process as when the poll looked.
func (m *State) RestartedProcessOf(projectID string, n *tree.Node) (LiveProcess, bool) {
	if n == nil {
		return LiveProcess{}, false
	}
	f, ok := m.agents.restore.repairs[repairKey(projectID, n.ID)]
	if !ok || f.ProjectID != projectID || f.ResumeID != n.ResumeID || f.OldPID != n.Process.TmuxPID || n.Outside {
		return LiveProcess{}, false
	}
	return f.Process, true
}

// sameDir reports whether two folders are the same place, following links.
func sameDir(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	clean := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return filepath.Clean(p)
	}
	return clean(a) == clean(b)
}

// ProcessGone reports, from the last poll's ps read, whether a recorded agent
// process is gone: its pid is not running, or (when its start time was
// recorded) it is running with another start time, so the pid was reused.
// Without a recorded start a running pid can't be proved gone. known is false
// when the last poll did not read this pid cleanly (not asked, or ps gave no
// clean answer).
func (m *State) ProcessGone(pid int, start string) (gone, known bool) {
	r := &m.agents.restore
	if !r.asked[pid] {
		return false, false
	}
	running, ok := r.pidStarts[pid]
	switch {
	case !ok || running == "":
		return true, true
	case start == "":
		return false, true
	}
	return !claudecode.SameProcess(pid, start, claudecode.FromTable(r.pidStarts)), true
}

// ---- the bottom line ----

// restoreCount is how many agents of the listed projects are stopped by a
// restart, as R would offer them: a project another window holds right now
// is left out (R says it is not offered), and so is a record whose program
// is not installed.
func (m *State) restoreCount() int {
	count := 0
	for _, p := range m.host.ProjectTrees() {
		if p.Held {
			continue
		}
		for _, n := range p.Tree.State().Nodes {
			// As R offers them: never a record of a program Arbor does not
			// bring back (agentops.BringBackRefusal).
			if n.AwaitsRestore() && m.BackgroundOnly(n) == "" && programs.ByRuntime(n.AgentRuntime).Allows(programs.BringBack) && tracking.SharedFolderRefusal(n) == "" && !unknownNamed(n) &&
				m.ProgramMissing(programs.ByRuntime(n.AgentRuntime)) == "" {
				count++
			}
		}
	}
	return count
}

// RestoreNote is the bottom line's "2 agents stopped by a restart · R restores
// them", "" when there are none or R was already answered this run.
func (m *State) RestoreNote() string {
	n := m.restoreCount()
	if n == 0 || m.agents.restore.quiet {
		return ""
	}
	if n == 1 {
		return "1 agent stopped by a restart · R restores it"
	}
	return strconv.Itoa(n) + " agents stopped by a restart · R restores them"
}

// HideRestoreNote stops showing the line for the rest of this run (R was
// answered; the rows stay and w restores one).
func (m *State) HideRestoreNote() { m.agents.restore.quiet = true }

// ---- the restore ----

// RestoreSpec is what one restore needs (agentops.RestoreSpec, copied across
// by the shell).
type RestoreSpec struct {
	Runtime, ID, Dir, Name, Model string
	// Role is the identity the agent was started with, Effort and Permission
	// its effort and permission mode ("" for a plain start).
	Role, Effort, Permission string
	Flags                    string // the owner's extra flags for claude (tree.Node.AgentFlags)
	PromptFile               string
	OwnerName                string // the --name the owner gave it (tree.Node.AgentName), "" for none
	AskedName                string // the name it was asked to start under (tree.Node.AskedName), "" for none
	Skip                     bool
	OldPID                   int
	OldStart                 string
	OldPane                  string // the pane Arbor recorded, which a w resume or :restart stopped ("" when not known)
	ProjectID                string
	FreshID                  string // the id a fresh start gives its new conversation (--session-id), "" for none
	Node                     string
	NoConversation           bool
	FoundSince               time.Time
	Ended                    []string
	ModelFrom                string
	ModelSeen, ModelShown    string
	ModelRan                 string
}

// Restored is where a restored agent runs now; Reused says the leftover shell
// session was reused, Fresh that it started as a new conversation because its
// old one had no transcript to continue.
type Restored struct {
	Name, Pane string
	PID        int
	Reused     bool
	Running    bool
	Fresh      bool
	// NewID is the id the fresh start gave its new conversation (FreshID).
	NewID string
}

// errNoTranscript is resumeSession's answer for a conversation Claude Code
// has no transcript of in any folder: an agent started (or :closed) and never
// spoken to since. There is nothing to continue, and nothing to lose.
var errNoTranscript = errors.New("Claude Code has no transcript of that conversation in any folder, so it can't be resumed")

// RestoreRefusal says why no restore can start now ("" when one can): tmux is
// missing, an agent is still starting, or no program the programs table brings
// back is installed (Claude Code's reason when none is). Each restore checks
// its own program again (RestoreAgent).
func (m *State) RestoreRefusal() string {
	claude := m.tmuxRefusalFor(tmuxdesk.ProgramClaude)
	if claude == "" {
		return ""
	}
	for _, k := range programs.All() {
		if k.IsClaudeCode() || !k.Allows(programs.BringBack) {
			continue
		}
		switch m.tmuxRefusalFor(k.Program) {
		case "":
			return ""
		case agentStarting:
			claude = agentStarting
		}
	}
	return claude
}

// programRefusal is why k's program can't start a restored agent ("" when it
// can). For Claude Code only its being installed is asked here: tmux and a
// start under way are RestoreRefusal's, before the restore is offered.
func (m *State) programRefusal(k programs.Kind) string {
	if !k.IsClaudeCode() {
		return m.tmuxRefusalFor(k.Program)
	}
	if m.desk != nil && m.desk.Available() && !programOnPath(m.desk.ClaudeBin) {
		return m.tmuxRefusalFor(k.Program)
	}
	return ""
}

// RestoreAgent starts an agent stopped by a restart again: claude --resume
// with its own conversation (or, when Claude Code provably has no transcript
// of it, so there is nothing to continue, a new conversation: Fresh), in its
// own folder, under its own name, on the same model, named after its own tmux
// session (--name), and with the permission prompts skipped only when Arbor
// recorded that it started it that way. The
// leftover shell session a restart left under its name is reused only when it
// is provably empty (tmuxdesk.Desk.RestoreRecorded); otherwise it starts as
// name-2. It may block: call it from a command.
func (m *State) RestoreAgent(ctx context.Context, spec RestoreSpec) (Restored, error) {
	k := programs.ByRuntime(spec.Runtime)
	if !k.Allows(programs.BringBack) {
		return Restored{}, tmuxdesk.NothingStarted(errors.New(k.Rule(programs.BringBack).Reason))
	}
	if why := m.programRefusal(k); why != "" {
		return Restored{}, tmuxdesk.NothingStarted(errors.New(why))
	}
	newAgain := spec.NoConversation && !k.IsClaudeCode()
	var id string
	fresh := newAgain
	if !newAgain {
		// The conversation must belong to the folder, and nothing may run it now.
		var err error
		var found *foundOnDisk
		if !spec.FoundSince.IsZero() {
			found = &foundOnDisk{since: spec.FoundSince, ended: spec.Ended}
		}
		id, err = m.resumeConversation(k.Runtime, spec.ID, spec.Dir, spec.ID != "" && tmuxdesk.Reported(ctx) == spec.ID, found)
		fresh = errors.Is(err, errNoTranscript)
		if err != nil && !fresh {
			return Restored{}, tmuxdesk.NothingStarted(err)
		}
	}
	newID := ""
	if fresh && !newAgain {
		id = "" // nothing to continue: start it fresh, the rest as recorded
		// under a new id when the caller made one (never one given before)
		// and claude takes the flag (SessionIDKnown)
		if spec.FreshID != "" && SessionIDKnown(ctx, m.desk) {
			newID = spec.FreshID
		}
	}
	if why := m.recordedStillRuns(spec.OldPID, spec.OldStart); why != "" {
		return Restored{}, tmuxdesk.NothingStarted(errors.New(why))
	}
	opts := tmuxdesk.StartOptions{Program: k.Program, Name: tmuxdesk.SanitizeName(spec.Name),
		Dir: spec.Dir, Resume: id, SkipPermissions: spec.Skip, Model: spec.Model, ProjectID: spec.ProjectID}
	opts.SessionID = newID
	lost := ""
	if k.IsClaudeCode() {
		lost = m.giveRoleBack(&opts, roleRecord{Role: spec.Role, Effort: spec.Effort, Permission: spec.Permission, Model: spec.Model, ModelFrom: spec.ModelFrom, Flags: spec.Flags, PromptFile: spec.PromptFile})
	} else {
		launchBack(&opts, spec.Model, spec.Effort)
		m.openCodeIdentityBack(&opts, spec.Role, spec.ModelFrom)
	}
	ctx = m.modelNow(ctx, &opts, spec.Role, spec.ModelFrom, shownModel{spec.ModelSeen, spec.ModelShown, spec.ModelRan})
	m.keepRecordedMode(&opts, id, spec.Dir)
	m.barSkip(ctx, &opts, lost)
	typed, promptCut, linesCut := "", false, ""
	if newAgain {
		first, cut, err := m.identityAgain(k, spec.Role)
		if err != nil {
			return Restored{}, tmuxdesk.NothingStarted(err)
		}
		first, promptCut = m.placedIdentity(opts, spec.ProjectID, spec.Role, first, cut, startPos{})
		if k.FirstPrompt == programs.PromptTyped {
			typed = first
		} else if first != "" && k.FirstPrompt == programs.PromptArg {
			opts.Args = []string{first}
		}
	}
	start := m.agents.restore.fn
	if start == nil {
		if m.desk == nil {
			return Restored{}, tmuxdesk.NothingStarted(tmuxdesk.ErrNotInstalled)
		}
		start = m.desk.RestoreRecorded
	}
	start = m.notedAgain(start)
	asked := spec.AskedName // the node's: "" for a record saved before it was kept, which keeps its name
	_, self := m.ownRecord(spec.ProjectID, opts.Name)
	if spec.Node != "" && spec.ProjectID != "" {
		self = tracking.NameHolder{Project: spec.ProjectID, Node: spec.Node}
	}
	opts.Name = m.nameFreerAsked()(opts.Name, asked, startOwnerOf(spec.ProjectID, self)) // its own name, unless another record holds it too (agent-tracking.md, "Names a record keeps")
	had := opts.Name
	m.backToPlainName(&opts, asked, self)
	m.givenNamesAgain(&opts, asked, self)
	if k.IsClaudeCode() {
		nameAsAgent(&opts, spec.OwnerName)
	}
	ctx, cancel := context.WithTimeout(ctx, m.host.StartTimeout()+30*time.Second)
	defer cancel()
	pos := m.handedAgain(ctx, k, id, fresh)
	briefedOpts, left := m.briefedAgain(opts, pos, spec.ID)
	if newAgain {
		briefedOpts, left, linesCut = m.briefedCut(opts, "", pos)
	}
	plain := typed == "" && len(opts.Args) == 0
	if newAgain {
		var typedLeft, typedCut string
		typed, typedLeft, typedCut = m.typedBriefedAt(opts, typed, "", pos, true)
		left, linesCut = firstText(left, typedLeft), firstText(linesCut, typedCut)
	}
	message := NewFirstMessage(typed)
	message.keeps, message.lines, message.former = true, plain, []string{had, tmuxdesk.SanitizeName(spec.Name)}
	ctx = WithFirstMessage(ctx, message)
	st, reused, err := start(linesOnly(withStartNode(ctx, spec.Node), opts, briefedOpts), briefedOpts, spec.OldPID)
	if err != nil {
		return Restored{}, startFailed(err)
	}
	if !st.Running {
		toldAgain(ctx, pos)
	}
	m.carryPositions(opts.Dir, had, st.Name)
	if newAgain {
		m.noteTold(message, typed != "", opts, "", st, startPos{}, linesCut)
	} else {
		m.tellAgain(opts, st, had, tmuxdesk.SanitizeName(spec.Name))
	}
	m.holdRulesLeft(st.Pane, st.PID, left)
	went := FirstMessageCut(promptCut, linesCut)
	if typed != "" {
		if err := m.typeFirst(ctx, message, st.Name); err != nil {
			went = ""
			if FirstHeld(err) {
				when := " gets its first message later: "
				if firstByHand(err) {
					when = " started, and its first message waits for you: "
				}
				m.setRoleNote(common.CleanLine(st.Name, 20) + when + common.CleanLine(err.Error(), 200))
				return Restored{Name: st.Name, Pane: st.Pane, PID: st.PID, Reused: reused, Running: st.Running, Fresh: fresh, NewID: newID}, nil
			}
			if FirstMayBeIn(err) {
				what := "its " + common.CleanLine(spec.Role, 20) + " identity's prompt"
				if plain {
					what = "its project lines"
				}
				m.setRoleNote(common.CleanLine(st.Name, 20) + " started, but " + MayBeInSays(what, err))
				return Restored{Name: st.Name, Pane: st.Pane, PID: st.PID, Reused: reused, Running: st.Running, Fresh: fresh, NewID: newID}, nil
			}
			lost := "its " + common.CleanLine(spec.Role, 20) + " identity: its prompt was"
			if plain {
				lost = "its project lines: they were"
			}
			m.setRoleNote(common.CleanLine(st.Name, 20) + " started without " + lost + " not typed (" + common.CleanLine(err.Error(), 80) + ")")
		}
	}
	if went != "" {
		m.setRoleNote(common.CleanLine(st.Name, 20) + ": " + went + fmt.Sprintf(" (cut at %d characters)", tmuxdesk.MaxSendBytes))
	}
	return Restored{Name: st.Name, Pane: st.Pane, PID: st.PID, Reused: reused, Running: st.Running, Fresh: fresh, NewID: newID}, nil
}

func (m *State) identityAgain(k programs.Kind, role string) (text string, cut bool, err error) {
	if role == "" || k.FirstPrompt != programs.PromptTyped && k.FirstPrompt != programs.PromptArg {
		return "", false, nil
	}
	got, problem := m.resolveRoleOn(role, k.ID)
	if problem == "" {
		if text, cut, err = readPromptFor(k.Program, got.PromptFile); err != nil {
			problem = "its prompt can't be read (" + common.CleanLine(err.Error(), 80) + ")"
		}
	}
	if problem != "" {
		return "", false, errors.New("its identity " + common.CleanLine(role, 30) + " can't be used now: " + common.CleanLine(problem, 100))
	}
	return text, cut, nil
}

func (m *State) ProcessReader() func(pids []int) (map[int]string, map[int]bool) {
	_, ps := m.cardOps()
	return func(pids []int) (map[int]string, map[int]bool) { return processStarts(ps, pids) }
}

func (m *State) PaneOwnersReader() func(ctx context.Context) (map[int]tmuxdesk.PaneOwner, error) {
	desk := m.desk
	return func(ctx context.Context) (map[int]tmuxdesk.PaneOwner, error) {
		if desk == nil {
			return nil, tmuxdesk.ErrNotInstalled
		}
		return desk.PaneOwnerInfo(ctx)
	}
}

// recordedStillRuns says why the recorded process might still be the agent
// ("" when it is provably gone): a restore must never start a second copy.
func (m *State) recordedStillRuns(pid int, start string) string {
	if pid <= 1 {
		return ""
	}
	_, ps := m.cardOps() // nil means the real ps
	starts, asked := processStarts(ps, []int{pid})
	running := starts[pid]
	switch {
	case !asked[pid]:
		return "Arbor couldn't check whether its old process (" + strconv.Itoa(pid) + ") still runs (ps gave no answer), so it did not restore it"
	case running == "":
		return "" // ps answered and the process is not running
	case start == "":
		return "process " + strconv.Itoa(pid) + " is running and Arbor can't prove it isn't this agent"
	case claudecode.SameProcess(pid, start, claudecode.FromTable(starts)):
		return "its process (" + strconv.Itoa(pid) + ") is still running"
	}
	return ""
}

// NoteRestarted records a restored agent as one Arbor started in this run, as
// a start does: its "starting" row until Claude lists it, its skip tag, and
// the folder trust check.
func (m *State) NoteRestarted(spec RestoreSpec, res Restored) {
	if res.Name == "" {
		return
	}
	m.settleRulesLeft(res.Name, res.Pane, res.PID)
	if m.agents.Started == nil {
		m.agents.Started = map[string]StartedAgent{}
	}
	// Skip is the caller's, from this very agent's own node (spec.Skip), never
	// from a record found by name: another agent may have left one under it.
	skip, chosen := spec.Skip, false
	old := tmuxdesk.SanitizeName(spec.Name)
	asked := spec.AskedName // the node's, from every caller
	if old != res.Name && res.Name == tmuxdesk.ClashPlainName(old, asked) {
		// It went back to the name it was asked to start under: the record
		// Arbor kept under the name it had (name-2) is this agent's, and goes.
		// Under any other name (name-3, because another agent now has the
		// name), the record under the old name is that other agent's and is
		// left alone.
		delete(m.agents.Started, old)
	} else if st, ok := m.agents.Started[old]; ok && old != res.Name && spec.OldPane != "" && st.Pane == spec.OldPane {
		// It started again under another name while its own was held by a
		// pane it never ran in (the owner's shell): the record under its old
		// name is its own, for the pane that was stopped, and goes too (it
		// would stand for that shell as an agent "not listed yet").
		delete(m.agents.Started, old)
	}
	if g, ok := m.roles.takeGiven(res.Pane, res.PID); ok {
		if g.from != "" {
			spec.Model, spec.ModelFrom = g.model, g.from
		}
		spec.Permission, skip, chosen = g.modeOn(programs.ByRuntime(spec.Runtime), spec.Permission), g.skip, g.chosen
		for _, t := range m.host.ProjectTrees() {
			giveStart(t.Tree, res.Pane, res.PID, g)
		}
	}
	m.agents.Started[res.Name] = StartedAgent{At: time.Now(), Skip: skip, SkipChosen: chosen, ProjectID: spec.ProjectID,
		Pane: res.Pane, PID: res.PID, Program: programOf(spec.Runtime), Model: spec.Model, ModelFrom: spec.ModelFrom, Dir: spec.Dir, Role: spec.Role, Effort: spec.Effort, Permission: spec.Permission, Flags: spec.Flags}
}
