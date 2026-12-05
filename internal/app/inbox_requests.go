package app

import (
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/inboxview"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is the inbox's Requests group and its retirement flags, wired
// into the one screen.
//
// The idea in plain words: a project's lead can ask the owner for a
// specialist, or propose a new craft (`arbor specialist request`, `arbor
// craft propose`). The owner answers here and only here: y approves, n
// declines, one key each. What y approves is what the owner was shown: the
// inbox line and the details panel carry a hash of the request's files as
// they were read for showing, y passes it on, and the approve refuses when
// the files say anything else by then ("changed since you looked"). A craft
// is installed only after its details (the whole file) were opened at that
// hash. Approving a specialist starts it through the very start c uses
// (agentsview.StartSpecialist) in the project's folder, as its craft, and
// marks it a specialist of the project; approving a craft puts its file into
// roles/. Nothing typed into a pane and nothing in a file can approve. Every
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

		roles    bool                     // a craft was installed: the identities are read again
		approved *workspace.ApproveResult // a specialist held for its start
		marked   bool                     // a stale approve's agent runs: mark it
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
		m.notice = why + ", so p did nothing"
		return nil
	}
	var cmd tea.Cmd
	if why := m.keysIn(m.rowProject(row), func() { cmd = inboxStop(m, row.Key) }); why != "" {
		m.notice = why + ", so p did nothing"
	}
	return cmd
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
	ws, now := m.ws, m.oneNow()
	if !approve {
		m.notice = "Declining..."
		return func() tea.Msg {
			r, err := ws.DeclineRequest(id, now)
			if err != nil {
				return requestAnsweredMsg{notice: "Not declined: " + common.CleanLine(err.Error(), 120)}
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
			m.notice = "Open the craft's details first (Enter): a craft is installed only after you have read its file"
			return nil
		}
		m.notice = "Installing..."
		return func() tea.Msg {
			got, err := ws.InstallCraft(id, hash, now)
			if err != nil {
				return requestAnsweredMsg{notice: "Not installed: " + common.CleanLine(err.Error(), 120)}
			}
			return requestAnsweredMsg{roles: true,
				notice: "Installed the craft " + common.CleanLine(got.Craft, 30) + " as roles/" + got.Outcome + "; leads see it from their next start",
				log:    "Installed the craft " + common.Quoted(got.Craft) + " proposed from " + common.Quoted(got.Lead) + "'s pane"}
		}
	case workspace.RequestSpecialist:
		inUse := m.agents.AgentNameUse()
		m.notice = "Approving..."
		return func() tea.Msg {
			res, err := ws.BeginApprove(id, hash, now, inUse)
			if err != nil {
				return requestAnsweredMsg{notice: "Not approved: " + common.CleanLine(err.Error(), 120)}
			}
			return requestAnsweredMsg{approved: &res, marked: res.AlreadyStarted}
		}
	}
	m.notice = "This Arbor does not know that kind of request"
	return nil
}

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
		case msg.marked:
			m.notice = common.CleanLine(r.Name, 30) + " was started by an earlier approve and runs; recorded as started, nothing more was started"
			cmds = append(cmds, m.agents.MarkStartedSpecialist(r.ProjectID, r.Name))
		default:
			cmd, why := m.agents.StartSpecialist(agentsview.SpecialistStart{RequestID: r.ID, Attempt: a.Attempt, ProjectID: r.ProjectID, Craft: r.Craft, Name: r.Name})
			if why != "" {
				ws, id, attempt := m.ws, r.ID, a.Attempt
				m.notice = "Not started: " + common.CleanLine(why, 120)
				cmds = append(cmds, func() tea.Msg { _ = ws.AbandonApprove(id, attempt, why); return inboxRequestsMsg{refresh: true} })
				break
			}
			m.notice = "Starting " + common.CleanLine(r.Name, 30) + " as a " + common.CleanLine(r.Craft, 30) + " specialist of " + common.CleanLine(r.Project, 30) + "..."
			_ = m.logEventIn(m.nameOfProject(r.ProjectID), "Approved the request "+r.ID+" for a "+common.Quoted(r.Craft)+" specialist "+common.Quoted(r.Name))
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
// hash: a craft can be installed only at a hash its details were opened at.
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
	m.reqPanel = requestPanel{id: r.ID, kind: r.Kind, hash: msg.snap.Hash, lines: msg.lines}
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
		id, kind, hash := p.id, p.kind, p.hash
		m.closeOverlay()
		return m.inboxAnswer(id, kind, hash, msg.String() == "y"), true
	case ":", "?":
		return nil, false
	}
	return nil, true // nothing else in the panel acts on what is behind it
}

// requestLines are a request's details, before wrapping. The first line
// after who asks says what the craft starts with (model, permission, skip).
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
			"Craft:   "+clean(r.Craft),
			"Name:    "+clean(r.Name),
			"Why:     "+clean(r.Why),
			"",
			"y starts it in the project's own folder (not a new worktree) and marks it a specialist under the lead. n declines.")
	case workspace.RequestCraft:
		out = append(out,
			"A new craft "+clean(r.Craft)+" for "+clean(r.Project)+", from "+from+" (the lead's name is what the request says; your y is what decides).",
			"Starts with: "+clean(s.Facts),
			"y puts exactly this file into your identities (roles/) under its name; n declines. The whole file:", "")
		for _, l := range strings.Split(strings.ReplaceAll(s.Draft, "\r\n", "\n"), "\n") {
			out = append(out, "  "+common.CleanLine(strings.ReplaceAll(l, "\t", "    "), 400))
		}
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

// requestText draws the panel: the details wrapped to the width, from the
// scroll line, with a dim line saying there is more.
func (m *Model) requestText(width, height int) string {
	var lines []string
	for _, l := range m.reqPanel.lines {
		if l == "" {
			lines = append(lines, "")
			continue
		}
		lines = append(lines, strings.Split(ansi.Wrap(l, max(10, width-2), ""), "\n")...)
	}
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
