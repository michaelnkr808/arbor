package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/michaelnkr808/arbor/internal/crew"
)

func TestRestoreFindsAConversationUnderCLAUDECONFIGDIR(t *testing.T) {
	home, cfg, dir := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(cfg, "projects", crew.Slug(real))
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "conv-1.jsonl"), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !restoreFinds(home, dir, "conv-1") {
		t.Error("a conversation under CLAUDE_CONFIG_DIR was not found")
	}
	if restoreFinds(home, dir, "conv-2") {
		t.Error("a conversation that is not saved was found")
	}
}
