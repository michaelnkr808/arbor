package app

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is w on a project's heading: pause every agent of the project,
// after one question. When every agent of the project that w could act on is
// paused already, the same w brings them all back instead (resume_project.go):
// the same pane, the same run, each agent resumed the way w on its own row
// resumes it.
//
// The idea in plain words: no new command for a mass action. The heading
// stands for its project, so w there pauses each of its agents exactly the
// way w on that agent's own row would (the same function, the same checks
// and refusals), one after another, after one pane that lists who will be
// paused and who is skipped and why. Specialists and plain agents go first
// and the lead last. A pause is quick (a commit and a stop), so there is no
// stopping half way and no claim file: each agent is looked at again right
// before its turn, and anything that changed meanwhile (it ended, was paused,
// a close took it) skips it with the reason.
//
// Stopping and quitting: Esc while the run goes stops it once the pause under
// way is done ("stopped: M not started"). q asks first while a run goes, as
// it does while closes run (close_quit.go). Quitting anyway leaves the agents
// not started as they were; nothing resumes the run on the next start. The
// pause under way at that moment is a single w's pause, with a single w's
// risk: an agent whose stop finished but whose answer never came back has no
// paused record (w on its row starts it again).

// pauseBatch is a project's pause.
type pauseBatch struct {
	projectID, project string // the project, its name as the heading shows it
	confirm            bool   // the pane asks (ovPauseAll)
	items              []*pauseItem
	skipped            []pauseSkip // left alone when the plan was made
	workers            int         // crew workers left out (one line in the pane)
	// The pane's scroll: a list taller than the pane is shown from scroll on,
	// and y counts only once every line has been on screen (seen).
	scroll, rows, room int
	seen               bool
	cur                *pauseItem // the agent whose pause is under way, nil between two
	since              time.Time  // when cur's pause started (pauseStepLimit)
	waitSince          time.Time  // since when the run waits for another pane (pauseWaitLimit)
	stopped            bool       // Esc: no pause starts any more
	// resume: the run brings paused agents back (resume_project.go) instead
	// of pausing running ones; already counts the agents a pause leaves out
	// because they are paused already (the pane says so).
	resume  bool
	already int
	// retryUntil ends the bring-back's second look at its skips
	// (resumeAllRetry), set when the queue first ran out.
	retryUntil time.Time
	answer     *agentops.Answer
}

// pauseItem is one agent a project's pause pauses, in the order they go.
type pauseItem struct {
	key, name string
	lead      bool
	// node and project are its record and the project that holds it, as
	// they were right before its pause started (pauseAllIsPaused).
	node, project string
	left, later   tracking.Left
	done          bool
	paused        bool   // the run did what it set out to: paused (or, resuming, back)
	why           string // why it was not paused (a single w's words)
	// skip: bringing it back was left to someone else (another window brings
	// it back, or its conversation already runs): named as skipped, never as
	// a failure, and never counted as back here.
	skip bool
	note string // a word on how it came back ("started fresh: ...")
	// noteAs is the short list the note puts it in when the last notice is
	// cut to one line ("started fresh"), "" for none.
	noteAs string
	// other: it runs again, brought back by another window, not this run
	// (resumeBackElsewhere); it counts as back.
	other bool
	// retries and lastTry: the bring-back's second looks at it
	// (resumeAllRetry).
	retries int
	lastTry time.Time
	again   bool // its skip is worth a second look (resumeLooksAgain)
	// folded: its resume opened w's pane (agentops startResume), so the pane
	// closing says the resume ended; an adopted agent's resume opens none
	// (resumeAllSettled).
	folded  bool
	closed  string
	refusal agentops.Refusal
	answer  *agentops.Answer
}

// pauseSkip is an agent a project's pause leaves alone, with the reason.
type pauseSkip struct{ name, why string }

// pauseLineWidth is the widest the last notice of a project's pause is.
const pauseLineWidth = 80

// Seams for the tests: the pause of one agent (a single w's, then its y),
// and whether that pause has ended.
var (
	pauseAllOne     = (*Model).pauseAllOneReal
	pauseAllSettled = func(m *Model) bool { return !m.tv.AgentFoldOpen() }
	// pauseAllBeforeOne runs between the run's last look and the pause (the
	// tests' other window acts there).
	pauseAllBeforeOne = func(*Model, agentsview.Row) {}
)

// pauseHeadingRefusal is why w can't pause the project of this heading, ""
// when it can (one line at 80 columns).
func pauseHeadingRefusal(row agentsview.Row) string {
	switch {
	case row.Remote != nil:
		machine := "another computer"
		if row.Remote.Machine != "" {
			machine = common.CleanLine(row.Remote.Machine, 30)
		}
		return "w on a heading pauses or brings back a project of this computer; " + machine + "'s agents are its own: use Arbor on " + machine
	case row.ProjectID == agentsview.RecentKey:
		return "Recent lists past conversations, none of them running, so w has nothing to pause or bring back there"
	case row.ProjectID == "":
		return "Other's agents are in no project: w pauses or resumes each one from its own row"
	}
	return ""
}

// pauseRowOf is the list row of an agent :restart's rows name: what a single
// w on that row works with (its key, its project, its listing).
func (m *Model) pauseRowOf(rr agentsview.RestartRow) agentsview.Row {
	row := agentsview.Row{Key: rr.Key, ProjectID: rr.ProjectID, TmuxName: rr.TmuxName}
	row.Name = rr.Name
	if rr.ListID != "" {
		for _, s := range m.agents.Inner().Sessions {
			if s.ID == rr.ListID {
				s := s
				row.Session = &s
				break
			}
		}
	}
	return row
}

// pauseRefusal is why w on this agent's row would not pause it now, "" when
// it would go on to its question: a close holds it, Arbor can't tell which
// process it is or has no record of it, it is paused already (paused is
// then true), a restart stopped it, it ended, or Arbor did not start it (a
// single w asks a stronger question there, which a mass pause never
// answers for the owner). It looks in the agent's own project.
func (m *Model) pauseRefusal(row agentsview.Row) (why string, paused bool) {
	why, paused, _, _ = m.pauseLook(row)
	return why, paused
}

// pauseLook is pauseRefusal with the agent's record and its project.
func (m *Model) pauseLook(row agentsview.Row) (why string, paused bool, id, project string) {
	if busy := m.closeBusyOn(row.Key); busy != "" {
		return busy, false, "", ""
	}
	project = m.rowProject(row)
	locked := m.keysIn(project, func() {
		id = m.recordedNodeFor(row.Key)
		if listID, ok := programs.ClaudeKeyID(row.Key); id == "" && ok && m.trackIndex().Undecided(listID) {
			why = tracking.UnknownIdentityWords
			return
		}
		var n *tree.Node
		if id != "" {
			n = m.keyStore().tree.Get(id)
		}
		switch {
		case n == nil:
			why = m.pauseNoRecordWhy(row)
		case n.Paused:
			why, paused = "paused already", true
		case n.StoppedByRestart:
			why = "a restart stopped it (w on its row brings it back)"
		case n.Outside:
			why = "Arbor did not start it (w on its row asks first)"
		case !programs.ByRuntime(n.AgentRuntime).Allows(programs.Pause):
			why = programs.ByRuntime(n.AgentRuntime).Rule(programs.Pause).Reason
		case tracking.IdentityUnknown(n):
			why = tracking.UnknownIdentityWords
		case n.Status == tree.StatusKilled:
			why = "it has ended"
		default:
			why = m.tv.PauseBackgroundWhy(n)
		}
	})
	if locked != "" {
		return locked, false, "", ""
	}
	return why, paused, id, project
}

// pauseNoRecordWhy is why the listing of an agent has no record bound to it
// right now, in words that say what is true: the record Arbor has of that
// agent is paused (another window paused it a moment ago), stopped by a
// restart, or was just started or resumed and the listing has not caught up.
func (m *Model) pauseNoRecordWhy(row agentsview.Row) string {
	listID := ""
	if row.Session != nil {
		listID = row.Session.ID
	}
	for _, n := range m.keyStore().tree.State().Nodes {
		if n == nil || n.Type != tree.NodeAgent || !(listID != "" && n.ClaudeID == listID || row.TmuxName != "" && n.Process.TmuxSession == row.TmuxName) {
			continue
		}
		switch {
		case n.Paused:
			return "paused already"
		case n.StoppedByRestart:
			return "a restart stopped it (w on its row brings it back)"
		case n.Status != tree.StatusKilled && !n.Outside:
			return "it was just started or resumed; try again in a moment"
		}
	}
	return "Arbor has no record of it"
}

// pauseProjectCommand is w with the cursor on a project's heading: it plans
// the project's pause and opens its pane. When no agent there could be
// paused and at least one is paused, it plans bringing them back instead
// (resumeProjectCommand); a project with some running and some paused is
// paused, and its pane says the paused ones stay paused.
func (m *Model) pauseProjectCommand(row agentsview.Row) tea.Cmd {
	if why := pauseHeadingRefusal(row); why != "" {
		m.notice = why
		return nil
	}
	if why := m.agents.CursorJumped("w"); why != "" { // the heading took the cursor a moment ago
		m.notice = why
		return nil
	}
	if b := m.pauseAll; b != nil && !b.confirm {
		m.notice = b.runName() + " is under way"
		return nil
	}
	if m.tv.AgentFoldOpen() || m.tv.StopPending() || m.tv.RestorePending() {
		m.notice = "Another agent action is open or still working; w on the heading again once it is done"
		return nil
	}
	b := &pauseBatch{projectID: row.ProjectID, project: common.CleanLine(row.Name, 30), confirm: true}
	lead := m.agents.LeadOf(row.ProjectID)
	var leadItem *pauseItem
	agents, already := 0, 0
	rows := m.agents.RestartRows()
	for _, rr := range rows {
		if rr.ProjectID != row.ProjectID {
			continue
		}
		if rr.Worker {
			b.workers++
			continue
		}
		if m.ghostRow(rr, rows) {
			continue // its paused record's own row stands for it
		}
		agents++
		label := common.CleanLine(rr.Name, common.MaxTitleRunes)
		why, paused, id, project := m.pauseLook(m.pauseRowOf(rr))
		if paused {
			already++
		}
		if why != "" {
			b.skipped = append(b.skipped, pauseSkip{label, why})
			continue
		}
		isLead := lead != "" && (workspace.SameAgentName(lead, leadName(rr)) || workspace.SameAgentName(lead, rr.Name))
		it := &pauseItem{key: rr.Key, name: label, lead: isLead, node: id, project: project, later: m.leftOf(project, id, label)}
		if isLead {
			leadItem = it
			continue
		}
		b.items = append(b.items, it)
	}
	if leadItem != nil {
		b.items = append(b.items, leadItem) // the lead last
	}
	b.already = already
	if len(b.items) == 0 && already > 0 {
		// Nothing left that w could pause, and some are paused: w brings
		// them back (resume_project.go).
		return m.resumeProjectCommand(row)
	}
	if len(b.items) == 0 {
		switch {
		case agents == 0 && b.workers > 0:
			m.notice = "No agent of " + b.project + " to pause (" + common.Plural(b.workers, "crew worker") + " belong to their leads)"
		case agents == 0:
			m.notice = b.project + " has no agent to pause"
		default:
			// Every skip with its reason; a list too long for two lines
			// names them and leaves the reasons to the log.
			var full, names []string
			for _, s := range b.skipped {
				full = append(full, s.name+": "+s.why)
				names = append(names, s.name)
			}
			head := "No agent of " + b.project + " can be paused right now"
			m.notice = head + "; skipped: " + strings.Join(full, "; ")
			if ansi.StringWidth(m.notice) > 2*pauseLineWidth {
				project := m.nameOfProject(b.projectID)
				for _, f := range full {
					_ = m.logEventIn(project, "Pause of "+common.Quoted(b.project)+": skipped "+f)
				}
				m.notice = pauseAllShort(head, names, "")
			}
		}
		return nil
	}
	m.pauseAll = b
	return m.openOverlay(ovPauseAll)
}

// pauseAllText draws the pane. A list taller than the pane is shown from its
// scroll on, with a line saying what is not shown; y counts only once every
// line has been on screen, so no agent is paused whose name the owner never
// saw.
func (m *Model) pauseAllText(width, height int) string {
	b := m.pauseAll
	if b == nil {
		return ""
	}
	text, dim, head := ui.PanelText, ui.PanelDim, ui.PanelHead
	var body []string
	wrap := func(style func(string) string, s string) {
		for _, l := range strings.Split(ansi.Wrap(s, max(1, width-2), ""), "\n") {
			body = append(body, style(" "+l))
		}
	}
	if b.resume {
		body = append(body, head(" Bring back "+common.Plural(len(b.items), "agent")+" of "+b.project+"?"), "")
		wrap(dim, resumeAllExplain)
		body = append(body, "", head(" Will bring back:"))
	} else {
		body = append(body, head(" Pause "+common.Plural(len(b.items), "agent")+" of "+b.project+"?"), "")
		wrap(dim, "Each one is paused the way w on its row pauses it: its changes are committed on its branch (nothing for an agent in the project folder), "+
			"then it is stopped, keeping its conversation. One at a time, the lead last. w on its row resumes it.")
		if b.already > 0 {
			// A mixed project: w pauses the rest; once all are paused, w on
			// the heading brings them all back.
			wrap(dim, common.Plural(b.already, "agent")+" paused already "+pluralVerb(b.already, "stays", "stay")+" paused: this pauses the rest. Once all are paused, w on the heading brings them all back.")
		}
		body = append(body, "", head(" Will pause:"))
	}
	for _, it := range b.items {
		line := "   " + it.name
		switch {
		case it.lead && b.resume:
			line += " (the lead, first)"
		case it.lead:
			line += " (the lead, last)"
		}
		if it.later.Identity != "" {
			wrap(text, "  "+line[3:]+"; w later brings it back"+tracking.Left{Identity: it.later.Identity, Asks: it.later.Asks, MayRun: it.later.MayRun}.Words()+it.later.WayOut(it.name))
			continue
		}
		if it.left.None() {
			body = append(body, text(line))
			continue
		}
		wrap(text, "  "+line[3:]+it.left.Words()+it.left.WayOut(it.name))
	}
	if len(b.skipped) > 0 || b.workers > 0 {
		body = append(body, "", head(" Skipped:"))
		if b.workers > 0 {
			body = append(body, dim("   "+common.Plural(b.workers, "crew worker")+": they belong to their leads"))
		}
		for _, s := range b.skipped {
			wrap(dim, "  "+s.name+": "+common.CleanLine(s.why, 200))
		}
	}
	tail := []string{"", dim(" y pauses   n cancels")}
	if b.resume {
		tail = []string{"", dim(" y brings them back   n cancels")}
	}
	if len(body)+len(tail) > height && !b.seen { // the long form says why y waits; wrapped, never cut
		tail = []string{""}
		for _, l := range strings.Split(ansi.Wrap("Shift+Down shows the rest; y counts once all were shown; n cancels", max(1, width-2), ""), "\n") {
			tail = append(tail, dim(" "+l))
		}
	}
	if len(body)+len(tail) <= height {
		b.scroll, b.rows, b.room, b.seen = 0, len(body), len(body), true
		return strings.Join(append(body, tail...), "\n")
	}
	room := max(1, height-len(tail)-1) // one line says what is not shown
	b.scroll = min(max(0, b.scroll), max(0, len(body)-room))
	b.rows, b.room = len(body), room
	end := min(b.scroll+room, len(body))
	if end >= len(body) {
		b.seen = true
	}
	out := append([]string{}, body[b.scroll:end]...)
	marker := " … " + strconv.Itoa(len(body)-end) + " more below (Shift+Down)"
	if end >= len(body) {
		marker = " … " + strconv.Itoa(b.scroll) + " more above (Shift+Up)"
	}
	out = append(out, dim(ansi.Truncate(marker, max(1, width), "…")))
	return strings.Join(append(out, tail...), "\n")
}

// pauseAllScroll scrolls the pane's list by lines (negative is up).
func (m *Model) pauseAllScroll(lines int) {
	if b := m.pauseAll; b != nil {
		b.scroll = min(max(0, b.scroll+lines), max(0, b.rows-b.room))
	}
}

// pauseAllKey takes the keys while the pane asks: Shift+Up and Shift+Down
// scroll it, y starts once every name was shown, and any other key (n, Esc
// ...) drops the offer and changes nothing.
func (m *Model) pauseAllKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	b := m.pauseAll
	if b == nil || !b.confirm {
		m.closeOverlay()
		return nil, false
	}
	if lines, ok := shiftScrollLines(msg); ok {
		m.pauseAllScroll(lines)
		return nil, true
	}
	if msg.String() == "y" {
		if !b.seen {
			m.notice = "Scroll to see all " + common.Plural(len(b.items), "agent") + " first (Shift+Down), then y; n cancels"
			return nil, true
		}
		b.confirm = false
		m.closeOverlay()
		project := m.nameOfProject(b.projectID)
		_ = m.logEventIn(project, b.logWord()+" of "+common.Plural(len(b.items), "agent")+" of "+common.Quoted(b.project)+" started")
		for _, s := range b.skipped {
			_ = m.logEventIn(project, b.logWord()+" of "+common.Quoted(b.project)+": skipped "+s.name+": "+s.why)
		}
		return m.pauseAllStart(), true
	}
	m.closeOverlay() // drops the plan (pauseAllPanelClosed)
	m.notice = "Nothing was paused"
	if b.resume {
		m.notice = "Nothing was brought back"
	}
	return nil, true
}

// pauseAllPanelClosed runs when the pane closes: a plan still asking is
// dropped (nothing was started).
func (m *Model) pauseAllPanelClosed() {
	if b := m.pauseAll; b != nil && b.confirm {
		m.pauseAll = nil
	}
}

// pauseTickMsg is the run's own clock: once a second while a project's
// pause runs, so the run moves on (and its time limits run out) even when
// nothing else happens on the screen.
type pauseTickMsg struct{ b *pauseBatch }

// The run's time limits: how long one agent's pause may take (a single w's
// own limit is two minutes, agentops foldTimeout), and how long the run waits
// for another pane (a pause, fold, ship or question of the owner's) to close
// before it skips the agent whose turn it is.
const (
	pauseStepLimit = 3 * time.Minute
	pauseWaitLimit = time.Minute
	pauseTickEvery = time.Second
)

// pauseTickCmd is the next tick of the run (a seam: the tests deliver the
// ticks by hand).
var pauseTickCmd = func(b *pauseBatch) tea.Cmd {
	return tea.Tick(pauseTickEvery, func(time.Time) tea.Msg { return pauseTickMsg{b} })
}

// pauseAllRunning reports whether a project's pause runs (past its y).
func (m *Model) pauseAllRunning() bool { return m.pauseAll != nil && !m.pauseAll.confirm }

// pauseAllAfter moves a project's pause on after every message: the pause
// under way ended (its pane closed), a time limit ran out, or the pane the
// run waited for closed. The run's own tick keeps it going until it ends.
func (m *Model) pauseAllAfter(msg tea.Msg) tea.Cmd {
	b := m.pauseAll
	if b == nil || b.confirm {
		return nil
	}
	t, tick := msg.(pauseTickMsg)
	if tick && t.b != b {
		return nil // a tick of a run that ended
	}
	cmd := m.pauseAllNext()
	if tick && m.pauseAll == b {
		cmd = tea.Batch(cmd, pauseTickCmd(b))
	}
	return cmd
}

// pauseAllStart is y in the pane: the run starts, with its clock.
func (m *Model) pauseAllStart() tea.Cmd {
	b := m.pauseAll
	cmd := m.pauseAllNext()
	if m.pauseAll == b {
		cmd = tea.Batch(cmd, pauseTickCmd(b))
	}
	return cmd
}

// pauseAllStop is Esc while a project's pause runs: no agent's pause starts
// any more; the one under way finishes, then the run ends and says how many
// were not started.
func (m *Model) pauseAllStop() {
	b := m.pauseAll
	b.stopped = true
	if b.cur == nil {
		m.pauseAllFinish()
		return
	}
	m.notice = "Stopping the pause of " + b.project + " once " + b.cur.name + "'s pause is done"
	if b.resume {
		m.notice = "Stopping bringing back " + b.project + " once " + b.cur.name + "'s resume is done"
	}
}

// pauseAllNext notes how the pause under way went, then starts the next
// agent's (each looked at again first), skipping the ones that can't be
// paused now, until one is under way or none is left. Every wait has a time
// limit, so a run always ends and says so.
//
// The pause under way has ended when its pane closed: handlePauseDone closes
// it once the stop answered (keys can't close a working pane). Another
// window removing the agent's record mid-pause closes it too (agentops
// ForgetNodes); the run then goes on while that stop still runs, which is
// harmless: the record says whether it was paused. Pauses take no claim the
// way a close does, so two windows may both pause one agent; the second says
// it had already ended.
func (m *Model) pauseAllNext() tea.Cmd {
	b := m.pauseAll
	if b == nil || b.confirm {
		return nil
	}
	now := m.oneNow()
	if it := b.cur; it != nil {
		switch {
		case b.resume && m.resumeAllSettled(it):
			back, known := m.resumeAllIsBack(it)
			if !known {
				return nil // its record can't be read now (another window holds the lock): the next tick looks again
			}
			it.paused, it.why = back, ""
			if answer := m.runAnswer(it); !back {
				it.notBack(answer, now)
			} else if answer.Kind == agentops.CameBackFresh {
				it.note, it.noteAs = it.name+" started fresh: its saved conversation is gone", freshLabel
			} else if answer.Kind == agentops.CameBackUnsure {
				it.note, it.noteAs = it.name+": Arbor can't tell yet whether it kept running (the process list did not answer)", unsureLabel
			}
		case !b.resume && pauseAllSettled(m):
			paused, known := m.pauseAllIsPaused(it)
			if !known {
				return nil // as above: decided on the next tick, not on a lock miss
			}
			it.paused = paused
			if !it.paused {
				it.why = pauseWhy(m.runAnswer(it), it.name)
			}
		case b.resume && now.Sub(b.since) > resumeStepLimit:
			if it.closed == "" {
				it.why = "its resume did not finish in " + resumeStepLimit.String()
			}
		case !b.resume && now.Sub(b.since) > pauseStepLimit:
			it.why = "its pause did not finish in " + pauseStepLimit.String()
		default:
			if it.closed != "" && it.answer.Outcome().Kind == agentops.NoOutcome {
				it.done, it.paused, it.why = true, false, it.closed
			}
			return nil
		}
		b.cur, it.done = nil, true
	}
	if b.stopped {
		m.pauseAllFinish()
		return nil
	}
	for _, it := range b.items {
		if it.done {
			continue
		}
		if !pauseAllSettled(m) || m.tv.StopPending() || m.tv.RestorePending() {
			// Another pane is open: wait for it, for a while.
			if b.waitSince.IsZero() {
				b.waitSince = now
			}
			if now.Sub(b.waitSince) <= pauseWaitLimit {
				m.notice = b.runningWords() + " the agents of " + b.project + ": " + it.name + " waits until the open pane is closed · Esc stops"
				return nil
			}
			b.waitSince = time.Time{}
			it.done, it.why = true, "another pane stayed open"
			continue
		}
		b.waitSince = time.Time{}
		rr, ok := m.pauseListed(it.key)
		if !ok {
			gone := m.pauseGone(it)
			it.done, it.why, it.refusal = true, gone.Reason, gone.Refusal
			it.skip = b.resume && resumeSkips(it.refusal) // its paused row went: brought back meanwhile is a skip
			resumeBackElsewhere(b, it)
			continue
		}
		row := m.pauseRowOf(rr)
		var why, id, project string
		var refused agentops.Outcome
		if b.resume {
			refused, id, project = m.resumeLookNow(row)
			why = refused.Reason
		} else {
			why, _, id, project = m.pauseLook(row)
		}
		if why != "" {
			it.done, it.why = true, why
			if b.resume {
				if it.refusal = refused.Refusal; it.refusal == agentops.RunsAgain {
					it.why = runsAgainWords
				}
				it.skip = resumeSkips(it.refusal) // brought back meanwhile (another window): a skip, not "not back"
				resumeBackElsewhere(b, it)
			}
			continue
		}
		it.node, it.project = id, project
		m.notice = ""
		pauseAllBeforeOne(m, row)
		var cmd tea.Cmd
		b.answer = nil
		if b.resume {
			cmd, why = resumeAllOne(m, row)
			it.folded = m.tv.AgentFoldOpen()
		} else {
			cmd, why = pauseAllOne(m, row)
		}
		it.answer = b.answer
		if why != "" {
			it.done, it.why = true, why
			if b.resume {
				it.notBack(m.runRefused(it, why), now)
				resumeBackElsewhere(b, it)
			}
			continue
		}
		b.cur, b.since = it, now
		m.notice = fmt.Sprintf("%s %d of %d agents of %s: %s... · Esc stops", b.runningWords(), m.pauseAllIndex(it)+1, len(b.items), b.project, it.name)
		return cmd
	}
	switch again, waiting := m.resumeAllRetry(now); {
	case again:
		return m.pauseAllNext()
	case len(waiting) > 0:
		m.notice = resumeWaitWords(b, waiting)
		return nil
	}
	m.pauseAllFinish()
	return nil
}

// pauseAllOneReal is the pause of one agent the way w and its y pause it:
// oneOnAgent (the close check, the project's lock, the record), then the
// pause's own checks and stop, all in that one turn of the lock. It is the
// pause and nothing else (agentops PauseRunning): an agent another window
// paused, or a restart stopped, a moment ago is refused, never resumed. It
// returns the pause's command, or why it did not start (a single w's words).
func (m *Model) pauseAllOneReal(row agentsview.Row) (tea.Cmd, string) {
	var cmd tea.Cmd
	started := false
	answer := &agentops.Answer{}
	m.oneOnAgent(row, "w", func() {
		answer = m.tv.Answering(func() { cmd, started = m.tv.PauseRunning() })
	})
	return m.runStarted(answer, cmd, started, agentops.NotPaused, "its pause did not start")
}

func (m *Model) runPaneClosed() {
	b := m.pauseAll
	if b == nil || b.cur == nil || m.tv.AgentFoldOpen() {
		return
	}
	switch {
	case !b.resume:
		b.cur.answer.Give(agentops.Outcome{Kind: agentops.NotPaused, Reason: m.notice})
	case b.cur.folded:
		b.cur.closed = m.notice
	}
}

// pauseListed is the listed row of the agent with this key, if it is still
// listed.
func (m *Model) pauseListed(key string) (agentsview.RestartRow, bool) {
	for _, rr := range m.agents.RestartRows() {
		if rr.Key == key {
			return rr, true
		}
	}
	return agentsview.RestartRow{}, false
}

// pauseGone is why an agent planned for a pause is no longer listed
// under its key: its record says it was paused or stopped meanwhile, or it
// is gone.
func (m *Model) pauseGone(it *pauseItem) agentops.Outcome {
	gone := notResumed("it is not on the list any more")
	resume := m.pauseAll != nil && m.pauseAll.resume
	m.keysIn(it.project, func() {
		switch n := m.keyStore().tree.Get(it.node); {
		case n == nil:
			if resume && m.pausedRowListed(it) {
				gone = notResumed("its record changed before its turn (w on its row brings it back)")
			}
		case resume && n.StoppedByRestart:
			gone = notResumed("a restart stopped it (R or w on its row brings it back)")
		case resume && recordRunsAgain(n):
			gone = runsAgain()
		case resume && !n.Paused:
			gone = notResumed(recordEndedWhy(n)) // closed, killed or folded: never counted as back
		case n.Paused:
			gone = notResumed("paused already")
		case n.StoppedByRestart:
			gone = notResumed("a restart stopped it (w on its row brings it back)")
		}
	})
	return gone
}

func (m *Model) pausedRowListed(it *pauseItem) bool {
	for _, rr := range m.agents.RestartRows() {
		if rr.NodeRow && rr.Name == it.name && rr.ProjectID == it.project {
			return true
		}
	}
	return false
}

// pauseAllIsPaused reports whether the agent's pause ended with it paused:
// its record says so.
// known is false when the record could not be read now (the project's lock
// is held by another window for a moment): the run then decides nothing and
// looks again on its next tick.
func (m *Model) pauseAllIsPaused(it *pauseItem) (paused, known bool) {
	why := m.keysIn(it.project, func() {
		n := m.keyStore().tree.Get(it.node)
		paused = n != nil && n.Paused
	})
	return paused, why == ""
}

func pauseWhy(o agentops.Outcome, name string) string {
	switch o.Kind {
	case agentops.NotPaused:
		return common.CleanLine(o.WhyFor(name), 200)
	case agentops.WasPaused:
		return common.CleanLine(o.Sentence(), 200)
	case agentops.NoOutcome, agentops.CameBack, agentops.CameBackFresh, agentops.CameBackUnsure, agentops.StartUnclear, agentops.NotBack:
	}
	return "it was not paused"
}

// pauseAllIndex is the place of the item in the run.
func (m *Model) pauseAllIndex(it *pauseItem) int {
	for i, x := range m.pauseAll.items {
		if x == it {
			return i
		}
	}
	return 0
}

// pauseAllFinish ends a project's pause with how it went: "Paused K of N;
// skipped: name (why), ...". The project's log gets every reason; the bottom
// line gets them when they fit one line of 80 columns, else the first names
// and "and N more".
func (m *Model) pauseAllFinish() {
	b := m.pauseAll
	m.pauseAll = nil
	done := 0
	// The groups the last notice names, in its order: the ones Esc left
	// before their turn, the ones that failed (a pause's "skipped", a
	// bring-back's "not back"), the ones left alone (a bring-back's
	// "skipped": planned, or left to another window), and a bring-back's
	// notes.
	stopped := nameGroup{label: "stopped, not started"}
	failed := nameGroup{label: "skipped"}
	left := nameGroup{label: "skipped"}
	if b.resume {
		failed.label = "not back"
	}
	var notes []string
	var without []tracking.Left
	fresh := nameGroup{label: freshLabel}
	unsure := nameGroup{label: unsureLabel}
	for _, s := range b.skipped { // known when the plan was made
		left.add(s.name, s.why)
	}
	for _, it := range b.items {
		switch {
		case it.paused:
			done++
			without = append(without, it.left.NewlyAsking())
			if it.note != "" {
				notes = append(notes, it.note)
			}
			switch it.noteAs {
			case freshLabel:
				fresh.add(it.name, "")
			case unsureLabel:
				unsure.add(it.name, "")
			}
		case !it.done:
			stopped.add(it.name, "") // stopped (Esc) before its turn
		case it.skip:
			left.add(it.name, it.why)
		default:
			failed.add(it.name, it.why)
		}
	}
	if !b.resume { // a pause names all it did not pause as skipped, in one list
		failed.names, failed.full = append(left.names, failed.names...), append(left.full, failed.full...)
		left = nameGroup{}
	}
	verb := "Paused"
	if b.resume {
		verb = "Brought back"
	}
	head := fmt.Sprintf("%s %d of %s of %s", verb, done, common.Plural(len(b.items)+len(b.skipped), "agent"), b.project)
	if others := countOthers(b); others > 0 {
		head += fmt.Sprintf(" (%d of them by another window)", others)
	}
	groups := []nameGroup{stopped, failed, left}
	s := head
	for _, g := range groups {
		if len(g.names) == 0 {
			continue
		}
		if g.full[0] == "" { // names only
			s += "; " + g.label + ": " + strings.Join(g.names, ", ")
			continue
		}
		s += "; " + g.label + ": " + strings.Join(g.full, "; ")
	}
	for _, n := range notes {
		s += "; " + n
	}
	lost := tracking.LeftList(without)
	if lost != "" {
		lost = "; " + lost
	}
	s += lost
	m.notice = s
	if ansi.StringWidth(s) > pauseLineWidth {
		// The short form names who came back fresh, or unsure, too: what
		// the owner may want to look at is never left to the log alone.
		m.notice = pauseAllShortGroups(head, "", []nameGroup{stopped, failed, fresh, unsure, left}) + lost
	}
	project := m.nameOfProject(b.projectID)
	_ = m.logEventIn(project, s)
	if len([]rune(ui.OneLine(s))) > maxLogLine { // too long for one log line: each reason on its own
		for _, g := range groups[1:] {
			for _, why := range g.full {
				_ = m.logEventIn(project, b.logWord()+" of "+common.Quoted(b.project)+": "+g.label+" "+why)
			}
		}
		for _, n := range notes {
			_ = m.logEventIn(project, b.logWord()+" of "+common.Quoted(b.project)+": "+n)
		}
	}
}

// nameGroup is one list the last notice of a run names: under its label,
// each name, and in full with its reason.
type nameGroup struct {
	label       string
	names, full []string
}

func (g *nameGroup) add(name, why string) {
	g.names = append(g.names, name)
	if why == "" {
		g.full = append(g.full, "")
		return
	}
	g.full = append(g.full, name+": "+why)
}

// pauseAllShort is the last notice in one line of pauseLineWidth: the count,
// then as many of the skipped names as fit, "and N more"; the log says why.
func pauseAllShort(head string, names []string, tail string) string {
	return pauseAllShortAs("skipped", head, names, tail)
}

// pauseAllShortAs is pauseAllShort with the word the names go under
// ("skipped", or "not back" when a project is brought back).
func pauseAllShortAs(label, head string, names []string, tail string) string {
	return pauseAllShortGroups(head, tail, []nameGroup{{label: label, names: names}})
}

// pauseAllShortGroups is the last notice in one line of pauseLineWidth: the
// count and tail, then each group's names, as many as fit, group by group
// ("and N more", or only "N label" when none fits); the log says why.
func pauseAllShortGroups(head, tail string, groups []nameGroup) string {
	shown := make([]int, len(groups))
	line := func() string {
		s := head + tail
		for i, g := range groups {
			switch {
			case len(g.names) == 0:
			case shown[i] == 0:
				s += fmt.Sprintf("; %d %s", len(g.names), g.label)
			default:
				s += "; " + g.label + ": " + closeNamesShort(g.names, shown[i])
			}
		}
		return s
	}
	for i := range groups {
		for shown[i] < len(groups[i].names) {
			shown[i]++
			if ansi.StringWidth(line()) > pauseLineWidth {
				shown[i]--
				break
			}
		}
	}
	s := line()
	if ansi.StringWidth(s) > pauseLineWidth {
		return ansi.Truncate(s, pauseLineWidth, "…")
	}
	if tail := " (why: the log)"; ansi.StringWidth(s+tail) <= pauseLineWidth {
		s += tail
	}
	return s
}

// pauseQuitQuestion is q's question while a project's pause runs.
func (m *Model) pauseQuitQuestion() string {
	b := m.pauseAll
	left := 0
	for _, it := range b.items {
		if !it.done && it != b.cur {
			left++
		}
	}
	if b.resume {
		now := ""
		if b.cur != nil {
			now = "; " + b.cur.name + ", starting now, may still come up"
		}
		for _, it := range b.items {
			if resumeAwaits(it) {
				left++ // skipped for now, waiting for its second look
			}
		}
		return "Bringing back " + b.project + " is under way; quitting brings no more back" + quitDetail(left, now) + ". Quit anyway? y/n"
	}
	return "The pause of " + b.project + " is under way; quitting pauses no more" + quitDetail(left, "") + ". Quit anyway? y/n"
}

// pauseQuit runs on every quit: a project's pause starts no more agents, and
// the log says which were not started. The pause under way is finished by
// pauseShutdown.
func (m *Model) pauseQuit() {
	b := m.pauseAll
	if b == nil {
		return
	}
	m.pauseAll = nil
	if b.confirm {
		return
	}
	var left []string
	for _, it := range b.items {
		if !it.done && it != b.cur {
			left = append(left, it.name)
		}
	}
	if len(left) > 0 {
		what := "the pause of "
		if b.resume {
			what = "bringing back "
		}
		_ = m.logEventIn(m.nameOfProject(b.projectID), "Arbor quit during "+what+common.Quoted(b.project)+"; not started: "+strings.Join(left, ", "))
	}
}

// pauseShutdown is the last step of a pause under way (a project's or a
// single w's) on every way out of Arbor: its stop is finished, or run when
// it has not begun, and recorded as paused, so no agent is left stopped with
// no record (agentops FinishPause). It runs in the pause's own project.
//
// The stop is waited for first, with no lock held; then the record is
// written under the project's lock, waited for as long as the quit's own
// save waits (quitLockWait). A record is never written without the lock (it
// would not be saved, and another window's could be lost), so when another
// window holds the lock all that time, the owner is told plainly, on the way
// out and in the log, which agent was stopped with no paused record and how
// to continue its conversation. The answer is that warning, "" when the
// record was saved or no pause was under way.
func (m *Model) pauseShutdown() string {
	project := m.tv.FlowProject()
	if project == "" {
		return ""
	}
	name, resume, stopped, ok := pauseSettle(m)
	if !ok {
		return ""
	}
	why, release := pauseLockForQuit(m, project)
	if why == "" {
		why = m.keysIn(project, func() { m.tv.FinishPause() })
		release()
	}
	if why == "" || !stopped {
		return "" // recorded, or nothing was stopped (the agent keeps running)
	}
	warn := name + " was stopped for its pause, but its paused record could not be saved (" + why + "): the next Arbor shows it ended, not paused"
	if resume != "" {
		warn += "; its conversation continues with claude --resume " + resume
	}
	_ = m.logEventIn(m.nameOfProject(project), warn)
	m.pauseQuitWarn = warn // Shutdown can run again; the warning stays
	return warn
}

// pauseSettle is the wait for the pause's stop (agentops SettlePause); the
// tests stand in for a stop that worked, which needs a live agent.
var pauseSettle = func(m *Model) (name, resumeID string, stopped, ok bool) { return m.tv.SettlePause() }

// pauseLockForQuit takes the lock of the pause's project for the record,
// waiting quitLockWait, and holds it for keysIn (which then uses it); release
// gives back what it took. It answers why the lock can't be had, "" when it
// is held.
var pauseLockForQuit = func(m *Model, project string) (why string, release func()) {
	none := func() {}
	if project == m.project.ID {
		if m.hold.lock != nil && m.hold.id == m.project.ID {
			return "", none
		}
		if m.lockOpen(quitLockWait) {
			m.hold.elsewhere = false
			return "", m.unlockOpen
		}
		return m.heldWhy(), none
	}
	s := m.storeOf(project)
	if s == nil || s.bad != nil || s.lock != nil {
		return "", none // keysIn says why, or uses the lock already held
	}
	if m.hold.lock != nil { // one project's lock at a time
		m.unlockOpen()
	}
	if !m.lockOther(s, quitLockWait) {
		return otherHeldWhy(s), none
	}
	return "", func() { m.unlockOther(s) }
}

// The short lists of a bring-back's last notice for the ones that came back
// in a way the owner may want to look at.
const (
	freshLabel  = "started fresh"
	unsureLabel = "can't tell yet if running"
)

// ghostRow reports whether rr is a listing left from a poll made before
// another window paused the agent (or a restart stopped it): its record
// (the one bound to the listing, else the one it matches by its listing id,
// its tmux session or its conversation) is paused now, and that record has
// its own row in rows. The heading's plans leave such a row out, so a project
// another window paused a moment ago is counted once per agent, not twice
// with a ghost "running" copy. The record is read under the project's lock,
// so what another window saved is read in first.
func (m *Model) ghostRow(rr agentsview.RestartRow, rows []agentsview.RestartRow) bool {
	if rr.NodeRow {
		return false
	}
	record := ""
	m.keysIn(m.rowProject(m.pauseRowOf(rr)), func() {
		if id := m.recordedNodeFor(rr.Key); id != "" { // still bound to it: a ghost only when that record is paused now
			if n := m.keyStore().tree.Get(id); n != nil && (n.Paused || n.StoppedByRestart) {
				record = id
			}
			return
		}
		for _, n := range m.keyStore().tree.State().Nodes {
			if n == nil || n.Type != tree.NodeAgent || !n.Paused && !n.StoppedByRestart {
				continue
			}
			if rr.ListID != "" && n.ClaudeID == rr.ListID || rr.TmuxName != "" && n.Process.TmuxSession == rr.TmuxName || rr.SessionID != "" && n.ResumeID == rr.SessionID {
				record = n.ID
				return
			}
		}
	})
	if record == "" {
		return false
	}
	for _, o := range rows {
		if _, id, ok := agentsview.NodeRowOf(o.Key); ok && o.NodeRow && id == record {
			return true
		}
	}
	return false
}

// resumeBackElsewhere counts an agent the bring-back found running again
// (another window brought it back, before its turn or before its second
// look) as back: it is back, whoever brought it, never "not back".
func resumeBackElsewhere(b *pauseBatch, it *pauseItem) {
	if b.resume && it.refusal == agentops.RunsAgain {
		it.paused, it.other, it.skip, it.again, it.why = true, true, false, false, ""
	}
}

// countOthers is how many of the agents counted as back another window
// brought back.
func countOthers(b *pauseBatch) int {
	n := 0
	for _, it := range b.items {
		if it.other {
			n++
		}
	}
	return n
}

// quitDetail is the bracket of q's question: how many were not started and
// who is starting now, with no "0 agents not started"; "" when there is
// nothing to say.
func quitDetail(left int, now string) string {
	var parts []string
	if left > 0 {
		parts = append(parts, common.Plural(left, "agent")+" not started")
	}
	if now != "" {
		parts = append(parts, strings.TrimPrefix(now, "; "))
	}
	if len(parts) == 0 {
		return ""
	}
	return " (" + strings.Join(parts, "; ") + ")"
}
