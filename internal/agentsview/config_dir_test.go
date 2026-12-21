package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestResumeFollowsClaudeConfigDir(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	r, calls := resumeRig(t)
	real, err := filepath.EvalSymlinks(r.alpha.Path)
	if err != nil {
		t.Fatal(err)
	}
	writeLines(t, filepath.Join(cfg, "projects", crew.Slug(real), "sess-cfg.jsonl"), `{}`)
	if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-cfg", r.alpha.Path, "quiet", false); err != nil {
		t.Fatalf("a conversation under CLAUDE_CONFIG_DIR was not found: %v", err)
	}
	if len(*calls) != 1 || (*calls)[0].Resume != "sess-cfg" {
		t.Errorf("starts %+v", *calls)
	}
}

func TestSilentAgentStartsFreshWhenCLAUDECONFIGDIRHoldsNoTranscript(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	r, calls := resumeRig(t)
	writeLines(t, filepath.Join(cfg, "projects", "other", "sess-x.jsonl"), `{}`)
	st, fresh, err := r.s.ResumePaused(context.Background(), tree.RuntimeClaude, "never-spoken", r.alpha.Path, "quiet", false)
	if err != nil || !fresh || st.Name != "quiet" || len(*calls) != 1 {
		t.Fatalf("resume: %+v fresh %v err %v, %d starts", st, fresh, err, len(*calls))
	}
}

func TestSilentAgentIsNotStartedFreshWhenCLAUDECONFIGDIRHasNoProjectsFolder(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	r, calls := resumeRig(t)
	if err := os.RemoveAll(filepath.Join(cfg, "projects")); err != nil {
		t.Fatal(err)
	}
	if _, fresh, err := r.s.ResumePaused(context.Background(), tree.RuntimeClaude, "never-spoken", r.alpha.Path, "quiet", false); err == nil || fresh || len(*calls) != 0 {
		t.Errorf("fresh %v err %v starts %d", fresh, err, len(*calls))
	}
}
