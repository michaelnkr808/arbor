package agentsview

import (
	"slices"

	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type paneProcess struct {
	pane string
	pid  int
}

type startsAgain struct {
	sessions map[string]bool
	starting map[string]bool
	panes    map[string]bool
	stopped  map[paneProcess]bool
	ran      map[paneProcess]bool
}

func (s startsAgain) standsForPane(p CodexPane) bool {
	return p.PaneID != "" && (s.panes[p.PaneID] || p.proc > 1 && s.stopped[paneProcess{p.PaneID, p.proc}])
}

func (s startsAgain) standsForStart(st StartedAgent) bool {
	return st.Pane != "" && (s.panes[st.Pane] || st.PID > 1 && s.ran[paneProcess{st.Pane, st.PID}])
}

func (m *State) startsUnderWay() startsAgain {
	s := startsAgain{sessions: map[string]bool{}, starting: map[string]bool{}, panes: map[string]bool{}, stopped: map[paneProcess]bool{}, ran: map[paneProcess]bool{}}
	if m.host == nil {
		return s
	}
	ws := m.host.Workspace()
	for _, p := range m.host.ProjectTrees() {
		made := m.panesOfStarts(p)
		for _, n := range ui.AllNodes(p.Tree) {
			if n.Type != tree.NodeAgent || !n.Paused && !n.AwaitsRestore() {
				continue
			}
			if n.Process.TmuxPane != "" && n.Process.TmuxPID > 1 {
				was := paneProcess{n.Process.TmuxPane, n.Process.TmuxPID}
				s.ran[was] = true
				if n.Process.ReplacedPID > 1 {
					s.stopped[was] = true
				}
			}
			sessions, panes := m.sessionsOfStart(n, made[n.ID]), m.panesOfStart(n, made[n.ID])
			if ws == nil || len(sessions)+len(panes) == 0 || !ws.RestoreClaimed(tracking.StartClaimKey(n, p.ID)) {
				continue
			}
			for _, id := range sessions {
				s.sessions[id] = true
			}
			for _, pane := range panes {
				s.panes[pane] = true
			}
			s.starting[NodeRowKey(p.ID, n.ID)] = true
		}
	}
	return s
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

func (m *State) panesOfStart(n *tree.Node, made map[string]bool) []string {
	var own []string
	for pane := range made {
		own = append(own, pane)
	}
	for _, p := range slices.Concat(m.agents.CodexPanes, m.agents.OpenCodePanes, m.agents.BasicPanes) {
		if p.PaneID != "" && p.proc > 1 && p.PaneID == n.Process.TmuxPane && p.proc == n.Process.TmuxPID {
			own = append(own, p.PaneID)
		}
	}
	return own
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
