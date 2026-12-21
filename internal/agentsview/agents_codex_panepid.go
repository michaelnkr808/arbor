package agentsview

import (
	"context"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func listedPanePIDs(ctx context.Context, desk *tmuxdesk.Desk, ps claudecode.ProcStartFunc, codex *CodexResult) {
	if !codex.Ok || len(codex.Panes) == 0 || desk == nil || !desk.Available() {
		return
	}
	owners, err := desk.PaneOwnerInfo(ctx)
	if err != nil {
		return
	}
	byPane := map[string]int{}
	for pid, o := range owners {
		if pid > 1 && o.PaneID != "" {
			byPane[o.PaneID] = pid
		}
	}
	var pids []int
	for i := range codex.Panes {
		if pid := byPane[codex.Panes[i].PaneID]; pid > 1 {
			codex.Panes[i].PanePID = pid
			pids = append(pids, pid)
		}
	}
	if len(pids) == 0 {
		return
	}
	starts, asked := processStarts(ps, pids)
	for i := range codex.Panes {
		pid := codex.Panes[i].PanePID
		if pid <= 1 {
			continue
		}
		if asked != nil {
			codex.Panes[i].PaneStart = starts[pid]
		}
		if desk.ReadArgv != nil {
			if argv, err := desk.ReadArgv(pid); err == nil && len(argv) > 0 {
				codex.Panes[i].PaneArgv = argv
			}
		}
	}
}
