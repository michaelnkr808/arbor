package common

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The editor is the setting, then $VISUAL, then $EDITOR, then nvim if it is on
// the PATH, then vi.
func TestEditorCommandFallbackOrder(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin) // a PATH with nothing on it
	run := func(setting string) string {
		return strings.Join(EditorCommand(setting, "/f.md").Args, "|")
	}
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "")
	if got := run(""); got != "vi|/f.md" {
		t.Errorf("nothing set, no nvim: %s", got)
	}
	if err := os.WriteFile(filepath.Join(bin, "nvim"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := run(" "); !strings.HasSuffix(got, "nvim|/f.md") {
		t.Errorf("nvim on PATH: %s", got)
	}
	t.Setenv("EDITOR", "ed -x")
	if got := run(""); got != "ed|-x|/f.md" {
		t.Errorf("EDITOR: %s", got)
	}
	t.Setenv("VISUAL", "vis --wait")
	if got := run(""); got != "vis|--wait|/f.md" {
		t.Errorf("VISUAL beats EDITOR: %s", got)
	}
	if got := run("code -w"); got != "code|-w|/f.md" {
		t.Errorf("the setting beats VISUAL: %s", got)
	}
}
