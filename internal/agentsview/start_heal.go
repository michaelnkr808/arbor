package agentsview

import (
	"encoding/json"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func (m *State) takeCutStarts(look startsLook) tea.Cmd {
	m.starts.waits, m.starts.after, m.starts.marked = nil, nil, map[string]tracking.Pane{}
	look.notes, look.owed = m.settleFirsts(look)
	if look.owed != nil {
		m.starts.owed = look.owed
	}
	m.sayStartJournalsSetAside()
	for _, n := range look.notes {
		if p, runs := look.panes.Panes[n.Token]; runs {
			m.starts.marked[p.Pane] = tracking.Pane{Session: p.Session, ID: p.Pane, First: tracking.Proc{PID: p.PID}}
		}
		if !m.settleStart(n, look) {
			if m.starts.waits == nil {
				m.starts.waits = map[string]bool{}
			}
			m.starts.waits[n.Session] = true
		}
	}
	return tea.Batch(m.starts.after...)
}

func (m *State) settleFirsts(look startsLook) (notes, owed []workspace.StartNote) {
	m.starts.going = nil
	owes := func(n workspace.StartNote) bool { return n.First != nil }
	if !slices.ContainsFunc(look.notes, owes) && !slices.ContainsFunc(look.owed, owes) {
		return look.notes, look.owed
	}
	ws := m.host.Workspace()
	held, mail, _ := ws.LoadHeldMail()
	var ids []string
	for _, e := range held {
		ids = append(ids, e.ID)
	}
	for _, e := range mail {
		ids = append(ids, e.ID)
	}
	settled := func(n workspace.StartNote) bool {
		if !owes(n) || m.starts.isFirstDone(n.Token) || firstWorkedOn(n, m.lastTurn) {
			return owes(n) && ws.SettleStartFirst(n.Token) == nil
		}
		at := slices.IndexFunc(ids, func(id string) bool { return workspace.FirstKeptAs(n.Token, id) })
		return at >= 0 && ws.SettleFirstKeptAs(ids[at]) == nil
	}
	for _, n := range look.notes {
		if settled(n) {
			n.First = nil
		}
		if owes(n) {
			m.starts.going = append(m.starts.going, n)
		}
		notes = append(notes, n)
	}
	return notes, slices.DeleteFunc(slices.Clone(look.owed), settled)
}

func (m *State) sayStartJournalsSetAside() {
	ws := m.host.Workspace()
	if ws == nil {
		return
	}
	for _, path := range ws.TakeStartJournalsSetAside() {
		line := "Arbor's start journal was damaged, so it was set aside as " + path + " and a new one begun; an agent whose start was cut off before then may not come back by itself"
		m.host.LogEvent(line)
		m.host.SetNotice(line)
	}
}

func (m *State) settleStart(n workspace.StartNote, look startsLook) bool {
	open, answer, own := m.starts.of(n.Token)
	if open {
		return false
	}
	if !own && !look.gone[n.Token] {
		return false
	}
	if !look.read {
		return own
	}
	p, runs := look.panes.Panes[n.Token]
	wait := startAnswerWait
	if answer.may {
		wait = lateAnswerWait
	}
	waits := own && !answer.asked && time.Since(answer.at) < wait
	if runs && m.recordHolds(p) {
		if !own && len(n.New) == 0 {
			_ = m.host.InProject(n.Project, func(t *tree.Manager, persist func()) {
				if giveStart(t, p.Pane, p.PID, notedGiven(n)) {
					persist()
				}
			})
		}
		untyped, left := m.starts.leftFirst(n.Token)
		switch {
		case n.First == nil:
			m.dropStart(n)
		case left && untyped && n.First.Going && m.host.Workspace().KeepStartFirst(n.Token) != nil:
		case left:
			if says, _ := m.takeNote(n, p.Session); says != "" && !untyped {
				m.host.LogEventIn(n.Project, "Agent "+common.Quoted(p.Session)+": "+strings.TrimPrefix(says, "; "))
			}
		case !own, answer.may && !waits:
			m.tookStart(n, tracking.Pane{Session: p.Session, ID: p.Pane, First: tracking.Proc{PID: p.PID}}, own)
		}
		return true
	}
	if waits {
		return !runs || m.answerTaken(n, p)
	}
	switch {
	case look.leaving[n.Token] && !runs:
		return own
	case !runs && own:
		if m.dropStart(n) && answer.may {
			m.lateStartGone(n)
		}
		return true
	case !runs:
		m.giveUpStart(n)
		return true
	case own && !answer.may:
		if n.First == nil {
			m.dropStart(n)
		}
		return true
	}
	if m.projectGone(n.Project) {
		m.dropStart(n)
		return true
	}
	pane := tracking.Pane{Server: look.panes.Server, Session: p.Session, ID: p.Pane, First: tracking.Proc{PID: p.PID, Start: look.starts[p.PID]}}
	if pane.First.Start == "" {
		return own
	}
	if len(n.New) > 0 {
		return m.takeNewStart(n, pane, own)
	}
	return m.takeStartAgain(n, pane, own)
}

func (m *State) settleUnchecked(n workspace.StartNote, pane tracking.Pane) (says string, err error) {
	name, k := copyAsked(n), programs.ByProgram(n.Program)
	if name == "" || m.recordedCopy(pane) {
		return "", nil
	}
	return "; Arbor had not checked and recorded the folder of this copy, so it did not get its message: end it and branch again. Its worktree, if " + k.Name + " made one, is named " + name + ", in " + k.CopyRoot(m.host.UserHome()) + "; " + removesCopy(k, name), m.host.Workspace().SettleStartFirst(n.Token)
}

func (m *State) takeNote(n workspace.StartNote, session string) (says string, took bool) {
	n, took, err := m.host.Workspace().TakeStartNote(n.Token, session)
	if err != nil {
		return "", false
	}
	m.starts.forget(n.Token)
	if !took || n.First == nil {
		return "", took
	}
	m.starts.owed = append(slices.Clone(m.starts.owed), n)
	return "; " + owedSays(n.First) + ": r on it opens the text, and you send it", true
}

func (m *State) lateStartGone(n workspace.StartNote) {
	if copyAsked(n) != "" {
		m.logWhole(n.Project, n.Name, "the copy Arbor refused and could not stop has ended; "+m.mayBeLeft(n))
		return
	}
	why := "tmux had not answered in time, and nothing of that start runs"
	m.abandonStart(n, why)
	not, kept := "Not resumed: ", ""
	if len(n.New) > 0 {
		not, kept = "Not started: ", keptWorktreeOf(n)
	}
	if kept != "" {
		kept = "; its worktree " + kept + " are kept: git worktree remove and git branch -D remove them"
	}
	m.host.LogEventIn(n.Project, "Agent "+common.Quoted(n.Name)+" did not start: "+why+kept)
	m.host.SetNotice(not + common.CleanLine(n.Name, noticeNameRunes) + ": " + why + kept)
}

func keptWorktreeOf(n workspace.StartNote) string {
	var msg AgentStartedMsg
	if len(n.New) == 0 || json.Unmarshal(n.New, &msg) != nil || msg.Wt == nil {
		return ""
	}
	return "folder " + msg.Wt.Path + " and branch " + msg.Wt.Branch
}

func (m *State) abandonStart(n workspace.StartNote, why string) {
	var msg AgentStartedMsg
	if len(n.New) == 0 || json.Unmarshal(n.New, &msg) != nil || msg.SpecialistRequest == "" {
		return
	}
	_, _ = m.host.Workspace().AbandonApprove(msg.SpecialistRequest, msg.SpecialistAttempt, "the start failed: "+why)
}

func (m *State) answerTaken(n workspace.StartNote, p tmuxdesk.MarkedPane) bool {
	st, ok := m.agents.Started[p.Session]
	return len(n.New) > 0 && ok && st.PID == p.PID
}

func (m *State) projectGone(id string) bool {
	_, ok, err := m.host.Workspace().ProjectByID(id)
	return err == nil && !ok
}

func (m *State) recordHolds(p tmuxdesk.MarkedPane) bool {
	return len(recordsAt(m.host.ProjectTrees(), p.Pane, p.PID)) > 0
}

func recordsAt(trees []ProjectTree, pane string, pid int) []*tree.Node {
	var out []*tree.Node
	for _, t := range trees {
		for _, r := range t.Tree.State().Nodes {
			if r.Process.TmuxPane == pane && r.Process.TmuxPID == pid {
				out = append(out, r)
			}
		}
	}
	return out
}

func (m *State) dropStart(n workspace.StartNote) bool {
	if err := m.host.Workspace().DropStartNote(n.Token); err != nil {
		return false
	}
	m.starts.forget(n.Token)
	return true
}

func (m *State) giveUpStart(n workspace.StartNote) {
	if !m.dropStart(n) {
		return
	}
	line := "Agent " + common.Quoted(n.Name) + ": Arbor stopped while it was starting it, and that start is not running"
	if kept := keptWorktreeOf(n); kept != "" {
		line += "; its worktree " + kept + " are kept"
		m.host.SetNotice(line)
	} else if left := m.mayBeLeft(n); left != "" {
		m.host.SetNotice(line + "; " + left)
		m.logWhole(n.Project, n.Name, left)
		if n.First != nil {
			m.logUnsent(n.Project, n.Name, n.First.Text)
		}
	}
	m.abandonStart(n, "Arbor stopped while it was starting it, and that start is not running")
	m.host.LogEventIn(n.Project, line)
}

func (m *State) refuseStart(n workspace.StartNote, why string) bool {
	if m.dropStart(n) {
		m.host.LogEventIn(n.Project, "Agent "+common.Quoted(n.Name)+": the start Arbor did not finish runs in tmux session "+common.Quoted(n.Session)+", but was not taken back: "+why)
	}
	return true
}

func (m *State) tookStart(n workspace.StartNote, pane tracking.Pane, own bool) bool {
	unchecked, err := m.settleUnchecked(n, pane)
	if err != nil {
		return true
	}
	note, took := m.takeNote(n, pane.Session)
	if !took {
		return true
	}
	if unchecked != "" && own {
		m.logWhole(n.Project, n.Name, "the copy Arbor refused and could not stop still runs in tmux session "+common.Quoted(pane.Session)+", and its row is back; it got no message")
		return true
	}
	name, runs, was, short := common.CleanLine(n.Name, noticeNameRunes), "runs again", "Arbor quit while it was bringing it back", " was being brought back when Arbor quit; it runs again"
	where := " (" + pane.ID + " " + strconv.Itoa(pane.First.PID) + ")"
	if len(n.New) > 0 {
		runs, was, short, where = "runs in tmux session "+common.Quoted(pane.Session), "Arbor stopped while it was starting it", " was being started when Arbor stopped; it runs, and its row is back", ""
	}
	if own {
		was = "tmux had not said in time that it started"
		short = " runs, though tmux had not said so in time; its row is back"
	}
	m.host.LogEventIn(n.Project, "Agent "+common.Quoted(n.Name)+" "+runs+": "+was+", and its record follows that start now"+where+note)
	m.host.SetNotice(name + short + unchecked + note)
	if unchecked != "" {
		m.logWhole(n.Project, n.Name, strings.TrimPrefix(unchecked, "; "))
		if n.First != nil {
			m.logUnsent(n.Project, n.Name, n.First.Text)
		}
	}
	return true
}

func (m *State) takeNewStart(n workspace.StartNote, pane tracking.Pane, own bool) bool {
	var msg AgentStartedMsg
	if err := json.Unmarshal(n.New, &msg); err != nil {
		return m.refuseStart(n, "its note can't be read")
	}
	msg.Name, msg.Pane, msg.PID, msg.Start, msg.Server = pane.Session, pane.ID, pane.First.PID, pane.First.Start, pane.Server
	if msg.Wt != nil {
		msg.Wt.Pane, msg.Wt.PID, msg.Wt.Start, msg.Wt.Server = msg.Pane, msg.PID, msg.Start, msg.Server
		if why := m.host.InProject(n.Project, func(t *tree.Manager, persist func()) { addWorktreeNodeOnce(t, persist, msg) }); why != "" {
			return false
		}
		if parent := msg.Wt.ParentName; parent != "" {
			if err := m.host.Workspace().AddWorker(n.Project, msg.Name, parent); err != nil {
				m.host.LogEventIn(n.Project, "Agent "+common.Quoted(msg.Name)+": its parent was not recorded ("+common.CleanLine(err.Error(), 80)+")")
			}
		}
	}
	if m.agents.Started == nil {
		m.agents.Started = map[string]StartedAgent{}
	}
	st := msg.startedAgent()
	st.At = n.At
	m.agents.Started[msg.Name] = st
	m.rememberStartReport(n, pane)
	m.finishTakenStart(msg)
	return m.tookStart(n, pane, own)
}

func (m *State) finishTakenStart(msg AgentStartedMsg) {
	if msg.SpecialistRequest == "" {
		return
	}
	finish := m.finishSpecialist(msg)
	if msg.Worker != nil {
		w := *msg.Worker
		w.Kickoff = false
		msg.Worker = &w
		finish = m.finishWorker(msg)
	}
	m.starts.after = append(m.starts.after, func() tea.Msg {
		marked, ok := finish().(SpecialistMarkedMsg)
		if !ok {
			return nil
		}
		marked.Note = ""
		return marked
	})
}

func (m *State) rememberStartReport(n workspace.StartNote, pane tracking.Pane) {
	if m.desk != nil {
		m.desk.TakeReportOf(pane.ID, pane.First.PID, tmuxdesk.Report{Name: n.Report.Name, Own: n.Report.Own, Missing: n.Report.Missing, Unread: n.Report.Unread})
	}
}

func (m *State) takeStartAgain(n workspace.StartNote, pane tracking.Pane, own bool) bool {
	refused, took := "", false
	_, ps := m.cardOps()
	why := m.host.InProject(n.Project, func(t *tree.Manager, persist func()) {
		stop := m.stopOfStart(n)
		r := tracking.PutBackStopped(t, stop.Record)
		if r == nil {
			r = m.recordOfStart(t, n)
		} else {
			pauseAdopted(r, stop)
		}
		if r == nil {
			refused = "its record is gone"
			return
		}
		if refused = startRefusal(r, n, pane, ps); refused != "" {
			return
		}
		if r.Outside {
			pauseAdopted(r, stop)
		}
		m.writeStartAgain(t, r, n, pane)
		persist()
		took = true
	})
	switch {
	case why != "":
		return false
	case refused != "":
		return m.refuseStart(n, refused)
	case took:
		_ = m.host.Workspace().DropStartIntentOf(n.Project, n.Node)
		m.rememberStartReport(n, pane)
		return m.tookStart(n, pane, own)
	}
	return true
}

func (m *State) stopOfStart(n workspace.StartNote) workspace.StopNote {
	stops, err := m.host.Workspace().StopNotes()
	if err != nil || n.Writer == os.Getpid() || n.Node == "" {
		return workspace.StopNote{}
	}
	for _, e := range stops {
		if len(e.Record) > 0 && e.Project == n.Project && e.Node == n.Node && e.Writer == n.Writer && e.WriterStart == n.WriterStart {
			return e
		}
	}
	return workspace.StopNote{}
}

func pauseAdopted(r *tree.Node, e workspace.StopNote) {
	l := tracking.NotedLaunch(e)
	if e.Token == "" {
		l = tracking.LaunchedOf(r)
	}
	l.Flags, l.Name = firstText(l.Flags, r.AgentFlags), firstText(l.Name, r.AgentName)
	tracking.PauseAdopted(r, firstText(e.Session, r.Process.TmuxSession), l)
}

func (m *State) recordOfStart(t *tree.Manager, n workspace.StartNote) *tree.Node {
	if n.Node != "" {
		return t.Get(n.Node)
	}
	var hit *tree.Node
	for _, r := range t.State().Nodes {
		if r.Type != tree.NodeAgent || r.EndedByYou || r.Status == tree.StatusKilled || r.Status == tree.StatusFolded {
			continue
		}
		named := r.Process.TmuxSession == n.Name && (samePath(r.WorktreePath, n.Dir) || samePath(r.ClaudeCwd, n.Dir))
		if !named && (n.Conv == "" || r.ResumeID != n.Conv) {
			continue
		}
		if hit != nil {
			return nil
		}
		hit = r
	}
	return hit
}

func startRefusal(r *tree.Node, n workspace.StartNote, pane tracking.Pane, ps claudecode.ProcStartFunc) string {
	was := r.Process
	switch {
	case r.Type != tree.NodeAgent || programs.ByRuntime(r.AgentRuntime).ID != programs.ByProgram(n.Program).ID:
		return "its record is another agent's now"
	case r.Status == tree.StatusKilled || r.Status == tree.StatusFolded || r.EndedByYou:
		return "its record has ended"
	case n.Node != "" && was.TmuxSession != n.Name && r.AskedName != n.Name && was.TmuxSession != pane.Session:
		return "its record is another agent's now"
	case was.TmuxPID <= 1 || was.TmuxPID == pane.First.PID || claudecode.PIDGone(was.TmuxPID):
		return ""
	}
	starts, asked := processStarts(ps, []int{was.TmuxPID})
	if asked[was.TmuxPID] && (starts[was.TmuxPID] == "" || was.ClaudeStart != "" && starts[was.TmuxPID] != was.ClaudeStart) {
		return ""
	}
	return "its record follows another running process"
}

func (m *State) writeStartAgain(t *tree.Manager, r *tree.Node, n workspace.StartNote, pane tracking.Pane) {
	k := programs.ByProgram(n.Program)
	r.Paused, r.StoppedByRestart = false, false
	if n.Conv != "" {
		if r.ResumeID != n.Conv {
			r.ResumeID, r.ResumeSince = n.Conv, ""
		}
	} else {
		if r.ResumeID != "" && r.ResumeID != n.NewConv && !slices.Contains(r.PrevResumeIDs, r.ResumeID) {
			r.PrevResumeIDs = append(r.PrevResumeIDs, r.ResumeID)
		}
		r.ResumeID, r.ResumeSince, r.ResumeReported = n.NewConv, "", false
		if n.NewConv != "" {
			r.GivenID = n.NewConv
		}
	}
	if k.Learns(programs.ConversationReported) && n.Report != (workspace.StartReport{}) {
		if old := r.ReportAs; old != "" && old != n.Report.Name {
			m.host.Workspace().DropTurnReport(old)
		}
		r.ReportAs, r.ReportOwn, r.ReportUnread = n.Report.Name, n.Report.Own, n.Report.Unread
		r.ResumeReported = n.Conv != "" && n.Report.Name != ""
	}
	tracking.WriteProcess(r, tracking.Written{Pane: pane, At: time.Now()})
	giveStart(t, pane.ID, pane.First.PID, notedGiven(n))
	if n.Greets && n.First == nil {
		tracking.NoteGreeted(r, n.At)
	}
	r.LiveKey, r.ClaudeID = "", "tmux:"+pane.Session
	if !tracking.BindsByProcess(r) {
		r.ClaudeID = pane.Session
	}
	r.LiveKey = tracking.RecordKey(r)
	_ = t.SetClaudeState(r.ID, "", tree.StatusIdle)
}
