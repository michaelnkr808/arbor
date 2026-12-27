package agentsview

import (
	"context"
	"slices"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func proveStarts(ctx context.Context, desk *tmuxdesk.Desk, ws *workspace.Workspace, records map[string][]codexRecord, codex *CodexResult) {
	if desk == nil || ws == nil {
		return
	}
	for i := range codex.Panes {
		p := &codex.Panes[i]
		report := desk.ReportGiven(programs.ByRuntime(p.Runtime), p.line)
		if report == "" || p.PanePID <= 1 || p.PaneStart == "" || !ws.HasTurnReport(report) ||
			slices.ContainsFunc(records[p.Name], func(r codexRecord) bool { return r.reportAs == report }) {
			continue
		}
		if desk.StartedPane(ctx, p.PaneID, p.PanePID) {
			p.report = report
		}
	}
}

func (m *State) provenByKey(e *TreeEntry, k programs.Kind, pane CodexPane) {
	if pane.report == "" || m.starts.waits[e.TmuxName] || !m.nameLeft(e.Key, pane.PanePID) ||
		m.recordHolds(tmuxdesk.MarkedPane{Pane: pane.PaneID, PID: pane.PanePID}) {
		return
	}
	with := k.LaunchedWith(pane.line)
	e.StartedHere, e.StartedPane, e.StartedPID, e.StartedStart = true, pane.PaneID, pane.PanePID, pane.PaneStart
	e.StartedModel, e.StartedEffort, e.StartedSkip, e.StartedDir = with.Model, with.Effort, with.Skip, pane.Path
	e.StartedReport = tmuxdesk.Report{Name: pane.report}
}

func (m *State) nameLeft(key string, pid int) bool {
	left := false
	for _, t := range m.host.ProjectTrees() {
		for _, n := range t.Tree.State().Nodes {
			if n.Type != tree.NodeAgent || !n.Kept || tracking.RecordKey(n) != key {
				continue
			}
			if n.Paused || n.StoppedByRestart {
				return false
			}
			left = left || n.Process.TmuxPID > 1 && n.Process.TmuxPID != pid
		}
	}
	return left
}
