package agentsview

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
)

const startSlack = 2 * time.Second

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
	shells := map[int][]string{}
	for i := range codex.Panes {
		p := &codex.Panes[i]
		pid := byPane[p.PaneID]
		if pid <= 1 {
			continue
		}
		p.PanePID = pid
		pids = append(pids, pid)
		if desk.ReadArgv == nil {
			continue
		}
		if argv, err := desk.ReadArgv(pid); err == nil && len(argv) > 0 {
			p.PaneArgv = argv
			if !codexRuns(argv) {
				shells[pid] = argv
			}
		}
	}
	if len(pids) == 0 {
		return
	}
	below := programBelow(ctx, desk, codexKind(), shells)
	runs := map[int]codexProcess{}
	for i := range codex.Panes {
		p := &codex.Panes[i]
		c, ok := below[p.PanePID]
		if !ok && codexRuns(p.PaneArgv) {
			c, ok = codexProcess{pid: p.PanePID, argv: p.PaneArgv}, true
		}
		if !ok {
			continue
		}
		runs[i] = c
		pids = append(pids, c.pid)
		p.line, p.runs = c.argv, c.pid
		p.resumed, p.resumes = codexKind().ResumeLine(c.argv)
		if p.resumed = strings.Trim(p.resumed, "\"';"); !codexcli.ThreadIDShaped(p.resumed) {
			p.resumed = ""
		}
	}
	starts, asked := processStarts(ps, pids)
	if asked == nil {
		return
	}
	for i := range codex.Panes {
		p := &codex.Panes[i]
		if p.PanePID <= 1 {
			continue
		}
		p.PaneStart = starts[p.PanePID]
		if c, ok := runs[i]; ok {
			p.began = tracking.ParseStart(starts[c.pid])
		}
	}
}

type codexProcess struct {
	pid  int
	argv []string
}

func codexKind() programs.Kind { return programs.ByID(programs.IDCodex) }

func codexRuns(argv []string) bool {
	runs, _ := codexKind().RunBy(argv)
	return runs
}

func programBelow(ctx context.Context, desk *tmuxdesk.Desk, k programs.Kind, shells map[int][]string) map[int]codexProcess {
	if len(shells) == 0 || desk.ReadForeground == nil {
		return nil
	}
	foreground, err := desk.ReadForeground(ctx, slices.Sorted(maps.Keys(shells)))
	if err != nil {
		return nil
	}
	out := map[int]codexProcess{}
	for shell, line := range shells {
		pid := foreground[shell]
		if pid <= 1 {
			continue
		}
		if pid == shell {
			out[shell] = codexProcess{pid: shell, argv: strings.Fields(strings.Join(line, " "))}
			continue
		}
		if argv, err := desk.ReadArgv(pid); err == nil {
			if runs, _ := k.RunBy(argv); runs {
				out[shell] = codexProcess{pid: pid, argv: argv}
			}
		}
	}
	return out
}

func (p CodexPane) resumedByHand(records []codexRecord) bool {
	return p.resumes && !slices.ContainsFunc(records, func(r codexRecord) bool {
		if p.resumed != "" && r.conv == p.resumed {
			return true
		}
		return r.reportAs != "" && slices.ContainsFunc(p.line, func(w string) bool { return strings.Contains(w, r.reportAs) })
	})
}

func (p CodexPane) resumedID(home string) string {
	if p.resumed == "" || p.began.IsZero() || !codexcli.Kept(home, p.resumed, p.Path) {
		return ""
	}
	for _, t := range codexcli.BeganKept(home, p.began.Add(-startSlack)) {
		if t.ID != p.resumed && t.AgentIn(p.Path) {
			return ""
		}
	}
	return p.resumed
}

func (p CodexPane) conversationSince() time.Time {
	if !p.began.IsZero() {
		return p.began.Add(-startSlack)
	}
	if pane := tracking.ParseStart(p.PaneStart); !pane.IsZero() && pane.Before(p.Created) {
		return pane.Add(-startSlack)
	}
	return p.Created
}
