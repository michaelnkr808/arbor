package agentsview

import (
	"slices"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tracking"
)

// This file is what the poll hands to internal/tracking: each listed Claude
// process as a tracking.Sighting, and the poll's ps answers as a
// tracking.PS (docs/reference/agent-tracking.md).

// paneStarts reads the start times of the panes' first processes that are
// not the listed claude itself (the shell a wrapped claude runs under). It
// runs in the poll's goroutine.
func paneStarts(ps claudecode.ProcStartFunc, sessions []claudecode.Session, panePIDs map[string]int) map[int]string {
	var pids []int
	for _, s := range sessions {
		if p := panePIDs[s.ID]; p > 1 && p != s.PID {
			pids = append(pids, p)
		}
	}
	if len(pids) == 0 {
		return nil
	}
	starts, asked := processStarts(ps, pids)
	if asked == nil {
		return nil
	}
	return starts
}

// Sightings are the listed Claude processes of the last poll that worked,
// as the tracking rule reads them. A session not in a pane of Arbor's tmux
// server has no pane; its home session is the one the poll put it under
// (shown beside an Arbor window, it is its own session again: applyShown).
func (m *State) Sightings() []tracking.Sighting {
	a := &m.agents
	r := &a.restore
	var out []tracking.Sighting
	for _, s := range a.Sessions { // one with no pid too: it is matched by its list key only (tracking.Index)
		start := r.starts[s.ID]
		sg := tracking.Sighting{Source: tracking.Local, ListID: s.ID, Conv: s.SessionID, Proc: tracking.Proc{PID: s.PID, Start: start},
			StartedAt: r.exactAt(s.PID, start), Interactive: s.Kind == "" || s.Kind == claudecode.KindInteractive, Cwd: s.Cwd}
		if pane := a.TmuxPanes[s.ID]; pane != "" {
			first := tracking.Proc{PID: a.PanePIDs[s.ID]}
			if first.PID == s.PID || first.PID <= 1 {
				first = tracking.Proc{PID: s.PID, Start: start}
			} else {
				first.Start = a.PaneStarts[first.PID]
			}
			sg.Pane = tracking.Pane{Server: r.server, Session: a.TmuxNames[s.ID], ID: pane, First: first}
			sg.Here = sg.Pane.Session
		}
		out = append(out, sg)
	}
	return out
}

func (r *restoreState) exactAt(pid int, start string) time.Time {
	if e, ok := r.exact[pid]; ok && start != "" && e.Printed == start {
		return e.At
	}
	return time.Time{}
}

func exactGaps(sessions []claudecode.Session, starts map[string]string, exact map[int]claudecode.ExactStart, why string) []string {
	if why != "" {
		return []string{why}
	}
	if exact == nil {
		return nil
	}
	var gaps []string
	add := func(gap string) {
		if !slices.Contains(gaps, gap) {
			gaps = append(gaps, gap)
		}
	}
	for _, s := range sessions {
		start := starts[s.ID]
		if s.PID <= 1 || start == "" {
			continue
		}
		switch e, ok := exact[s.PID]; {
		case !ok:
			add("a listed claude's /proc/<pid>/stat could not be read")
		case e.Printed != start:
			add("ps prints a listed claude's start otherwise than /proc gives it")
		}
	}
	return gaps
}

func (m *State) noteExactGaps(gaps []string) {
	a := &m.agents
	for _, gap := range gaps {
		if a.exactNoted[gap] {
			continue
		}
		if a.exactNoted == nil {
			a.exactNoted = map[string]bool{}
		}
		a.exactNoted[gap] = true
		m.host.LogEvent("Start times: " + gap + "; a start through a wrapper is judged by ps's start, which on Linux can be up to two seconds early")
	}
}

func sessionPIDs(sessions []claudecode.Session) []int {
	var pids []int
	for _, s := range sessions {
		if s.PID > 1 {
			pids = append(pids, s.PID)
		}
	}
	return pids
}

// TrackPS answers a pid's start time from the last poll's ps reads: the
// recorded agent processes and the panes' first processes. known is false
// for a pid the poll did not ask about.
func (m *State) TrackPS() tracking.PS {
	r := &m.agents.restore
	pidStarts, asked := r.pidStarts, r.asked
	panes := m.agents.PaneStarts
	return func(pid int) (string, bool) {
		if asked[pid] {
			return pidStarts[pid], true
		}
		if s, ok := panes[pid]; ok {
			return s, true
		}
		return "", false
	}
}

// trackIndexer is a host that keeps the Index of the agents as they are now
// (the app builds it once per message: internal/app/tracking.go).
type trackIndexer interface{ TrackIndex() *tracking.Index }

// trackIndex is the tracking rule over every listed project's records and
// the last poll's listings: the host's, else (a test's host, the report)
// built here from the trees the host gives.
func (m *State) trackIndex() *tracking.Index {
	if m.host == nil {
		return tracking.Build(nil, m.Sightings(), m.TrackPS())
	}
	if h, ok := m.host.(trackIndexer); ok {
		if ix := h.TrackIndex(); ix != nil {
			return ix
		}
	}
	return m.indexOf(m.host.ProjectTrees())
}

func (m *State) indexOf(trees []ProjectTree) *tracking.Index {
	var facts []tracking.RecordFacts
	for _, p := range trees {
		for _, n := range p.Tree.State().Nodes {
			if tracking.BindsByProcess(n) {
				facts = append(facts, tracking.FactsOf(p.ID, n, false))
			}
		}
	}
	return tracking.Build(facts, m.Sightings(), m.TrackPS())
}

// TmuxServerNow is the tmux server the last poll saw, "" when not known.
func (m *State) TmuxServerNow() string {
	if s, ok := m.TmuxServer(); ok {
		return s
	}
	return ""
}

// OriginProject is the project a listed agent was started for, as this
// window's start journal or its marks say (the tracking origin table, rows 3
// and 4, read without its record: origin.go), "" when neither says.
func (m *State) OriginProject(listID string) string {
	for _, s := range m.agents.Sessions {
		if s.ID == listID {
			return m.whoIs(s).evidence
		}
	}
	return ""
}
