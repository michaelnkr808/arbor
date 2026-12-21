package agentops

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/michaelnkr808/arbor/internal/crew"
)

func TestConversationSavedFollowsClaudeConfigDir(t *testing.T) {
	home, cfg, dir := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	folder := filepath.Join(cfg, "projects", crew.Slug(realOrClean(dir)))
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "conv-1.jsonl"), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !realConversationSaved("conv-1", dir) {
		t.Error("a conversation saved under CLAUDE_CONFIG_DIR was not found")
	}
	if realConversationSaved("conv-2", dir) {
		t.Error("a conversation that is not saved was found")
	}
}
