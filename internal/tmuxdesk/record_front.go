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
	at, err := d.readerNow(ctx, t, k, pid)
	return at.pid, err
}

func (d *Desk) readerNow(ctx context.Context, t Target, k programs.Kind, pid int) (readingAgent, error) {
	at := readingAgent{pid: pid}
	if pid > 1 {
		if holds, stopped, err := d.holdsTerminal(ctx, pid, t.PaneID); err == nil && holds && stopped {
			return readingAgent{}, ErrStoppedInFront
		}
	} else if at = d.readerIn(ctx, t.PaneID, k); at.stopped {
		return readingAgent{}, ErrStoppedInFront
	}
	return at, d.recordInFront(ctx, t)
}

func (d *Desk) readerIn(ctx context.Context, pane string, k programs.Kind) readingAgent {
	if d.ReadJob == nil || d.ReadArgv == nil || d.ReadProcessTable == nil {
		return readingAgent{}
	}
	own, err := d.PanePID(ctx, pane)
	if err != nil {
		return readingAgent{unread: !PaneGone(err) && !errors.Is(err, errNoPaneProcess)}
	}
	at, _, err := d.agentAt(ctx, pane, own, k)
	if err != nil {
		return readingAgent{unread: true}
	}
	return at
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
