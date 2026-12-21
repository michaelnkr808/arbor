package agentsview

import (
	"context"
	"errors"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// This file is the v key: show an agent's real terminal beside
// Arbor, in Arbor's own tmux window.
//
// The idea in plain words: the pane the agent already runs in is moved next to
// Arbor, so what you type goes straight to the agent and nothing is copied or
// delayed. v on the shown agent, or quitting Arbor, puts it back. The moving
// itself, and every safety check, is in tmuxdesk (sidebar.go); this file only
// picks the agent under the cursor, asks for the move and says what happened.
//
// The tmux calls are a handful of quick commands, so they run right inside the
// key press (and so quitting can finish putting the pane back before the
// program exits).

// liveTimeout limits one show or put-back (a few tmux commands in a row).
const liveTimeout = 15 * time.Second

// liveSidebar is the part of tmuxdesk.Sidebar this view uses; a test gives it
// a fake.
type liveSidebar interface {
	Toggle(ctx context.Context, t tmuxdesk.Target, program string) (tmuxdesk.Outcome, error)
	Focus(ctx context.Context) error
	// SetLabel puts a label on the border of the pane shown beside Arbor; it
	// goes away when the pane is put back.
	SetLabel(ctx context.Context, label string) error
	Hide(ctx context.Context) error
	// Widen and Restore give Arbor's own pane room for a panel of the one
	// screen and take it back (tmuxdesk/sidebar_widen.go).
	Widen(ctx context.Context) error
	// Size sets Arbor's pane to a share of the window while an agent is shown.
	Size(ctx context.Context, percent, minCols int) error
	Restore(ctx context.Context) error
	// RestoreSize undoes Size: the width Arbor's pane had before the list's share.
	RestoreSize(ctx context.Context) error
	RestoreMarked(ctx context.Context) (int, error)
	Origins() map[string]string
}

// SetListShare tells the sidebar how wide Arbor's pane will be while an agent
// is shown (the same numbers SizePane gets), so that opening an agent splits
// the window at that width at once instead of splitting at 60% and resizing
// afterwards. Nothing happens without a live view or for a sidebar
// that does not take a share.
func (m *State) SetListShare(percent, minCols int) {
	if sh, ok := m.sidebar.(interface{ SetShare(percent, minCols int) }); ok {
		sh.SetShare(percent, minCols)
	}
}

// liveRow shows the agent of a row beside Arbor and moves focus into it, or
// puts it back when it is the one already shown. Every refusal
// of the old v key applies: Arbor's own pane, an unidentified pane, and a
// shell, except a Claude agent that runs below the shell in the terminal's
// foreground process group (tmuxdesk's checkTarget).
func (m *State) liveRow(row Row) tea.Cmd { return m.showRow(row, true) }

func (m *State) showRow(row Row, keys bool) tea.Cmd {
	if m.desk == nil || m.sidebar == nil {
		m.host.SetNotice("tmux isn't available, so Arbor can't show an agent beside itself")
		return nil
	}
	if !m.desk.InTmux() {
		m.host.SetNotice(tmuxdesk.NotInTmuxText)
		return nil
	}
	target, why := m.showTargetFor(row)
	if t, ok := m.trustTarget(row); ok { // an unlisted agent on the trust dialog: only shown, never typed into
		target, why = t, ""
	}
	if why != "" {
		m.host.SetNotice(firstText(m.EndedWhy(row, "Enter"), why))
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), liveTimeout)
	defer cancel()
	outcome, err := m.sidebar.Toggle(ctx, target.Pane, target.Program)
	name := common.CleanLine(row.Name, common.MaxTitleRunes)
	// A layout warning is not a failure: the outcome happened, and the notice
	// adds what tmux would not do.
	warn, err := layoutWarning(err)
	if err != nil {
		m.host.SetNotice(liveFailure(err))
		return nil
	}
	switch outcome {
	case tmuxdesk.PutBack:
		m.host.SetNotice("Put " + name + " back where it came from" + warn)
	default:
		// Shown or swapped: type straight into it. The notice says how to
		// come back to this list (the owner's own tmux key).
		// The key comes first: the status bar cuts a long notice at the end.
		m.setShownBorder(row)
		m.rememberShown(row)                        // for the flip key (agents_flip.go)
		note := m.focusBack() + " back to the list" // one row of the bottom line
		if !keys {
			note = name + " is beside Arbor again; the keys stay on the list"
		} else if err := m.sidebar.Focus(ctx); err != nil {
			note = "Showing " + name + " beside Arbor, but couldn't move into it (" + common.CleanLine(err.Error(), 80) + "). Use your tmux pane keys"
		}
		m.host.SetNotice(note + warn)
	}
	// A viewer of another machine that was shown before is closed now
	// (agents_viewer.go); a close that was refused says why.
	if problem := m.closeHiddenViewers(); problem != "" {
		m.host.SetNotice(problem)
	}
	m.logLive(outcome, name, row.ProjectID)
	return nil
}

func (m *State) showTargetFor(row Row) (answerTarget, string) {
	t, why := m.answerTargetFor(row)
	k := programs.ByRuntime(row.Runtime)
	if why == "" || row.NodeID != "" || row.Head || row.Worktree != "" || row.ProjectID == RecentKey || k.Allows(programs.Reply) || !k.ShowsBeside() {
		return t, why
	}
	panes := m.agents.BasicPanes
	if k.IsOpenCode() {
		panes = m.agents.OpenCodePanes
	}
	for _, p := range panes {
		if p.Name == row.TmuxName && p.PaneID != "" && (k.IsOpenCode() || programs.ByRuntime(p.Runtime).ID == k.ID) {
			return m.checkedTarget(answerTarget{Name: p.Name, Program: k.Program, Pane: tmuxdesk.Target{PaneID: p.PaneID, Session: p.Name}, Shown: row.Name})
		}
	}
	return answerTarget{}, "Arbor can't tell which pane that " + k.Name + " agent is in"
}

// focusBack names the key that moves focus back to Arbor's list.
func (m *State) focusBack() string {
	if m.desk == nil {
		return tmuxdesk.FocusFallback
	}
	return m.desk.FocusPhrase()
}

// logLive writes one line to the daily log, under the agent's project
// ("" for none: the open project's): which agent (by its name on screen) was
// shown or put back, never any of its text.
func (m *State) logLive(outcome tmuxdesk.Outcome, name, project string) {
	verb := "showed"
	if outcome == tmuxdesk.PutBack {
		verb = "put back"
	}
	if project == RecentKey {
		project = ""
	}
	m.host.LogEventIn(project, "live view: "+verb+" "+name)
}

// openBesideNote is what answering says about an agent that is shown beside
// Arbor: its pane is not in its own session, so Arbor's checks for typing into
// it would refuse anyway (and with a misleading reason). Typing is done in the
// pane itself.
const openBesideNote = "It's open beside Arbor: type in it directly"

// shownBeside reports whether the pane is the one shown beside Arbor.
func (m *State) shownBeside(paneID string) bool {
	if m.sidebar == nil || paneID == "" {
		return false
	}
	_, ok := m.sidebar.Origins()[paneID]
	return ok
}

// liveFailure words a refused or failed show.
func liveFailure(err error) string {
	switch {
	case errors.Is(err, tmuxdesk.ErrNotInTmux):
		return tmuxdesk.NotInTmuxText
	case errors.Is(err, tmuxdesk.ErrNotAgent):
		return "That pane isn't running the agent any more, so Arbor left it alone"
	case errors.Is(err, tmuxdesk.ErrProcessUnread):
		return "Arbor couldn't check the agent's process just now, so it left it alone; try again in a moment"
	}
	return "Couldn't show it beside Arbor: " + err.Error()
}

// RecoverLive puts back any pane a crashed Arbor left beside it. The shell
// calls it once when Arbor starts.
func (m *State) RecoverLive() {
	if m.sidebar == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), liveTimeout)
	defer cancel()
	n, err := m.sidebar.RestoreMarked(ctx)
	m.cleanViewers(ctx) // after the put-back: a viewer a crash left beside Arbor is back in its own session now
	var layoutErr *tmuxdesk.LayoutError
	switch {
	case errors.As(err, &layoutErr):
		m.host.SetNotice("Put back an agent a previous Arbor left beside it, but " + common.CleanLine(layoutErr.Error(), 120))
	case n > 0:
		m.host.SetNotice("Put back an agent a previous Arbor left beside it")
	}
}

// PutBackLive puts the shown pane back and closes every viewer of another
// machine (agents_viewer.go). The shell calls it when Arbor quits; it is
// harmless when nothing is shown, so it may be called more than once.
func (m *State) PutBackLive() {
	if m.sidebar == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), liveTimeout)
	defer cancel()
	m.sidebar.Hide(ctx)
	m.closeHiddenViewers()
}

// letGoOfGone puts Arbor's own window back the way it was when the pane it
// shows went away under it: another Arbor window stopped that agent (it put
// the pane back into its session first) or it ended. Hide finds the pane gone
// or unmarked, so it only ends the stand-in if one is left and gives Arbor's
// window its layout and border line back. Nothing is done when Arbor shows
// another pane by now.
func (m *State) letGoOfGone(pane string) {
	if pane == "" || !m.shownBeside(pane) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), liveTimeout)
	defer cancel()
	_ = m.sidebar.Hide(ctx)
}

// liveOrigins is the shown pane and the session it came from, for the poll
// command (it is read now, on the Update goroutine, and handed over).
func (m *State) liveOrigins() map[string]string {
	if m.sidebar == nil {
		return nil
	}
	return m.sidebar.Origins()
}

// withShownElsewhere adds to own (the pane this Arbor shows, and its session)
// the panes other Arbor windows show beside themselves (tmuxdesk ShownOrigins:
// their marks prove whose they are), so a poll names each of them after its
// own session too. What this Arbor knows about its own pane wins. own is not
// changed.
func withShownElsewhere(own, elsewhere map[string]string) map[string]string {
	if len(elsewhere) == 0 {
		return own
	}
	all := make(map[string]string, len(own)+len(elsewhere))
	for pane, session := range elsewhere {
		all[pane] = session
	}
	for pane, session := range own {
		all[pane] = session
	}
	return all
}

// applyShown puts the agent that is shown beside Arbor back under its own
// session in a poll's answers. While its pane sits in Arbor's window tmux says
// the pane belongs to Arbor's own session, which would make the agent look
// like Arbor's own terminal (no jump, no answering, a new name).
func applyShown(msg *ClaudePollMsg, shown map[string]string) {
	if len(shown) == 0 {
		return
	}
	for id, pane := range msg.Tmux.Panes {
		if session, ok := shown[pane]; ok {
			msg.Tmux.Names[id] = session
		}
	}
	for _, panes := range [][]CodexPane{msg.Codex.Panes, msg.OpenCode.Panes, msg.Basic.Panes} {
		for i, p := range panes {
			if session, ok := shown[p.PaneID]; ok {
				panes[i].Name = session
			}
		}
	}
}

// shownMarks gives the pane shown beside Arbor the project mark of its own
// session (tmuxdesk.ProjectOption). tmux reports the mark of the session a
// pane is in, which for the shown pane is Arbor's own; the stand-in pane that
// took its place sits in its own session and carries that session's mark. A
// session whose mark can't be read that way loses it: no mark is better than
// Arbor's. It asks tmux once, and only while a listed agent is shown.
func shownMarks(ctx context.Context, desk *tmuxdesk.Desk, tm *tmuxResult, shown map[string]string) {
	if len(shown) == 0 || tm.Projects == nil {
		return
	}
	var ids []string
	for id, pane := range tm.Panes {
		if _, ok := shown[pane]; ok {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return
	}
	var owners map[int]tmuxdesk.PaneOwner
	if desk != nil {
		owners, _ = desk.PaneOwnerInfo(ctx)
	}
	for _, id := range ids {
		pane := tm.Panes[id]
		mark, found := "", false
		for _, o := range owners {
			if o.Session == shown[pane] && o.PaneID != pane {
				if found && o.Project != mark {
					mark = "" // two answers for one session: none
					break
				}
				mark, found = o.Project, true
			}
		}
		if mark == "" {
			delete(tm.Projects, id)
			continue
		}
		tm.Projects[id] = mark
	}
}

// anyShown reports whether an agent is open beside Arbor: a swapped pane
// (Origins).
func (m *State) anyShown() bool {
	return m.sidebar != nil && len(m.sidebar.Origins()) > 0
}

// TakeOwnPaneSize is the size (columns and rows) tmux gave Arbor's own pane
// by the last layout change Arbor made to it (showing, switching, putting back,
// SizePane, WidenPane, RestorePane), read in the same tmux call as the change;
// ok is false when there is nothing new (or without a live view). tmux tells
// Arbor about a pane resize with a signal it may hold back for a quarter of a
// second when the pane was resized a moment before, and what Arbor reads then
// is the old size; Arbor uses this one to draw at the new size at once.
func (m *State) TakeOwnPaneSize() (w, h int, ok bool) {
	if sw, has := m.sidebar.(interface{ TakeOwnSize() (int, int, bool) }); has {
		return sw.TakeOwnSize()
	}
	return 0, 0, false
}
