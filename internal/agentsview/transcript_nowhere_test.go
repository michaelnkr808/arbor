package agentsview

import (
	"os"
	"path/filepath"
	"testing"
)

// The owner: R offered an agent that was never spoken to and then failed,
// "Arbor couldn't read whether Claude Code has a transcript": in a home where
// Claude Code had kept no transcript at all, its projects folder did not
// exist yet, and that was taken for a doubt. Claude Code's own folder there
// and no projects folder means no transcript anywhere.
func TestNoProjectsFolderMeansNoTranscriptAnywhere(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	home := t.TempDir()
	const id = "6bb422bb-d0c4-6e36-0501-61c37218c224"
	if transcriptNowhere(home, id) {
		t.Error("no ~/.claude at all: Arbor may look in the wrong place, so it is a doubt")
	}
	if err := os.MkdirAll(filepath.Join(home, ".claude", "sessions"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !transcriptNowhere(home, id) {
		t.Error("~/.claude with no projects folder: no transcript anywhere")
	}
	dir := filepath.Join(home, ".claude", "projects", "-p")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if !transcriptNowhere(home, id) {
		t.Error("a projects folder without it: no transcript anywhere")
	}
	if err := os.WriteFile(filepath.Join(dir, id+".jsonl"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if transcriptNowhere(home, id) {
		t.Error("its transcript is there")
	}
}
