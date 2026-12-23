package app

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/inboxview"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is the inbox's Requests group and its retirement flags, wired
// into the one screen.
//
// The idea in plain words: a project's lead can ask the owner for a
// specialist, or propose a new identity (`arbor specialist request`, `arbor
// identity propose`). The owner answers here and only here: y approves, n
// declines, one key each. What y approves is what the owner was shown: the
// inbox line and the details panel carry a hash of the request's files as
// they were read for showing, y passes it on, and the approve refuses when
// the files say anything else by then ("changed since you looked"). An identity
// is installed only after its details (the whole file) were opened at that
// hash. Approving a specialist starts it through the very start c uses
// (agentsview.StartSpecialist) in the project's folder, as its identity, and
// marks it a specialist of the project; approving an identity puts its file into
// roles/. A new specialist of a new identity is one request and one y: like a new
// identity, only after its details (the whole identity file) were opened at
// that hash; y installs the identity, then starts the specialist through the
// same start, in that order. Nothing typed into a pane and nothing in a file can approve. Every
// file read and write of an answer runs in a command, never on the UI thread.
//
// A specialist that has done nothing for days (Settings, "Offer to retire
// idle specialists after") is a flag: p stops it the way :restart stops an
// agent (agentops.StopLikeRestart), so w brings it back with its
// conversation, and x puts the flag away until it works and goes idle again.

// requestPanel is the details panel Enter opens on a request: what was read
// for it, once, in a command (no file is read while it draws).
type requestPanel struct {
	id     string
	kind   workspace.RequestKind
	hash   string   // the snapshot shown; y here passes it
	lines  []string // the details, before wrapping
	scroll int      // the first line shown
	// plain marks a panel that only shows text (Codex's answer about a lead's
	// decisions): y and n do nothing in it.
	plain bool

	pickProgram bool
	modelLines  map[string]string
	effortLines map[string]string
	craft       string
	skipsOn     []string
	pick        *requestPick
}

type requestPick struct {
	program string
	items   []requestPickItem
	cursor  int
	typing  bool
	input   textinput.Model
	note    string
	fixed   string
}

type requestPickItem struct {
	label, value string
	other        bool
	why          string
}

type requestModelsMsg struct {
	pick  *requestPick
	lines []agentsview.PickerLine
}

// activityEvery is how often the specialists' activity stamps are saved.
const activityEvery = 5 * time.Minute

// activityState is this window's own last-active stamps of the specialists,
// and which specialists it has seen running (a specialist seen running again,
// after a pause, a restore or Arbor's start, is stamped then).
type activityState struct {
	seen  map[string]time.Time
	live  map[string]bool
	dirty bool
	saved time.Time
	// idle is the last background read's verdict (inboxview.ReadIdle).
	idle []inboxview.IdleSpecialist
}

// The messages of this file: the details read, an answer done, the
// requests read again.
type (
	requestLoadedMsg struct {
		snap  workspace.RequestSnapshot
		lines []string
		err   error
		// keySeq is the key that asked for it (onescreen_panel.go oneAskedFor)
		keySeq int
	}
	requestAnsweredMsg struct {
		notice  string
		log     string
		project string // the project of the request's lead: log is filed under it

		roles    bool                     // an identity was installed: the identities are read again
		approved *workspace.ApproveResult // a specialist held for its start
		marked   bool                     // a stale approve's agent runs: mark it
		auto     bool
		program  string
		model    string
	}
	inboxRequestsMsg struct {
		items   []inboxview.Item
		refresh bool // read them again (after a write)
	}
)

// ---- the activity stamps and the retirement flags ----

// inboxStampActivity runs after an agents poll: each running specialist that
// works, needs you or has workers going is stamped now, and so is one this
// window sees running for the first time since it started or since it was
// stopped (a resume with w or R). It returns the save command when one is due.
func (m *Model) inboxStampActivity() tea.Cmd {
	a := &m.inboxActivity
	if a.seen == nil {
		a.seen, a.live = map[string]time.Time{}, map[string]bool{}
	}
	now := m.oneNow()
	running := map[string]bool{}
	for _, s := range m.agents.SpecialistRows() {
		if !s.Running {
			continue
		}
		k := workspace.ActivityKey(s.ProjectID, s.Name)
		running[k] = true
		if s.Active || !a.live[k] {
			a.seen[k] = now
			a.dirty = true
		}
	}
	// The leads are stamped while they work, for the stale-brief nudge
	// (leadkeep.go). Not on first sight: there "active" must mean it worked.
	for _, r := range m.leadRows() {
		if leadActive(r) {
			a.seen[workspace.ActivityKey(r.ProjectID, leadName(r))] = now
			a.dirty = true
		}
	}
	a.live = running
	if !a.dirty || (!a.saved.IsZero() && now.Sub(a.saved) < activityEvery) {
		return nil
	}
	a.dirty, a.saved = false, now
	ws, seen := m.ws, m.activityCopy()
	return func() tea.Msg { _ = ws.SaveActivity(seen); return nil }
}

func (m *Model) activityCopy() map[string]time.Time {
	seen := make(map[string]time.Time, len(m.inboxActivity.seen))
	for k, v := range m.inboxActivity.seen {
		seen[k] = v
	}
	return seen
}

// inboxQuietSpecialists are the specialists the retirement read looks at:
// running and doing nothing now.
func (m *Model) inboxQuietSpecialists() []inboxview.SpecialistSeen {
	var out []inboxview.SpecialistSeen
	for _, s := range m.agents.SpecialistRows() {
		if s.Running && !s.Active {
			out = append(out, inboxview.SpecialistSeen{Key: s.Key, Name: s.Name, TmuxName: s.TmuxName, ProjectID: s.ProjectID, Project: s.Project, Cwd: s.Cwd, SessionID: s.SessionID})
		}
	}
	return out
}

// inboxRetire are the idle specialists' flags, from the last background read
// (which re-read the activity file and the transcripts), kept to the
// specialists still quiet now and to this window's newer stamps. It reads no
// file: it runs on every draw.
func (m *Model) inboxRetire() []inboxview.Item {
	days := m.keys.settings.RetireIdleAfter()
	if days <= 0 || len(m.inboxActivity.idle) == 0 {
		return nil
	}
	quiet := map[string]bool{}
	for _, s := range m.agents.SpecialistRows() {
		if s.Running && !s.Active {
			quiet[s.Key] = true
		}
	}
	var idle []inboxview.IdleSpecialist
	for _, s := range m.inboxActivity.idle {
		if !quiet[s.Key] {
			continue
		}
		if at := m.inboxActivity.seen[workspace.ActivityKey(s.ProjectID, s.Name)]; at.After(s.Since) {
			s.Since = at
		}
		idle = append(idle, s)
	}
	return inboxview.RetireFlags(idle, days, m.oneNow())
}

// inboxPause is p: on an idle specialist's flag, stop that agent the way
// :restart stops one (its conversation kept, w brings it back), in the agent's
// own project, the way w on the list does it (the open project stays).
func (m *Model) inboxPause() tea.Cmd {
	it, ok := m.inbox.Selected(m.inboxItems())
	if !ok || !it.Retire {
		m.notice = "p pauses a specialist that has been idle for days; move onto one first"
		return nil
	}
	if _, err := m.agents.SpecialistRowFor(it.RowKey); err != nil {
		m.notice = "That specialist is not on the list any more"
		return nil
	}
	if !m.inboxPoint(it.RowKey) {
		return nil
	}
	row, ok := m.agents.CursorRow()
	if !ok || row.Key != it.RowKey {
		m.notice = "That specialist is not on the list any more"
		return nil
	}
	if why := m.closeBusyOn(row.Key); why != "" {
		m.notice = m.inboxPauseRefusal(row.Key, why)
		return nil
	}
	var cmd tea.Cmd
	if why := m.keysIn(m.rowProject(row), func() { cmd = inboxStop(m, row.Key) }); why != "" {
		m.notice = why + ", so p did nothing"
	}
	return cmd
}

// inboxPauseRefusal is p's notice for an agent a close holds. The ":close off"
// hint is for a close of this window only: it does not stop another window's.
func (m *Model) inboxPauseRefusal(key, why string) string {
	notice := why + ", so p did nothing"
	if m.closeOwnedHere(key) {
		notice += " (:close off stops it while it waits)"
	}
	return notice
}

// inboxStop is the stop p runs: the Tree's StopLikeRestart. Tests wrap it to
// see that p reached it.
var inboxStop = func(m *Model, key string) tea.Cmd { return m.tv.StopLikeRestart(key) }

// ---- y and n ----

// inboxRowAnswer is y or n on the request under the inbox's cursor.
func (m *Model) inboxRowAnswer(key string) tea.Cmd {
	it, ok := m.inbox.Selected(m.inboxItems())
	if !ok || it.Kind != inboxview.KindRequest {
		m.notice = key + " answers a lead's request; move onto one first"
		return nil
	}
	return m.inboxAnswer(it.RequestID, workspace.RequestKind(it.RequestKind), it.Hash, key == "y")
}

// inboxAnswer is y or n on a request, with the hash of what the owner was
// shown. It runs in a command; the answer comes back as requestAnsweredMsg.
func (m *Model) inboxAnswer(id string, kind workspace.RequestKind, hash string, approve bool) tea.Cmd {
	return m.inboxAnswerOn(id, kind, hash, approve, "", "")
}

func (m *Model) inboxAnswerOn(id string, kind workspace.RequestKind, hash string, approve bool, program, model string) tea.Cmd {
	ws, now := m.ws, m.oneNow()
	if !approve {
		m.notice = "Declining..."
		return func() tea.Msg {
			r, err := ws.DeclineRequest(id, now)
			if err != nil {
				return requestAnsweredMsg{notice: "Not declined: " + common.CleanLine(err.Error(), 120)}
			}
			if r.State == workspace.RequestInstalled { // a lost start: its identity stays
				return requestAnsweredMsg{notice: "Closed the request; the identity " + common.CleanLine(r.Craft, 30) + " stays installed, and the lead can ask again without --file",
					log: "Closed the request " + r.ID + " after Arbor lost track of the start of " + common.Quoted(r.Name), project: r.ProjectID}
			}
			return requestAnsweredMsg{notice: "Declined the request from " + common.CleanLine(r.Lead, 30) + "'s pane; its status now says declined",
				log: "Declined the request " + r.ID + " from " + common.Quoted(r.Lead) + "'s pane", project: r.ProjectID}
		}
	}
	if hash == "" {
		m.notice = "Not approved: " + workspace.ErrChanged.Error()
		return nil
	}
	switch kind {
	case workspace.RequestCraft:
		if m.inboxSeenHash[id] != hash {
			m.notice = "Open the identity's details first (Enter): an identity is installed only after you have read its file"
			return nil
		}
		m.notice = "Installing..."
		return func() tea.Msg {
			got, err := ws.InstallCraft(id, hash, now)
			if err != nil {
				return requestAnsweredMsg{notice: "Not installed: " + common.CleanLine(err.Error(), 120)}
			}
			return requestAnsweredMsg{roles: true,
				notice: "Installed the identity " + common.CleanLine(got.Craft, 30) + " as roles/" + got.Outcome + "; leads see it from their next start",
				log:    "Installed the identity " + common.Quoted(got.Craft) + " proposed from " + common.Quoted(got.Lead) + "'s pane"}
		}
	case workspace.RequestSpecialist, workspace.RequestNewSpecialist, workspace.RequestWorker:
		// A new identity goes in only after its details were opened at this
		// hash. A y without that look only ever reaches ResolveLostStart,
		// which decides under the lock whether it is a lost start and can
		// only record a running agent or close the request: whatever the
		// request file says, it never installs or starts anything.
		unread := kind == workspace.RequestNewSpecialist && m.inboxSeenHash[id] != hash
		inUse, ours := m.agents.AgentNameUse(), m.agents.AgentStartedHere()
		m.notice = "Approving..."
		return func() tea.Msg {
			inboxAnswerHook()
			var res workspace.ApproveResult
			var err error
			if unread {
				res, err = ws.ResolveLostStart(id, now, inUse, ours)
				if errors.Is(err, workspace.ErrNotLostStart) {
					return requestAnsweredMsg{notice: "Open the request's details first (Enter): a new identity is installed, and its specialist started, only after you have read its file"}
				}
			} else {
				if s, serr := ws.SnapshotRequest(id); serr == nil && s.PickProgram && program == "" {
					return requestAnsweredMsg{notice: "No program was named for " + common.CleanLine(s.Request.Name, 30) + ": Enter opens the request, and y there asks for its program and model"}
				}
				res, err = ws.BeginApprove(id, hash, now, inUse, ours)
				if errors.Is(err, workspace.ErrLostStart) {
					res, err = ws.ResolveLostStart(id, now, inUse, ours)
				}
			}
			if err != nil {
				var unread *workspace.TreeUnreadableError
				if errors.As(err, &unread) { // 80 columns: the file is on the log line
					msg := requestAnsweredMsg{notice: "Not approved: can't read a saved agents file (see the log)", log: "Not approved the request " + id + ": " + unread.Error()}
					if r, _, rerr := ws.ReadRequest(id); rerr == nil {
						msg.project = r.ProjectID
					}
					return msg
				}
				return requestAnsweredMsg{notice: "Not approved: " + common.CleanLine(err.Error(), 160)}
			}
			msg := requestAnsweredMsg{approved: &res, marked: res.AlreadyStarted, program: program, model: model}
			if res.Closed && res.Why != "" { // the same sentence the notice and "arbor specialist status" say
				msg.log, msg.project = "Closed the request "+res.Request.ID+": "+res.Why, res.Request.ProjectID
			}
			if r := res.Request; r.Installed != "" && r.State == workspace.RequestApproving {
				msg.roles = true
				msg.log, msg.project = "Installed the identity "+common.Quoted(r.Craft)+" as roles/"+r.Installed+" for a new specialist asked for from "+common.Quoted(r.Lead)+"'s pane", r.ProjectID
			}
			return msg
		}
	}
	m.notice = "This Arbor does not know that kind of request"
	return nil
}

// inboxAnswerHook runs first in an answer's command. Tests use it to change
// the request file at that moment.
var inboxAnswerHook = func() {}

// handleRequestAnswered takes an answer: says it, logs it, and for an
// approved specialist starts it (or marks the one a stale approve started).
func (m *Model) handleRequestAnswered(msg requestAnsweredMsg) tea.Cmd {
	cmds := []tea.Cmd{m.inboxRequestsCmd()}
	if msg.log != "" {
		_ = m.logEventIn(m.nameOfProject(msg.project), msg.log)
	}
	if msg.roles {
		m.CheckRoles()
	}
	if msg.notice != "" {
		m.notice = msg.notice
	}
	if a := msg.approved; a != nil {
		r := a.Request
		switch {
		case a.Closed && a.Why != "":
			// The notice fits 80 columns, advice first; the whole sentence is in
			// the log and in "arbor specialist status".
			m.notice = "Closed: " + common.CleanLine(a.Request.Name, 24) + " isn't Arbor's here (see the log)"
		case a.Closed:
			m.notice = common.CleanLine(r.Name, 30) + " is not running, so the request is closed; the identity " + common.CleanLine(r.Craft, 30) + " stays installed, and the lead can ask again without --file"
		case msg.marked && r.Kind == workspace.RequestWorker:
			m.notice = common.CleanLine(r.Name, 30) + " was started by an earlier approve and runs; recorded as started, nothing more was started"
			cmds = append(cmds, m.agents.MarkStartedWorker(r.ProjectID, r.Name, r.Lead))
		case msg.marked:
			m.notice = common.CleanLine(r.Name, 30) + " was started by an earlier approve and runs; recorded as started, nothing more was started"
			cmds = append(cmds, m.agents.MarkStartedSpecialist(r.ProjectID, r.Name))
		case r.Kind == workspace.RequestWorker:
			cmd, why := m.agents.StartWorker(agentsview.WorkerStart{RequestID: r.ID, Attempt: a.Attempt, ProjectID: r.ProjectID, Parent: r.Lead, Craft: r.Craft, Name: r.Name, Program: r.Program, Model: r.Model, Effort: r.Effort, Task: r.Task, Auto: msg.auto})
			if why != "" {
				ws, id, attempt := m.ws, r.ID, a.Attempt
				m.notice = "Not started: " + common.CleanLine(why, 120)
				cmds = append(cmds, func() tea.Msg { _, _ = ws.AbandonApprove(id, attempt, why); return inboxRequestsMsg{refresh: true} })
				break
			}
			m.notice = "Starting " + common.CleanLine(r.Name, 30) + " as a worker of " + common.CleanLine(r.Lead, 30) + " in a worktree of its own..."
			logged := "Approved the request " + r.ID + " for a worker " + common.Quoted(r.Name) + " of " + common.Quoted(r.Lead) + " on " + programs.ByID(r.Program).Name
			if msg.auto {
				logged = "Started a worker with no answer from the owner, under the setting \"Leads may start workers without asking\": the request " + r.ID + " for " + common.Quoted(r.Name) + " of " + common.Quoted(r.Lead) + " on " + programs.ByID(r.Program).Name
				m.notice = "Starting " + common.CleanLine(r.Name, 30) + " as a worker of " + common.CleanLine(r.Lead, 30) + " (your setting: leads may start workers without asking)..."
			}
			_ = m.logEventIn(m.nameOfProject(r.ProjectID), logged)
			cmds = append(cmds, cmd)
		default:
			program, model := r.Program, r.Model
			if msg.program != "" {
				program, model = msg.program, msg.model
			}
			cmd, why := m.agents.StartSpecialist(agentsview.SpecialistStart{RequestID: r.ID, Attempt: a.Attempt, ProjectID: r.ProjectID, Craft: r.Craft, Name: r.Name, Program: program, Model: model, Picked: msg.program != ""})
			if why != "" {
				ws, id, attempt := m.ws, r.ID, a.Attempt
				m.notice = "Not started: " + common.CleanLine(why, 120)
				if r.Installed != "" {
					installed := r
					installed.State = workspace.RequestInstalled
					m.notice = agentsview.InstalledNotStarted(installed, why)
				}
				cmds = append(cmds, func() tea.Msg { _, _ = ws.AbandonApprove(id, attempt, why); return inboxRequestsMsg{refresh: true} })
				break
			}
			m.notice = "Starting " + common.CleanLine(r.Name, 30) + " as a specialist of " + common.CleanLine(r.Project, 30) + " (identity " + common.CleanLine(r.Craft, 30) + ")..."
			if r.Installed != "" {
				m.notice = "Installed the identity " + common.CleanLine(r.Craft, 30) + "; starting " + common.CleanLine(r.Name, 30) + " as a specialist of " + common.CleanLine(r.Project, 30) + "..."
			}
			logged := "Approved the request " + r.ID + " for a specialist " + common.Quoted(r.Name) + " of the identity " + common.Quoted(r.Craft)
			if msg.program != "" {
				logged += " on " + programs.ByID(msg.program).Name + ", the program you picked"
				if msg.model != "" {
					logged += " with the model " + common.Quoted(msg.model)
				} else {
					logged += " with its own default model"
				}
			}
			_ = m.logEventIn(m.nameOfProject(r.ProjectID), logged)
			cmds = append(cmds, cmd)
		}
	}
	return tea.Batch(cmds...)
}

// inboxRequestsCmd reads the requests again in a command, so an answered one
// leaves the inbox at once and not on the next read.
func (m *Model) inboxRequestsCmd() tea.Cmd {
	ws, now := m.ws, m.oneNow()
	return func() tea.Msg {
		items, _ := inboxview.ReadRequests(ws, now)
		return inboxRequestsMsg{items: items}
	}
}

// ---- the details panel ----

// inboxOpenRequest is Enter on a request: its details are read once, in a
// command, and the panel opens when they are in (requestLoadedMsg).
func (m *Model) inboxOpenRequest(id string) tea.Cmd {
	ws, now, seq := m.ws, m.oneNow(), m.one.keySeq
	m.notice = "Reading the request..."
	m.askWait = askWaitState{on: true, since: time.Now()} // keys typed meanwhile never act on the row (keyburst.go)
	return func() tea.Msg {
		s, err := ws.SnapshotRequest(id)
		if err != nil {
			return requestLoadedMsg{err: err, keySeq: seq}
		}
		return requestLoadedMsg{snap: s, lines: requestLines(s, now), keySeq: seq}
	}
}

// handleRequestLoaded opens the panel on what was read, and remembers its
// hash: an identity can be installed only at a hash its details were opened at.
func (m *Model) handleRequestLoaded(msg requestLoadedMsg) tea.Cmd {
	if msg.err != nil {
		m.notice = "The request can't be read: " + common.CleanLine(msg.err.Error(), 80)
		return nil
	}
	r := msg.snap.Request
	if m.inboxSeenHash == nil {
		m.inboxSeenHash = map[string]string{}
	}
	m.inboxSeenHash[r.ID] = msg.snap.Hash
	cmd := m.openOverlay(ovRequest)
	m.reqPanel = requestPanel{id: r.ID, kind: r.Kind, hash: msg.snap.Hash, lines: msg.lines, pickProgram: msg.snap.PickProgram, modelLines: msg.snap.ModelLines, effortLines: msg.snap.EffortLines, craft: r.Craft, skipsOn: msg.snap.SkipsOn}
	m.notice = ""
	return cmd
}

// inboxOpenText is Enter on a flag that has details to read: the panel opens
// on its text (Codex's answer about a lead's decisions). Nothing is read from a
// file here: the text came with the flag.
func (m *Model) inboxOpenText(it inboxview.Item) tea.Cmd {
	lines := []string{
		common.CleanLine(it.Title, 200) + " (" + common.CleanLine(it.Project, 60) + "), as Codex read the lead's decisions log. Codex can be wrong; the lead decided these on its own.",
		"",
	}
	for _, l := range strings.Split(strings.ReplaceAll(it.Body, "\r\n", "\n"), "\n") {
		lines = append(lines, common.CleanLine(strings.ReplaceAll(l, "\t", "    "), 400))
	}
	lines = append(lines, "", "Esc closes this. x on the flag puts it away until the next read that questions something.")
	cmd := m.openOverlay(ovRequest)
	m.reqPanel = requestPanel{id: it.ID, lines: lines, plain: true}
	m.notice = ""
	return cmd
}

// requestKey is the details panel's keys: Esc closes it, j k (and the arrows,
// Ctrl-d, Ctrl-u, g, G) scroll it, y and n answer the request it shows, as
// it was shown.
func (m *Model) requestKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	p := &m.reqPanel
	if p.pick != nil {
		if msg.String() == "enter" {
			return m.requestPickChoose(), true
		}
		return m.requestPickKey(msg), true
	}
	switch msg.String() {
	case "esc":
		m.closeOverlay()
	case "j", "down":
		p.scroll++
	case "k", "up":
		p.scroll = max(0, p.scroll-1)
	case "ctrl+d", "pgdown", " ":
		p.scroll += 10
	case "ctrl+u", "pgup":
		p.scroll = max(0, p.scroll-10)
	case "g", "home":
		p.scroll = 0
	case "G", "end":
		p.scroll = 1 << 20 // cut to the last page when drawn
	case "y", "n":
		if p.plain {
			return nil, true
		}
		if msg.String() == "y" && p.pickProgram {
			m.openRequestPick()
			return nil, true
		}
		id, kind, hash := p.id, p.kind, p.hash
		m.closeOverlay()
		return m.inboxAnswer(id, kind, hash, msg.String() == "y"), true
	case ":", "?":
		return nil, false
	}
	return nil, true // nothing else in the panel acts on what is behind it
}

// requestLines are a request's details, before wrapping. The first line
// after who asks says what the identity starts with (model, permission, skip).
func requestLines(s workspace.RequestSnapshot, now time.Time) []string {
	r := s.Request
	clean := func(t string) string { return common.CleanLine(t, 200) }
	from := clean(r.Lead) + "'s pane"
	var out []string
	switch r.Kind {
	case workspace.RequestSpecialist:
		out = append(out,
			"A request for a specialist in "+clean(r.Project)+", from "+from+" (the lead's name is what the request says; your y is what decides).",
			"Starts with: "+clean(s.Facts),
			"",
			"Identity:   "+clean(r.Craft),
			"Name:    "+clean(r.Name),
			"Why:     "+clean(r.Why),
			"",
			"y starts it in the project's own folder (not a new worktree) and marks it a specialist under the lead. n declines.")
	case workspace.RequestWorker:
		identity := "none"
		if r.Craft != "" {
			identity = clean(r.Craft)
		}
		out = append(out,
			"A request for a worker in "+clean(r.Project)+", from "+from+" (the asker's name is what the request says; your y is what decides).",
			"Starts with: "+clean(s.Facts),
			"")
		if !r.Proven {
			out = append(out, "Unproven: Arbor could not check that this request was made from "+clean(r.Lead)+"'s own pane, so it never starts by itself, whatever your setting.", "")
		}
		out = append(out,
			"Name:      "+clean(r.Name),
			"Parent:    "+clean(r.Lead),
			"Program:   "+programs.ByID(r.Program).Name,
			"Identity:  "+identity,
			"")
		if k := programs.ByID(r.Program); k.Warning != "" {
			out = append(out, "Warning: "+k.Warning+".", "")
		}
		out = append(out, "Task:")
		for _, l := range strings.Split(r.Task, "\n") {
			out = append(out, "  "+common.CleanLine(strings.ReplaceAll(l, "\t", "    "), 400))
		}
		out = append(out, "",
			"y starts it in a new worktree of the project, with the task as its first message, and records "+clean(r.Lead)+" as its parent: it is listed folded under it and reports to it with arbor send. n declines.")
	case workspace.RequestCraft:
		out = append(out,
			"A new identity "+clean(r.Craft)+" for "+clean(r.Project)+", from "+from+" (the lead's name is what the request says; your y is what decides).",
			"Starts with: "+clean(s.Facts),
			"y puts exactly this file into your identities (roles/) under its name; n declines. The whole file:", "")
		out = append(out, draftLines(s.Draft)...)
	case workspace.RequestNewSpecialist:
		if r.LostStart(now) {
			out = append(out,
				"Arbor lost track of starting "+clean(r.Name)+", a new specialist of "+clean(r.Project)+" with the new identity "+clean(r.Craft)+": you approved it, the identity went into your identities as roles/"+clean(r.Installed)+", and Arbor stopped before it knew whether the start worked.",
				"y records "+clean(r.Name)+" as the project's specialist when it runs, and otherwise closes the request (the lead can ask again without --file). n closes it. Nothing is installed or started by either. The installed file:", "")
			out = append(out, draftLines(s.Draft)...)
			break
		}
		craft := "Identity:   " + clean(r.Craft) + " (new: not in your identities yet)"
		if s.CraftTaken {
			craft = "Identity:   " + clean(r.Craft) + " (an identity of that name is in your identities by now: y will be refused; n declines)"
		}
		out = append(out,
			"A request for a new specialist with a new identity in "+clean(r.Project)+", from "+from+" (the lead's name is what the request says; your y is what decides).",
			"Starts with: "+clean(s.Facts),
			"",
			craft,
			"Name:    "+clean(r.Name),
			"Why:     "+clean(r.Why),
			"",
			"y puts exactly this file into your identities (roles/) under its name, then starts "+clean(r.Name)+" in the project's own folder (not a new worktree) as a specialist under the lead. n declines: nothing is installed. The whole identity file:", "")
		out = append(out, draftLines(s.Draft)...)
	}
	state := r.StatusLine(now)
	if left := workspace.RequestTTL - now.Sub(r.Created); r.Open(now) && left > 0 {
		if left >= time.Hour {
			state += ", expires in " + common.Plural(int(left.Hours()), "hour")
		} else {
			state += ", expires in " + common.Plural(max(1, int(left.Minutes())), "minute")
		}
	}
	out = append(out, "", "Request "+r.ID+": "+state)
	if r.Note != "" {
		out = append(out, "Last try: "+clean(r.Note))
	}
	return out
}

// draftLines are an identity file's lines as the details show them, indented.
func draftLines(draft string) []string {
	var out []string
	for _, l := range strings.Split(strings.ReplaceAll(draft, "\r\n", "\n"), "\n") {
		out = append(out, "  "+common.CleanLine(strings.ReplaceAll(l, "\t", "    "), 400))
	}
	return out
}

func wrapRequestLines(in []string, width int) []string {
	var lines []string
	for _, l := range in {
		if l == "" {
			lines = append(lines, "")
			continue
		}
		lines = append(lines, strings.Split(ansi.Wrap(l, max(10, width-2), ""), "\n")...)
	}
	return lines
}

// requestText draws the panel: the details wrapped to the width, from the
// scroll line, with a dim line saying there is more.
func (m *Model) requestText(width, height int) string {
	if m.reqPanel.pick != nil {
		return m.requestPickText(width, height)
	}
	lines := wrapRequestLines(m.reqPanel.lines, width)
	room := max(1, height-1)
	last := max(0, len(lines)-room)
	m.reqPanel.scroll = min(max(0, m.reqPanel.scroll), last)
	shown := lines[m.reqPanel.scroll:min(len(lines), m.reqPanel.scroll+room)]
	out := make([]string, 0, height)
	for _, l := range shown {
		out = append(out, ui.PanelText(" "+l))
	}
	if last > 0 {
		out = append(out, ui.PanelText(" ("+strconv.Itoa(m.reqPanel.scroll+1)+"-"+strconv.Itoa(m.reqPanel.scroll+len(shown))+" of "+strconv.Itoa(len(lines))+" lines; j k scroll)"))
	}
	return strings.Join(out, "\n")
}

func (m *Model) inboxAutoStartWorkers(items []inboxview.Item) tea.Cmd {
	if !m.keys.settings.WorkersStartAlone() || m.agents.StartBusy() {
		return nil
	}
	for _, it := range items {
		if it.Kind != inboxview.KindRequest || it.RequestKind != string(workspace.RequestWorker) || !it.Waiting || it.Hash == "" {
			continue
		}
		if !it.Proven || !workspace.WorkersStartAlone(true, it.Program) || m.inboxAutoTried[it.RequestID] {
			continue
		}
		if m.inboxAutoTried == nil {
			m.inboxAutoTried = map[string]bool{}
		}
		m.inboxAutoTried[it.RequestID] = true
		return m.inboxAutoStart(it.RequestID, it.Hash)
	}
	return nil
}

func (m *Model) inboxAutoStart(id, hash string) tea.Cmd {
	ws, now := m.ws, m.oneNow()
	inUse, ours := m.agents.AgentNameUse(), m.agents.AgentStartedHere()
	return func() tea.Msg {
		res, err := ws.BeginApprove(id, hash, now, inUse, ours)
		if err != nil {
			return inboxRequestsMsg{refresh: true}
		}
		if !res.AlreadyStarted && !workspace.WorkerAutoStarts(true, res.Request) {
			_, _ = ws.AbandonApprove(id, res.Attempt, "")
			return inboxRequestsMsg{refresh: true}
		}
		return requestAnsweredMsg{approved: &res, marked: res.AlreadyStarted, auto: true}
	}
}

func (m *Model) openRequestPick() {
	p := &m.reqPanel
	pick := &requestPick{}
	for _, k := range programs.All() {
		if !k.Allows(programs.StartIdentity) || k.IsOpenCode() || m.agents.ProgramMissing(k) != "" {
			continue
		}
		label := k.Name
		if slices.Contains(p.skipsOn, k.ID) {
			label += " · skips permission prompts"
		}
		pick.items = append(pick.items, requestPickItem{label: label, value: k.ID})
	}
	if len(pick.items) == 0 {
		m.notice = "No program that can start this specialist is installed (OpenCode agents are started from the picker, c)"
		return
	}
	p.pick = pick
}

func (m *Model) requestTyping() bool {
	p := &m.reqPanel
	return m.one.overlay == ovRequest && p.pick != nil && p.pick.typing
}

func (m *Model) requestPickModels(k programs.Kind, lines []agentsview.PickerLine) []requestPickItem {
	own := m.reqPanel.modelLines[k.ID]
	var items []requestPickItem
	for _, l := range lines {
		if own != "" && !l.Dim && !l.Other && l.Value == own {
			continue
		}
		label := l.Name
		if l.Detail != "" {
			label += " (" + l.Detail + ")"
		}
		items = append(items, requestPickItem{label: label, value: l.Value, other: l.Other, why: l.Why})
	}
	if own != "" && m.reqPanel.pick.fixed == "" {
		items = append([]requestPickItem{{label: common.CleanLine(own, 60) + " (from " + common.CleanLine(m.reqPanel.craft, 30) + ")", value: own}}, items...)
	}
	return items
}

func (m *Model) handleRequestModels(msg requestModelsMsg) {
	pick := m.reqPanel.pick
	if pick == nil || pick != msg.pick || pick.program == "" {
		return
	}
	was := pick.items[common.ClampTo(pick.cursor, len(pick.items))]
	pick.items = m.requestPickModels(programs.ByID(pick.program), msg.lines)
	pick.cursor = max(0, slices.IndexFunc(pick.items, func(it requestPickItem) bool {
		return was.why == "" && it.why == "" && it.other == was.other && it.value == was.value
	}))
	if !pick.typing {
		pick.note = ""
	}
}

func (m *Model) requestPickKey(msg tea.KeyMsg) tea.Cmd {
	p := &m.reqPanel
	pick := p.pick
	if pick.typing {
		if msg.String() == "esc" {
			pick.typing, pick.note = false, ""
			return nil
		}
		var cmd tea.Cmd
		pick.input, cmd = pick.input.Update(msg)
		return cmd
	}
	switch msg.String() {
	case "esc":
		if pick.program != "" {
			m.openRequestPick()
			return nil
		}
		p.pick = nil
	case "j", "down":
		pick.cursor, pick.note = min(pick.cursor+1, len(pick.items)-1), ""
	case "k", "up":
		pick.cursor, pick.note = max(pick.cursor-1, 0), ""
	}
	return nil
}

func (m *Model) requestPickChoose() tea.Cmd {
	pick := m.reqPanel.pick
	if pick.typing {
		name := strings.TrimSpace(pick.input.Value())
		if name == "" {
			pick.note = "Type a model name, or Esc to go back to the list"
			return nil
		}
		if why := workspace.CheckProgramModel(pick.program, name); why != "" {
			pick.note = common.CleanLine(name, 60) + ": " + why
			return nil
		}
		return m.finishRequestPick(pick.program, name)
	}
	it := pick.items[common.ClampTo(pick.cursor, len(pick.items))]
	if pick.program == "" {
		k := programs.ByID(it.value)
		lines, fixed, read := m.agents.IdentityModels(k)
		pick.program, pick.cursor, pick.note, pick.fixed = k.ID, 0, "", fixed
		pick.items = m.requestPickModels(k, lines)
		if read == nil {
			return nil
		}
		return func() tea.Msg { return requestModelsMsg{pick: pick, lines: read()} }
	}
	switch {
	case it.why != "":
		pick.note = it.why
		return nil
	case it.other:
		in := ui.NewInput()
		in.Prompt = "> "
		in.Width = 40
		in.Focus()
		pick.typing, pick.input, pick.note = true, in, ""
		return nil
	}
	return m.finishRequestPick(pick.program, it.value)
}

func (m *Model) finishRequestPick(program, model string) tea.Cmd {
	p := m.reqPanel
	m.closeOverlay()
	return m.inboxAnswerOn(p.id, p.kind, p.hash, true, program, model)
}

func (m *Model) requestPickHints() []ui.Hint {
	pick := m.reqPanel.pick
	switch {
	case pick.typing:
		return ui.Hints("Esc back to the list", "↵ starts it on that model")
	case pick.program == "":
		return ui.Hints("Esc back", "↵ picks the program", "j k move")
	case pick.items[common.ClampTo(pick.cursor, len(pick.items))].other:
		return ui.Hints("Esc back", "↵ types a name", "j k move")
	}
	return ui.Hints("Esc back", "↵ starts it", "j k move")
}

func (m *Model) requestPickText(width, height int) string {
	pick := m.reqPanel.pick
	craft := common.CleanLine(m.reqPanel.craft, 30)
	var head, foot []string
	if pick.program == "" {
		head = append(head, craft+" runs on any program, and the request names none. Pick the program it starts on:", "")
		foot = append(foot, "", "OpenCode is not offered here: you start OpenCode agents from the picker (c).")
	} else {
		name := programs.ByID(pick.program).Name
		if slices.Contains(m.reqPanel.skipsOn, pick.program) {
			head = append(head, craft+" skips permission prompts: on "+name+" it runs commands without asking you.", "")
		}
		if pick.fixed != "" {
			head = append(head, pick.fixed+".")
		}
		if effort := m.reqPanel.effortLines[pick.program]; effort != "" {
			line := "Effort on " + name + ": " + common.CleanLine(effort, 20) + " (from " + craft + ")."
			if programs.ByID(pick.program).Launch().ListedEfforts {
				line += " It goes with a listed model; default starts without it."
			}
			head = append(head, line)
		}
		head = append(head, "Pick the model "+craft+" starts with on "+name+":", "")
	}
	if pick.note != "" {
		foot = append(foot, "", pick.note)
	}
	head, foot = wrapRequestLines(head, width), wrapRequestLines(foot, width)
	rows := []string{"Full model name: " + pick.input.View()}
	if !pick.typing {
		rows = nil
		room := max(1, height-len(head)-len(foot)-1)
		from := max(0, min(pick.cursor-room/2, len(pick.items)-room))
		to := min(len(pick.items), from+room)
		for i := from; i < to; i++ {
			mark := "  "
			if i == pick.cursor {
				mark = "▶ "
			}
			rows = append(rows, ansi.Truncate(mark+pick.items[i].label, max(10, width-2), "…"))
		}
		if to-from < len(pick.items) {
			rows = append(rows, "  ("+strconv.Itoa(pick.cursor+1)+" of "+strconv.Itoa(len(pick.items))+")")
		}
	}
	var out []string
	for _, l := range slices.Concat(head, rows, foot) {
		out = append(out, ui.PanelText(" "+l))
	}
	return strings.Join(out[:min(len(out), max(1, height))], "\n")
}
