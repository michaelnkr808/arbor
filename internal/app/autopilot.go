package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is :autopilot in this Arbor window (internal/autopilot decides).
//
// The idea in plain words: :autopilot picks one running Claude agent (the
// selected one, or else the open project's lead), shows what it will hand it
// (the goal, the stop time, where the decisions log goes) and, on y, saves the
// run under Arbor's home. From then on every agents poll runs one round of the
// autopilot off the UI thread: the brief is typed when the agent sits at its
// input line, an idle agent is nudged now and then, and the run stops at its
// time, at the weekly usage hard stop (with a pause) or on
// ":autopilot off", with one wrap-up message. Each start, nudge and stop is
// one daily-log line. Only the window that holds the autopilot's runner lock
// types anything; another window only shows it.

// autopilotNow is the clock (tests set their own).
var autopilotNow = time.Now

// autopilotScreenLines is how much of the agent's pane is read before Arbor
// types into it.
const autopilotScreenLines = 60

// autopilotState is the autopilot in this window.
type autopilotState struct {
	runner *autopilot.Runner
	busy   bool             // a round is running (never two)
	last   autopilot.Report // the last round
	errMsg string           // the last error said, so it is said once
	// The panel: the start being confirmed, or (nil) the current run.
	pending *autopilot.State
	refusal string          // why the pending start can't go (y does nothing)
	warn    string          // a warning about the pending start (its permission mode)
	shown   autopilot.State // the run the status panel shows
	// sender is this window's checked typing path, shared with the lead
	// nudge and :close (leadSend), so a paste left in a box blocks that
	// pane for every one of them.
	sender *autopilotSender
}

// autopilotMsgKind says which job an autopilotMsg reports.
type autopilotMsgKind int

const (
	autopilotRound autopilotMsgKind = iota + 1
	autopilotStarted
	autopilotOffDone
)

// autopilotMsg is what an autopilot job did.
type autopilotMsg struct {
	kind autopilotMsgKind
	rep  autopilot.Report
	st   autopilot.State
	err  error
}

// autopilotStore is the autopilot's file under the Arbor home.
func (m *Model) autopilotStore() autopilot.Store { return autopilot.Store{Home: m.ws.Home()} }

// autopilotRunner builds the runner the first time a desk that may type is
// there; nil when there is none (arbor report, no tmux, a read-only desk).
func (m *Model) autopilotRunner() *autopilot.Runner {
	a := &m.autopilot
	if a.runner != nil {
		return a.runner
	}
	d := m.sweepDesk()
	if d == nil {
		return nil
	}
	deps := autopilotDeps(d, m.ws, m.agents.Pauser(), m.leadSend())
	deps.OnPRs = m.outsideOnPRs // the run's pull requests get the outside check's review (outsidecheck.go)
	a.runner = autopilot.NewRunner(deps)
	return a.runner
}

// autopilotDeps is the runner's world: this desk's panes, typing through the
// input-line check, the pause, and the saved usage figures.
func autopilotDeps(d *tmuxdesk.Desk, ws *workspace.Workspace, pauser agentsview.Pauser, send func(context.Context, autopilot.Target, string) error) autopilot.Deps {
	if send == nil {
		send = newAutopilotSender(d).Send
	}
	return autopilot.Deps{
		Store: autopilot.Store{Home: ws.Home()},
		Now:   func() time.Time { return autopilotNow() },
		Panes: func(ctx context.Context) ([]autopilot.Pane, error) {
			owners, err := d.PaneOwnerInfo(ctx)
			if err != nil {
				return nil, err
			}
			out := make([]autopilot.Pane, 0, len(owners))
			for pid, o := range owners {
				out = append(out, autopilot.Pane{Session: o.Session, ID: o.PaneID, PID: pid})
			}
			return out, nil
		},
		Send:  send,
		Pause: pauser.Pause,
		Usage: ws.ClaudeUsage,
		// The usage refresh, under one limit (one claim
		// for every Arbor window), so the hard stop sees fresh figures also
		// when no agent Arbor started is there to report them.
		ClaimRefresh: func(now time.Time) (bool, error) {
			due, _, err := ws.ClaimUsageRefresh(now, autopilot.RefreshEvery)
			return due, err
		},
		Refresh: usageRefresher{ws: ws}.Refresh,
		Busy: func(pid int) []string {
			names, err := claudecode.BackgroundCommands(pid)
			if err != nil {
				return nil
			}
			return names
		},
	}
}

// errInputNotEmpty means the agent's input box already holds text (the
// owner's, half typed): Arbor types nothing into it.
var errInputNotEmpty = errors.New("its input box has text in it; Arbor types nothing until it is empty")

// errPasteLeft means one of Arbor's checked pastes went into the box but its
// Enter did not (the agent woke as it landed). Arbor never clears the box: it
// types nothing more there until the box is empty again.
var errPasteLeft = errors.New("Arbor's last message was left in its input box without Enter; Arbor types nothing more there until the box is empty (clear it, or send it yourself, and autopilot goes on)")

// errCommandLeft means SendCommand typed the command into the box but did
// not press Enter (the screen changed, or the typing was cancelled, after it
// went in): it sits in the box, and that pane is blocked like a paste left
// there. errCommandMenuLeft is the same when Claude's command menu did not put
// the command first.
var (
	errCommandLeft     = errors.New("the command was left in its input box without Enter")
	errCommandMenuLeft = errors.New("Claude's command menu did not put the command first, so it was left in its input box without Enter")
)

// autopilotSender types for the autopilot through Desk.Reply: the target is
// checked (the pane, its session, the Claude process inside it), the text goes
// in as one bracketed paste, and Enter is pressed only once the screen shows
// it landed in the input line. Before that, nothing is typed unless the agent
// sits idle at its own input line with no question or menu on screen and no
// typed text in the box (Claude's dimmed placeholder does not count). It
// remembers, by pane, that a paste was left in a box without Enter, so it says
// that (one reason, one notice) until the box is seen empty again; it never
// deletes anything from the box.
type autopilotSender struct {
	d    *tmuxdesk.Desk
	mu   sync.Mutex
	left map[string]bool // pane id -> Arbor's paste was left in its box
}

func newAutopilotSender(d *tmuxdesk.Desk) *autopilotSender {
	return &autopilotSender{d: d, left: map[string]bool{}}
}

// Send types text into the target's pane, or says why it typed nothing.
func (s *autopilotSender) Send(ctx context.Context, t autopilot.Target, text string) error {
	if n := utf8.RuneCountInString(text); n > tmuxdesk.MaxReplyRunes {
		return fmt.Errorf("the message is %d characters, more than one paste may have (%d)", n, tmuxdesk.MaxReplyRunes)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := s.ready(ctx, t); err != nil {
		return err
	}
	_, err := s.d.Reply(ctx, tmuxdesk.Target{PaneID: t.Pane, Session: t.Session, PID: t.ClaudePID}, tmuxdesk.ProgramClaude, text)
	return s.afterTyping(ctx, t, err)
}

// SendCommand types one command of tmuxdesk's fixed list (only "/close",
// for :close) into the target's pane under the same checks as Send, or says
// why it typed nothing. Any other text that starts with "/" is refused, as
// Send refuses it.
func (s *autopilotSender) SendCommand(ctx context.Context, t autopilot.Target, command string) error {
	if !tmuxdesk.SlashCommandAllowed(command) {
		return fmt.Errorf("%q is not a command Arbor types", command)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := s.ready(ctx, t); err != nil {
		return err
	}
	err := s.d.SlashCommand(ctx, tmuxdesk.Target{PaneID: t.Pane, Session: t.Session, PID: t.ClaudePID}, command)
	switch {
	case errors.Is(err, tmuxdesk.ErrCommandMenu):
		s.setLeft(t.Pane, true)
		return errCommandMenuLeft
	case err != nil && ctx.Err() != nil:
		// Cancelled (or out of time) after it may have typed: look with a
		// fresh context whether the command sits in the box.
		look, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if after, cerr := s.d.CapturePaneStyled(look, t.Pane, autopilotScreenLines); cerr == nil {
			if typed, found := autopilotInputText(after); found && typed != "" {
				s.setLeft(t.Pane, true)
				return errCommandLeft
			}
		}
		return err
	}
	if err = s.afterTyping(ctx, t, err); errors.Is(err, errPasteLeft) {
		return errCommandLeft
	}
	return err
}

// ready is the look before anything is typed: Claude idle at its own input
// line, no question or menu on screen, nothing typed in the box, and no
// paste of Arbor's left in it.
func (s *autopilotSender) ready(ctx context.Context, t autopilot.Target) error {
	styled, err := s.d.CapturePaneStyled(ctx, t.Pane, autopilotScreenLines)
	if err != nil {
		return err
	}
	typed, found := autopilotInputText(styled)
	switch {
	case found && typed == "":
		s.setLeft(t.Pane, false) // the box is empty again
	case found && s.isLeft(t.Pane):
		return errPasteLeft
	}
	if ok, why := tmuxdesk.ReplyReady(ansi.Strip(styled), tmuxdesk.ProgramClaude); !ok {
		if why == "" {
			why = "it is not at its input line"
		}
		return errors.New(why)
	}
	switch {
	case !found:
		return errors.New("Claude is not showing its input line")
	case typed != "":
		return errInputNotEmpty
	}
	return nil
}

// afterTyping takes the typing's error: when the screen changed after the
// text went in, it may sit in the box without its Enter, and that pane is
// remembered as blocked until the box is seen empty again.
func (s *autopilotSender) afterTyping(ctx context.Context, t autopilot.Target, err error) error {
	if errors.Is(err, tmuxdesk.ErrScreenChanged) {
		if after, cerr := s.d.CapturePaneStyled(ctx, t.Pane, autopilotScreenLines); cerr == nil {
			if typed, found := autopilotInputText(after); found && typed != "" {
				s.setLeft(t.Pane, true)
				return errPasteLeft
			}
		}
	}
	return err
}

func (s *autopilotSender) setLeft(pane string, left bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if left {
		s.left[pane] = true
	} else {
		delete(s.left, pane)
	}
}

func (s *autopilotSender) isLeft(pane string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.left[pane]
}

// autopilotInputText reads Claude's input box from a styled capture
// (capture-pane -e): the text typed in it, "" when it is empty. found is false
// when the screen shows no input line (a "❯" line with a rule line above it).
// Claude draws its placeholder (and prompt suggestions) dimmed, with the
// cursor as an inverse first letter, so those letters are not typed text.
// tmux carries a style from one line to the next, so the whole capture is
// read in order and a wrapped dim placeholder stays dim on its next row.
func autopilotInputText(styled string) (typed string, found bool) {
	lines := strings.Split(strings.TrimRight(styled, "\n"), "\n")
	plain := make([]string, len(lines))
	rows := make([][]styledCell, len(lines))
	var sgr sgrState
	for i, l := range lines {
		plain[i] = strings.TrimSpace(strings.ReplaceAll(ansi.Strip(l), nbsp, " "))
		rows[i] = sgr.cells(l)
	}
	at := -1
	for i := max(1, len(lines)-14); i < len(lines); i++ {
		if strings.HasPrefix(plain[i], "❯") && strings.HasPrefix(plain[i-1], "─") {
			at = i
		}
	}
	if at < 0 {
		return "", false
	}
	var cells []styledCell
	for i := at; i < len(lines) && (i == at || !strings.HasPrefix(plain[i], "─")); i++ {
		row := rows[i]
		if i == at {
			for j, c := range row {
				if c.r == '❯' {
					row = row[j+1:]
					break
				}
			}
		}
		cells = append(cells, row...)
		cells = append(cells, styledCell{r: ' '})
	}
	var visible []styledCell
	for _, c := range cells {
		if c.r != ' ' {
			visible = append(visible, c)
		}
	}
	placeholder := len(visible) > 0
	for i, c := range visible {
		switch {
		case c.dim:
		case i == 0 && c.inverse && len(visible) > 1: // the cursor on the placeholder's first letter
		default:
			placeholder = false
		}
	}
	if placeholder {
		return "", true
	}
	var b strings.Builder
	for _, c := range cells {
		if !c.dim {
			b.WriteRune(c.r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " "), true
}

// nbsp is the no-break space Claude draws after its prompt mark.
var nbsp = string(rune(0xa0))

// styledCell is one character of a styled capture and how it is drawn.
type styledCell struct {
	r            rune
	dim, inverse bool
}

// sgrState is the drawing style while a styled capture is read, carried from
// one line to the next as tmux does.
type sgrState struct{ dim, inverse bool }

// cells reads one line of a styled capture. SGR sequences set dim (2, off
// with 22 or 0) and inverse (7, off with 27 or 0); the arguments of a colour
// (38, 48 or 58 with ;5;N or ;2;R;G;B, and any colon form) are skipped, so a
// colour number is never read as a style. Any other escape sequence is
// skipped; a no-break space is a space.
func (st *sgrState) cells(line string) []styledCell {
	var out []styledCell
	rs := []rune(line)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		if r == 0x1b {
			if i+1 < len(rs) && rs[i+1] == '[' {
				j := i + 2
				for j < len(rs) && (rs[j] < 0x40 || rs[j] > 0x7e) {
					j++
				}
				if j < len(rs) && rs[j] == 'm' {
					st.apply(string(rs[i+2 : j]))
				}
				i = j
				continue
			}
			// Another escape (OSC and the like): skip to its end.
			for i+1 < len(rs) && rs[i+1] != 0x07 && rs[i+1] != '\\' {
				i++
			}
			i++
			continue
		}
		if r == 0xa0 {
			r = ' '
		}
		if unicode.IsControl(r) {
			continue
		}
		out = append(out, styledCell{r: r, dim: st.dim, inverse: st.inverse})
	}
	return out
}

// apply takes in one SGR sequence's parameters.
func (st *sgrState) apply(params string) {
	if params == "" {
		params = "0"
	}
	ps := strings.Split(params, ";")
	for k := 0; k < len(ps); k++ {
		p := ps[k]
		if strings.Contains(p, ":") {
			continue // a colon form (38:2::R:G:B, 4:3): its arguments are inside it
		}
		switch p {
		case "0", "":
			st.dim, st.inverse = false, false
		case "2":
			st.dim = true
		case "22":
			st.dim = false
		case "7":
			st.inverse = true
		case "27":
			st.inverse = false
		case "38", "48", "58":
			if k+1 < len(ps) {
				switch ps[k+1] {
				case "5":
					k += 2
				case "2":
					k += 4
				}
			}
		}
	}
}

// autopilotTick runs one round after a poll that worked.
func (m *Model) autopilotTick() tea.Cmd {
	a := &m.autopilot
	r := m.autopilotRunner()
	if r == nil || a.busy {
		return nil
	}
	a.busy = true
	m.outsideSync() // the Codex rows, for the pull request reviews this round may ask for
	agents, cfg := m.autopilotAgents(), autopilot.Config{HardCeiling: m.autopilotHard()}
	return func() tea.Msg {
		return autopilotMsg{kind: autopilotRound, rep: r.Tick(context.Background(), agents, cfg)}
	}
}

// autopilotHard is the weekly hard stop in percent: the Settings row.
func (m *Model) autopilotHard() int { return m.keys.settings.HardStop() }

// autopilotAgents is what the poll knows about each Claude agent in a tmux
// pane, by pane id, copied on the UI thread: its state, last message, Claude
// process, conversation and live workers (a lead waiting on its workers is
// not waiting on the owner). Only read while a run is known to be active.
func (m *Model) autopilotAgents() map[string]autopilot.Agent {
	out := map[string]autopilot.Agent{}
	if !m.autopilot.last.Active {
		return out
	}
	last := m.agents.Inner().Last
	for _, r := range m.agents.RestartRows() {
		if r.Pane == "" || r.Worker || r.NodeRow || r.Runtime != tree.RuntimeClaude {
			continue
		}
		if _, dup := out[r.Pane]; dup {
			continue
		}
		out[r.Pane] = autopilot.Agent{Listed: r.ListID != "", State: r.State, Last: last[r.Key], SessionID: r.SessionID,
			PID: r.PID, LiveWorkers: r.LiveWorkers}
	}
	return out
}

// handleAutopilot takes in what an autopilot job did.
func (m *Model) handleAutopilot(msg autopilotMsg) tea.Cmd {
	a := &m.autopilot
	switch msg.kind {
	case autopilotRound:
		a.busy = false
		a.last = msg.rep
		if a.pending == nil {
			a.shown = msg.rep.State
		}
		for _, e := range msg.rep.Events { // about its agent: under that agent's project
			_ = m.logLine(projectLine{msg.rep.State.Target.ProjectID, e})
		}
		if p := msg.rep.Paused; p != nil {
			m.autopilotMarkPaused(*p)
		}
		// autopilotMarkPaused may have worked in another project (stores.go
		// inProject) and not had the open project's lock back: the rest only
		// sets notices, and changes no tree.
		switch {
		case len(msg.rep.Events) > 0:
			m.notice = common.CleanLine(msg.rep.Events[len(msg.rep.Events)-1], 200)
		case len(msg.rep.Notes) > 0:
			m.notice = common.CleanLine(msg.rep.Notes[len(msg.rep.Notes)-1], 200)
		}
		if msg.rep.Err != nil {
			if text := "Autopilot: " + common.CleanLine(msg.rep.Err.Error(), 160); text != a.errMsg {
				a.errMsg, m.notice = text, text
			}
		} else {
			a.errMsg = ""
		}
	case autopilotStarted:
		if msg.err != nil {
			m.notice = "Autopilot did not start: " + common.CleanLine(msg.err.Error(), 160)
			return nil
		}
		st := msg.st
		line := "Autopilot on: " + st.Target.Name + " owns " + st.GoalText()
		if t := st.UntilText(); t != "" {
			line += " until " + t
		}
		_ = m.logLine(projectLine{st.Target.ProjectID, line + "; decisions log " + st.Log})
		a.last.Active, a.shown = true, st
		m.notice = "Autopilot on: Arbor types the brief into " + st.Target.Name + " as soon as it sits at its input line"
		return m.autopilotTick()
	case autopilotOffDone:
		switch {
		case msg.err != nil:
			m.notice = "Autopilot: " + common.CleanLine(msg.err.Error(), 160)
		case msg.st.Phase == autopilot.PhaseStopping && msg.st.Briefed.IsZero():
			// The stop line is written once, by the window that ends the run.
			m.notice = "Autopilot is off. If the brief was already going in, one wrap-up message follows"
		case msg.st.Phase == autopilot.PhaseStopping:
			m.notice = "Autopilot is stopping: Arbor types one wrap-up message into " + msg.st.Target.Name
		default:
			m.notice = "No autopilot is running"
		}
		a.shown = msg.st
		return m.autopilotTick()
	}
	return nil
}

// autopilotMarkPaused gives the paused agent's node the paused mark and its
// conversation, the way the hard stop does, so its row says paused and
// w resumes it. The node is looked for in every project's tree, and marked
// under its project's lock (stores.go inProject).
func (m *Model) autopilotMarkPaused(p autopilot.Paused) {
	match := func(n *tree.Node) bool {
		return n != nil && tracking.Current(n) && !n.Paused && n.Process.TmuxSession == p.Session && n.Process.TmuxPane == p.Pane && n.Process.TmuxPID == p.PID
	}
	for _, s := range m.usableStores() {
		found := false
		for _, n := range s.tree.State().Nodes {
			found = found || match(n)
		}
		if !found {
			continue
		}
		if why := m.inProject(s.proj.ID, func(s *projectStore) {
			for _, n := range s.tree.State().Nodes {
				if !match(n) {
					continue
				}
				n.Paused = true
				if p.Resume != "" {
					n.ResumeID = p.Resume
				}
				_ = s.tree.SetClaudeState(n.ID, "paused", tree.StatusIdle)
				storeHost{treeHost{m}, s}.Persist()
			}
		}); why != "" {
			m.notice = "Autopilot paused " + p.Session + ", but Arbor could not mark it paused: " + why
		}
	}
}

// autopilotQuit gives the runner lock back as Arbor quits; the run stays on
// disk and another (or the next) Arbor window goes on with it.
func (m *Model) autopilotQuit() {
	if m.autopilot.runner != nil {
		m.autopilot.runner.Close()
	}
}

// ---- the command ----

// autopilotCommand is ":autopilot [TIME] [GOAL]" and ":autopilot off".
func (m *Model) autopilotCommand(arg string) tea.Cmd {
	a := &m.autopilot
	arg = strings.TrimSpace(arg)
	store := m.autopilotStore()
	if strings.EqualFold(arg, "off") {
		now := autopilotNow()
		return func() tea.Msg {
			st, err := store.Off(now)
			return autopilotMsg{kind: autopilotOffDone, st: st, err: err}
		}
	}
	st, err := store.Load()
	if err != nil {
		m.notice = "Autopilot can't read its file: " + common.CleanLine(err.Error(), 160)
		return nil
	}
	if st.Active() {
		a.pending, a.shown = nil, st
		m.openOverlay(ovAutopilot)
		return nil
	}
	if m.sweepDesk() == nil {
		m.notice = "tmux can't be used from this window, so autopilot can't type into an agent"
		return nil
	}
	now := autopilotNow()
	until, goal, err := autopilot.ParseArgs(arg, now)
	if err != nil {
		m.notice = "That time can't be read: " + common.CleanLine(err.Error(), 60) + " (try 8am, 7:30pm or 23:00)"
		return nil
	}
	target, project, why := m.autopilotTarget()
	if why != "" {
		m.notice = why
		return nil
	}
	if m.closeHolds(target.Session, target.Pane) { // close.go: a close in flight holds the agent
		m.notice = target.Name + " is being closed (:close off cancels it while it waits for /close); autopilot can't take it now"
		return nil
	}
	logPath := autopilot.LogPath(target.Cwd, now)
	if logPath == "" {
		m.notice = "Arbor doesn't know which folder " + target.Name + " works in, so it can't name its decisions log"
		return nil
	}
	a.pending = &autopilot.State{Target: target, ProjectID: target.ProjectID, Project: project, Goal: goal, Until: until, Log: logPath}
	a.refusal, a.warn = m.autopilotOverHard(now), autopilotPermissionWarning(m.sweepDesk(), target.ClaudePID)
	if m.openOverlay(ovAutopilot); m.one.overlay != ovAutopilot {
		a.pending = nil
	}
	return nil
}

// autopilotOverHard says why no run may start when the saved weekly figure
// is fresh and already at or over the hard stop; "" otherwise.
func (m *Model) autopilotOverHard(now time.Time) string {
	return autopilotHardRefusal(m.ws, m.autopilotHard(), now)
}

func autopilotHardRefusal(ws *workspace.Workspace, hard int, now time.Time) string {
	figures, _ := ws.ClaudeUsage()
	if used, _, over := autopilot.WeeklyHardStop(figures, hard, now); over {
		return fmt.Sprintf("The weekly usage is %.0f%%, at or above the hard stop of %d%% (Settings), so autopilot would stop at once. Nothing was started.", used, hard)
	}
	return ""
}

// autopilotPermissionWarning reads the target's Claude command line for its
// permission mode and warns when it is (or may be) the default mode, or plan
// mode: there an agent asks before it edits or runs things, and would sit on
// those questions all night (Arbor never answers them).
func autopilotPermissionWarning(d *tmuxdesk.Desk, pid int) string {
	if d == nil || pid <= 0 {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	args, err := d.ProcessArgs(ctx, []int{pid})
	if err != nil {
		return "Arbor can't read its command line to tell its permission mode; in Claude's default mode it may stall on permission prompts overnight."
	}
	switch mode := claudePermissionMode(args[pid]); mode {
	case "":
		return "Its command line sets no permission mode, so it runs in the mode Claude's settings give it (default unless set there); in default mode it may stall on permission prompts overnight."
	case "default", "plan":
		return "It runs in Claude's " + mode + " permission mode; it may stall on permission prompts overnight."
	}
	return ""
}

// claudePermissionMode is the permission mode a claude command line asks for:
// --permission-mode MODE, or bypassPermissions for
// --dangerously-skip-permissions; "" when it names none.
func claudePermissionMode(args string) string {
	f := strings.Fields(args)
	for i, a := range f {
		switch {
		case a == "--dangerously-skip-permissions":
			return "bypassPermissions"
		case a == "--permission-mode" && i+1 < len(f):
			return f[i+1]
		case strings.HasPrefix(a, "--permission-mode="):
			return strings.TrimPrefix(a, "--permission-mode=")
		}
	}
	return ""
}

// autopilotTarget is the agent :autopilot hands the work to: the selected
// agent when it is a running Claude agent, otherwise the lead of the project
// the cursor is in (cursorProject).
// project is the name of the project it is listed in. why says, when there is
// none, why not.
func (m *Model) autopilotTarget() (t autopilot.Target, project, why string) {
	rows := m.agents.RestartRows()
	if row, ok := m.agents.CursorRow(); ok && row.Remote == nil && !row.Head && row.Key != "" {
		for _, r := range rows {
			if r.Key == row.Key {
				if t, why := autopilotUsable(r, m.agents.OwnPane()); why == "" {
					return t, m.autopilotProjectName(r), ""
				}
			}
		}
	}
	proj, ok := m.cursorProject()
	if !ok {
		return t, "", "Select a running Claude agent, or put the cursor on a project to hand its lead the work (:project lists them)"
	}
	lead := m.agents.LeadOf(proj.ID)
	if lead == "" {
		return t, "", "Select a running Claude agent first (" + common.CleanLine(proj.Name, 30) + " has no lead to fall back on; :lead sets one)"
	}
	leadWhy := ""
	for _, r := range rows {
		if r.ProjectID != proj.ID || r.Worker || !(workspace.SameAgentName(lead, r.TmuxName) || workspace.SameAgentName(lead, r.Name)) {
			continue
		}
		t, why := autopilotUsable(r, m.agents.OwnPane())
		if why == "" {
			return t, m.autopilotProjectName(r), ""
		}
		leadWhy = why
	}
	if leadWhy == "" {
		leadWhy = common.Quoted(lead) + " is not running"
	}
	return t, "", "Select a running Claude agent: the project's lead " + leadWhy
}

func (m *Model) autopilotProjectName(r agentsview.RestartRow) string {
	if r.Project != "" {
		return r.Project
	}
	return m.project.Name
}

// autopilotUsable says whether a listed agent can be the autopilot's target:
// a Claude agent of its own (not a worker, not paused) running in a tmux pane
// Arbor may type into (never Arbor's own pane; another window of Arbor's
// session is fine), past its startup question.
func autopilotUsable(r agentsview.RestartRow, ownPane string) (autopilot.Target, string) {
	name := common.Quoted(r.Name)
	switch {
	case r.Runtime != tree.RuntimeClaude:
		return autopilot.Target{}, name + " is not a Claude agent"
	case r.Worker:
		return autopilot.Target{}, name + " is a lead's worker"
	case r.NodeRow:
		return autopilot.Target{}, name + " is paused (w resumes it)"
	case ownPane != "" && r.Pane == ownPane:
		return autopilot.Target{}, name + " runs in Arbor's own tmux pane, and Arbor never types there"
	case ownPane == "" && r.OwnHost:
		// tmux does not say which pane Arbor is: any pane of its session
		// could be Arbor.
		return autopilot.Target{}, name + " runs in the tmux session Arbor is in, and tmux doesn't say which pane is Arbor's, so Arbor never types there"
	case r.TmuxName == "" || r.Pane == "" || r.PID <= 0 || r.ListID == "":
		return autopilot.Target{}, name + " is not running in a tmux pane Arbor can type into"
	case r.Startup:
		return autopilot.Target{}, name + " sits on a startup question; answer it first"
	}
	switch claudecode.State(r.State) {
	case claudecode.StateWorking, claudecode.StateIdle, claudecode.StateNeedsYou:
	case claudecode.StateDone, claudecode.StateFailed, claudecode.StateStopped, claudecode.StateUnknown:
		return autopilot.Target{}, name + " is not running"
	default:
		return autopilot.Target{}, name + " is not running"
	}
	return autopilot.Target{Name: r.Name, Session: r.TmuxName, Pane: r.Pane, ClaudePID: r.PID, SessionID: r.SessionID, Cwd: r.Cwd,
		ProjectID: r.ProjectID, Outside: r.Outside}, ""
}

// autopilotConfirm is y on the panel: find the pane's process (the proof every
// later message and the pause check against) and save the run.
func (m *Model) autopilotConfirm() tea.Cmd {
	a := &m.autopilot
	if a.pending == nil {
		return nil
	}
	d := m.sweepDesk()
	store := m.autopilotStore()
	if d == nil {
		m.notice = "tmux can't be used from this window, so autopilot can't type into an agent"
		return nil
	}
	if a.refusal != "" {
		m.notice = a.refusal
		return nil
	}
	st, now, hard, ws := *a.pending, autopilotNow(), m.autopilotHard(), m.ws
	a.pending = nil
	m.closeOverlay()
	m.notice = "Starting autopilot for " + st.Target.Name + "..."
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		owners, err := d.PaneOwnerInfo(ctx)
		if err != nil {
			return autopilotMsg{kind: autopilotStarted, err: err}
		}
		for pid, o := range owners {
			if o.PaneID == st.Target.Pane && o.Session == st.Target.Session {
				st.Target.PanePID = pid
			}
		}
		if st.Target.PanePID <= 0 {
			return autopilotMsg{kind: autopilotStarted, err: errors.New("tmux no longer shows " + st.Target.Name + "'s pane")}
		}
		if why := autopilotHardRefusal(ws, hard, now); why != "" {
			return autopilotMsg{kind: autopilotStarted, err: errors.New(why)}
		}
		// The claim check and the start hold the typing lock, as a :close's
		// claim and its look at the autopilot file do: one of the two wins.
		lock, err := ws.TypingLock(typingLockWait)
		if err != nil {
			return autopilotMsg{kind: autopilotStarted, err: err}
		}
		defer lock.Release()
		if ws.ClosingAgent(st.Target.Session, st.Target.Pane, time.Now()) {
			return autopilotMsg{kind: autopilotStarted, err: errors.New(st.Target.Name + " is being closed (in this or another window)")}
		}
		saved, err := store.Start(st, now)
		if errors.Is(err, autopilot.ErrActive) {
			err = errors.New("another autopilot runs already (:autopilot shows it)")
		}
		return autopilotMsg{kind: autopilotStarted, st: saved, err: err}
	}
}

// ---- the panel ----

// autopilotKey is the panel's keys: y starts (only on the confirm), n or Esc
// closes and starts nothing.
func (m *Model) autopilotKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	switch msg.String() {
	case "esc", "n":
		if m.autopilot.pending != nil {
			m.notice = "Autopilot not started"
		}
		m.closeOverlay()
	case "y":
		return m.autopilotConfirm(), true
	case ":", "?", ",":
		return nil, false
	}
	return nil, true
}

// autopilotClosePanel forgets the confirm.
func (m *Model) autopilotClosePanel() {
	m.autopilot.pending, m.autopilot.refusal, m.autopilot.warn = nil, "", ""
}

// autopilotHints are the panel's keys for the bottom line.
func (m *Model) autopilotHints() []ui.Hint {
	if m.autopilot.pending != nil && m.autopilot.refusal == "" {
		return ui.Hints("y starts", "n cancels")
	}
	return nil
}

// autopilotText draws the panel: the confirm, or the current run.
func (m *Model) autopilotText(width, height int) string {
	a := &m.autopilot
	text, dim, head := ui.PanelText, ui.PanelDim, ui.PanelHead
	var out []string
	wrap := func(style func(string) string, s string) {
		for _, line := range strings.Split(ansi.Wordwrap(s, max(width-2, 20), ""), "\n") {
			out = append(out, style(" "+line))
		}
	}
	row := func(label, value string) {
		out = append(out, dim(fmt.Sprintf(" %-10s ", label))+text(value))
	}
	st := a.shown
	if a.pending != nil {
		st = *a.pending
	}
	until := st.UntilText()
	if until == "" {
		until = "no set time: until the weekly usage hard stop or :autopilot off"
	}
	if a.pending != nil {
		out = append(out, head(" Autopilot: hand one agent the work while you are away"), "")
	} else {
		out = append(out, head(" Autopilot "+autopilotPhaseWords(st)), "")
	}
	row("Agent", st.Target.Name+" (tmux "+st.Target.Session+", pane "+st.Target.Pane+")")
	row("Goal", st.GoalText())
	row("Until", until)
	row("Decisions", st.Log)
	out = append(out, "")
	if a.pending != nil {
		wrap(text, "Arbor types an ownership brief into its pane: decide everything yourself, write each decision and why in the log, open pull requests but never merge, force-push, push to main or delete data, stay inside the goal.")
		wrap(dim, fmt.Sprintf("While it sits idle at its input line Arbor nudges it to decide and go on (after %s idle, at most every %s, %d times a run). It never types into a question on screen and never stops an agent for being idle.",
			common.HumanAgo(autopilot.IdleFor), common.HumanAgo(autopilot.NudgeEvery), autopilot.NudgeCap))
		wrap(dim, fmt.Sprintf("It stops at the time, at the weekly usage hard stop (%d%%, then the agent is also paused) or on :autopilot off, with one wrap-up message. It ends early when the agent says %s.", m.autopilotHard(), autopilot.DoneMarker))
		if a.warn != "" {
			out = append(out, "")
			wrap(text, "Warning: "+a.warn)
		}
		if a.refusal != "" {
			out = append(out, "")
			wrap(text, a.refusal)
			out = append(out, "", text(" Esc closes"))
		} else {
			out = append(out, "", text(" y starts · n or Esc cancels"))
		}
	} else {
		last := "none yet"
		if !st.LastNudge.IsZero() {
			last = "the last " + common.HumanAgo(autopilotNow().Sub(st.LastNudge)) + " ago"
		}
		row("Nudges", fmt.Sprintf("%d of %d, %s", st.Nudges, autopilot.NudgeCap, last))
		if w := a.last.Waiting; w != "" && st.Active() {
			row("Waiting", w)
		}
		if st.Phase == autopilot.PhaseEnded {
			row("Ended", st.EndWhy)
		} else if m.autopilot.runner != nil && m.autopilot.runner.Here() {
			row("Runs in", "this Arbor window")
		} else {
			row("Runs in", "another Arbor window (or the next one to poll)")
		}
		if st.Active() {
			out = append(out, "", text(" :autopilot off stops it (one wrap-up message) · Esc closes"))
		}
	}
	for i, line := range out {
		out[i] = ansi.Truncate(line, width, "…")
	}
	if len(out) > height {
		out = out[:height]
	}
	return strings.Join(out, "\n")
}

// autopilotPhaseWords says where a run is, in words.
func autopilotPhaseWords(st autopilot.State) string {
	switch st.Phase {
	case autopilot.PhaseBriefing:
		return "is on: the brief waits for the agent's input line"
	case autopilot.PhaseOn:
		return "is on"
	case autopilot.PhaseStopping:
		return "is stopping: " + st.StopWhy
	case autopilot.PhaseEnded:
		return "has ended"
	case autopilot.PhaseNone:
		return "is off"
	}
	return "is off"
}

// usageRefresher is the usage refresh the autopilot asks for when the figures
// are missing or old: the same tiny Haiku turn as ":usage refresh"
// (runUsageProbe), with what it reports saved where the autopilot reads it. It
// runs in the runner's goroutine, so it saves through the workspace (which has
// its own lock), not through the Model; the next poll takes the figures in.
type usageRefresher struct{ ws *workspace.Workspace }

func (q usageRefresher) Refresh(ctx context.Context) error {
	windows, err := runUsageProbe(ctx)
	if len(windows) == 0 {
		if err == nil {
			err = errors.New("Claude sent no usage figure")
		}
		return err
	}
	_, err = saveUsage(q.ws, windows) // under the status lines' lock, never over a newer figure
	return err
}
