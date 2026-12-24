package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/setupscan"
)

func TestFirstRunTellsSomeoneOnOtherProgramsWhatToDo(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	if _, err := exec.LookPath("claude"); err == nil {
		t.Skip("this computer has a claude in /usr/bin or /bin")
	}
	if note := firstRunNote(); note != "" {
		t.Errorf("no agent program is installed: %q", note)
	}
	for _, program := range []string{"codex", "opencode", "muse"} {
		writeScript(t, filepath.Join(bin, program), "#!/bin/sh\nexit 1\n")
	}
	note := firstRunNote()
	if !strings.HasPrefix(note, "Press c to start an agent on Codex, OpenCode or Muse Code. ") || !strings.Contains(note, "setup looks for Claude Code work only") {
		t.Errorf("%q", note)
	}
	writeScript(t, filepath.Join(bin, "claude"), "#!/bin/sh\nexit 1\n")
	note = firstRunNote()
	if !strings.HasPrefix(note, "Press c to start an agent on Claude Code, Codex, OpenCode or Muse Code. ") || !strings.Contains(note, "on the others") {
		t.Errorf("with claude too: %q", note)
	}
}

func TestFirstRunFindsNothingAndSaysSoOnlyThen(t *testing.T) {
	for _, c := range []struct {
		r    setupscan.Report
		want int
	}{{setupscan.Report{}, 1}, {somethingToBring(), 0}} {
		w, called := newOfferWorld(t), 0
		o := w.offer("n\n", c.r, nil, 0)
		o.found = func() { called++ }
		o.run()
		if called != c.want {
			t.Errorf("called %d times, want %d", called, c.want)
		}
	}
}
