package agentsview

import (
	"maps"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const greetWait = 2 * time.Minute

type movesSeen struct {
	at      time.Time
	before  common.AgentSet
	servers map[string]serverSeen
	greeted map[string]time.Time
	closing map[string]bool
	kept    map[string]bool
}

type serverSeen struct {
	id     string
	others bool
}

type moveKind int

const (
	notMoved moveKind = iota
	movedIdle
	movedAnyway
)

func (m *State) keepWorking(prev, next common.AgentSet) {
	s := &m.notify.Moves
	kept := map[string]bool{}
	for id, now := range next {
		was, seen := prev[id]
		if !seen || now.State != stateStarting || was.State != claudecode.StateWorking {
			continue
		}
		if s.kept[id] || m.moveOf(now.Tmux) == movedIdle {
			now.State, kept[id] = was.State, true
			next[id] = now
		}
	}
	s.kept = kept
}

func (m *State) onlyReal(events []common.AgentEvent, msg ClaudePollMsg) []common.AgentEvent {
	s := &m.notify.Moves
	server, answered := msg.Tmux.Server, msg.Tmux.Ok && msg.Tmux.ServerRead
	greeted := m.greetings()
	own := m.ownTurns(greeted)
	died := map[string]bool{}
	for name, was := range s.servers {
		died[name] = answered && was.id != server && (was.others || m.othersOn(was.id) > 1)
	}
	var out []common.AgentEvent
	for _, ev := range events {
		_, screen := s.before[ev.Key]
		switch {
		case ev.Tmux == "":
		case ev.Kind == common.EventFinished && screen:
			if greeting := m.takeGreeting(ev.Tmux, greeted); greeting || own[ev.Tmux] || !ev.Ended.IsZero() && s.closing[ev.Tmux] {
				continue
			}
		case ev.Kind == common.EventEnded && died[ev.Tmux]:
			ev.Moved = true
		case ev.Kind == common.EventEnded || ev.Kind == common.EventFinished:
			switch move := m.moveOf(ev.Tmux); {
			case move == notMoved:
			case move == movedIdle && screen && !own[ev.Tmux] && s.before[ev.Key].State == claudecode.StateWorking:
				ev.Kind = common.EventFinished
			default:
				ev.Moved = true
			}
		}
		out = append(out, ev)
	}
	m.noteServers(msg, server, answered)
	s.at = msg.At
	return out
}

func (m *State) othersOn(server string) int {
	n := 0
	for _, s := range m.notify.Moves.servers {
		if s.id == server {
			n++
		}
	}
	return n
}

func (m *State) noteServers(msg ClaudePollMsg, server string, answered bool) {
	s := &m.notify.Moves
	was := s.servers
	s.servers = map[string]serverSeen{}
	for name, on := range was {
		if answered && on.id != server {
			s.servers[name] = on
		}
	}
	seen, _ := m.agentsSeen()
	for _, set := range []common.AgentSet{seen, m.notify.CodexPrev} {
		for _, a := range set {
			switch {
			case a.Tmux == "":
			case answered && server != "" && m.listedOn(a.Tmux, msg):
				s.servers[a.Tmux] = serverSeen{id: server, others: othersThan(a.Tmux, msg.Tmux.Live)}
			case was[a.Tmux].id != "":
				s.servers[a.Tmux] = was[a.Tmux]
			}
		}
	}
}

func (m *State) listedOn(session string, msg ClaudePollMsg) bool {
	return msg.Tmux.Live == nil || msg.Tmux.Live[session]
}

func othersThan(session string, live map[string]bool) bool {
	return len(live) > 1 || len(live) == 1 && !live[session]
}

func (m *State) ownTurns(greeted map[string]time.Time) map[string]bool {
	s := &m.notify.Moves
	was := s.closing
	s.closing = map[string]bool{}
	ws := m.host.Workspace()
	if ws == nil {
		return was
	}
	claims, _ := ws.CloseClaims(m.HistoryNow())
	for id, a := range m.notify.CodexPrev {
		_, claimed := workspace.FindCloseClaim(claims, a.Tmux, "")
		before, seen := s.before[id]
		switch {
		case claimed:
			s.closing[a.Tmux] = was[a.Tmux] || seen && before.State != claudecode.StateWorking
		case a.State == claudecode.StateWorking:
			s.closing[a.Tmux] = was[a.Tmux]
		}
		if at, ok := greeted[a.Tmux]; ok && a.State != claudecode.StateWorking && a.State != stateStarting && time.Since(at) > greetWait {
			m.takeGreeting(a.Tmux, greeted)
		}
	}
	return was
}

func (m *State) moveOf(session string) moveKind {
	if session == "" {
		return notMoved
	}
	project, n := m.recordInTmux(session)
	ws := m.host.Workspace()
	if ws != nil && ws.HasStartJournal() {
		stops, _ := ws.StopNotes()
		for _, e := range stops {
			if e.Session != session && (n == nil || e.Project != project || e.Node != n.ID) {
				continue
			}
			switch e.For {
			case workspace.StopForRestart, workspace.StopForClose:
				return movedIdle
			case workspace.StopForStop, workspace.StopForPause:
				return movedAnyway
			}
		}
		starts, _ := ws.StartNotes()
		for _, e := range starts {
			if !e.Taken && len(e.New) == 0 && (e.Session == session || n != nil && e.Project == project && e.Node == n.ID) {
				return movedIdle
			}
		}
	}
	if ws != nil {
		claims, _ := ws.CloseClaims(m.HistoryNow())
		if _, closing := workspace.FindCloseClaim(claims, session, ""); closing {
			return movedIdle
		}
	}
	switch {
	case n == nil:
	case n.Paused || n.StoppedByRestart:
		return movedAnyway
	case tracking.StartedAgainSince(n, m.notify.Moves.at):
		return movedIdle
	}
	return notMoved
}

func (m *State) recordInTmux(session string) (string, *tree.Node) {
	for _, p := range m.host.ProjectTrees() {
		for _, n := range ui.AllNodes(p.Tree) {
			if n.Type == tree.NodeAgent && n.Process.TmuxSession == session && tracking.Current(n) {
				return p.ID, n
			}
		}
	}
	return "", nil
}

func (m *State) greetings() map[string]time.Time {
	s, out := &m.notify.Moves, map[string]time.Time{}
	fresh := func(session string, at time.Time) bool {
		return session != "" && at.After(s.greeted[session]) && !m.notify.StartedAt.After(at.Add(greetWait))
	}
	for _, p := range m.host.ProjectTrees() {
		for _, n := range ui.AllNodes(p.Tree) {
			if n.Type != tree.NodeAgent || !tracking.Current(n) {
				continue
			}
			if at := tracking.GreetedAt(n); !at.IsZero() && fresh(n.Process.TmuxSession, at) {
				out[n.Process.TmuxSession] = at
			}
		}
	}
	for session, at := range m.starts.greetings() {
		if !fresh(session, at) {
			continue
		}
		if !out[session].Equal(at) {
			m.keepGreeting(session, at)
		}
		out[session] = at
	}
	return out
}

func (m *State) keepGreeting(session string, at time.Time) {
	project, n := m.recordInTmux(session)
	if n == nil {
		return
	}
	_ = m.host.InProject(project, func(t *tree.Manager, persist func()) {
		if r := t.Get(n.ID); r != nil && r.Process.TmuxSession == session {
			tracking.NoteGreeted(r, at)
			persist()
		}
	})
}

func (m *State) takeGreeting(session string, greeted map[string]time.Time) bool {
	at, ok := greeted[session]
	if !ok {
		return false
	}
	s := &m.notify.Moves
	if s.greeted == nil {
		s.greeted = map[string]time.Time{}
	}
	s.greeted[session] = at
	delete(greeted, session)
	return true
}

func (b *startBook) greets(session string, at time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.greeted == nil {
		b.greeted = map[string]time.Time{}
	}
	b.greeted[session] = time.UnixMilli(at.UnixMilli())
}

func (b *startBook) startsAgain(session string, greets bool) {
	if greets {
		b.greets(session, time.Now())
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.greeted, session)
}

func (b *startBook) greetings() map[string]time.Time {
	b.mu.Lock()
	defer b.mu.Unlock()
	return maps.Clone(b.greeted)
}
