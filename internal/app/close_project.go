package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/logview"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is :close on a project's heading: every agent of the project
// that a single :close would accept is closed, a few at a time.
//
// The idea in plain words: no new command for a mass action. The heading
// stands for its project, so :close there runs the very same :close
// (close.go) on each of its agents, with every check and wait of a single
// one, after one pane that lists who will be closed and who is skipped and
// why. Each /close costs usage and takes minutes, so at most closeAllAtOnce
// run at the same time. Specialists and plain agents go first and the
// project's lead last, once all of them are done, so the lead's /close sees
// what its team finished. :close off or Esc stops starting new ones; those
// already under way run on to their end, and the last notice says how it
// went.
//
// Each agent's close is a closeState of its own (closeItem.run), driven by
// the same steps as a single :close: its messages carry its token
// (closeOfMsg), and every reader of the close state outside close.go asks
// about all of them (closeRuns, closeKeys, closeInProject, closeForgetGone,
// closeAsking, closeEscBusy).

// closeAllAtOnce is how many closes of a project's close run at the same time.
const closeAllAtOnce = 3

const closeScreenWait = time.Minute

// closeBatch is a project's close.
type closeBatch struct {
	projectID, project string // the project, its name as the heading shows it
	confirm            bool   // the pane asks (ovCloseAll)
	claiming           bool   // y: the claims of every agent are being written (closeAllClaim)
	stopped            bool   // :close off or Esc: no new close starts
	leadWaits          bool   // the lead's turn came, but another window still closes an agent of the project (or the claim file can't be read)
	leadWhy            string // what the line says it waits for
	turns              []closeTurn
	items              []*closeItem
	skipped            []closeSkip
	workers            int    // crew workers left out (one line in the pane)
	said               string // the progress notice last set
	// claimMu is held by the command that writes the claims at y and by
	// every give-back on the way out, so a quit while the claims are being
	// written leaves none behind: the give-back sets quitting first, and a
	// claim command that sees it writes nothing.
	claimMu  sync.Mutex
	quitting bool
}

// closeItem is one agent a project's close closes, in the order they start.
type closeItem struct {
	key, name string
	lead      bool
	target    autopilot.Target // its tmux session and pane when it was planned (closeHolds)
	// claimKey and token are its claim in the claim file, written for every
	// agent at y (closeAllClaim) so no other window closes or restarts it
	// while it waits its turn; claimUntil is when that claim runs out (it is
	// renewed meanwhile). The token goes on to its close when it starts;
	// token is "" once nothing of this item holds the claim.
	claimKey, token string
	left            tracking.Left
	ownToken        string // the token of its claim, kept after the close took it (closeOthersInProject)
	claimUntil      time.Time
	run             *closeState // its close, nil until it starts
	result          string      // the last thing its close said (a notice of a single :close)
	closed          bool        // started again as a new conversation
	boxText         bool
	atWork          bool
	unreadSince     time.Time
	turnAt, againAt time.Time
	worksAt         closeWorker
	done            bool // its close ended (closed or not)
	// watching says its new conversation's watch has not answered yet
	// (closeWatched): the run's summary waits for it. ended says that
	// conversation ended right after it started, endedStopped that its row
	// is a stopped row again.
	watching, ended, endedStopped bool
}

// closeSkip is an agent a project's close leaves alone, with the reason.
type closeSkip struct{ name, why string }

// ---- every close under way ----

// closeRuns is every close under way: this window's single :close and each
// started close of a project's close that has not ended.
func (m *Model) closeRuns() []*closeState {
	var out []*closeState
	if m.closing.phase != closeNone {
		out = append(out, &m.closing)
	}
	if b := m.closeAll; b != nil {
		for _, it := range b.items {
			if it.run != nil && it.run.phase != closeNone {
				out = append(out, it.run)
			}
		}
	}
	return out
}

// closeByToken is the close a message's token belongs to, nil for none.
func (m *Model) closeByToken(token string) *closeState {
	if token == "" {
		return nil
	}
	if m.closing.token == token {
		return &m.closing
	}
	if b := m.closeAll; b != nil {
		for _, it := range b.items {
			if it.run != nil && it.run.token == token {
				return it.run
			}
		}
	}
	return nil
}

// closeOfMsg is the close a message belongs to; a blank one (whose token
// matches no message) when it belongs to none under way. A timer with no
// token (a test's) is the single :close's.
func (m *Model) closeOfMsg(msg tea.Msg) *closeState {
	token := ""
	switch msg := msg.(type) {
	case closeTypedMsg:
		token = msg.token
	case closeSummaryMsg:
		token = msg.token
	case closeStoppedMsg:
		token = msg.token
	case closeStartedMsg:
		token = msg.token
	case closeWatchedMsg:
		token = msg.token
	case closeGreetedMsg:
		token = msg.token
	case closeRenewedMsg:
		token = msg.token
	case closeTimeoutMsg:
		if msg.token == "" {
			return &m.closing
		}
		token = msg.token
	}
	if r := m.closeByToken(token); r != nil {
		return r
	}
	return &closeState{}
}

// closeItemOf is the item of a project's close whose close is r, nil when r
// is a single :close.
func (m *Model) closeItemOf(r *closeState) *closeItem {
	if b := m.closeAll; b != nil {
		for _, it := range b.items {
			if it.run == r {
				return it
			}
		}
	}
	return nil
}

// closeOn runs a step of the close r. A step of one agent of a project's
// close does not take the bottom line (the project's progress keeps it):
// what it said is kept as that agent's result.
func (m *Model) closeOn(r *closeState, step func() tea.Cmd) tea.Cmd {
	it := m.closeItemOf(r)
	if it == nil {
		return step()
	}
	prev := m.notice
	cmd := step()
	if m.notice != prev {
		it.result, m.notice = m.notice, prev
	}
	return cmd
}

// closeItemByToken is the agent of a project's close whose close had the
// claim token, nil for none (a single :close, or the run is over).
func (m *Model) closeItemByToken(token string) *closeItem {
	if b := m.closeAll; b != nil && token != "" {
		for _, it := range b.items {
			if it.ownToken == token {
				return it
			}
		}
	}
	return nil
}

// closeAllWatching reports whether a project's close still waits for the
// watch of a new conversation it started.
func (m *Model) closeAllWatching() bool {
	if b := m.closeAll; b != nil {
		for _, it := range b.items {
			if it.watching {
				return true
			}
		}
	}
	return false
}

// closeMarkClosed records that the close r started its agent again as a new
// conversation (for a project's close's summary).
func (m *Model) closeMarkClosed(r *closeState) {
	if it := m.closeItemOf(r); it != nil {
		it.closed = true
		return
	}
	m.home.closeSaid.forget(r.projectID, r.shown())
}

// closeCmds batches the commands that are not nil: nil for none, the one
// itself for one.
func closeCmds(cmds ...tea.Cmd) tea.Cmd {
	var out []tea.Cmd
	for _, c := range cmds {
		if c != nil {
			out = append(out, c)
		}
	}
	switch len(out) {
	case 0:
		return nil
	case 1:
		return out[0]
	}
	return tea.Batch(out...)
}

// ---- what the rest of Arbor asks ----

// (closeKeys, the row keys of the agents a close holds, is in close_holds.go.)

// closeInProject reports whether a close works in project id: its store is
// kept meanwhile.
func (m *Model) closeInProject(id string) bool {
	if b := m.closeAll; b != nil && b.projectID == id {
		return true
	}
	for _, r := range m.closeRuns() {
		if r.projectID == id {
			return true
		}
	}
	return false
}

// closeForgetGone forgets the node of every close in project id whose node
// is gone (another window removed it).
func (m *Model) closeForgetGone(id string, gone map[string]bool) {
	for _, r := range m.closeRuns() {
		if r.node != "" && r.projectID == id && gone[r.node] {
			r.node = ""
		}
	}
}

// closeAsking reports whether a close's question is up: a single :close's
// y/n, a project's close's pane, or q's question while closes run.
func (m *Model) closeAsking() bool {
	return m.anyHolds(keysOf(holdQuitAsk, holdCloseAsk, holdCloseAll))
}

// closeEscBusy reports whether Esc belongs to a close: one types or waits for
// /close, or a project's close still starts new ones.
func (m *Model) closeEscBusy() bool {
	for _, r := range m.closeRuns() {
		if r.phase == closeTyping || r.phase == closeWaiting {
			return true
		}
	}
	b := m.closeAll
	return b != nil && !b.confirm && !b.stopped
}

// ---- the plan and the pane ----

// closeProjectCommand is :close with the cursor on a project's heading: it
// plans the project's close and opens its pane.
func (m *Model) closeProjectCommand(row agentsview.Row) tea.Cmd {
	if why := headingRefusal("close", row); why != "" {
		m.notice = why
		return nil
	}
	b := &closeBatch{projectID: row.ProjectID, project: common.CleanLine(row.Name, 30), confirm: true}
	lead := m.agents.LeadOf(row.ProjectID)
	var leadItem *closeItem
	why := m.keysIn(row.ProjectID, func() {
		for _, rr := range m.agents.RestartRows() {
			if rr.ProjectID != row.ProjectID {
				continue
			}
			if rr.Worker {
				b.workers++
				continue
			}
			label := common.CleanLine(rr.Name, common.MaxTitleRunes)
			isLead := lead != "" && (workspace.SameAgentName(lead, leadName(rr)) || workspace.SameAgentName(lead, rr.Name))
			st, why := m.closeCheckInProject(rr.Key, row.ProjectID, label, isLead, "")
			if why != "" {
				b.skipped = append(b.skipped, closeSkip{label, closeSkipWhy(why, label)})
				continue
			}
			it := &closeItem{key: rr.Key, name: label, lead: isLead, target: st.target, claimKey: st.claimKey, atWork: st.atWork, left: st.left}
			if isLead {
				leadItem = it
				continue
			}
			b.items = append(b.items, it)
		}
	})
	if why != "" {
		m.notice = "Not closed: " + why
		return nil
	}
	if leadItem != nil {
		b.items = append(b.items, leadItem) // the lead last
	}
	if len(b.items) == 0 {
		m.notice = "No agent of " + b.project + " can be closed right now"
		switch {
		case len(b.skipped) > 0:
			m.notice += " (" + common.Plural(len(b.skipped), "agent") + " skipped, for example " + b.skipped[0].name + ": " + b.skipped[0].why + ")"
		case b.workers > 0:
			m.notice += " (" + common.Plural(b.workers, "crew worker") + " belong to their leads)"
		}
		return nil
	}
	m.closeAll = b
	return m.openOverlay(ovCloseAll)
}

func (m *Model) closeCheckInProject(key, project, name string, lead bool, token string) (closeState, string) {
	st, why := m.closeCheck(key, project, name, lead, token, true)
	if why == "" && st.forget {
		return closeState{}, "Not closed: " + name + ": " + closeMaybeError{st.ritual}.Error() + "; run :close on that agent itself to say whether it was sent"
	}
	return st, why
}

// closeSkipWhy is a single :close's refusal without the words the pane
// already says ("Not closed: NAME: ").
// The agent's name is said once, before the reason: in the reason it is
// "it" ("being closed in another window", "Arbor did not start it").
func closeSkipWhy(why, name string) string {
	why = strings.TrimPrefix(why, "Not closed: ")
	if name != "" {
		why = strings.ReplaceAll(why, common.Quoted(name), name)
	}
	why = strings.TrimPrefix(why, name+": ")
	if rest, ok := strings.CutPrefix(why, name+" is "); ok {
		why = rest
	} else if rest, ok := strings.CutPrefix(why, name+" "); ok {
		why = "it " + rest
	}
	if name != "" {
		why = replaceWord(why, name+"'s", "its")
	}
	why = replaceWord(why, name, "it")
	if why == "" {
		return "not closed"
	}
	return why
}

// replaceWord replaces each whole-word use of word in s (not a part of a
// longer name: no letter, digit, - or _ right before or after it).
func replaceWord(s, word, with string) string {
	if word == "" {
		return s
	}
	inName := func(c byte) bool {
		return c == '-' || c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
	}
	var out strings.Builder
	for {
		i := strings.Index(s, word)
		if i < 0 {
			out.WriteString(s)
			return out.String()
		}
		end := i + len(word)
		if (i > 0 && inName(s[i-1])) || (end < len(s) && inName(s[end])) {
			out.WriteString(s[:end])
		} else {
			out.WriteString(s[:i] + with)
		}
		s = s[end:]
	}
}

// closeAllText draws the pane.
func (m *Model) closeAllText(width, _ int) string {
	b := m.closeAll
	if b == nil {
		return ""
	}
	text, dim, head := ui.PanelText, ui.PanelDim, ui.PanelHead
	var out []string
	wrap := func(style func(string) string, s string) {
		for _, l := range strings.Split(ansi.Wrap(s, max(1, width-2), ""), "\n") {
			out = append(out, style(" "+l))
		}
	}
	out = append(out, head(" Close "+common.Plural(len(b.items), "agent")+" of "+b.project+"?"), "")
	wrap(dim, "Each one runs your /close (Arbor's wrap-up where you have none), then starts again as a new conversation with the same name, identity and folder; "+
		"its old conversation stays on disk. "+fmt.Sprint(closeAllAtOnce)+" at a time at most, the lead last, once its team is done.")
	out = append(out, "", head(" Will close:"))
	for _, it := range b.items {
		var notes []string
		if it.lead {
			notes = append(notes, "the lead, last")
		}
		if it.atWork {
			notes = append(notes, "working now, waited for up to "+closeTurnMinutes())
		}
		if m.askedYou(it.key) {
			notes = append(notes, askedYouWords)
		}
		line := "   " + it.name
		if len(notes) > 0 {
			line += " (" + strings.Join(notes, "; ") + ")"
		}
		if it.left.None() && it.left.Gone == "" {
			out = append(out, text(line))
			continue
		}
		wrap(text, "  "+line[3:]+it.left.Words()+it.left.WayOut(it.name))
	}
	if len(b.skipped) > 0 || b.workers > 0 {
		out = append(out, "", head(" Skipped:"))
		if b.workers > 0 {
			out = append(out, dim("   "+common.Plural(b.workers, "crew worker")+": they belong to their leads"))
		}
		for _, s := range b.skipped {
			wrap(dim, "  "+s.name+": "+ui.OneLine(s.why))
		}
	}
	out = append(out, "", dim(" y closes   n cancels"))
	return strings.Join(out, "\n")
}

// closeAllKey takes the keys while the pane asks: y starts, n or Esc
// cancels; every other key is used up (the list behind is not acted on).
func (m *Model) closeAllKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	b := m.closeAll
	if b == nil || !b.confirm {
		m.closeOverlay()
		return nil, false
	}
	switch msg.String() {
	case "y":
		b.confirm = false
		m.home.closeSaid = closeSaid{}
		m.closeOverlay()
		_ = m.logEventIn(m.nameOfProject(b.projectID), "Close of "+common.Plural(len(b.items), "agent")+" of "+common.Quoted(b.project)+" started")
		return m.closeAllClaim(), true
	case "n", "esc":
		m.closeOverlay() // cancels the plan (closeAllPanelClosed)
		m.notice = "Nothing was closed"
	}
	return nil, true
}

// closeAllPanelClosed runs when the pane closes: a plan still asking is
// dropped (nothing was started).
func (m *Model) closeAllPanelClosed() {
	if b := m.closeAll; b != nil && b.confirm {
		m.closeAll = nil
	}
}

// ---- the run ----

// closeAllStep moves a project's close on: it notes the closes that ended,
// starts new ones (at most closeAllAtOnce under way, the lead only once all
// the others are done), and ends the run with a summary once nothing is
// left to start or finish. It runs after every step of a close and every
// poll.
func (m *Model) closeAllStep() tea.Cmd {
	b := m.closeAll
	if b == nil || b.confirm || b.claiming {
		return nil
	}
	running := 0
	for _, it := range b.items {
		if it.run != nil && !it.done && it.run.phase == closeNone {
			it.done = true
		}
		if it.run != nil && !it.done {
			running++
		}
	}
	var cmds []tea.Cmd
	b.leadWaits, b.leadWhy, b.turns = false, "", nil
	if !b.stopped {
		held := false
		for _, it := range b.items {
			if running >= closeAllAtOnce || it.lead && (running > 0 || held) {
				break // the lead starts only once every other close is done
			}
			if it.run != nil {
				continue
			}
			over := m.closeTurnOver(it)
			if why := m.closeTurnWhy(it); why != "" && !over {
				held = true
				cmds = append(cmds, m.closeTurnHold(it, why))
				continue
			}
			if it.lead {
				if why := m.closeOthersInProject(); why != "" && over {
					cmds = append(cmds, m.closeAllLeaveOut(it, "Not closed: "+it.name+": "+strings.TrimPrefix(why, "the lead ")+"; that did not end in "+closeTurnMinutes()))
					continue
				} else if why != "" {
					b.leadWaits, b.leadWhy = true, why // and once no other window closes one of its team
					cmds = append(cmds, m.closeTurnHold(it, closeWaitsWindow))
					break
				}
			}
			cmds = append(cmds, m.closeAllStart(it))
			if it.run == nil {
				held = true
				continue
			}
			if !it.done {
				running++
			}
		}
	}
	left := false
	for _, it := range b.items {
		if !it.done && (it.run != nil || !b.stopped) || it.watching {
			left = true
		}
	}
	if !left {
		return closeCmds(append(cmds, m.closeAllFinish())...)
	}
	if line := m.closeAllLine(); line != b.said {
		m.notice, b.said = line, line
	}
	return closeCmds(cmds...)
}

// closeItemWaitsForList reports whether the close of a Claude agent waits
// to start because Claude Code's list failed: it starts once a list has
// worked again, while the other programs' closes go on.
func (m *Model) closeItemWaitsForList(it *closeItem) bool {
	if !m.agents.ClaudeListUnread() || m.agents.ClaudeListUnknown() {
		return false
	}
	for _, r := range m.agents.RestartRows() {
		if r.Key == it.key {
			return programs.ByRuntime(r.Runtime).IsClaudeCode()
		}
	}
	return false
}

func (m *Model) closeItemWaitsForScreen(it *closeItem) bool {
	for _, r := range m.agents.RestartRows() {
		if r.Key != it.key || !r.Unread {
			continue
		}
		now := m.oneNow()
		if it.unreadSince.IsZero() {
			it.unreadSince = now
		}
		return now.Sub(it.unreadSince) <= closeScreenWait
	}
	it.unreadSince = time.Time{}
	return false
}

// closeAllStart starts the close of one agent: the checks of a single :close
// again (the plan was made a while ago), then its typing.
func (m *Model) closeAllStart(it *closeItem) tea.Cmd {
	b := m.closeAll
	var st closeState
	reason := ""
	if why := m.keysIn(b.projectID, func() { st, reason = m.closeCheckInProject(it.key, b.projectID, it.name, it.lead, it.token) }); why != "" {
		reason = "Not closed: " + why
	}
	if how := m.keeper().lostHow(it.token); how != lostNone { // the keeper found its claim taken or run out while it waited
		reason = "Not closed: " + it.name + ": " + closeLostNotice(how)
		m.keeper().drop(it.claimKey, it.token)
		it.token = ""
	}
	if reason == "" && st.atWork {
		if !m.closeTurnOver(it) {
			it.worksAt = m.closeWorkerOf(it.key)
			return m.closeTurnHold(it, closeWaitsWorking)
		}
		reason = "Not closed: " + it.name + ": still working " + closeTurnMinutes() + " after its turn came"
	}
	if reason != "" {
		return m.closeAllLeaveOut(it, reason)
	}
	it.run = &closeState{}
	*it.run = st
	r := it.run
	r.token, it.token = it.token, "" // the claim is its close's now (closeClear gives it back)
	r.handed = true
	cmd := m.closeOn(r, func() tea.Cmd { return m.closeType(r) })
	if r.phase == closeNone {
		it.done = true // refused before anything was typed
	}
	return cmd
}

func (m *Model) closeAllLeaveOut(it *closeItem, reason string) tea.Cmd {
	it.run, it.done, it.result = &closeState{}, true, reason
	return m.closeAllRelease(it)
}

// closeAllStop is :close off and Esc while a project's close runs: no new
// close starts; those under way finish.
func (m *Model) closeAllStop() tea.Cmd {
	b := m.closeAll
	if b == nil {
		return nil
	}
	b.stopped = true
	if b.claiming {
		m.notice = "Stopped: no close of " + b.project + " starts" // the claims' answer ends the run (closeAllClaimed)
		b.said = m.notice
		return nil
	}
	if len(m.closeAllRunning()) == 0 && !m.closeAllWatching() {
		return m.closeAllFinish()
	}
	// The agents still waiting their turn are let go now.
	var cmds []tea.Cmd
	for _, it := range b.items {
		if !it.done && it.run == nil {
			it.done = true
			cmds = append(cmds, m.closeAllRelease(it))
		}
	}
	m.notice = m.closeAllLine()
	b.said = m.notice
	return closeCmds(cmds...)
}

// closeAllRunning are the names of the agents whose close is under way.
func (m *Model) closeAllRunning() []string {
	var names []string
	if b := m.closeAll; b != nil {
		for _, it := range b.items {
			if it.run != nil && !it.done {
				names = append(names, it.name)
			}
		}
	}
	return names
}

// closeAllLine is the bottom line while a project's close runs. It names
// the agents whose /close waits for the owner (a question, a permission), as
// a single :close's line does: the run waits for them too.
func (m *Model) closeAllLine() string {
	b := m.closeAll
	names := strings.Join(m.closeAllRunning(), ", ")
	waits := m.closeAllWaitsForYou()
	if b.stopped {
		return "Stopped starting closes of " + b.project + "; still finishing: " + names + waits
	}
	started := 0
	for _, it := range b.items {
		if it.run != nil {
			started++
		}
	}
	esc := "stops starting more"
	switch turns := b.turnsWords(); {
	case names == "" && b.leadWaits:
		names = b.leadWhy
	case names == "" && turns != "":
		names, esc = turns, "ends the wait"
	case names == "":
		names = "starting the next one"
	case turns != "":
		waits += "; " + turns
	}
	return fmt.Sprintf("Closing %d of %d agents of %s: %s%s · %s", started, len(b.items), b.project, names, waits, m.closeWayOut(esc))
}

// closeAllWaitsForYou is "; NAME waits for you" for the agents of a
// project's close whose /close or wrap-up waits for the owner ("" for none).
func (m *Model) closeAllWaitsForYou() string {
	var names []string
	command, wrapUp := false, false
	if b := m.closeAll; b != nil {
		for _, it := range b.items {
			if it.run != nil && !it.done && it.run.phase == closeWaiting && !it.run.ownerSince.IsZero() {
				names = append(names, it.name)
				if it.run.ritual.shown() == CloseText {
					command = true
				} else {
					wrapUp = true
				}
			}
		}
	}
	what := CloseText
	switch {
	case command && wrapUp:
		what = CloseText + " or " + closeWrapUpName
	case wrapUp:
		what = closeWrapUpName
	}
	switch len(names) {
	case 0:
		return ""
	case 1:
		return "; " + names[0] + " waits for you (" + what + " asks something; Arbor waits too)"
	}
	return "; " + strings.Join(names, ", ") + " wait for you (" + what + " asks something; Arbor waits too)"
}

// closeAllFinish ends a project's close with how it went, and gives back
// the claims of the agents it never started. The project's log gets the
// whole story (every reason); the bottom line gets it when it fits
// closeAllNoteWidth, else the counts and the first names (closeAllShort).
func (m *Model) closeAllFinish() tea.Cmd {
	b := m.closeAll
	var release []tea.Cmd
	for _, it := range b.items {
		release = append(release, m.closeAllRelease(it))
	}
	closed, endedStopped := 0, 0
	var notClosed, notClosedNames, notClosedWhys, notStarted, ended, notes, startedNew, leftWhy []string
	var unsent []bool
	var left, bare []closeLeft
	var without []tracking.Left
	for _, it := range b.items {
		switch {
		case it.closed:
			closed++
			startedNew = append(startedNew, it.name)
			without = append(without, it.left.NewlyAsking())
			if it.left.Identity != "" {
				bare = append(bare, closeBareOf(it.name, it.left.Identity))
			}
			if it.ended {
				ended = append(ended, it.name)
				if it.endedStopped {
					endedStopped++
				}
			}
			if it.result != "" && !strings.HasPrefix(it.result, "Closed "+it.name+":") {
				notes = append(notes, it.result) // closed, with something to do (a lead's first message not typed)
			}
		case it.run == nil:
			notStarted = append(notStarted, it.name)
			left = append(left, closeLeftOf(it.name, "you stopped the close before its turn", false))
		default:
			why := closeSkipWhy(it.result, it.name)
			notClosed = append(notClosed, it.name+" ("+why+")")
			notClosedWhys = append(notClosedWhys, why)
			leftWhy = append(leftWhy, it.name+" ("+closeWhyShort(why)+")")
			notClosedNames = append(notClosedNames, it.name)
			unsent = append(unsent, it.boxText || closeBoxTextWhy(it.result))
			left = append(left, closeLeftOf(it.name, why, unsent[len(unsent)-1]))
		}
	}
	for _, k := range b.skipped {
		why := ui.OneLine(k.why)
		notClosed = append(notClosed, k.name+" ("+why+")")
		notClosedWhys = append(notClosedWhys, why)
		leftWhy = append(leftWhy, k.name+" ("+closeWhyShort(why)+")")
		notClosedNames = append(notClosedNames, k.name)
		unsent = append(unsent, closeBoxTextWhy(k.why))
		left = append(left, closeLeftOf(k.name, why, unsent[len(unsent)-1]))
	}
	all := len(b.items) + len(b.skipped)
	head := fmt.Sprintf("Closed %d of %d agents of %s", closed, all, b.project)
	s := ""
	if len(notStarted) > 0 {
		s += "; not started: " + strings.Join(notStarted, ", ") + " (stopped)"
	}
	if closed > 0 && closed < all {
		s += "; started new: " + strings.Join(startedNew, ", ")
	}
	if len(ended) > 0 {
		s += "; ended right after it started: " + strings.Join(ended, ", ")
		switch {
		case endedStopped == len(ended) && len(ended) == 1:
			s += " (its row stays: w on it starts it again)"
		case endedStopped == len(ended):
			s += " (their rows stay: w on each starts it again)"
		}
	}
	lost := tracking.LeftList(without)
	if lost != "" {
		lost = "; " + lost
	}
	s += lost
	if len(notes) > 0 {
		s += ". " + strings.Join(notes, ". ")
	}
	m.closeAll = nil
	leftOut, rest := "", s
	s = head + rest
	first := s
	if len(notClosed) > 0 {
		why := strings.Join(notClosed, "; ")
		leftOut = "Not closed in " + b.project + ": " + strings.Join(leftWhy, "; ")
		s, first = head+"; not closed: "+why+rest, "Not closed: "+why+". "+head+rest
	}
	said := s
	switch w := ansi.StringWidth(s); {
	case w > closeAllLineWidth && slices.Contains(unsent, true):
		said = closeAllShortWhy(head, notClosedNames, unsent, notStarted, ended) + lost
	case m.width < closeAllLineWidth && len(ui.WrapText(s, max(1, m.width-2))) > closeAllNoteRows:
		said = first
	case w > closeAllNoteWidth:
		said = closeAllShortWhy(head, notClosedNames, unsent, notStarted, ended) + lost
	}
	if leftOut == "" && len(left) > 0 {
		leftOut = closeLeftHome(b.project, left)
	}
	m.closeSay(said, leftOut)
	was := &m.home.closeSaid
	was.projectID, was.project, was.head, was.closed, was.left, was.bare = b.projectID, b.project, head, startedNew, left, bare
	project := m.nameOfProject(b.projectID)
	_ = m.logEventIn(project, s)
	if len([]rune(s)) > maxLogLine { // too long for one log line: each reason on its own
		for i, why := range notClosedWhys {
			m.closeLogWhy(project, "Close of "+common.Quoted(b.project)+": not closed: "+notClosedNames[i], why)
		}
	}
	return closeCmds(release...)
}

func (m *Model) closeLogWhy(project, who, why string) {
	why = logview.MaskSecrets(ui.OneLine(why))
	if whole := who + " (" + why + ")"; utf8.RuneCountInString(whole) <= maxLogLine {
		_ = m.logEventIn(project, whole)
		return
	}
	before, _ := closeRemedy(why)
	for _, part := range []struct{ head, text string }{
		{who + ": ", before},
		{who + ", what to do: ", strings.TrimLeft(why[len(before):], ":;. (")},
	} {
		if part.text == "" {
			continue
		}
		for _, line := range ui.WrapText(part.text, maxLogLine-ansi.StringWidth(part.head)) {
			_ = m.logEventIn(project, part.head+strings.TrimSpace(line))
		}
	}
}

// closeAllLineWidth is the widest a project's close's last notice is.
const closeAllLineWidth = 80

const (
	closeAllNoteWidth = 200
	closeAllNoteRows  = 3
)

// closeAllShort is the last notice of a project's close in one line of
// closeAllLineWidth: the count, then the first names of the agents not
// closed and not started ("a, b and 3 more"), as many as fit; the log
// says why.
func closeAllShort(head string, notClosed, notStarted, ended []string) string {
	s, _ := closeAllShortTagged(head, notClosed, nil, notStarted, ended)
	return s
}

const closeUnsentTag = " (unsent text in its box)"

func closeBoxTextWhy(why string) bool {
	for _, s := range []string{tmuxdesk.ErrBoxNotEmpty.Error(), errInputNotEmpty.Error(), "something is already typed in its input box"} {
		if strings.Contains(why, s) {
			return true
		}
	}
	return false
}

func closeBoxHeldErr(err error) bool {
	return errors.Is(err, tmuxdesk.ErrBoxNotEmpty) || errors.Is(err, errInputNotEmpty) || errors.Is(err, errBoxHeld) || closeBoxTextWhy(err.Error())
}

func closeAllShortWhy(head string, notClosed []string, unsent []bool, notStarted, ended []string) string {
	if len(unsent) == len(notClosed) {
		if s, ok := closeAllShortTagged(head, notClosed, unsent, notStarted, ended); ok {
			return s
		}
	}
	return closeAllShort(head, notClosed, notStarted, ended)
}

func closeAllShortTagged(head string, notClosed []string, unsent []bool, notStarted, ended []string) (string, bool) {
	shownNames := notClosed
	allUnsent, anyUnsent := len(unsent) > 0, false
	if len(unsent) == len(notClosed) {
		shownNames = make([]string, len(notClosed))
		for i, n := range notClosed {
			shownNames[i] = n
			if unsent[i] {
				shownNames[i] += closeUnsentTag
				anyUnsent = true
			} else {
				allUnsent = false
			}
		}
	}
	tagging := len(unsent) > 0 && anyUnsent
	mixed := tagging && !allUnsent
	nu := 0
	if mixed {
		var first, rest []string
		for i, n := range notClosed {
			if unsent[i] {
				first = append(first, shownNames[i])
			} else {
				rest = append(rest, n)
			}
		}
		nu = len(first)
		shownNames = append(first, rest...)
	}
	parts := []struct {
		label string
		names []string
	}{{"not closed", shownNames}, {"not started", notStarted}, {"ended right after it started", ended}}
	// shown[i] is how many names of part i are shown; give one name at a
	// time to each part in turn while the line still fits.
	shown := make([]int, len(parts))
	line := func() string {
		s := head
		for i, p := range parts {
			if len(p.names) == 0 {
				continue
			}
			if shown[i] == 0 {
				s += fmt.Sprintf("; %d %s", len(p.names), p.label)
				continue
			}
			if mixed && i == 0 {
				s += "; " + p.label + ": " + closeMixedShort(p.names, nu, shown[i])
				continue
			}
			s += "; " + p.label + ": " + closeNamesShort(p.names, shown[i])
		}
		return s
	}
	for grew := true; grew; {
		grew = false
		for i, p := range parts {
			if mixed && i == 0 && shown[0] == 0 {
				shown[0] = len(p.names)
				if ansi.StringWidth(line()) <= closeAllLineWidth {
					grew = true
					continue
				}
				shown[0] = 0
			}
			if shown[i] < len(p.names) {
				shown[i]++
				if ansi.StringWidth(line()) > closeAllLineWidth {
					shown[i]--
					continue
				}
				grew = true
			}
		}
	}
	s := line()
	if ansi.StringWidth(s) > closeAllLineWidth {
		return ansi.Truncate(s, closeAllLineWidth, "…"), !tagging
	}
	if tagging && shown[0] == 0 {
		return s, false
	}
	if tagging && allUnsent && shown[0] == len(notClosed) || mixed {
		return s, true
	}
	if tail := " (why: the log)"; ansi.StringWidth(s+tail) <= closeAllLineWidth {
		s += tail
	}
	return s, true
}

func closeMixedShort(names []string, nu, n int) string {
	u := min(n, nu)
	s := strings.Join(names[:u], ", ")
	o := names[nu : nu+max(n-nu, 0)]
	hidden := len(names) - n
	if len(o) > 0 {
		s += "; " + strings.Join(o, ", ")
	}
	if hidden > 0 {
		s += fmt.Sprintf(" and %d more", hidden)
	}
	return s + " (why: the log)"
}

// closeNamesShort is the first n names (n > 0), then "and K more".
func closeNamesShort(names []string, n int) string {
	if n >= len(names) {
		return strings.Join(names, ", ")
	}
	return strings.Join(names[:n], ", ") + fmt.Sprintf(" and %d more", len(names)-n)
}

// ---- the claims ----

// The claims of a project's close's agents. At y every agent of the plan is
// claimed in the claim file (every window's), the lead and the ones waiting
// their turn too: another window's :close, :restart and :autopilot then
// leave them alone ("being closed in another window"). Each claim goes on
// to the agent's close when it starts, and is given back when that close
// ends, when the run is stopped before the agent's turn, when the agent is
// skipped at its turn, and when Arbor quits.
type (
	// closeAllClaimedMsg is the answer of the claims written at y: one
	// error per agent of the batch, nil for a claim that holds.
	closeAllClaimedMsg struct {
		batch *closeBatch
		errs  []error
	}
)

// closeAllClaim is y in the pane: it claims every agent of the plan, in a
// command (the claim file's lock may be held by another window); the run
// starts when the answer comes (closeAllClaimed).
func (m *Model) closeAllClaim() tea.Cmd {
	b := m.closeAll
	b.claiming = true
	until := time.Now().Add(closeClaimFor())
	type claim struct {
		key string
		c   workspace.CloseClaim
	}
	claims := make([]claim, len(b.items))
	for i, it := range b.items {
		it.token, it.claimUntil = newCloseToken(), until
		it.ownToken = it.token
		claims[i] = claim{it.claimKey, workspace.CloseClaim{Token: it.token, Session: it.target.Session, Pane: it.target.Pane, Until: until}}
	}
	m.notice = "Closing " + common.Plural(len(b.items), "agent") + " of " + b.project + ": claiming them..."
	b.said = m.notice
	ws := m.ws
	return func() tea.Msg {
		b.claimMu.Lock()
		defer b.claimMu.Unlock()
		errs := make([]error, len(claims))
		for i, c := range claims {
			if b.quitting {
				errs[i] = errCloseQuitting
				continue
			}
			errs[i] = ws.ClaimClose(c.key, c.c, time.Now())
		}
		return closeAllClaimedMsg{batch: b, errs: errs}
	}
}

// closeAllClaimed takes the claims' answer: an agent another window claimed
// first (or whose claim could not be written) is not closed, with the
// reason; the run then starts (closeUpdate moves it on).
func (m *Model) closeAllClaimed(msg closeAllClaimedMsg) tea.Cmd {
	b := m.closeAll
	if b != msg.batch || !b.claiming { // never expected: the run ended meanwhile
		var cmds []tea.Cmd
		for i, it := range msg.batch.items {
			if i < len(msg.errs) && msg.errs[i] == nil {
				cmds = append(cmds, m.closeAllRelease(it))
			}
		}
		return closeCmds(cmds...)
	}
	b.claiming = false
	for i, it := range b.items {
		var err error
		if i < len(msg.errs) {
			err = msg.errs[i]
		}
		switch {
		case err == nil:
			// The keeper renews it while the agent waits its turn.
			m.keeper().hold(it.claimKey, workspace.CloseClaim{Token: it.token, Session: it.target.Session, Pane: it.target.Pane, Until: it.claimUntil})
			continue
		case errors.Is(err, workspace.ErrCloseClaimed):
			it.result = "Not closed: " + it.name + " is being closed in another window" + m.closeClaimEnds(it.claimKey)
		default:
			it.result = "Not closed: its close claim could not be written in " + m.ws.CloseClaimPath() + " (" + common.CleanLine(err.Error(), 100) + ")"
		}
		it.token, it.done, it.run = "", true, &closeState{}
	}
	if b.stopped {
		return m.closeAllStop()
	}
	return nil
}

// errCloseQuitting is the claim command's answer once Arbor quits.
var errCloseQuitting = errors.New("Arbor is quitting")

// closeAllRelease gives back the claim an agent of a project's close still
// holds before its close (nil when it holds none).
func (m *Model) closeAllRelease(it *closeItem) tea.Cmd {
	if it.token == "" {
		return nil
	}
	m.keeper().drop(it.claimKey, it.token)
	ws, key, token, name, until := m.ws, it.claimKey, it.token, it.name, it.claimUntil
	it.token = ""
	return func() tea.Msg {
		if err := releaseClaim(ws, key, token); err != nil {
			return closeReleaseFailedMsg{name: name, until: until, err: err}
		}
		return nil
	}
}

// closeOthersInProject says why the lead waits for another window: another
// window's close (a claim that is not this run's) holds an agent of the
// project of the run, or the claim file can't be read, so nobody can tell
// ("" when neither: the lead goes on). The lead waits for it, as it waits for
// its own team. An unreadable file counts as held, the safe side, as
// Workspace.ClosingAgent counts it.
func (m *Model) closeOthersInProject() string {
	b := m.closeAll
	claims, err := m.ws.CloseClaimsHealed(time.Now())
	if err != nil {
		return "the lead waits: " + m.closeUnreadWhy(err) + ", so Arbor can't tell whether another window is closing an agent of " + common.CleanLine(b.project, 30)
	}
	mine := map[string]bool{}
	for _, it := range b.items {
		mine[it.ownToken] = true // a close that ended may not have given its claim back yet
	}
	for key, c := range claims {
		if strings.HasPrefix(key, b.projectID+"/") && !mine[c.Token] {
			return "the lead waits until another window's close of an agent of " + common.CleanLine(b.project, 30) + " is done"
		}
	}
	return ""
}
