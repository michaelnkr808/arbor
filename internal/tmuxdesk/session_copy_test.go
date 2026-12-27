package tmuxdesk

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestABranchWhoseParentMovedOnRightBeforeTheCopyStartsNothing(t *testing.T) {
	d, log, _, _ := grokForkDesk(t, gkForkHelp)
	o := grokFork(t.TempDir(), "go")
	asked := 0
	o.Fork.Still = func() string { asked++; return "it moved on" }
	_, err := d.StartRecorded(context.Background(), o)
	if err == nil || err.Error() != "it moved on" || !StartedNothing(err) || asked != 1 || startedSession(t, log) {
		t.Errorf("err %v, asked %d times", err, asked)
	}
}

func TestAProgramWhoseScreenArborCannotReadIsNotTakenForIdle(t *testing.T) {
	d, _, _, _ := grokForkDesk(t, gkForkHelp)
	for _, k := range programs.All() {
		_, readable := NotIdle(k, "")
		if readable != (notIdleReaders[k.ID] != nil) {
			t.Errorf("%s: readable %v", k.Name, readable)
		}
		if why := d.parentBusy(context.Background(), k, "%2"); !readable && !strings.Contains(why, "can't tell from "+k.Name+"'s screen whether it is idle") {
			t.Errorf("%s: %q", k.Name, why)
		}
	}
}

func TestAProgramsHelpIsReadWithoutTheKeysItsStartLosesToo(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "program")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nenv\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ANTHROPIC_API_KEY", "XAI_API_KEY", "META_API_KEY", "KEPT_BY_ALL"} {
		t.Setenv(name, "set")
	}
	for _, k := range programs.All() {
		out, err := readHelpOf(context.Background(), k, bin)
		if err != nil {
			t.Fatal(err)
		}
		l := k.Launch()
		if !strings.Contains(string(out), "KEPT_BY_ALL=set") || strings.Contains(string(out), "ANTHROPIC_API_KEY=") == !l.KeepsKeys {
			t.Errorf("%s reads its help with\n%s", k.Name, out)
		}
		for _, name := range l.StripEnv {
			if strings.Contains(string(out), name+"=") {
				t.Errorf("%s reads its help with %s", k.Name, name)
			}
		}
	}
	out, err := readHelp(context.Background(), bin)
	if err != nil || strings.Contains(string(out), "ANTHROPIC_API_KEY=") {
		t.Errorf("Claude Code's help: %v\n%s", err, out)
	}
}
