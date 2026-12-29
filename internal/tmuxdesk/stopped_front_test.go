package tmuxdesk

import (
	"context"
	"errors"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestAProcessStoppedWhileItStartsAChildIsSeenAndABusyOneIsNot(t *testing.T) {
	for name, c := range map[string]struct {
		out  string
		want bool
	}{
		"its unstarted child is stopped": {"250 200 250 Dl+ muse --a b\n260 250 250 T+ muse --a b\n", true},
		"its helper is stopped":          {"250 200 250 Dl+ muse\n260 250 250 T+ python server.py\n", false},
		"another's child is stopped":     {"250 200 250 Dl+ muse\n260 240 250 T+ muse\n", false},
		"a child in another group":       {"250 200 250 Dl+ muse\n260 250 260 T muse\n", false},
		"a traced child":                 {"250 200 250 Dl+ muse\n260 250 250 t+ muse\n", false},
		"it goes on meanwhile":           {"250 200 250 Sl+ muse\n260 250 250 T+ muse\n", false},
		"nothing read":                   {"", false},
	} {
		if got := stoppedStartingChild(c.out, 250); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestAnAgentWhoseStateCannotBeReadIsNotTakenForStopped(t *testing.T) {
	native := namedSleep(t, "codex")
	k := programs.ByID(programs.IDCodex)
	f := newFoundShell(t)
	f.typed("exec '" + native + "' 300")
	f.find(k, "")
	target := Target{PaneID: f.pane, Session: "keen"}
	read, table := f.d.ReadJob, f.d.ReadProcessTable
	stopped := func(ctx context.Context, pid int) (Job, error) {
		job, err := read(ctx, pid)
		job.Stopped = true
		return job, err
	}
	for name, c := range map[string]struct {
		job   func(context.Context, int) (Job, error)
		table func(context.Context) (map[int]int, error)
		want  error
	}{
		"running":            {read, table, nil},
		"stopped":            {stopped, table, ErrStoppedInFront},
		"no state":           {func(context.Context, int) (Job, error) { return Job{Stopped: true}, errors.New("ps timed out") }, table, nil},
		"no process table":   {stopped, func(context.Context) (map[int]int, error) { return nil, errors.New("ps timed out") }, nil},
		"nothing to read it": {nil, table, nil},
	} {
		f.d.ReadJob, f.d.ReadProcessTable = c.job, c.table
		if err := f.d.checkTarget(context.Background(), target, k); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
