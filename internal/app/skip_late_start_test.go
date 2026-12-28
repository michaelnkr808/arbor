package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestASkipAgentWhoseStartAnsweredLateKeepsItsTag(t *testing.T) {
	realProcesses(t)
	eachCutProgram(t, func(t *testing.T, r *cutRig) {
		r.recordOf(skipRecord{chosen: true})
		late := true
		r.m.agents.SetBranchOps(nil, func(ctx context.Context, o tmuxdesk.StartOptions) (tmuxdesk.Started, error) {
			st, err := r.desk.StartRecorded(ctx, o)
			if err == nil && late {
				late = false
				return tmuxdesk.Started{}, errors.New("tmux did not answer in time")
			}
			return st, err
		})
		r.pressesW()
		if late {
			t.Fatalf("w started nothing: %q", r.m.notice)
		}
		r.polls(2)
		time.Sleep(2100 * time.Millisecond)
		r.polls(3)
		data, err := json.Marshal(r.oneOf("a late w"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "proc_by_hand") {
			t.Errorf("Arbor's own start counts as by hand: %s", data)
		}
		want := ""
		if r.k.Launch().SkipFlag != "" {
			want = "skip"
		}
		if row, ok := rowNamed(r.m, "keen"); !ok || row.Tag != want {
			t.Errorf("tag %q, want %q", row.Tag, want)
		}
	})
}
