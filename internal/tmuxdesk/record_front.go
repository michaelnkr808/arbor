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
	holds, err := d.PaneHolds(ctx, t.PaneID, t.RecordPID)
	if err != nil {
		return err
	}
	if holds && t.RecordStart != "" && d.ReadStart != nil {
		got, err := d.ReadStart(t.RecordPID)
		if err != nil {
			return ErrProcessUnread
		}
		holds = claudecode.SameProcess(t.RecordPID, t.RecordStart, claudecode.FromTable(map[int]string{t.RecordPID: got}))
	}
	if !holds || !d.foregroundIn(ctx, t.RecordPID, t.PaneID) {
		return ErrOtherInFront
	}
	return nil
}
