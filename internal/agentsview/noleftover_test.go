package agentsview

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// Review: which starts may take over a shell left under the
// agent's name. w (ResumePaused) and :restart (ResumeAgent) stopped the
// agent's own pane in this tmux server, so a shell there is the owner's: they
// pass NoLeftover. R after a reboot (RestoreAgent) still reuses a restart's
// leftover shell.
func TestOnlyRReusesALeftoverShell(t *testing.T) {
	b := newBranchRig(t, tree.RuntimeClaude)
	b.h.home = t.TempDir()
	dir := b.alpha.Path
	writeLines(t, filepath.Join(claudeSessionDir(b.h.home, dir), "conv.jsonl"), `{}`)
	b.s.SetOutsideOps(t.TempDir(), onlyArborRuns, nil)
	b.s.agents.startFn = nil // every start again goes through the restore step (tmuxdesk.RestoreRecorded)
	var calls []tmuxdesk.StartOptions
	b.s.SetRestoreStart(func(_ context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
		calls = append(calls, o)
		return tmuxdesk.Started{Name: o.Name, Pane: "%5", PID: 55}, false, nil
	})
	if _, err := b.s.RestoreAgent(context.Background(), RestoreSpec{ID: "conv", Dir: dir, Name: "keen"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "conv", dir, "keen", false); err != nil {
		t.Fatal(err)
	}
	if _, _, err := b.s.ResumePaused(context.Background(), tree.RuntimeClaude, "conv", dir, "keen", false); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 3 {
		t.Fatalf("%d starts, want 3", len(calls))
	}
	if calls[0].NoLeftover {
		t.Error("R (a restore after a reboot) does not reuse a restart's leftover shell")
	}
	if !calls[1].NoLeftover || !calls[2].NoLeftover {
		t.Errorf(":restart or w may take over a shell under the agent's name: %v %v", calls[1].NoLeftover, calls[2].NoLeftover)
	}
}
