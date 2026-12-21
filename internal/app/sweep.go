package app

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// This file is the tmux sweep in this Arbor window: the automatic pass on the
// agents poll and the :sweep panel (tmuxdesk/sweep.go decides and closes).
//
// The idea in plain words: at most every few minutes, after a poll, Arbor
// reads which tmux names it recorded for agents in every project and asks the
// desk to close the sessions under those names that are provably empty and
// have been quiet a while. Each close is one line in the daily log. :sweep
// lists what else looks empty and closes it only when you press y; it also
// shows what the automatic pass closed lately.

// sweepEvery is the least time between two automatic passes.
const sweepEvery = 5 * time.Minute

// sweepRecentMax is how many automatic closes :sweep remembers.
const sweepRecentMax = 20

// sweepNow is the clock (tests set their own).
var sweepNow = time.Now

// sweepState is the sweep's memory in this window.
type sweepState struct {
	busy   bool        // a pass, a listing or a close is running (never two)
	last   time.Time   // when the last automatic pass started
	recent []sweepDone // what the automatic pass closed, newest first
	// The panel: what the listing found, whether it is still reading, and a
	// note (an error, or why nothing can be read).
	items   []tmuxdesk.SweepItem
	loading bool
	note    string
}

// sweepDone is one automatic close.
type sweepDone struct {
	name string
	at   time.Time
}

// sweepMsgKind says which job a sweepMsg reports.
type sweepMsgKind int

const (
	sweepAutoDone sweepMsgKind = iota + 1
	sweepListDone
	sweepCloseDone
)

// sweepMsg is what a sweep job found or did.
type sweepMsg struct {
	kind   sweepMsgKind
	closed []string
	left   []string // asked to close, but changed and left alone
	items  []tmuxdesk.SweepItem
	err    error
}

// readSweepKnown reads every projects/<id>/session.json under the Arbor home,
// read only, for the tmux names Arbor recorded for agents. A file that exists
// but can't be read makes the result incomplete: the automatic pass then
// closes nothing.
func readSweepKnown(home string) tmuxdesk.SweepKnown {
	k := tmuxdesk.SweepKnown{Agents: map[string][]tmuxdesk.KnownAgent{}, Held: map[string]string{}, Complete: true}
	entries, err := os.ReadDir(filepath.Join(home, "projects"))
	if err != nil {
		k.Complete = errors.Is(err, fs.ErrNotExist)
		return k
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		st, err := tree.Load(filepath.Join(home, "projects", e.Name(), "session.json"))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			k.Complete = false
			continue
		}
		for _, n := range st.Nodes {
			addSweepKnown(&k, n)
		}
	}
	return k
}

// addSweepKnown adds the tmux session name Arbor recorded for one node. Only
// that: an agent's display name is not proof, so an owner's shell that merely
// shares it is never closed by itself (:sweep still offers it).
func addSweepKnown(k *tmuxdesk.SweepKnown, n *tree.Node) {
	if n == nil {
		return
	}
	var dirs []string
	for _, d := range []string{n.WorktreePath, n.ClaudeCwd} {
		if d != "" {
			dirs = append(dirs, d)
		}
	}
	if len(dirs) == 0 {
		dirs = []string{""}
	}
	name := n.Process.TmuxSession
	if !tmuxdesk.ValidName(name) {
		return
	}
	if !madeByArbor(n) {
		if (n.Paused || n.StoppedByRestart) && !n.EndedByYou && n.Status != tree.StatusKilled && n.Status != tree.StatusFolded && k.Held != nil {
			k.Held[name] = common.CleanLine(n.Title, 40)
			if k.Held[name] == "" {
				k.Held[name] = name
			}
		}
		return
	}
	for _, d := range dirs {
		k.Agents[name] = append(k.Agents[name], tmuxdesk.KnownAgent{Dir: d, PID: n.Process.TmuxPID})
	}
}

func madeByArbor(n *tree.Node) bool {
	p := n.Process
	return !n.Outside && p.TmuxPane != "" && (p.AgentPID > 1 || p.TmuxPID > 1 && p.ClaudeStart != "")
}

// sweepDesk is the desk the sweep works on; nil when there is none or it may
// not change anything.
func (m *Model) sweepDesk() *tmuxdesk.Desk {
	d := m.agents.Desk()
	if d == nil || d.ReadOnly {
		return nil
	}
	return d
}

// sweepTick starts the automatic pass after a poll that worked, at most once
// every sweepEvery, while the Settings row is on.
func (m *Model) sweepTick() tea.Cmd {
	s := &m.sweep
	d := m.sweepDesk()
	now := sweepNow()
	if d == nil || !m.keys.settings.AutoSweep() || s.busy || (!s.last.IsZero() && now.Sub(s.last) < sweepEvery) {
		return nil
	}
	s.busy, s.last = true, now
	home, restoring := m.ws.Home(), m.restoringNames()
	return func() tea.Msg {
		closed, items, err := d.SweepAuto(context.Background(), readSweepKnown(home), restoring, now)
		return sweepMsg{kind: sweepAutoDone, closed: closed, items: items, err: err}
	}
}

// sweepOpen starts the listing for the :sweep panel.
func (m *Model) sweepOpen() tea.Cmd {
	s := &m.sweep
	s.items, s.note, s.loading = nil, "", false
	d := m.sweepDesk()
	if d == nil {
		s.note = "tmux can't be used from this window, so there is nothing to sweep."
		return nil
	}
	if s.busy {
		s.note = "A sweep is running; open :sweep again in a moment."
		return nil
	}
	s.busy, s.loading = true, true
	home, restoring, now := m.ws.Home(), m.restoringNames(), sweepNow()
	return func() tea.Msg {
		items, err := d.SweepList(context.Background(), readSweepKnown(home), restoring, now)
		return sweepMsg{kind: sweepListDone, items: items, err: err}
	}
}

// sweepCloseAll is y in the panel: close every listed session, each checked
// again by tmux as it is closed.
func (m *Model) sweepCloseAll() tea.Cmd {
	s := &m.sweep
	d := m.sweepDesk()
	if d == nil || s.busy || len(s.items) == 0 {
		return nil
	}
	s.busy = true
	items := append([]tmuxdesk.SweepItem(nil), s.items...)
	m.closeOverlay()
	m.notice = "Closing " + common.Plural(len(items), "empty tmux session") + "..."
	return func() tea.Msg {
		var msg sweepMsg
		msg.kind = sweepCloseDone
		for _, it := range items {
			ok, err := d.SweepClose(context.Background(), it)
			switch {
			case err != nil:
				msg.err = err
				msg.left = append(msg.left, it.Name)
			case ok:
				msg.closed = append(msg.closed, it.Name)
			default:
				msg.left = append(msg.left, it.Name)
			}
		}
		return msg
	}
}

// handleSweep takes in what a sweep job found or did.
func (m *Model) handleSweep(msg sweepMsg) {
	s := &m.sweep
	s.busy = false
	switch msg.kind {
	case sweepAutoDone:
		now := sweepNow()
		for _, name := range msg.closed {
			_ = m.logEvent("Closed the empty tmux session " + common.Quoted(name) + " (automatic sweep)")
			s.recent = append([]sweepDone{{name: name, at: now}}, s.recent...)
		}
		if len(s.recent) > sweepRecentMax {
			s.recent = s.recent[:sweepRecentMax]
		}
	case sweepListDone:
		s.loading = false
		s.items = msg.items
		if msg.err != nil {
			s.note = "Could not read tmux: " + common.CleanLine(msg.err.Error(), 200)
		}
	case sweepCloseDone:
		for _, name := range msg.closed {
			_ = m.logEvent("Closed the empty tmux session " + common.Quoted(name) + " (:sweep)")
		}
		s.items = nil
		text := "Closed " + common.Plural(len(msg.closed), "empty tmux session")
		if len(msg.left) > 0 {
			text += "; left alone because it changed or could not be checked: " + strings.Join(msg.left, ", ")
		}
		m.notice = common.CleanLine(text, 300)
	}
}

// sweepKey is the panel's keys: y closes every listed session, n or Esc
// closes the panel and touches nothing.
func (m *Model) sweepKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	switch msg.String() {
	case "esc", "n":
		m.closeOverlay()
	case "y":
		return m.sweepCloseAll(), true
	case ":", "?", ",":
		return nil, false
	}
	return nil, true // nothing else in the panel acts on the list behind it
}

// sweepClosePanel forgets the panel's listing.
func (m *Model) sweepClosePanel() {
	m.sweep.items, m.sweep.note, m.sweep.loading = nil, "", false
}

// sweepText draws the panel.
func (m *Model) sweepText(width, height int) string {
	s := &m.sweep
	now := sweepNow()
	var out []string
	text, dim, head := ui.PanelText, ui.PanelDim, ui.PanelHead
	out = append(out, dim(" Empty-looking tmux sessions Arbor does not close by itself."), "")
	switch {
	case s.note != "":
		out = append(out, text(" "+s.note))
	case s.loading:
		out = append(out, dim(" Looking..."))
	case len(s.items) == 0:
		out = append(out, dim(" Nothing to close."))
	default:
		for _, it := range s.items {
			kind := "an idle shell"
			if it.Kind == tmuxdesk.SweepDead {
				kind = "dead panes only"
			}
			why := it.Why
			if it.Auto {
				why = "the automatic pass would close it"
			}
			out = append(out, text("  "+it.Name)+dim(" · "+kind+" · last active "+common.HumanAgo(it.Idle)+" · "+why))
		}
		out = append(out, "", text(" y closes all of these · n or Esc leaves them"))
	}
	out = append(out, "", head(" Closed by itself lately"))
	if !m.keys.settings.AutoSweep() {
		out = append(out, dim("   the automatic sweep is off (Settings, Tmux sweep)"))
	}
	if len(s.recent) == 0 {
		out = append(out, dim("   nothing yet"))
	}
	for _, r := range s.recent {
		out = append(out, text("   "+r.name)+dim(" · "+common.HumanAgo(now.Sub(r.at))))
	}
	for i, line := range out {
		out[i] = ansi.Truncate(line, width, "…")
	}
	if len(out) > height {
		out = out[:height]
	}
	return strings.Join(out, "\n")
}
