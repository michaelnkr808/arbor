package tmuxdesk

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAStartThatTmuxDoesNotAnswerInTimeMayHaveRun(t *testing.T) {
	d, _ := fakeDesk(t, false)
	t.Setenv("FAKE_TMUX_SLOW_NEW", "5")
	d.StartTimeout = 300 * time.Millisecond
	_, err := d.StartRecorded(context.Background(), StartOptions{Name: "slow", Dir: t.TempDir()})
	if err == nil || !StartMayHaveRun(err) {
		t.Fatalf("err %v may have run %v", err, StartMayHaveRun(err))
	}
}

func TestAStartTmuxRefusedDidNotRun(t *testing.T) {
	d, _ := fakeDesk(t, false)
	t.Setenv("FAKE_TMUX_FAIL", "duplicate session: x")
	_, err := d.StartRecorded(context.Background(), StartOptions{Name: "x", Dir: t.TempDir()})
	if err == nil || StartMayHaveRun(err) {
		t.Fatalf("err %v may have run %v", err, StartMayHaveRun(err))
	}
	if StartMayHaveRun(errors.New("tmux new-session timed out")) || StartMayHaveRun(&Error{Op: "has-session", TimedOut: true}) {
		t.Error("an error the start call did not mark counts")
	}
	if StartMayHaveRun(uncertainStart(&Error{Op: "new-session", Cause: &os.PathError{Op: "fork/exec", Path: "/nope/tmux", Err: os.ErrNotExist}})) {
		t.Error("a tmux that is not there ran nothing")
	}
	if u := uncertainStart(&Error{Op: "new-session", TimedOut: true}); !StartMayHaveRun(u) || !strings.Contains(u.Error(), "timed out") {
		t.Errorf("a timed-out start: %v", u)
	}
}
