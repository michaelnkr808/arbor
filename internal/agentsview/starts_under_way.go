package agentsview

import (
	"slices"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type paneProcess struct {
	pane string
	pid  int
}

type recordedAgent struct {
	paneProcess
	program string
}

func recordedOf(n *tree.Node) recordedAgent {
	return recordedAgent{paneProcess{n.Process.TmuxPane, n.Process.TmuxPID}, programs.ByRuntime(n.AgentRuntime).ID}
}

func listedAgent(p CodexPane) recordedAgent {
	return recordedAgent{paneProcess{p.PaneID, p.proc}, programs.ByRuntime(p.Runtime).ID}
}

func (a recordedAgent) known() bool { return a.pane != "" && a.pid > 1 }

type startsAgain struct {
	sessions map[string]bool
	starting map[string]bool
	panes    map[string]bool
	made     map[string]string
	asks     map[string]Row
	stopped  map[recordedAgent]bool
	ran      map[paneProcess]bool
	unseen   map[string]bool
	replaced map[recordedAgent]bool
}

func (s startsAgain) standsForPane(p CodexPane) bool {
	return p.PaneID != "" && (s.panes[p.PaneID] || s.stopped[listedAgent(p)] || s.replaced[listedAgent(p)])
}

func (s startsAgain) withUnseen(p ProjectTree, rows []Row) []Row {
	for _, n := range ui.AllNodes(p.Tree) {
		if key := NodeRowKey(p.ID, n.ID); s.unseen[key] {
			rows = slices.DeleteFunc(rows, func(r Row) bool { return r.Key == key })
			rows = append(rows, recordRow(p, n, StartingState))
		}
	}
	return rows
}

func (s startsAgain) hear(pane string, held Row) {
	if key := s.made[pane]; key != "" && held.NeedsYou() {
		s.asks[key] = held
	}
}

func (s startsAgain) drawOn(row *Row) {
	if !s.starting[row.Key] {
		return
	}
	row.State, row.Dim, row.StartsAgain = StartingState, false, true
	held, asks := s.asks[row.Key]
	if !asks {
		return
	}
	row.State, row.Warn, row.Rank, row.Asks, row.AtLimit, row.standsFor = held.State, held.Warn, held.Rank, held.Asks, held.AtLimit, &held
	if held.Session != nil && held.Session.Reason != held.State {
		row.Asks = held.Session.Reason
	}
}

func (r Row) running() Row {
	if r.standsFor != nil {
		return *r.standsFor
	}
	return r
}

func (s startsAgain) standsForStart(st StartedAgent) bool {
	return st.Pane != "" && (s.panes[st.Pane] || st.PID > 1 && s.ran[paneProcess{st.Pane, st.PID}])
}

func (m *State) startsUnderWay() startsAgain {
	s := startsAgain{sessions: map[string]bool{}, starting: map[string]bool{}, panes: map[string]bool{}, made: map[string]string{}, asks: map[string]Row{},
		stopped: map[recordedAgent]bool{}, ran: map[paneProcess]bool{}, unseen: map[string]bool{}, replaced: map[recordedAgent]bool{}}
	if m.host == nil {
		return s
	}
	ws := m.host.Workspace()
	for _, p := range m.host.ProjectTrees() {
		made := m.panesOfStarts(p)
		for _, n := range ui.AllNodes(p.Tree) {
			if n.Type != tree.NodeAgent {
				continue
			}
			key := NodeRowKey(p.ID, n.ID)
			if m.startUnseen(n) {
				s.starting[key], s.unseen[key] = true, true
				if was, ran := m.starts.before[key]; ran {
					s.replaced[was] = true
				}
				continue
			}
			if !n.Paused && !n.AwaitsRestore() {
				continue
			}
			stopping := m.starts.stopping[key] > 1 && m.starts.stopping[key] == tracking.ProcessOf(n).PID
			if was := recordedOf(n); was.known() {
				s.ran[was.paneProcess] = true
				if n.Process.ReplacedPID > 1 || stopping {
					s.stopped[was] = true
				}
			}
			sessions, panes := m.sessionsOfStart(n, made[n.ID]), m.panesOfStart(n, made[n.ID], stopping)
			if ws == nil || len(sessions)+len(panes) == 0 || !ws.RestoreClaimed(tracking.StartClaimKey(n, p.ID)) {
				continue
			}
			for _, id := range sessions {
				s.sessions[id] = true
			}
			for _, pane := range panes {
				s.panes[pane] = true
			}
			for pane := range made[n.ID] {
				s.made[pane] = key
			}
			s.starting[key] = true
		}
	}
	return s
}

func (m *State) startUnseen(n *tree.Node) bool {
	shows := m.readOnly || programs.ByRuntime(n.AgentRuntime).RecordShowsStart()
	if n.Outside || !tracking.LiveClaim(n) || !shows || !tracking.WrittenAfter(n, m.agents.panesAt) {
		return false
	}
	now := recordedOf(n)
	return now.known() && len(m.sessionsOfStart(n, map[string]bool{now.pane: true})) == 0 && !slices.ContainsFunc(slices.Concat(m.agents.CodexPanes, m.agents.OpenCodePanes, m.agents.BasicPanes), func(p CodexPane) bool {
		return p.PaneID == now.pane && (p.proc <= 1 || p.proc == now.pid)
	})
}

func (m *State) sessionsOfStart(n *tree.Node, made map[string]bool) []string {
	var own []string
	for _, s := range m.agents.Sessions {
		sameConv := n.ResumeID != "" && s.SessionID == n.ResumeID
		otherConv := n.ResumeID != "" && s.SessionID != "" && s.SessionID != n.ResumeID
		if sameConv || made[m.agents.TmuxPanes[s.ID]] || !otherConv && n.Process.TmuxSession != "" && m.tmuxNameOf(s.ID) == n.Process.TmuxSession {
			own = append(own, s.ID)
		}
	}
	return own
}

func (m *State) panesOfStart(n *tree.Node, made map[string]bool, stopping bool) []string {
	var own []string
	for pane := range made {
		own = append(own, pane)
	}
	if was := recordedOf(n); was.known() && (stopping || m.starts.recorded[was]) {
		own = append(own, was.pane)
	}
	return own
}

func (m *State) eachRecorded(do func(project, key string, n *tree.Node, a recordedAgent)) {
	if m.host == nil {
		return
	}
	for _, p := range m.host.ProjectTrees() {
		for _, n := range ui.AllNodes(p.Tree) {
			if a := recordedOf(n); n.Type == tree.NodeAgent && a.known() {
				do(p.ID, NodeRowKey(p.ID, n.ID), n, a)
			}
		}
	}
}

func (m *State) expectRecorded() {
	before := map[string]recordedAgent{}
	m.eachRecorded(func(_, key string, n *tree.Node, a recordedAgent) {
		if was, seen := m.starts.before[key]; seen {
			before[key] = was
		} else if tracking.LiveClaim(n) {
			before[key] = a
		}
	})
	m.starts.before = before
}

func (m *State) followRecorded() {
	listed := map[recordedAgent]bool{}
	for _, p := range slices.Concat(m.agents.CodexPanes, m.agents.OpenCodePanes, m.agents.BasicPanes) {
		if a := listedAgent(p); a.known() {
			listed[a] = true
		}
	}
	recorded, before := map[recordedAgent]bool{}, map[string]recordedAgent{}
	if m.host == nil {
		return
	}
	ws := m.host.Workspace()
	m.eachRecorded(func(project, key string, n *tree.Node, a recordedAgent) {
		if was := m.starts.before[key]; listed[was] {
			before[key] = was
		}
		if listed[a] && (tracking.LiveClaim(n) || m.starts.recorded[a] && ws != nil && ws.RestoreClaimed(tracking.StartClaimKey(n, project))) {
			before[key], recorded[a] = a, true
		}
	})
	m.starts.recorded, m.starts.before = recorded, before
}

func (m *State) panesOfStarts(p ProjectTree) map[string]map[string]bool {
	var made map[string]map[string]bool
	for pane, note := range m.starts.running {
		if note.Project != p.ID || len(note.New) > 0 {
			continue
		}
		n := m.recordOfStart(p.Tree, note)
		if n == nil {
			continue
		}
		if made == nil {
			made = map[string]map[string]bool{}
		}
		if made[n.ID] == nil {
			made[n.ID] = map[string]bool{}
		}
		made[n.ID][pane] = true
	}
	return made
}

func (b *startBook) see(look startsLook) {
	if !look.read {
		return
	}
	b.running = map[string]workspace.StartNote{}
	for _, n := range look.notes {
		if p, runs := look.panes.Panes[n.Token]; runs {
			b.running[p.Pane] = n
		}
	}
}
