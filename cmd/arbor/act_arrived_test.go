package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestActSaysWhetherARefusedReplyMayHaveArrived(t *testing.T) {
	for _, c := range []struct {
		err     error
		arrived string
	}{
		{fmt.Errorf("tmux load-buffer timed out%w", quiet{tmuxdesk.ErrPasteTried}), "maybe"},
		{errors.New("tmux load-buffer timed out"), "no"},
		{tmuxdesk.ErrBoxNotEmpty, "no"},
	} {
		ops := alphaOps()
		ops.replyErr = c.err
		r := runActLine(t, ops, machines.ActRequest{Version: machines.ActVersion, Act: machines.ActReply, ID: "claude:a", Pane: "%7", Text: "hello"})
		if r.Done || r.Arrived != c.arrived || strings.Contains(r.Said, "nothing sent") != (c.arrived == "no") {
			t.Errorf("%v: the answer %+v", c.err, r)
		}
	}
}

type quiet struct{ error }

func (quiet) Error() string   { return "" }
func (q quiet) Unwrap() error { return q.error }

func TestAnActAnswerWithAFieldThisArborDoesNotKnowIsRead(t *testing.T) {
	r, err := machines.DecodeResult([]byte(`{"arbor_act_answer":1,"done":false,"said":"no","a_later_field":"x"}`))
	if err != nil || r.Said != "no" || r.Arrived != "" {
		t.Errorf("%+v, %v", r, err)
	}
}
