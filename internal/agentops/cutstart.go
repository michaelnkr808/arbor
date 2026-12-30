package agentops

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/procenv"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

var readProcess = procenv.Read

var startMayHaveRun = tmuxdesk.StartMayHaveRun

type cutBook struct {
	held       map[string]bool
	waits      map[string]int
	stuck      map[string]bool
	badJournal bool
}

type cutStep int

const (
	cutSkip cutStep = iota
	cutWait
	cutDrop
	cutHeal
)

type cutVerdict struct {
	step    cutStep
	why     string
	counted bool
	entry   AgentEntry
}

func (m *State) resumeAttempt(n *tree.Node, project, runtime, name, dir string) *tmuxdesk.Attempt {
	ws := m.host.Workspace()
	if ws == nil || !programs.ByRuntime(runtime).IsClaudeCode() || n.ResumeID == "" || !n.Paused {
		return nil
	}
	token, err := tmuxdesk.NewAttemptToken()
	if err != nil {
		return nil
	}
	server, known := m.host.TmuxServer()
	if !known {
		server = ""
	}
	e := workspace.StartIntent{Token: token, Project: project, Node: n.ID, Name: name, Conv: n.ResumeID, Dir: dir,
		Writer: os.Getpid(), Server: server, WasPID: n.Process.TmuxPID, WasStart: n.Process.ClaudeStart, WasPane: n.Process.TmuxPane}
	return tmuxdesk.NewAttempt(token, func(session string) error {
		e.Session, e.At = session, time.Now()
		return ws.PutStartIntent(e)
	})
}

func (m *State) answerAttempt(a *tmuxdesk.Attempt, project, node, name string, answer error) {
	if n := m.host.Tree().Get(node); name == "" && n != nil {
		name = agentName(n)
	}
	name = firstNonEmpty(name, node)
	if err := a.Err(); err != nil {
		m.host.LogEvent("Agent " + common.Quoted(name) + ": its start was not noted on disk, so it can't come back by itself if Arbor quits before the start is recorded (" + common.CleanLine(err.Error(), 160) + ")")
	}
	if !a.Begun() || startMayHaveRun(answer) {
		return
	}
	if err := m.host.Workspace().DropStartIntent(project, node, a.Token()); err != nil {
		m.host.LogEvent("Agent " + common.Quoted(name) + ": its start note could not be removed (" + common.CleanLine(err.Error(), 160) + ")")
	}
}

func (m *State) healCutStarts() bool {
	b := m.book()
	b.cut.held = nil
	ws := m.host.Workspace()
	if ws == nil || !ws.HasStartJournal() {
		return false
	}
	all, err := ws.StartJournal()
	if err != nil {
		if !b.cut.badJournal {
			b.cut.badJournal = true
			m.host.LogEvent("Arbor can't read its start journal (" + common.CleanLine(err.Error(), 200) + "): an agent whose start was cut off when Arbor quit won't come back by itself until that file is repaired or removed")
		}
		return false
	}
	b.cut.badJournal = false
	project := m.host.Project().ID
	keys := make([]string, 0, len(all))
	for k, e := range all {
		if e.Project == project {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	changed := false
	unknown := m.claudeListUnknown()
	for _, k := range keys {
		e := all[k]
		if n := m.host.Tree().Get(e.Node); unknown && n != nil && claudeRecord(n) {
			if b.cut.held == nil {
				b.cut.held = map[string]bool{}
			}
			b.cut.held[e.Node] = true
			continue
		}
		v := m.cutStartOf(e)
		switch v.step {
		case cutSkip:
		case cutWait:
			if b.cut.held == nil {
				b.cut.held = map[string]bool{}
			}
			b.cut.held[e.Node] = true
			if !v.counted {
				break
			}
			if b.cut.waits == nil {
				b.cut.waits = map[string]int{}
			}
			if b.cut.waits[e.Token]++; b.cut.waits[e.Token] > m.host.MissesToRemove() {
				delete(b.cut.held, e.Node)
				m.dropCut(e, "Arbor could not tell whether it is that start: "+v.why)
			}
		case cutDrop:
			m.dropCut(e, v.why)
		case cutHeal:
			if m.healCut(e, v.entry) {
				changed = true
			}
		}
	}
	return changed
}

func (m *State) dropCut(e workspace.StartIntent, why string) {
	b := m.book()
	delete(b.cut.waits, e.Token)
	line := "Agent " + common.Quoted(e.Name) + ": a start Arbor did not finish was not taken as its own (" + why + ")"
	if err := m.host.Workspace().DropStartIntent(e.Project, e.Node, e.Token); err != nil {
		if !b.cut.stuck[e.Token] {
			if b.cut.stuck == nil {
				b.cut.stuck = map[string]bool{}
			}
			b.cut.stuck[e.Token] = true
			m.host.LogEvent(line + ", but its start note could not be removed (" + common.CleanLine(err.Error(), 160) + ")")
		}
		return
	}
	delete(b.cut.stuck, e.Token)
	m.host.LogEvent(line)
}

func (m *State) cutStartOf(e workspace.StartIntent) cutVerdict {
	t := m.host.Tree()
	n := t.Get(e.Node)
	claimed := m.host.StartClaimed(e.Conv)
	if n != nil {
		claimed = claimed || m.startClaimed(n, e.Project)
	}
	if claimed || e.Writer == os.Getpid() {
		return cutVerdict{step: cutSkip}
	}
	if n == nil || n.Type != tree.NodeAgent {
		return cutVerdict{step: cutDrop, why: "its record is gone"}
	}
	switch {
	case n.Status == tree.StatusKilled || n.Status == tree.StatusFolded || n.EndedByYou:
		return cutVerdict{step: cutDrop, why: "its record has ended"}
	case !n.Paused:
		return cutVerdict{step: cutDrop, why: "its record is not paused any more"}
	case n.ResumeID != e.Conv:
		return cutVerdict{step: cutDrop, why: "its record follows another conversation now"}
	case n.Process.TmuxPID != e.WasPID || n.Process.ClaudeStart != e.WasStart || n.Process.TmuxPane != e.WasPane:
		return cutVerdict{step: cutDrop, why: "its record follows another process now"}
	}
	server, known := m.host.TmuxServer()
	if !known {
		return cutVerdict{step: cutWait, counted: true, why: "tmux did not answer"}
	}
	if e.Server == "" || server != e.Server {
		return cutVerdict{step: cutDrop, why: "the tmux server is not the one it started on"}
	}
	carriers, unclear := m.cutCarriers(e.Token)
	if unclear != "" {
		return cutVerdict{step: cutWait, counted: true, why: unclear}
	}
	switch {
	case len(carriers) == 0 && time.Since(e.At) < tracking.LaunchWindow:
		return cutVerdict{step: cutWait}
	case len(carriers) == 0:
		return cutVerdict{step: cutDrop, why: "no running process is that start"}
	case len(carriers) > 1:
		return cutVerdict{step: cutDrop, why: strconv.Itoa(len(carriers)) + " processes carry that start's mark"}
	}
	c := carriers[0]
	var entry AgentEntry
	found := false
	for _, a := range m.host.ProjectAgents() {
		if !a.Worker && a.PID == c.pid {
			entry, found = a, true
			break
		}
	}
	if !found {
		return cutVerdict{step: cutWait, counted: true, why: "its process is not on this project's list"}
	}
	if entry.Pane == "" || entry.PanePID != entry.PID {
		return cutVerdict{step: cutDrop, why: "its process is not its tmux pane's own process"}
	}
	at := tracking.ParseStart(entry.ProcStart)
	if at.IsZero() || entry.Cwd == "" || entry.SessionID == "" {
		return cutVerdict{step: cutWait, counted: true, why: "its start time, folder or conversation can't be read yet"}
	}
	if at.Before(e.At.Add(-3*time.Second)) || at.After(e.At.Add(tracking.LaunchWindow)) {
		return cutVerdict{step: cutDrop, why: "its process started at " + common.Quoted(entry.ProcStart) + ", not when Arbor started it"}
	}
	if !resumesOnly(c.proc.Argv, e.Conv) {
		return cutVerdict{step: cutDrop, why: "its command line does not continue its conversation"}
	}
	if !sameFolder(entry.Cwd, e.Dir) {
		return cutVerdict{step: cutDrop, why: "it works in " + common.Quoted(entry.Cwd) + ", not in " + common.Quoted(e.Dir)}
	}
	if entry.TmuxName != e.Session {
		return cutVerdict{step: cutDrop, why: "it runs in tmux session " + common.Quoted(entry.TmuxName) + ", not in " + common.Quoted(e.Session)}
	}
	if m.conversationProcesses(entry.SessionID, e.Conv) != 1 {
		return cutVerdict{step: cutDrop, why: "another process has its conversation"}
	}
	if m.host.TrackIndex().Held(entry.ID, e.Project, n.ID) || m.processClaimed(n, entry.PID) {
		return cutVerdict{step: cutDrop, why: "another record already holds that process (an Arbor window of an older build may have taken it)"}
	}
	return cutVerdict{step: cutHeal, entry: entry}
}

type cutCarrier struct {
	pid  int
	proc procenv.Process
}

func (m *State) cutCarriers(token string) ([]cutCarrier, string) {
	var carriers []cutCarrier
	seen := map[int]bool{}
	for _, s := range m.host.AgentSessions() {
		if s.PID <= 1 || seen[s.PID] {
			continue
		}
		seen[s.PID] = true
		p, err := readProcess(s.PID)
		if err != nil {
			return nil, "the environment of process " + strconv.Itoa(s.PID) + " can't be read"
		}
		v, has := p.Lookup(tmuxdesk.AttemptVariable)
		switch {
		case has == procenv.Unclear:
			return nil, "process " + strconv.Itoa(s.PID) + " carries the start mark more than once"
		case has == procenv.Present && v == token:
			carriers = append(carriers, cutCarrier{pid: s.PID, proc: p})
		}
	}
	return carriers, ""
}

func (m *State) conversationProcesses(conv, was string) int {
	pids := map[int]bool{}
	for _, s := range m.host.AgentSessions() {
		if s.PID > 1 && (s.SessionID == conv || s.SessionID == was) {
			pids[s.PID] = true
		}
	}
	return len(pids)
}

func resumesOnly(argv []string, conv string) bool {
	resumes := 0
	for i, a := range argv {
		switch a {
		case "--resume", "-r":
			if i+1 >= len(argv) || argv[i+1] != conv {
				return false
			}
			resumes++
		case "--continue", "-c", "--fork-session", "--session-id":
			return false
		}
		if strings.HasPrefix(a, "--resume=") || strings.HasPrefix(a, "--session-id=") || strings.HasPrefix(a, "--fork-session=") {
			return false
		}
	}
	return resumes == 1
}

func (m *State) healCut(e workspace.StartIntent, entry AgentEntry) bool {
	t := m.host.Tree()
	n := t.Get(e.Node)
	if n == nil {
		return false
	}
	server, _ := m.host.TmuxServer()
	pane := tracking.Pane{Server: server, Session: entry.TmuxName, ID: entry.Pane, First: tracking.Proc{PID: entry.PID, Start: entry.ProcStart}}
	n.Paused = false
	lost := m.LeftOut(n, "")
	left := lost.Words()
	n.SkipPermissions = n.SkipPermissions && !lost.Barred
	tracking.WriteProcess(n, tracking.Written{Pane: pane, At: time.Now()})
	n.ResumeID = entry.SessionID
	n.ClaudeID, n.LiveKey = entry.ID, entry.Key
	noteResumed(m.host, n, e.Name, e.WasPane, e.Dir, pane)
	_ = t.SetClaudeState(n.ID, "", tree.StatusIdle)
	m.host.ForgetMiss(n.ID)
	m.host.Persist()
	delete(m.book().cut.waits, e.Token)
	if err := m.host.Workspace().DropStartIntent(e.Project, e.Node, e.Token); err != nil {
		m.host.LogEvent("Agent " + common.Quoted(e.Name) + ": its start note could not be removed (" + common.CleanLine(err.Error(), 160) + ")")
	}
	m.host.LogEvent("Agent " + common.Quoted(e.Name) + " runs again: Arbor quit while it was bringing it back, and its record follows that start now (" +
		fmt.Sprintf("%s %d", entry.Pane, entry.PID) + ")" + left)
	m.host.SetNotice(e.Name + " was being brought back when Arbor quit; it runs again" + left + lost.WayOut(e.Name))
	return true
}
