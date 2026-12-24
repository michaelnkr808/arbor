package tmuxdesk

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestALateStartSaysWhatIsKnownOfIt(t *testing.T) {
	why := errors.New("no answer")
	runs, unsure := LateStart(why, "keen"), LateStart(why, "")
	for _, err := range []error{runs, unsure, fmt.Errorf("the agent did not start: %w", runs)} {
		if !StartUnsure(err) || !StartMayHaveRun(err) || StartedNothing(err) || !errors.Is(err, why) {
			t.Errorf("%v: unsure %v, may have run %v, started nothing %v", err, StartUnsure(err), StartMayHaveRun(err), StartedNothing(err))
		}
	}
	if s, ok := RunsIn(runs); !ok || s != "keen" {
		t.Errorf("runs in %q %v", s, ok)
	}
	if _, ok := RunsIn(unsure); ok || !strings.Contains(unsure.Error(), "can't tell whether it started") {
		t.Errorf("unsure: %v", unsure)
	}
	already := AlreadyRuns("keen-2", "Arbor started it")
	if s, ok := RunsIn(already); !ok || s != "keen-2" || StartUnsure(already) || !StartedNothing(already) {
		t.Errorf("already: %v", already)
	}
	if _, ok := RunsIn(why); ok || StartUnsure(why) || StartUnsure(nil) {
		t.Error("a plain error is a late start")
	}
}

func TestSendFirstMessageAsksRightBeforeItTypes(t *testing.T) {
	d, log := codexDesk(t, idleScreen)
	ctx := WithBeforePaste(context.Background(), func() error { return errors.New("the note could not be written") })
	if err := d.SendFirstMessage(ctx, "cx", "hello", 0); err == nil || !strings.Contains(err.Error(), "the note could not be written") {
		t.Errorf("err %v", err)
	}
	for _, c := range calls(t, log) {
		if c[0] == "send-keys" {
			t.Errorf("typed %q", c)
		}
	}
}
