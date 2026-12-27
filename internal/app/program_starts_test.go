package app

import (
	"context"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestEveryProgramThePickerStartsRunsInItsOwnPane(t *testing.T) {
	eachCutProgram(t, func(t *testing.T, r *cutRig) {
		if ok, why := r.k.May(programs.StartPicker); !ok {
			t.Fatalf("no start to try: %s", why)
		}
		before := len(r.agents())
		if _, err := r.desk.Start(context.Background(), tmuxdesk.StartOptions{Program: "zzz", Name: "odd", Dir: r.dir}); err == nil {
			t.Error("a program Arbor does not know was started")
		}
		if got := r.agents(); len(got) != before {
			t.Fatalf("a refused start left %q", got)
		}
		name, err := r.desk.Start(context.Background(), tmuxdesk.StartOptions{Program: r.k.Program, Name: "plain", Dir: r.dir})
		if err != nil || name != "plain" {
			t.Fatalf("%q %v", name, err)
		}
		at := slices.IndexFunc(r.agents(), func(l string) bool { return strings.HasPrefix(l, "plain ") })
		if at < 0 {
			t.Fatalf("no pane: %q", r.agents())
		}
		pid, _ := strconv.Atoi(strings.Fields(r.agents()[at])[2])
		pane := &foundRig{claudeEnv: r.claudeEnv, t: t, socket: r.socket}
		pane.until(r.k.Program+" to be the process of its own pane", func() bool {
			words, err := tmuxdesk.ProcessArgv(pid)
			return err == nil && slices.ContainsFunc(words, func(w string) bool { return filepath.Base(w) == r.k.Program })
		})
		if out, err := exec.Command("tmux", "-L", r.socket, "display-message", "-p", "-t", "=plain:", "#{pane_current_path}").Output(); err != nil || !strings.HasSuffix(strings.TrimSpace(string(out)), "/keen") {
			t.Errorf("it runs in %q (%v)", out, err)
		}
	})
}
