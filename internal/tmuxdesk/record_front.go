package tmuxdesk

import (
	"context"
	"errors"
	"fmt"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
)

var ErrOtherInFront = fmt.Errorf("%w: the program in front there is not the one Arbor has on record", ErrNotAgent)

var ErrStoppedInFront = fmt.Errorf("%w: it is stopped and reads nothing until it is continued", ErrNotAgent)

func (d *Desk) readsKeys(ctx context.Context, t Target, k programs.Kind, pid int) (int, error) {
	if pid > 1 {
		if holds, stopped, err := d.holdsTerminal(ctx, pid, t.PaneID); err == nil && holds && stopped {
			return 0, ErrStoppedInFront
		}
	} else if d.ReadJob != nil && d.ReadArgv != nil && d.ReadProcessTable != nil {
		if own, err := d.PanePID(ctx, t.PaneID); err == nil {
			if at, _, err := d.agentAt(ctx, t.PaneID, own, k); err == nil && at.stopped {
				return 0, ErrStoppedInFront
			} else if err == nil {
				pid = at.pid
			}
		}
	}
	return pid, d.recordInFront(ctx, t)
}

func (d *Desk) recordInFront(ctx context.Context, t Target) error {
	if t.RecordPID <= 1 {
		return nil
	}
	own, err := d.PanePID(ctx, t.PaneID)
	if err != nil || own == t.RecordPID {
		return err
	}
	if d.ReadProcessTable == nil {
		return ErrProcessUnread
	}
	parents, err := d.ParentTable(ctx)
	if err != nil || len(parents) == 0 {
		return ErrProcessUnread
	}
	if _, runs := parents[t.RecordPID]; !runs {
		return nil
	}
	if t.RecordStart != "" {
		if d.ReadStart == nil {
			return ErrProcessUnread
		}
		start, err := d.ReadStart(t.RecordPID)
		if err != nil || start == "" {
			return ErrProcessUnread
		}
		if !claudecode.SameProcess(t.RecordPID, t.RecordStart, claudecode.FromTable(map[int]string{t.RecordPID: start})) {
			return nil
		}
	}
	if !HasAncestor(parents, t.RecordPID, map[int]bool{own: true}) {
		return ErrOtherInFront
	}
	front, err := d.frontIn(ctx, t.RecordPID, t.PaneID)
	switch {
	case errors.Is(err, ErrStoppedInFront):
		return err
	case err != nil:
		return ErrProcessUnread
	case !front:
		return ErrOtherInFront
	}
	return nil
}
