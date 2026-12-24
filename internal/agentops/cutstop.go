package agentops

import (
	"errors"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

var arborStart = sync.OnceValue(func() string { s, _ := claudecode.PSStart(os.Getpid()); return s })

const (
	cutStopSettles  = 30 * time.Second
	closeStartsMost = 5 * time.Minute
)

const (
	stopToRestart = workspace.StopForRestart
	stopToClose   = workspace.StopForClose
	stopLike      = workspace.StopForStop
	stopToPause   = workspace.StopForPause
	stopToDelete  = workspace.StopForDelete
)

var stopPSStart = claudecode.PSStart

type stopNote = workspace.StopNote

type cutStop struct {
	note stopNote
	at   time.Time
}

type stopBook struct {
	open     map[string]bool
	starting map[string]time.Time
	under    map[string]bool
	cut      map[string]cutStop
}

func (m *State) noteStop(n *tree.Node, e stopNote) (string, error) {
	if n == nil {
		return "", nil
	}
	ws, p := m.host.Workspace(), tracking.ProcessOf(n)
	whole := !n.Kept && e.For != stopToDelete
	if ws == nil || !p.Known() && !whole {
		return "", nil
	}
	if !p.Known() {
		return "", errors.New("Arbor does not know its process, so nothing was stopped")
	}
	if whole {
		if err := checkStarts(m.host); err != nil {
			return "", err
		}
	}
	token, err := tmuxdesk.NewAttemptToken()
	if err == nil && whole {
		e.Record, err = tracking.StopRecord(n)
	}
	if err != nil && whole {
		return "", stopNotNoted(err)
	}
	if err != nil {
		return "", nil
	}
	if q := programs.ByRuntime(n.AgentRuntime).Quit(); q.Set() && !n.Outside {
		e.Typed = q.Typed
	}
	e.Token, e.Project, e.Node, e.PID, e.Start = token, m.host.Project().ID, n.ID, p.PID, p.Start
	e.Writer, e.WriterStart, e.At = os.Getpid(), arborStart(), time.Now()
	b := m.book()
	if b.stops.open == nil {
		b.stops.open = map[string]bool{}
	}
	b.stops.open[token] = true
	if err := ws.PutStopNote(e); err != nil && whole {
		m.stopAnswered(token)
		return "", stopNotNoted(err)
	} else if err != nil {
		m.host.LogEvent("Agent " + common.Quoted(agentName(n)) + ": its stop was not noted on disk, so Arbor may not say so if it is cut off meanwhile (" + common.CleanLine(err.Error(), 160) + ")")
	}
	return token, nil
}

func stopNotNoted(err error) error {
	return errors.New("Arbor can't note its stop (" + common.CleanLine(err.Error(), 60) + "), so nothing was stopped")
}

func (m *State) recordOf(p tracking.Proc) *tree.Node {
	for _, n := range m.agentNodes() {
		if n.Type == tree.NodeAgent && tracking.Current(n) && tracking.ProcessOf(n).Same(p) {
			return n
		}
	}
	return nil
}

func stopNoteOf(why string, it restartItem) stopNote {
	return stopNote{For: why, Session: it.Row.TmuxName, Flags: tmuxdesk.JoinFlags(it.Launch.Flags), OwnerName: tracking.OwnerName(it.Launch.Args)}
}

func (m *State) stopAnswered(token string) {
	if token == "" {
		return
	}
	delete(m.book().stops.open, token)
	delete(m.book().stops.starting, token)
	_ = m.host.Workspace().DropStopNote(token)
}

func (m *State) dropStopsOf(n *tree.Node) {
	delete(m.book().stops.cut, n.ID)
	ws, project := m.host.Workspace(), m.host.Project().ID
	if ws == nil || !ws.HasStartJournal() {
		return
	}
	all, err := ws.StopNotes()
	if err != nil {
		return
	}
	for token, e := range all {
		p := tracking.Proc{PID: e.PID, Start: e.Start}
		if e.Project == project && (tracking.ProcessOf(n).Same(p) || len(e.Record) == 0 && e.Node == n.ID || tracking.RecordContinues(e.Record, n)) {
			m.stopAnswered(token)
		}
	}
}

func (m *State) stopStandsUntilStart(token string) bool {
	b := m.book()
	if token == "" || !b.stops.open[token] {
		return false
	}
	if b.stops.starting == nil {
		b.stops.starting = map[string]time.Time{}
	}
	b.stops.starting[token] = time.Now()
	return true
}

func (m *State) startAwaited(e stopNote) bool {
	n, since := m.host.Tree().Get(e.Node), m.book().stops.starting[e.Token]
	return since.IsZero() || n != nil && n.Paused && time.Since(since) < closeStartsMost
}

func arborGone(pid int, start string) bool {
	if pid == os.Getpid() {
		return start != arborStart()
	}
	if claudecode.PIDGone(pid) {
		return true
	}
	now, err := claudecode.PSStart(pid)
	return err == nil && start != "" && now != "" && now != start
}

func (m *State) stillRuns(p tracking.Proc) (runs, known bool) {
	if ProcessGone(p.PID) {
		return false, true
	}
	if gone, known := m.host.ProcessGone(p.PID, p.Start); known && p.Start != "" {
		return !gone, true
	}
	start, err := stopPSStart(p.PID)
	return start == p.Start, err == nil && start != "" && p.Start != ""
}

func (m *State) healCutStops() bool {
	changed := m.settleCutStops()
	m.book().stops.under = map[string]bool{}
	var all map[string]stopNote
	ws, project := m.host.Workspace(), m.host.Project().ID
	if ws != nil && ws.HasStartJournal() {
		var err error
		if all, err = ws.StopNotes(); err != nil {
			return changed
		}
	}
	var tokens []string
	for token, e := range all {
		if e.Project == project {
			tokens = append(tokens, token)
		}
	}
	sort.Slice(tokens, func(i, j int) bool { return all[tokens[i]].At.Before(all[tokens[j]].At) })
	var says []string
	for _, token := range tokens {
		e, there := all[token]
		if !there {
			continue
		}
		own := e.Writer == os.Getpid() && e.WriterStart == arborStart()
		p := tracking.Proc{PID: e.PID, Start: e.Start}
		n := m.host.Tree().Get(e.Node)
		holds := n != nil && tracking.Current(n) && tracking.ProcessOf(n).Same(p)
		if !holds {
			if r := m.recordOf(p); r != nil {
				n, holds = r, true
			}
		}
		if own && m.book().stops.open[token] {
			if !m.startAwaited(e) {
				m.stopAnswered(token)
			}
			continue
		}
		if !own && !arborGone(e.Writer, e.WriterStart) {
			if holds && n.Paused {
				m.book().stops.under[n.ID] = true
				tracking.Stopped(n)
			}
			continue
		}
		if !own && !holds {
			if r := tracking.PutBackStopped(m.host.Tree(), e.Record); r != nil {
				n, holds, changed = r, true, true
			} else if r := tracking.HeldStopped(m.host.Tree(), e.Record); r != nil && e.For == stopToClose {
				says = append(says, m.saysCut(r, e, "w"))
			}
		}
		if !own && holds {
			runs, known := m.stillRuns(p)
			if !known {
				continue
			}
			switch {
			case runs:
				says = append(says, m.takeBackStopped(n, e))
				changed = true
			case m.startUnderWay(n, e):
				continue
			default:
				said, took := m.stopWentThrough(n, e)
				if e.For == stopToDelete {
					if left, err := ws.StopNotes(); err == nil {
						all = left
					}
				}
				if changed = took || changed; said != "" {
					says = append(says, said)
				}
			}
			if len(e.Record) > 0 {
				m.host.Persist()
			}
		}
		_ = ws.DropStopNote(token)
	}
	if len(says) > 0 {
		m.host.SetNotice(strings.Join(says, "; "))
	}
	return changed
}

func (m *State) runsAfterAll(n *tree.Node) {
	if n.Paused || n.StoppedByRestart {
		n.Paused, n.StoppedByRestart = false, false
		_ = m.host.Tree().SetClaudeState(n.ID, "", tree.StatusIdle)
	}
	tracking.ForgetReplaced(n)
	m.host.ForgetMiss(n.ID)
	delete(m.book().pausedAt, n.ID)
}

func (m *State) startUnderWay(n *tree.Node, e stopNote) bool {
	notes, err := m.host.Workspace().StartNotes()
	if err != nil {
		return true
	}
	for _, s := range notes {
		if !s.Taken && s.Project == m.host.Project().ID && (s.Node == n.ID || len(e.Record) > 0 && s.Node == e.Node || s.Node == "" && s.Name == n.Process.TmuxSession) {
			return true
		}
	}
	return false
}

func (m *State) stopWentThrough(n *tree.Node, e stopNote) (says string, took bool) {
	switch {
	case e.For == stopToDelete:
		m.host.ForgetMiss(n.ID)
		m.finishDelete(n, " Arbor was cut off while it was deleting it.")
		return "", true
	case n.ResumeID == "":
		return "", false
	}
	key := "w"
	switch {
	case n.Outside:
		m.pauseOutside(n, firstNonEmpty(e.Session, n.Process.TmuxSession), e.Flags, e.OwnerName)
	case e.For == stopToPause:
		n.Paused, n.StoppedByRestart = true, false
		m.notePaused(n)
		_ = m.host.Tree().SetClaudeState(n.ID, "paused", tree.StatusIdle)
	default:
		m.stoppedAsRestart(n)
		key = "R"
	}
	m.host.ForgetMiss(n.ID)
	return m.saysCut(n, e, key), true
}

func (m *State) saysCut(n *tree.Node, e stopNote, key string) string {
	why := "stopped: Arbor was cut off while it was stopping it; " + key + " brings it back"
	switch e.For {
	case stopToRestart, stopToClose:
		why = "was stopped by :" + e.For + ", and Arbor was cut off before it started it again; " + key + " brings it back"
	case stopToPause:
		why = "is paused: Arbor was cut off while it was pausing it; " + key + " brings it back"
	}
	m.host.LogEvent("Agent " + common.Quoted(agentName(n)) + " " + why)
	if e.For == stopToClose {
		m.closeTold(n)
	}
	return common.CleanLine(agentName(n), common.MaxTitleRunes) + " " + why
}

func (m *State) closeTold(n *tree.Node) {
	ws, project := m.host.Workspace(), m.host.Project().ID
	if !ws.HasCloseJournal() {
		return
	}
	_ = ws.ChangeCloseJournal(func(all map[string]workspace.CloseJournalEntry) error {
		for key, e := range all {
			if e.Project == project && (e.Node == n.ID || e.OldID != "" && e.OldID == n.ResumeID) {
				e.Told = true
				all[key] = e
			}
		}
		return nil
	})
}

func (m *State) stoppedAsRestart(n *tree.Node) {
	n.Paused, n.StoppedByRestart, n.EndUnseen = false, true, false
	m.notePaused(n)
	_ = m.host.Tree().SetClaudeState(n.ID, "", tree.StatusIdle)
	m.host.ForgetMiss(n.ID)
}

func (m *State) takeBackStopped(n *tree.Node, e stopNote) string {
	b := m.book()
	m.runsAfterAll(n)
	if b.stops.cut == nil {
		b.stops.cut = map[string]cutStop{}
	}
	b.stops.cut[n.ID] = cutStop{note: e, at: time.Now()}
	tail := ""
	if e.Typed != "" {
		tail = " (" + e.Typed + " may stand in its box: Arbor neither sends it nor types over it)"
	}
	m.host.LogEvent("Agent " + common.Quoted(agentName(n)) + " still runs: Arbor was cut off while it was stopping it, so its record follows it again" + tail)
	return common.CleanLine(agentName(n), common.MaxTitleRunes) + " still runs: Arbor was cut off while stopping it" + tail
}

func (m *State) settleCutStops() bool {
	b, changed := m.book(), false
	for id, c := range b.stops.cut {
		n, p := m.host.Tree().Get(id), tracking.Proc{PID: c.note.PID, Start: c.note.Start}
		if n == nil || !tracking.LiveClaim(n) || !tracking.ProcessOf(n).Same(p) || time.Since(c.at) > cutStopSettles {
			delete(b.stops.cut, id)
			continue
		}
		if runs, known := m.stillRuns(p); runs || !known {
			continue
		}
		delete(b.stops.cut, id)
		if says, took := m.stopWentThrough(n, c.note); took {
			if says != "" {
				m.host.SetNotice(says)
			}
			changed = true
			continue
		}
		if n.ResumeID == "" {
			continue
		}
		if n.Outside {
			m.pauseOutside(n, n.Process.TmuxSession, "", "")
		} else {
			n.Paused = true
			m.notePaused(n)
			_ = m.host.Tree().SetClaudeState(n.ID, "paused", tree.StatusIdle)
		}
		m.host.ForgetMiss(n.ID)
		m.host.LogEvent("Agent " + common.Quoted(agentName(n)) + " has ended: the stop Arbor was cut off in went through after all, so it is paused; w resumes it")
		m.host.SetNotice(common.CleanLine(agentName(n), common.MaxTitleRunes) + " has ended after all, so it is paused: w resumes it")
		changed = true
	}
	return changed
}

func (m *State) pauseOutside(n *tree.Node, session, flags, ownerName string) {
	tracking.PauseAdopted(n, session, flags, ownerName)
	_ = m.host.Tree().SetClaudeState(n.ID, "paused", tree.StatusIdle)
}
