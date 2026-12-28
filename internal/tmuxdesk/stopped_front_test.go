package tmuxdesk

import (
	"context"
	"errors"
	"testing"
)

func TestAStoppedChildOfTheSameGroupIsSeen(t *testing.T) {
	for out, want := range map[string]bool{
		"Dl+    250\nT+     250\n": true,
		"Dl+    250\nS+     250\n": false,
		"Dl+    250\nT      260\n": false,
		"Dl+    250\nt+     250\n": false,
		"":                         false,
	} {
		if got := groupHasStopped(out, 250); got != want {
			t.Errorf("groupHasStopped(%q) = %v", out, got)
		}
	}
}

func TestAStoppedProgramThatIsThePanesOwnProcessIsNotInFront(t *testing.T) {
	f := newFoundShell(t)
	target := Target{PaneID: f.pane, Session: "keen", RecordPID: f.pid}
	if err := f.d.recordInFront(context.Background(), target); err != nil {
		t.Fatalf("running: %v", err)
	}
	read := f.d.ReadJob
	f.d.ReadJob = func(ctx context.Context, pid int) (Job, error) {
		job, err := read(ctx, pid)
		job.Stopped = true
		return job, err
	}
	if err := f.d.recordInFront(context.Background(), target); !errors.Is(err, ErrStoppedInFront) {
		t.Fatalf("stopped: %v", err)
	}
}
