package agentsview

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestOnlyAResumeOfItsOwnConversationCarriesTheStartAttempt(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	r, _ := resumeRig(t)
	var seen []*tmuxdesk.Attempt
	r.s.SetRestoreStart(func(ctx context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
		seen = append(seen, tmuxdesk.AttemptIn(ctx))
		return tmuxdesk.Started{Name: o.Name, Pane: "%5", PID: 55}, true, nil
	})
	a := tmuxdesk.NewAttempt("feedc0de", nil)
	ctx := tmuxdesk.WithAttempt(context.Background(), a)
	if _, fresh, err := r.s.ResumePaused(ctx, tree.RuntimeClaude, "sess-1", r.alpha.Path, "quiet", false); err != nil || fresh {
		t.Fatalf("resume: fresh %v err %v", fresh, err)
	}
	if _, fresh, err := r.s.ResumePaused(ctx, tree.RuntimeClaude, "never-spoken", r.alpha.Path, "quiet", false); err != nil || !fresh {
		t.Fatalf("fresh resume: fresh %v err %v", fresh, err)
	}
	if len(seen) != 2 || seen[0] != a || seen[1] != nil {
		t.Errorf("attempts seen by the starts: %v, want the attempt, then none for the fresh start", seen)
	}
}

func TestAStartThatMayTakeOverAShellCarriesNoStartAttempt(t *testing.T) {
	for server, carries := range map[string]bool{"srv-before": false, "srv-now": true} {
		b := newBranchRig(t, tree.RuntimeClaude)
		dir := pausedKeen(t, b, server)
		var seen []*tmuxdesk.Attempt
		var opts []tmuxdesk.StartOptions
		b.s.SetRestoreStart(func(ctx context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
			seen, opts = append(seen, tmuxdesk.AttemptIn(ctx)), append(opts, o)
			return tmuxdesk.Started{Name: o.Name, Pane: "%5", PID: 55}, false, nil
		})
		a := tmuxdesk.NewAttempt("feedc0de", nil)
		if _, _, err := b.s.ResumePaused(tmuxdesk.WithAttempt(context.Background(), a), tree.RuntimeClaude, "conv", dir, "keen", false); err != nil {
			t.Fatal(err)
		}
		if len(seen) != 1 || opts[0].NoLeftover != carries || (seen[0] == a) != carries {
			t.Errorf("paused on %q: leftover kept off %v, attempt carried %v, want %v", server, opts[0].NoLeftover, len(seen) == 1 && seen[0] == a, carries)
		}
	}
}

func TestACodexResumeCarriesNoStartAttempt(t *testing.T) {
	r, _ := resumeRig(t)
	writeLines(t, filepath.Join(r.h.home, ".codex", "sessions", "2026", "11", "11", "rollout-2026-11-11T09-00-00-aaa.jsonl"),
		metaLine("aaa", r.alpha.Path, `"originator":"codex-tui","source":"cli"`))
	t.Setenv("CODEX_HOME", "")
	var seen []*tmuxdesk.Attempt
	r.s.SetRestoreStart(func(ctx context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
		seen = append(seen, tmuxdesk.AttemptIn(ctx))
		return tmuxdesk.Started{Name: o.Name, Pane: "%5", PID: 55}, true, nil
	})
	a := tmuxdesk.NewAttempt("feedc0de", nil)
	if _, err := r.s.ResumeAgent(tmuxdesk.WithAttempt(context.Background(), a), tree.RuntimeCodex, "aaa", r.alpha.Path, "web-reviewer", false); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 1 || seen[0] != nil {
		t.Errorf("attempts seen by the Codex start: %v, want none", seen)
	}
}
