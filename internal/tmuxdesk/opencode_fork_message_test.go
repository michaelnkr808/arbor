package tmuxdesk

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/ui"
)

const (
	msgParent = "ses_0000000000000000000000000P"
	msgForkA  = "ses_000000000000000000000000AA"
	msgForkB  = "ses_000000000000000000000000BB"
	msgForkC  = "ses_000000000000000000000000CC"
	msgForkD  = "ses_000000000000000000000000DD"
	msgForkE  = "ses_000000000000000000000000EE"
	msgForkF  = "ses_000000000000000000000000FF"
)

func forkListRun(ids []string, deleteErr error) programRun {
	return func(ctx context.Context, dir, program string, args ...string) (string, error) {
		switch args[0] + " " + args[1] {
		case "session list":
			var items []string
			for _, id := range ids {
				items = append(items, fmt.Sprintf(`{"id":%q,"created":%d}`, id, time.Now().UnixMilli()))
			}
			return "[" + strings.Join(items, ",") + "]", nil
		case "session export":
			return fmt.Sprintf(`{"info":{"id":%q,"fork":{"sessionID":%q}}}`, args[3], msgParent), nil
		}
		return "", deleteErr
	}
}

func shownOnBottomLine(err error, width int) string {
	text := "Could not start the agent: " + common.ClaudeErrorText(err)
	return strings.Join(ui.WrapNote(text, width, 3), " ")
}

func TestTheLongestBranchFailureShowsEveryForkIdAndTheHint(t *testing.T) {
	long := errors.New(strings.Repeat("exit status 1: the model service refused the request ", 6))
	cases := map[string]struct {
		err  error
		ids  []string
		hint string
	}{
		"several forks": {
			err: lostFork(context.Background(), forkListRun([]string{msgForkA, msgForkB, msgForkC}, nil), "opencode", t.TempDir(), msgParent, time.Now().Add(-time.Minute), forkFailure(msgParent, "", long)),
			ids: []string{msgForkA, msgForkB, msgForkC}, hint: "opencode session list",
		},
		"four forks": {
			err: lostFork(context.Background(), forkListRun([]string{msgForkA, msgForkB, msgForkC, msgForkD}, nil), "opencode", t.TempDir(), msgParent, time.Now().Add(-time.Minute), forkFailure(msgParent, "", long)),
			ids: []string{msgForkA, msgForkB, msgForkC, "and 1 more"}, hint: "opencode session list",
		},
		"five forks": {
			err: lostFork(context.Background(), forkListRun([]string{msgForkA, msgForkB, msgForkC, msgForkD, msgForkE}, nil), "opencode", t.TempDir(), msgParent, time.Now().Add(-time.Minute), forkFailure(msgParent, "", long)),
			ids: []string{msgForkA, msgForkB, msgForkC, "and 2 more"}, hint: "opencode session list",
		},
		"six forks": {
			err: lostFork(context.Background(), forkListRun([]string{msgForkA, msgForkB, msgForkC, msgForkD, msgForkE, msgForkF}, nil), "opencode", t.TempDir(), msgParent, time.Now().Add(-time.Minute), forkFailure(msgParent, "", long)),
			ids: []string{msgForkA, msgForkB, msgForkC, "and 3 more"}, hint: "opencode session list",
		},
		"no fork left": {
			err:  lostFork(context.Background(), forkListRun(nil, nil), "opencode", t.TempDir(), msgParent, time.Now().Add(-time.Minute), forkFailure(msgParent, "", long)),
			hint: "opencode session list",
		},
		"one fork that stays": {
			err: lostFork(context.Background(), forkListRun([]string{msgForkA}, long), "opencode", t.TempDir(), msgParent, time.Now().Add(-time.Minute), forkFailure(msgParent, "", long)),
			ids: []string{msgForkA}, hint: "opencode session list",
		},
		"list unreadable": {
			err:  lostFork(context.Background(), func(context.Context, string, string, ...string) (string, error) { return "", long }, "opencode", t.TempDir(), msgParent, time.Now().Add(-time.Minute), forkFailure(msgParent, "", long)),
			hint: "opencode session list",
		},
	}
	for name, c := range cases {
		if c.err == nil {
			t.Fatalf("%s: no error", name)
		}
		for _, width := range []int{80, 120, 200} {
			shown := shownOnBottomLine(c.err, width)
			for _, want := range append([]string{c.hint}, c.ids...) {
				if !strings.Contains(shown, want) {
					t.Errorf("%s at %d columns: %q is missing from %q", name, width, want, shown)
				}
			}
		}
	}
}

func TestACopyThatCouldNotBeDeletedShowsItsIdAndTheHint(t *testing.T) {
	d := &Desk{runProgram: forkListRun(nil, errors.New(strings.Repeat("permission denied for the session store ", 8)))}
	o := StartOptions{Dir: t.TempDir(), SessionID: msgForkD, Fork: &ForkOptions{From: msgParent}}
	err := d.dropCopy(context.Background(), "opencode", o, errors.New(strings.Repeat("OpenCode would not start the copy ", 8)))
	for _, width := range []int{80, 200} {
		shown := shownOnBottomLine(err, width)
		for _, want := range []string{msgForkD, "opencode session list", "start failed: OpenCode would"} {
			if !strings.Contains(shown, want) {
				t.Errorf("%d columns: %q is missing from %q", width, want, shown)
			}
		}
	}
}
