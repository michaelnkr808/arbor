package agentsview

import (
	"cmp"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is the Agents poll without a screen, for `arbor report` (the
// remote side of machines: another computer's Arbor shows this one's agents).
//
// The idea in plain words: the report must list the agents exactly as the
// Agents view would, so it runs the very same State, the same poll command and
// the same handlePoll, and reads the same rows. What it leaves out is
// everything that acts: no listeners are registered (no notifications, no
// history records), the Host it gets writes nothing (Persist and LogEvent do
// nothing), the State is marked read-only (agent_projects.json is read, never
// pruned; no history record is queued), the tmux desk refuses every verb that
// is not a read (tmuxdesk.Desk.ReadOnly), and the commands handlePoll hands
// back (the next tick, the preview, the trust probe) are dropped unrun.

// HeadlessConfig is what a headless poll needs besides the Arbor home.
type HeadlessConfig struct {
	Project  workspace.Project // the project the report is run for (its records are read like the TUI's own project's)
	Tree     *tree.Manager     // that project's saved tree, read only; nil is an empty one
	UserHome string            // the user's home folder (~/.claude is read under it)
	// PollEvery and QuietAfter are the "Agents poll" and "Quiet after"
	// settings (0 for QuietAfter turns the quiet check off).
	PollEvery  time.Duration
	QuietAfter time.Duration
	Claude     *claudecode.Client
	// Desk must be read-only (tmuxdesk.Desk.ReadOnly); NewHeadless sets it.
	Desk *tmuxdesk.Desk
	// Trees are the saved trees of every project to read, Project's among
	// them (arbor list: the TUI knows every project's records, and an agent's
	// name, project and origin need the record wherever it is filed). Nil
	// keeps the one Tree, as arbor report has always read.
	Trees     []ProjectTree
	ReadTrees func() []ProjectTree
}

// Headless runs the Agents poll with no screen and no side effects.
type Headless struct {
	st   *State
	host *headlessHost

	// Close may come from another goroutine (the signal watcher in `arbor
	// report`) while Poll runs, and from two at once. The State is not built
	// for that, so Close never touches it: it flips this flag and cancels the
	// context (which is safe from anywhere).
	// tmuxOK says the latest poll could ask tmux (no server running is an
	// answer; tmux missing or failing is not). Only Poll writes it.
	tmuxOK  bool
	panesOK bool

	closed    atomic.Bool
	closeOnce sync.Once
	cancel    func()
}

// HeadlessRow is one row of the list as the Agents view lays it out, with
// what a remote viewer needs besides: the project it sits under and the tmux
// pane that opens it.
type HeadlessRow struct {
	Row
	// ProjectName is the name of the project heading the row sits under
	// ("Other", "Recent"); for a heading, its own project.
	ProjectName string
	// Pane is the tmux pane to open for the row ("%12"): the agent's own pane,
	// its lead's pane for a crew worker row, "" when it is not in tmux.
	Pane        string
	RecordPID   int
	RecordStart string
	// The dim lines the list draws under an agent: its catch-up line (recap
	// or latest handoff) and how old it is, and the first line of the last
	// thing it said. "" when there is none.
	Catch, CatchAge, Last string
	// Ident is the agent's stable identity when its row key is not stable (an
	// agent Arbor did not start: its process), "" otherwise. A remote viewer
	// keeps the agent's label by it (machines.Row.Ident).
	Ident string
	// Listing is what `arbor list` reads besides the row (headless_list.go).
	Listing Listing
}

// NewHeadless makes a headless poll on the Arbor home ws, which it only
// reads. Nothing is read until Poll.
func NewHeadless(ws *workspace.Workspace, c HeadlessConfig) *Headless {
	t := c.Tree
	if t == nil {
		t = tree.NewManager("Root")
	}
	if c.Desk != nil {
		c.Desk.ReadOnly = true
	}
	h := &headlessHost{ws: ws, project: c.Project, tree: t, trees: c.Trees, userHome: c.UserHome, every: c.PollEvery, quiet: c.QuietAfter, readEvery: c.ReadTrees}
	st := &State{readOnly: true}
	st.host = h // no listeners: registerAgentListeners is never called
	h.st = st
	if c.Claude != nil {
		st.EnableClaude(c.Claude)
	}
	st.desk = c.Desk // no live sidebar: nothing is moved or shown
	st.GuardParked(c.Desk)
	return &Headless{st: st, host: h, cancel: st.agents.Cancel}
}

// Poll runs one poll to the end, on this goroutine. It is false when no poll
// could start (claude is missing, or Close was called).
func (h *Headless) Poll() bool {
	if h.closed.Load() {
		return false
	}
	cmd := h.st.pollNow()
	if cmd == nil {
		return false
	}
	msg, ok := cmd().(ClaudePollMsg)
	if !ok {
		h.st.agents.Polling = false
		return false
	}
	h.tmuxOK, h.panesOK = msg.Tmux.Ok, msg.Codex.Ok
	if h.host.readEvery != nil {
		h.host.takeTrees(h.host.readEvery())
	}
	_ = h.st.handlePoll(msg) // the next tick, the preview and the trust probe: dropped unrun
	h.st.agents.TickPending = false
	h.readToday()
	return true
}

// readToday reads today's history records for the Recent group, the read half
// of FlushHistory (which also writes, so it is not called here).
func (h *Headless) readToday() {
	ws := h.host.ws
	hs := &h.st.history
	if day := h.st.HistoryNow().Format(workspace.DayLayout); day != hs.Day {
		hs.Day = day
		hs.Today, _ = ws.ReadHistory(day)
	}
}

// TmuxOK reports whether the latest poll could ask tmux. When it could not,
// every listed session looks like one outside tmux, which is false.
func (h *Headless) TmuxOK() bool { return h.tmuxOK }

func (h *Headless) GuardParked(d *tmuxdesk.Desk) { h.st.GuardParked(d) }

func (h *Headless) PanesOK() bool { return h.panesOK }

// PollDelay is the pause between two polls, as the TUI waits it.
func (h *Headless) PollDelay() time.Duration { return h.st.PollDelay() }

// PollErr is why the latest poll failed, "" when it worked.
func (h *Headless) PollErr() string { return h.st.agents.PollErr }

func (h *Headless) ClaudeListErr() string {
	if !h.st.agents.ClaudeListFailed {
		return ""
	}
	return h.st.agents.PollErr
}

// ClaudeListEmpty reports whether the latest poll read Claude Code's list and
// it named no session.
func (h *Headless) ClaudeListEmpty() bool {
	return !h.st.ClaudeListUnread() && len(h.st.agents.Sessions) == 0
}

func (h *Headless) HurryClaude(limit time.Duration) {
	if h.st.claude != nil {
		h.st.claude.Timeout = min(h.st.claude.Timeout, limit)
	}
}

// Close cancels any claude call in flight; Poll does nothing after it. It is
// safe to call more than once and from another goroutine than Poll.
func (h *Headless) Close() {
	h.closeOnce.Do(func() {
		h.closed.Store(true)
		if h.cancel != nil {
			h.cancel()
		}
	})
}

// Rows is the list in the order the Agents view draws it, with every project
// and every lead's workers laid out open (a remote viewer folds for itself).
func (h *Headless) Rows() []HeadlessRow {
	st := h.st
	st.syncLabels()
	rows := st.treeRows()
	names := projectNames(rows)
	facts := st.readWhoFacts()
	var rec recordReader // nil reads no record (a nil *headlessHost would not be a nil interface)
	if h.host != nil {
		rec = h.host
	}
	out := make([]HeadlessRow, 0, len(rows))
	for _, r := range rows {
		if r.Label == "" {
			r.Label = st.LabelOf(r.Key)
		}
		hr := st.listedRow(rec, facts, names, r)
		if id := cmp.Or(r.asksAs, r.ident()); id != r.Key {
			hr.Ident = id
		}
		if isAgentRow(r) {
			if programs.IsClaudeKey(r.Key) {
				if c, ok := st.CatchUpOf(r.Key); ok {
					hr.Catch, hr.CatchAge = c.Text, c.Age
				}
			}
			hr.Last = firstLine(st.LastOf(r.Key))
		}
		out = append(out, hr)
	}
	return out
}

// isAgentRow reports whether a row is an agent rather than a heading, a note
// or a workers line (the rows the list draws dim lines under).
func isAgentRow(r Row) bool {
	return !r.Head && !r.Header && !r.WorkersGroup && !r.FinishedGroup && r.Key != ""
}

// firstLine is the first line of a text that says something, trimmed.
func firstLine(text string) string {
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return ""
}

// headingName is a heading's project name.
func headingName(r Row) string {
	if r.ShortName != "" {
		return r.ShortName
	}
	return r.Name
}

// paneOf is the tmux pane that opens a row: its own, or its lead's for a
// worker (and the lead's workers and finished lines); "" for anything else.
func (m *State) paneOf(r Row) string {
	a := &m.agents
	switch {
	case r.Worker || r.WorkersGroup || r.FinishedGroup:
		id := r.LeadID
		if id == "" {
			id = programs.ClaudeKeyIDOf(r.LeadKey)
		}
		if m.tmuxNameOf(id) == "" {
			return ""
		}
		return a.TmuxPanes[id]
	case r.Session != nil:
		if r.TmuxName == "" {
			return ""
		}
		return a.TmuxPanes[r.Session.ID]
	}
	k, _, _ := programs.OfKey(r.Key)
	return m.programPane(k, r.TmuxName)
}

// headlessHost is the Host of a headless poll: it answers the questions the
// poll asks and does nothing for everything else.
type headlessHost struct {
	ws       *workspace.Workspace
	project  workspace.Project
	tree     *tree.Manager
	trees    []ProjectTree // every project's tree when set (HeadlessConfig.Trees); else just tree
	userHome string
	every    time.Duration
	quiet    time.Duration
	notice   string
	st       *State // the report's own Agents state: which tmux session each listed session runs in
	// ix is the tracking Index of the report's last poll (ixPoll), built once
	// per poll: the tree is read-only here, so only a poll changes it.
	ix     *tracking.Index
	ixPoll int

	readEvery func() []ProjectTree
	allTrees  []ProjectTree
}

func (h *headlessHost) Notice() string                  { return h.notice }
func (h *headlessHost) SetNotice(text string)           { h.notice = text }
func (h *headlessHost) Workspace() *workspace.Workspace { return h.ws }
func (h *headlessHost) Project() workspace.Project      { return h.project }
func (h *headlessHost) ProjectName() string             { return h.project.Name }
func (h *headlessHost) UserHome() string                { return h.userHome }
func (h *headlessHost) View() common.ViewKind           { return common.ViewAgents }
func (h *headlessHost) LogEvent(string) error           { return nil } // read-only: no daily log
func (h *headlessHost) LogEventIn(string, string) error { return nil }
func (h *headlessHost) ShowView(common.ViewKind)        {}

func (h *headlessHost) PollSetting() (time.Duration, bool) {
	if h.every <= 0 {
		return 0, false
	}
	return h.every, true
}
func (h *headlessHost) QuietSetting() (time.Duration, bool) { return h.quiet, true }

// The report writes no team file and asks no model.
func (h *headlessHost) TeamSetting() bool { return false }
func (h *headlessHost) SummaryProvider() (llm.Provider, error) {
	return nil, errors.New("the report asks no model")
}
func (h *headlessHost) AgentModelSetting() string { return "" }
func (h *headlessHost) DefaultSkipSetting() bool  { return false }

func (h *headlessHost) Tree() *tree.Manager { return h.tree }

// ClaudeNodeFor is the live node of a session in the saved tree, as the Tree
// view finds it (agentops.ClaudeNodeFor).
// A record of an agent Arbor started never stands for a session in another
// tmux session (a hand copy of its conversation: the tracking rule binds it to none).
func (h *headlessHost) ClaudeNodeFor(id string) *tree.Node {
	if h.st == nil {
		return nil // no listing: no process to bind
	}
	if project, n := h.recordOf(id); project == h.project.ID {
		return n
	}
	return nil
}

// recordOf is the record the listed session id is bound to, in whichever
// project's tree it is (the one tracking rule across every tree read), and
// that project's id; nil for none.
func (h *headlessHost) recordOf(id string) (string, *tree.Node) {
	if h.st == nil {
		return "", nil // no listing: no process to bind
	}
	if polls := h.st.Inner().Polls; h.ix == nil || h.ixPoll != polls {
		var facts []tracking.RecordFacts
		for _, p := range h.ProjectTrees() {
			for _, n := range ui.AllNodes(p.Tree) {
				if tracking.BindsByProcess(n) {
					facts = append(facts, tracking.FactsOf(p.ID, n, false))
				}
			}
		}
		h.ix, h.ixPoll = tracking.Build(facts, h.st.Sightings(), h.st.TrackPS()), polls
	}
	project, node, ok := h.ix.Record(tracking.Local, id)
	if !ok {
		return "", nil
	}
	for _, p := range h.ProjectTrees() {
		if p.ID == project {
			if n := p.Tree.Get(node); n != nil && n.Status != tree.StatusKilled {
				return project, n
			}
		}
	}
	return "", nil
}

func (h *headlessHost) Persist()            {} // read-only: the session file is never written
func (h *headlessHost) SyncNodes(time.Time) {}

func (h *headlessHost) takeTrees(all []ProjectTree) {
	h.allTrees = all
	for _, p := range all {
		if p.ID == h.project.ID {
			h.tree = p.Tree
		}
		for i := range h.trees {
			if h.trees[i].ID == p.ID {
				h.trees[i] = p
			}
		}
	}
}

// ProjectTrees is the one tree the report was given, as last read (the other
// projects' records are not listed: the report lists agents, it keeps no
// records).
func (h *headlessHost) ProjectTrees() []ProjectTree {
	if len(h.trees) > 0 {
		return h.trees
	}
	return []ProjectTree{{ID: h.project.ID, Name: h.project.Name, Tree: h.tree}}
}

func (h *headlessHost) EveryTree() []ProjectTree { return h.allTrees }

func (h *headlessHost) ClaudeNodeIn(projectID, id string) *tree.Node {
	if project, n := h.recordOf(id); project == projectID {
		return n
	}
	return nil
}

// InProject refuses: the report changes no tree.
func (h *headlessHost) InProject(string, func(*tree.Manager, func())) string {
	return "the report changes nothing"
}

func (h *headlessHost) OpenClaudePrompt(PromptStage, string) tea.Cmd { return nil }
func (h *headlessHost) CloseClaudePrompt()                           {}
func (h *headlessHost) EditFile(string, func(error) tea.Msg) tea.Cmd { return nil }
func (h *headlessHost) StartTimeout() time.Duration                  { return 0 }
func (h *headlessHost) StartFailure(what string, err error) string   { return what }
func (h *headlessHost) OverlayMotion(tea.KeyMsg, []string, *int, func() tea.Cmd) (tea.Cmd, bool) {
	return nil, false
}
func (h *headlessHost) CheckAgentStart(string) (tmuxdesk.StartOptions, string) {
	return tmuxdesk.StartOptions{}, "read-only"
}
func (h *headlessHost) ResolveAgentStart(string) (tmuxdesk.StartOptions, string) {
	return tmuxdesk.StartOptions{}, "read-only"
}
func (h *headlessHost) AddProject(string) bool { return false }

func (h *headlessHost) BeginReview() tea.Cmd                 { return nil }
func (h *headlessHost) IsLinkedWorktree(string) bool         { return false }
func (h *headlessHost) ReviewVerdict() (ReviewVerdict, bool) { return ReviewVerdict{}, false }
