package tmuxdesk

import (
	"context"
	"errors"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

const listedStart = "Thu Dec 10 17:00:00 2026"

func startsOf(starts map[int]string) func(int) (string, error) {
	return func(pid int) (string, error) {
		if s, ok := starts[pid]; ok {
			return s, nil
		}
		return "", errors.New("no such process")
	}
}

func TestATargetWhosePidStartedAtAnotherTimeIsRefused(t *testing.T) {
	fg := Job{PGID: 250, TPGID: 250, TTY: "ttys009"}
	for name, c := range map[string]struct {
		starts map[int]string
		start  string
		want   error
	}{
		"same start":           {map[int]string{201: listedStart}, listedStart, nil},
		"same start, spaced":   {map[int]string{201: listedStart}, "Thu Dec 10  17:00:00 2026", nil},
		"pid reused later":     {map[int]string{201: "Thu Dec 10 17:05:00 2026"}, listedStart, ErrNotAgent},
		"start unreadable":     {map[int]string{}, listedStart, ErrProcessUnread},
		"no start on the card": {map[int]string{201: "Thu Dec 10 17:05:00 2026"}, "", nil},
	} {
		t.Run(name, func(t *testing.T) {
			for _, wrapped := range []bool{false, true} {
				sc := wrapScene(t, fg, nil)
				if !wrapped {
					sc = newScene(t)
					sc.start(sc.arbor)
				}
				sc.d.ReadStart = startsOf(c.starts)
				tg := sc.claudeTarget()
				tg.Start = c.start
				err := sc.d.checkTarget(context.Background(), tg, programs.ByProgram(ProgramClaude))
				if c.want == nil && err != nil || c.want != nil && !errors.Is(err, c.want) {
					t.Errorf("wrapped=%v: err = %v, want %v", wrapped, err, c.want)
				}
			}
		})
	}
}

func TestATargetWithAStartIsRefusedWhenNoStartCanBeRead(t *testing.T) {
	sc := wrapScene(t, Job{PGID: 250, TPGID: 250, TTY: "ttys009"}, nil)
	sc.d.ReadStart = nil
	tg := sc.claudeTarget()
	tg.Start = listedStart
	if err := sc.d.checkTarget(context.Background(), tg, programs.ByProgram(ProgramClaude)); !errors.Is(err, ErrProcessUnread) {
		t.Errorf("err = %v, want ErrProcessUnread", err)
	}
}

func TestAReplyToAReusedPidTypesNothing(t *testing.T) {
	sc := wrapScene(t, Job{PGID: 250, TPGID: 250, TTY: "ttys009"}, nil)
	sc.d.ReadStart = startsOf(map[int]string{201: "Thu Dec 10 17:05:00 2026"})
	sc.d.EnterDelay = 0
	tg := sc.claudeTarget()
	tg.Start = listedStart
	if _, err := sc.d.Reply(context.Background(), tg, ProgramClaude, "hello"); !errors.Is(err, ErrNotAgent) {
		t.Fatalf("Reply err = %v, want ErrNotAgent", err)
	}
	if sc.srv.ranAny("send-keys") || sc.srv.ranAny("paste-buffer") {
		t.Fatal("something was typed into a pane whose pid now names another process")
	}
}
