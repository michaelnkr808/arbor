package tmuxdesk

import (
	"context"
	"fmt"

	"github.com/michaelnkr808/arbor/internal/claudecode"
)

var ErrOtherInFront = fmt.Errorf("%w: the program in front there is not the one Arbor has on record", ErrNotAgent)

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
	case err != nil:
		return ErrProcessUnread
	case !front:
		return ErrOtherInFront
	}
	return nil
}
