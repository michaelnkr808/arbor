package agentsview

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// This file is Enter on another machine's row (agents_machines.go): its agent
// opens in the right pane, the same way a local agent does.
//
// The idea in plain words: the agent runs in that machine's tmux, so there is
// no pane here to show. Arbor opens a viewer (tmuxdesk/viewer.go), a small
// detached tmux session whose one pane runs "ssh -t that-machine arbor attach
// %12", and shows that pane beside the list with the same swap as a local
// agent. Enter on a machine's heading does the same with that machine's own
// Arbor (ssh -t that-machine arbor desk), which is how everything not done from
// here yet (starting, answering with A, pausing, shipping) is done. A viewer
// lives only while it is shown: Enter again, Esc, switching to another agent
// and quitting all put it back and close it, each close with the proof
// CloseViewer asks for. When ssh ends by itself (the link is lost, or the
// agent's pane is gone over there) the pane stays until the watch below sees
// it, puts it back, closes it and says what happened.

// viewerDesk is the part of tmuxdesk.Desk the viewers use; a test gives it a
// fake (UseViewerDesk).
type viewerDesk interface {
	StartViewer(ctx context.Context, spec tmuxdesk.ViewerSpec) (tmuxdesk.Viewer, error)
	CloseViewer(ctx context.Context, v tmuxdesk.Viewer) (bool, error)
	ViewerState(ctx context.Context, v tmuxdesk.Viewer) (tmuxdesk.ViewerState, error)
}

// viewerSidebar is the sidebar's show for a viewer (tmuxdesk.Sidebar has it).
type viewerSidebar interface {
	ToggleViewer(ctx context.Context, v tmuxdesk.Viewer) (tmuxdesk.Outcome, error)
}

// viewerEvery is how often the shown viewer's ssh is looked at.
const viewerEvery = time.Second

// openViewer is a viewer this Arbor opened and has not closed yet.
type openViewer struct {
	tmuxdesk.Viewer
	// Machine is the saved machine's name; ID the row's id on the wire, ""
	// for the machine's own desk; Name is what the notices call it.
	Machine, ID, Name string
	// Who is the agent's identity (remoteIdent: the machine and the ident
	// that machine sent, or the id), "" for the desk. "Is it the one shown"
	// is asked by it, so an agent whose id changed with /clear there is
	// still the same agent.
	Who string
	// Stuck is why its close was refused, "" while none was.
	Stuck string
}

// viewersState is the view's part for the viewers.
type viewersState struct {
	desk    viewerDesk // nil means the Agents view's desk
	open    []openViewer
	ticking bool // a viewerTickMsg is on its way
}

// viewerTickMsg is the watch's timer; viewerStateMsg its reading of the shown
// viewer's pane.
type (
	viewerTickMsg  struct{}
	viewerStateMsg struct {
		pane  string
		state tmuxdesk.ViewerState
		err   error
	}
)

// UseViewerDesk replaces what opens and closes viewers; the tests give a fake.
func (m *State) UseViewerDesk(d viewerDesk) { m.viewers.desk = d }

// viewerDesk is what opens and closes viewers, nil when nothing can.
func (m *State) viewerDeskNow() viewerDesk {
	if m.viewers.desk != nil {
		return m.viewers.desk
	}
	if m.desk == nil {
		return nil
	}
	return m.desk
}

// remoteRefusal says why Enter on a remote row opens nothing, or "".
func remoteRefusal(row Row) string {
	ref := row.Remote
	name := common.CleanLine(ref.Machine, 30)
	switch {
	case row.Head && ref.ID == "":
		return "" // the machine's own desk
	case ref.ID == "":
		return "That line only says how " + name + " is doing; Enter on " + name + "'s heading opens its desk"
	case ref.Heading:
		return "That is a heading of a project on " + name + "; its agents are the rows under it"
	case isRemoteRecent(row):
		return "That agent has finished on " + name + ", so there is no pane to open"
	case ref.Terminal:
		return "That is a terminal session on " + name + ", not in tmux, so there is no pane to open from here"
	case RemotePaneUnsent(row) != "":
		return RemotePaneUnsent(row)
	case ref.Pane == "" || !machines.ValidPane(ref.Pane):
		return "That row has no tmux pane on " + name + " to open"
	case ref.Stale:
		return name + " is not connected, so this row may be out of date; Enter on its heading opens its desk"
	}
	return ""
}

// openRemote is Enter on a remote row or on a machine's heading: open it
// beside Arbor, or close it when it is the one shown. A remote agent's label
// comes here too (showRemoteLabelled), but never for the one shown: a label
// does not close.
func (m *State) openRemote(row Row) tea.Cmd {
	ref := row.Remote
	id := ref.ID
	if row.Head {
		id = ""
	}
	if ov, ok := m.viewerOfRow(row); ok {
		return m.closeShownViewer(ov)
	}
	if why := remoteRefusal(row); why != "" {
		m.host.SetNotice(why)
		return nil
	}
	machine := common.CleanLine(ref.Machine, 30)
	vd := m.viewerDeskNow()
	vs, canShow := m.sidebar.(viewerSidebar)
	switch {
	case m.desk == nil || m.sidebar == nil || vd == nil:
		m.host.SetNotice("tmux isn't available, so Arbor can't show an agent beside itself")
		return nil
	case !m.desk.InTmux():
		m.host.SetNotice(tmuxdesk.NotInTmuxText)
		return nil
	case !canShow:
		m.host.SetNotice("This Arbor can't show another machine's agent beside itself")
		return nil
	}
	st, ok := m.RemoteStatus(ref.Machine)
	if !ok {
		m.host.SetNotice(machine + " is no longer saved (:machines lists them)")
		return nil
	}
	ssh, err := exec.LookPath(machines.SSHProgram())
	if err != nil {
		m.host.SetNotice("ssh wasn't found, so Arbor can't open " + machine)
		return nil
	}
	remote := []string{"desk"} // its running desk, whatever it was opened for (cmd/arbor/desk.go)
	name := machine + "'s desk"
	if id != "" {
		remote = []string{"attach", ref.Pane}
		name = common.CleanLine(row.Name, common.MaxTitleRunes) + " on " + machine
	}
	argv := append([]string{ssh}, machines.ViewerArgs(st.Machine, machines.RemoteCommand(st.Machine, remote...))...)
	ctx, cancel := context.WithTimeout(context.Background(), liveTimeout)
	defer cancel()
	v, err := vd.StartViewer(ctx, tmuxdesk.ViewerSpec{Owner: os.Getpid(), Machine: st.Machine.Name, ID: id, Argv: argv})
	if err != nil {
		m.host.SetNotice("Couldn't open " + machine + ": " + common.CleanLine(err.Error(), 120))
		return nil
	}
	ov := openViewer{Viewer: v, Machine: st.Machine.Name, ID: id, Name: name}
	if id != "" {
		ov.Who = remoteIdent(row)
	}
	m.viewers.open = append(m.viewers.open, ov)
	_, err = vs.ToggleViewer(ctx, v)
	warn, err := layoutWarning(err)
	if err != nil {
		note := liveFailure(err)
		if problem := m.closeHiddenViewers(); problem != "" {
			note += ". " + problem
		}
		m.host.SetNotice(note)
		return nil
	}
	m.syncLabels()
	label := labelBorderOne(m.LabelOf(row.Key), common.CleanLine(row.Name, common.MaxTitleRunes), machine, "", "") // its label here, as a local agent's border has
	if id == "" {
		label = labelBorderOne("", machine, "its own Arbor", "", "")
	}
	m.sidebar.SetLabel(ctx, label)
	if m.desk != nil {
		m.desk.FocusKey(ctx) // the owner's own way back, read from tmux (cached after the first good read)
	}
	note := m.focusBack() + " back to the list"
	if err := m.sidebar.Focus(ctx); err != nil {
		note = "Showing " + name + " beside Arbor, but couldn't move into it (" + common.CleanLine(err.Error(), 80) + "). Use your tmux pane keys"
	}
	note += warn
	if problem := m.closeHiddenViewers(); problem != "" { // the viewer shown before, if one was
		note = problem
	}
	m.host.SetNotice(note)
	m.host.LogEvent("live view: showed " + name)
	return m.viewerTick()
}

// closeShownViewer is Enter on the remote row that is shown: put it back and
// close its viewer.
func (m *State) closeShownViewer(ov openViewer) tea.Cmd {
	vs, ok := m.sidebar.(viewerSidebar)
	if !ok {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), liveTimeout)
	defer cancel()
	_, err := vs.ToggleViewer(ctx, ov.Viewer)
	warn, err := layoutWarning(err)
	if err != nil {
		m.host.SetNotice(liveFailure(err))
		return nil
	}
	note := "Closed " + ov.Name + warn
	if problem := m.closeHiddenViewers(); problem != "" {
		note = problem
	}
	m.host.SetNotice(note)
	m.host.LogEvent("live view: closed " + ov.Name)
	return nil
}

// viewerOfRow is the open viewer of a remote row (or of a machine's desk,
// for its heading) that is shown beside Arbor. An agent is matched by its
// identity, not its id, which changes with /clear there for an agent that
// machine's Arbor did not start.
func (m *State) viewerOfRow(row Row) (openViewer, bool) {
	ref := row.Remote
	if ref == nil {
		return openViewer{}, false
	}
	who := ""
	if !row.Head {
		who = remoteIdent(row)
	}
	for _, ov := range m.viewers.open {
		if ov.Machine == ref.Machine && ov.Who == who && (who != "" || ov.ID == "") && m.shownBeside(ov.Pane) {
			return ov, true
		}
	}
	return openViewer{}, false
}

// shownViewer is the open viewer that is shown beside Arbor right now.
func (m *State) shownViewer() (openViewer, bool) {
	for _, ov := range m.viewers.open {
		if m.shownBeside(ov.Pane) {
			return ov, true
		}
	}
	return openViewer{}, false
}

// closeHiddenViewers closes every open viewer that is not shown beside Arbor
// (a viewer lives only while it is shown). It runs after every show and
// put-back. A close CloseViewer refuses closes nothing, and the answer says
// why ("" when every close went through, or when the refusal was said
// before); that viewer stays on the list, so a later show, put-back or quit
// tries again. Only a viewer that is gone already is dropped.
func (m *State) closeHiddenViewers() string {
	if len(m.viewers.open) == 0 {
		return ""
	}
	vd := m.viewerDeskNow()
	var keep []openViewer
	problem := ""
	for _, ov := range m.viewers.open {
		if m.shownBeside(ov.Pane) || vd == nil {
			keep = append(keep, ov)
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), liveTimeout)
		_, err := vd.CloseViewer(ctx, ov.Viewer)
		cancel()
		if err == nil {
			continue // closed, or gone already
		}
		why := "Left the view of " + ov.Name + " open (tmux session " + ov.Session + "): " + common.CleanLine(err.Error(), 120)
		if why != ov.Stuck {
			problem = why
		}
		ov.Stuck = why
		keep = append(keep, ov)
	}
	m.viewers.open = keep
	return problem
}

// viewerTick starts the watch while a viewer is open (one timer at a time).
func (m *State) viewerTick() tea.Cmd {
	if m.viewers.ticking || len(m.viewers.open) == 0 {
		return nil
	}
	m.viewers.ticking = true
	return tea.Tick(viewerEvery, func(time.Time) tea.Msg { return viewerTickMsg{} })
}

// handleViewerTick reads the shown viewer's pane, off the Update goroutine.
func (m *State) handleViewerTick() tea.Cmd {
	m.viewers.ticking = false
	ov, ok := m.shownViewer()
	vd := m.viewerDeskNow()
	if !ok || vd == nil {
		// Nothing of ours is shown any more (it was put back some other way).
		if problem := m.closeHiddenViewers(); problem != "" {
			m.host.SetNotice(problem)
		}
		return nil
	}
	v := ov.Viewer
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), liveTimeout)
		defer cancel()
		st, err := vd.ViewerState(ctx, v)
		return viewerStateMsg{pane: v.Pane, state: st, err: err}
	}
}

// handleViewerState acts on a reading: when the shown viewer's ssh has ended,
// the pane goes back, the viewer is closed and the notice says why.
func (m *State) handleViewerState(msg viewerStateMsg) tea.Cmd {
	ov, _ := m.shownViewer()
	if m.viewerStateIdle(msg) {
		return m.viewerTick()
	}
	ctx, cancel := context.WithTimeout(context.Background(), liveTimeout)
	defer cancel()
	warn, err := layoutWarning(m.sidebar.Hide(ctx))
	if err != nil {
		m.host.SetNotice(liveFailure(err))
		return m.viewerTick()
	}
	note := viewerEndedText(ov, msg.state) + warn
	if problem := m.closeHiddenViewers(); problem != "" {
		note += " " + problem
	}
	m.host.SetNotice(note)
	m.host.LogEvent("live view: " + ov.Name + " ended")
	return m.viewerTick()
}

func (m *State) viewerStateIdle(msg viewerStateMsg) bool {
	ov, ok := m.shownViewer()
	return !ok || ov.Pane != msg.pane || msg.err != nil || (!msg.state.Dead && !msg.state.Gone)
}

func (m *State) ViewerIdle(msg tea.Msg) bool {
	switch msg := msg.(type) {
	case viewerTickMsg:
		_, ok := m.shownViewer()
		return ok && m.viewerDeskNow() != nil
	case viewerStateMsg:
		return m.viewerStateIdle(msg)
	}
	return false
}

// viewerEndedText says in words why a shown viewer ended, from ssh's exit
// status.
func viewerEndedText(ov openViewer, st tmuxdesk.ViewerState) string {
	machine := common.CleanLine(ov.Machine, 30)
	switch {
	case st.Gone || st.Status == tmuxdesk.SSHLost:
		return "Lost the connection to " + machine + ". Enter opens it again."
	case st.Status == 127:
		return machines.NotInstalledText + " on " + machine + " (or not where Arbor looks; :machine add can name its path)."
	case ov.ID == "" && st.Status == 0:
		// The attach ended: the desk there was quit, or left.
		return machine + "'s desk closed. Enter on its heading opens it again."
	case ov.ID == "":
		return "Couldn't open " + machine + "'s desk (arbor desk ended with status " + strconv.Itoa(st.Status) + "); open it on " + machine + " itself."
	}
	return "That agent's pane is gone on " + machine + "."
}

// cleanViewers closes the viewers a crashed Arbor left (tmuxdesk's
// CleanViewers), at start.
func (m *State) cleanViewers(ctx context.Context) {
	if c, ok := m.sidebar.(interface {
		CleanViewers(ctx context.Context) (int, error)
	}); ok {
		c.CleanViewers(ctx)
	}
}
