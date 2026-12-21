package agentsview

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

const (
	reportedMine   = "0199a2b3-c4d5-7e6f-8a9b-00000000000a"
	reportedTheirs = "0199a2b3-c4d5-7e6f-8a9b-00000000000b"
)

func TestAReportedCodexConversationIsResumedInASharedFolder(t *testing.T) {
	r, calls := resumeRig(t)
	t.Setenv("CODEX_HOME", "")
	dir := r.alpha.Path
	day := filepath.Join(r.h.home, ".codex", "sessions", "2026", "12", "01")
	writeLines(t, filepath.Join(day, "rollout-2026-12-01T10-00-02-"+reportedMine+".jsonl"), threadAt(reportedMine, dir, "2026-12-01T10:00:02.000Z", terminalThread))
	writeLines(t, filepath.Join(day, "rollout-2026-12-01T10-01-00-"+reportedTheirs+".jsonl"), threadAt(reportedTheirs, dir, "2026-12-01T10:01:00.000Z", terminalThread))
	if _, _, err := r.s.ResumePaused(context.Background(), tree.RuntimeCodex, reportedMine, dir, "cx", false); err == nil {
		t.Fatal("a conversation of a shared folder was resumed with no report")
	}
	ctx := tmuxdesk.WithReported(context.Background(), reportedMine)
	if _, _, err := r.s.ResumePaused(ctx, tree.RuntimeCodex, reportedMine, dir, "cx", false); err != nil {
		t.Fatalf("reported: %v", err)
	}
	if o := (*calls)[len(*calls)-1]; o.Program != tmuxdesk.ProgramCodex || o.Resume != reportedMine || o.Dir != dir {
		t.Errorf("options %+v", o)
	}
	spec := RestoreSpec{Runtime: tree.RuntimeCodex, ID: reportedTheirs, Dir: dir, Name: "cy", Model: "gpt-x"}
	if _, err := r.s.RestoreAgent(tmuxdesk.WithReported(context.Background(), reportedTheirs), spec); err != nil {
		t.Fatalf("R: %v", err)
	}
	if o := (*calls)[len(*calls)-1]; o.Resume != reportedTheirs || o.Model != "gpt-x" {
		t.Errorf("options %+v", o)
	}
	other := t.TempDir()
	if _, _, err := r.s.ResumePaused(tmuxdesk.WithReported(context.Background(), reportedMine), tree.RuntimeCodex, reportedMine, other, "cx", false); err == nil ||
		err.Error() != "Arbor can't find Codex's conversation "+reportedMine+" in this agent's folder, so it will not resume it" {
		t.Errorf("another folder: %v", err)
	}
	if _, _, err := r.s.ResumePaused(tmuxdesk.WithReported(context.Background(), reportedTheirs), tree.RuntimeCodex, reportedMine, dir, "cx", false); err == nil || !strings.Contains(err.Error(), "Codex") {
		t.Errorf("a mark for another conversation counts: %v", err)
	}
}
