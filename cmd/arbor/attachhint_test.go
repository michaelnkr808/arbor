package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAttachHintNamesTheSession(t *testing.T) {
	got := attachHint([]string{"attach-session", "-t", "=arbor"})
	if !strings.Contains(got, "running in tmux session arbor") || !strings.Contains(got, "tmux attach -t arbor") {
		t.Errorf("hint = %q", got)
	}
	if attachHint([]string{"new-session", "-d", "-s", "arbor"}) != "" {
		t.Error("a hint for a step that is not the attach")
	}
}

func TestFailedAttachPrintsTmuxsErrorThenTheHint(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "tmux")
	script := "#!/bin/sh\nif [ \"$1\" = attach-session ]; then echo 'open terminal failed: not a terminal' >&2; exit 1; fi\nexit 0\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	plan := &tmuxRun{Bin: fake, Steps: [][]string{{"new-session", "-d", "-s", "arbor"}, {"attach-session", "-t", "=arbor"}}}
	var out, errOut bytes.Buffer
	code := runTmuxTo(plan, strings.NewReader(""), &out, &errOut)
	if code != 1 {
		t.Errorf("exit code = %d", code)
	}
	lines := strings.Split(strings.TrimSpace(errOut.String()), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "open terminal failed") || !strings.Contains(lines[1], "tmux attach -t arbor") {
		t.Errorf("stderr = %q", errOut.String())
	}
}

func TestSuccessfulAttachPrintsNoHint(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "tmux")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	var errOut bytes.Buffer
	plan := &tmuxRun{Bin: fake, Steps: [][]string{{"attach-session", "-t", "=arbor"}}}
	if code := runTmuxTo(plan, strings.NewReader(""), &bytes.Buffer{}, &errOut); code != 0 || errOut.Len() != 0 {
		t.Errorf("code %d stderr %q", code, errOut.String())
	}
}
