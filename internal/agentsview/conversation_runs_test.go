package agentsview

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestAConversationStillRunningIsANamedRefusalInTheSameWords(t *testing.T) {
	for _, c := range []struct{ runs, want string }{
		{"sess-1", "that conversation is running right now (process 7001); resuming it would start a second copy writing the same transcript"},
		{"sess-2", "its conversation went on as sess-2, which is running right now (process 7001); resuming it would start a second copy"},
	} {
		r, calls := resumeRig(t)
		procs := &fakeProcs{starts: map[int]string{7001: procA}}
		dir := t.TempDir()
		r.s.SetOutsideOps(dir, procs.ps, nil)
		writeLines(t, filepath.Join(claudeSessionDir(r.h.home, r.alpha.Path), "sess-2.jsonl"), derivedLine("sess-2", "sess-1", "clear"))
		writeCard(t, dir, 7001, c.runs, r.alpha.Path, procA, "idle")
		_, resumed := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, "quiet", false)
		_, kept := r.s.ResumeKeeping(context.Background(), "sess-1", r.alpha.Path, "quiet", RestartLaunch{})
		for _, err := range []error{resumed, kept} {
			if err == nil || err.Error() != c.want || !errors.Is(err, tmuxdesk.ErrConversationRuns) || !tmuxdesk.StartedNothing(err) || len(*calls) != 0 {
				t.Errorf("err %v, starts %d", err, len(*calls))
			}
		}
	}
}
