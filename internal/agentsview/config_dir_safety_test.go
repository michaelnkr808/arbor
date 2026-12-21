package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func withLiveProcess(t *testing.T) {
	t.Helper()
	procs := &fakeProcs{starts: map[int]string{7001: procA}}
	was := standInPS
	SetStandInPS(claudecode.ProcStartFunc(procs.ps))
	t.Cleanup(func() { SetStandInPS(was) })
}

func TestALiveCardUnderCLAUDECONFIGDIRBlocksAResume(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	withLiveProcess(t)
	r, calls := resumeRig(t)
	cards := filepath.Join(cfg, "sessions")
	if err := os.MkdirAll(cards, 0o755); err != nil {
		t.Fatal(err)
	}
	writeCard(t, cards, 7001, "sess-1", r.alpha.Path, procA, "idle")
	_, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, "quiet", false)
	if err == nil || !strings.Contains(err.Error(), "running right now") || len(*calls) != 0 {
		t.Fatalf("err %v, starts %d", err, len(*calls))
	}
}

func TestALiveCardUnderHomeBlocksAResumeWhenTheConfigFolderIsElsewhere(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	withLiveProcess(t)
	r, calls := resumeRig(t)
	cards := filepath.Join(r.h.home, ".claude", "sessions")
	if err := os.MkdirAll(cards, 0o755); err != nil {
		t.Fatal(err)
	}
	writeCard(t, cards, 7001, "sess-1", r.alpha.Path, procA, "idle")
	_, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, "quiet", false)
	if err == nil || !strings.Contains(err.Error(), "running right now") || len(*calls) != 0 {
		t.Fatalf("err %v, starts %d", err, len(*calls))
	}
}

func TestAConversationSavedUnderHomeIsFoundAndNeverStartedFreshWhenTheConfigFolderIsElsewhere(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	r, calls := resumeRig(t)
	real, err := filepath.EvalSymlinks(r.alpha.Path)
	if err != nil {
		t.Fatal(err)
	}
	writeLines(t, filepath.Join(r.h.home, ".claude", "projects", crew.Slug(real), "sess-home.jsonl"), `{}`)
	st, fresh, err := r.s.ResumePaused(context.Background(), tree.RuntimeClaude, "sess-home", r.alpha.Path, "quiet", false)
	if err != nil || fresh || len(*calls) != 1 || (*calls)[0].Resume != "sess-home" {
		t.Fatalf("resume: %+v fresh %v err %v starts %+v", st, fresh, err, *calls)
	}
}

func TestAnAgentWhoseConversationIsInHomeOnlyIsNotStartedFreshForAnUnrelatedId(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	r, calls := resumeRig(t)
	real, err := filepath.EvalSymlinks(r.alpha.Path)
	if err != nil {
		t.Fatal(err)
	}
	writeLines(t, filepath.Join(r.h.home, ".claude", "projects", crew.Slug(real), "sess-home.jsonl"), `{}`)
	if _, fresh, err := r.s.ResumePaused(context.Background(), tree.RuntimeClaude, "never-spoken", r.alpha.Path, "quiet", false); err != nil || !fresh || len(*calls) != 1 {
		t.Errorf("an id saved nowhere: fresh %v err %v starts %d", fresh, err, len(*calls))
	}
	if transcriptNowhere(r.h.home, "sess-home") {
		t.Error("a conversation saved under home counted as saved nowhere")
	}
}

func TestARelativeCLAUDECONFIGDIRIsADoubtAndNothingIsStartedFresh(t *testing.T) {
	r, calls := resumeRig(t)
	t.Setenv("CLAUDE_CONFIG_DIR", "rel/claude")
	_, fresh, err := r.s.ResumePaused(context.Background(), tree.RuntimeClaude, "never-spoken", r.alpha.Path, "quiet", false)
	if err == nil || fresh || len(*calls) != 0 || !strings.Contains(err.Error(), "not an absolute path") {
		t.Fatalf("fresh %v err %v starts %d", fresh, err, len(*calls))
	}
}
