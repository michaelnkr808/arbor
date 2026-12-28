package tmuxdesk

import (
	"context"
	"errors"
	"fmt"

	"github.com/michaelnkr808/arbor/internal/claudecode"
)

var ErrOtherInFront = fmt.Errorf("%w: the program in front there is not the one Arbor has on record", ErrNotAgent)

var ErrStoppedInFront = fmt.Errorf("%w: it is stopped and reads nothing until it is continued", ErrNotAgent)

func (d *Desk) recordInFront(ctx context.Context, t Target) error {
	if t.RecordPID <= 1 {
		return nil
	}
	own, err := d.PanePID(ctx, t.PaneID)
	if err != nil {
		return err
	}
	if own == t.RecordPID {
		if d.ReadJob != nil {
			if job, err := d.ReadJob(ctx, own); err == nil && job.Stopped {
				return ErrStoppedInFront
			}
		}
		return nil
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
