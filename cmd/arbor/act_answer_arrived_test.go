package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

type failingAnswer struct {
	*fakeActOps
	err error
}

func (f failingAnswer) Answer(context.Context, tmuxdesk.Target, tmuxdesk.Prompt, int) (string, error) {
	return "", f.err
}

func TestActSaysWhetherAnAnswerThatFailedMayHaveArrived(t *testing.T) {
	for _, c := range []struct {
		err   error
		maybe bool
	}{
		{fmt.Errorf("tmux if-shell timed out%w", quiet{tmuxdesk.ErrSendTried}), true},
		{tmuxdesk.ErrScreenChanged, false},
		{errors.New("tmux capture-pane timed out"), false},
	} {
		ops := alphaOps()
		ops.screen = permissionScreen(t)
		look := runActLine(t, ops, machines.ActRequest{Version: machines.ActVersion, Act: machines.ActPrompt, ID: "claude:a", Pane: "%7"})
		if !look.Done {
			t.Fatalf("no question: %+v", look)
		}
		r := runActLine(t, failingAnswer{ops, c.err}, machines.ActRequest{Version: machines.ActVersion, Act: machines.ActAnswer, ID: "claude:a", Pane: "%7", Choice: 1, Block: look.Block})
		if r.Done || (r.Arrived == machines.ActArrivedMaybe) != c.maybe || strings.Contains(r.Said, "may have arrived") != c.maybe || strings.Contains(r.Said, "nothing chosen") == c.maybe {
			t.Errorf("%v: the answer %+v", c.err, r)
		}
	}
}
