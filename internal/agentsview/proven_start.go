package agentsview

import (
	"context"
	"slices"

	"github.com/michaelnkr808/arbor/internal/claudecode"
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
		p.report = desk.ReportGiven(programs.ByRuntime(p.Runtime), p.line)
		if p.report == "" || p.PanePID <= 1 || p.PaneStart == "" || !ws.HasTurnReport(p.report) ||
			slices.ContainsFunc(records[p.Name], func(r codexRecord) bool { return r.reportAs == p.report }) {
			continue
		}
		p.proven = desk.StartedPane(ctx, p.PaneID, p.PanePID)
	}
}

func (m *State) provenByKey(e *TreeEntry, k programs.Kind, pane CodexPane) {
	if !pane.proven || m.starts.waits[e.TmuxName] || m.recordHolds(tmuxdesk.MarkedPane{Pane: pane.PaneID, PID: pane.PanePID}) {
		return
	}
	with := k.LaunchedWith(pane.line)
	e.Proven = tracking.ProvenStart{Pane: tracking.Pane{Session: e.TmuxName, ID: pane.PaneID, First: tracking.Proc{PID: pane.PanePID, Start: pane.PaneStart}},
		Model: with.Model, Effort: with.Effort, Skip: with.Skip, Dir: pane.Path, Report: pane.report}
}

func (m *State) ReportsGiven() (names map[string]bool, known bool) {
	names = map[string]bool{}
	if m.desk == nil || m.agents.PanesUnread {
		return names, false
	}
	for _, p := range m.agents.CodexPanes {
		if len(p.line) == 0 {
			return names, false
		}
		names[p.report] = true
	}
	return names, true
}

type leftRecord struct {
	conv string
	pid  int
}

func (m *State) leftRecords() map[string][]leftRecord {
	out := map[string][]leftRecord{}
	for _, t := range m.host.ProjectTrees() {
		for _, n := range t.Tree.State().Nodes {
			if n.Type != tree.NodeAgent || !n.Kept || n.Outside || n.Paused || n.StoppedByRestart || n.EndedByYou || n.Status == tree.StatusFolded ||
				n.ResumeID == "" || n.Process.TmuxPID <= 1 {
				continue
			}
			if tracking.BindsByProcess(n) {
				continue
			}
			key := tracking.RecordKey(n)
			out[key] = append(out[key], leftRecord{conv: n.ResumeID, pid: n.Process.TmuxPID})
		}
	}
	return out
}

func proveResumed(ctx context.Context, desk *tmuxdesk.Desk, ps claudecode.ProcStartFunc, records map[string][]leftRecord, lists ...[]CodexPane) {
	if desk == nil || desk.ReadArgv == nil || len(records) == 0 {
		return
	}
	var own []*CodexPane
	for _, panes := range lists {
		for i := range panes {
			p := &panes[i]
			k := programs.ByRuntime(p.Runtime)
			left := records[k.RowKey(p.Name)]
			if p.proc <= 1 || len(left) == 0 || slices.ContainsFunc(left, func(r leftRecord) bool { return r.pid == p.proc }) {
				continue
			}
			runs := codexProcess{argv: p.line}
			if len(runs.argv) == 0 {
				runs = runningIn(ctx, desk, k, p.proc)
			}
			for _, r := range left {
				if k.Resumes(runs.argv, r.conv) {
					p.runsConv = r.conv
				}
			}
			if p.runsConv != "" && runs.pid == p.proc && p.PanePID <= 1 {
				p.PanePID, p.PaneArgv = p.proc, runs.argv
				own = append(own, p)
			}
		}
	}
	if len(own) == 0 {
		return
	}
	pids := make([]int, len(own))
	for i, p := range own {
		pids[i] = p.proc
	}
	starts, _ := processStarts(ps, pids)
	for _, p := range own {
		p.PaneStart = starts[p.proc]
	}
}

func runningIn(ctx context.Context, desk *tmuxdesk.Desk, k programs.Kind, pid int) codexProcess {
	argv, err := desk.ReadArgv(pid)
	if err != nil || len(argv) == 0 {
		return codexProcess{}
	}
	if runs, _ := k.RunBy(argv); runs {
		return codexProcess{pid: pid, argv: argv}
	}
	return programBelow(ctx, desk, k, map[int][]string{pid: argv})[pid]
}
