package agentsview

import (
	"slices"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tracking"
)

func tagSkip(row *Row, skips bool) {
	if skips {
		row.Tag = "skip"
	}
}

func (m *State) sessionSkips(f whoFacts, w who, s claudecode.Session) bool {
	if f.all != nil {
		f = *f.all
		w = m.whoOf(f, s)
	}
	switch {
	case w.record != nil && w.record.Process.ProcByHand:
		return false
	case w.journal != "":
		return m.agents.Started[w.journal].Skip
	case w.record != nil && f.ix.Replaced(s.ID):
		return w.record.SkipPermissions && tracking.LiveClaim(w.record)
	case w.record != nil:
		return tracking.RunsWithSkip(w.record, f.ix.Proc(s.ID), "")
	}
	if w.marks != nil {
		return w.marks.Launch.Skip
	}
	return w.adopted == nil && m.paneUntold(programs.ByID(programs.IDClaudeCode), m.tmuxNameOf(s.ID)) && m.StartedWithSkip(m.tmuxNameOf(s.ID))
}

func (m *State) paneUntold(k programs.Kind, name string) bool {
	st, ok := m.agents.Started[name]
	return ok && st.Pane == "" && !st.Ended && programs.ByProgram(st.Program).ID == k.ID
}

func (m *State) paneSkips(k programs.Kind, p CodexPane) bool {
	first := tracking.Proc{PID: p.PanePID, Start: p.PaneStart}
	if first.PID <= 1 {
		first = tracking.Proc{PID: p.proc}
	}
	flag := k.Launch().SkipFlag
	if flag == "" || p.byHand || len(p.line) > 0 && !slices.Contains(p.line, flag) {
		return false
	}
	if m.paneUntold(k, p.Name) {
		return m.StartedWithSkip(p.Name)
	}
	if p.PaneID == "" || first.PID <= 1 {
		return false
	}
	if st, ok := m.startIn(k, p); ok && st.PID == first.PID {
		return st.Skip
	}
	for _, n := range recordsAt(m.everyTree(), p.PaneID, first.PID) {
		if programs.ByRuntime(n.AgentRuntime).ID == k.ID && tracking.RunsWithSkip(n, first, m.TmuxServerNow()) {
			return true
		}
	}
	return false
}

func (m *State) startIn(k programs.Kind, p CodexPane) (StartedAgent, bool) {
	st, ok := m.agents.Started[p.Name]
	return st, ok && !st.Ended && st.Pane != "" && st.Pane == p.PaneID && programs.ByProgram(st.Program).ID == k.ID
}

type everyTreeHost interface{ EveryTree() []ProjectTree }

func (m *State) everyTree() []ProjectTree {
	if h, ok := m.host.(everyTreeHost); ok {
		if trees := h.EveryTree(); trees != nil {
			return trees
		}
	}
	if m.host == nil {
		return nil
	}
	return m.host.ProjectTrees()
}
