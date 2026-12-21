package tmuxdesk

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func settingsLeft(t *testing.T, d *Desk) []string {
	t.Helper()
	left, err := filepath.Glob(filepath.Join(d.OpenCodeConfigDir, "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	return left
}

func TestAStartThatFailsAfterTheCopyDeletesTheCopyAndItsSettings(t *testing.T) {
	for name, start := range map[string]func(d *Desk, o StartOptions) error{
		"recorded": func(d *Desk, o StartOptions) error { _, err := d.StartRecorded(context.Background(), o); return err },
		"plain":    func(d *Desk, o StartOptions) error { _, err := d.Start(context.Background(), o); return err },
	} {
		d, _, _, s := openCodeForkDesk(t, "")
		t.Setenv("FAKE_TMUX_FAIL", "no space for a new session")
		o := branchOptions(s.dir)
		o.Model = "opencode/big-pickle"
		err := start(d, o)
		if err == nil {
			t.Fatalf("%s: started", name)
		}
		if name == "recorded" && !StartedNothing(err) {
			t.Errorf("%s: err %v", name, err)
		}
		runs := ocRuns(t, s)
		if len(runs) != 5 || !strings.Contains(runs[3], "session import") || !strings.HasSuffix(runs[4], "|session delete --standalone "+ocCopy) {
			t.Errorf("%s: OpenCode ran %q", name, runs)
		}
		if left := settingsLeft(t, d); len(left) != 0 {
			t.Errorf("%s: settings left %q", name, left)
		}
	}
}

func TestACopyThatCanNotBeDeletedAfterAFailedStartIsNamed(t *testing.T) {
	d, _, _, s := openCodeForkDesk(t, "delcopy")
	t.Setenv("FAKE_TMUX_FAIL", "no space for a new session")
	_, err := d.StartRecorded(context.Background(), branchOptions(s.dir))
	if err == nil || !StartedNothing(err) || !strings.Contains(err.Error(), ocCopy+", could not be deleted, so it is left in OpenCode's list") {
		t.Errorf("err %v", err)
	}
}

func TestTheOwnersTwoSettingsVariablesRefuseABranchBeforeAnythingIsCopied(t *testing.T) {
	d, log, _, s := openCodeForkDesk(t, "")
	ownersTmux(t, d, true)
	o := branchOptions(s.dir)
	o.Model = "opencode/big-pickle"
	_, err := d.StartRecorded(context.Background(), o)
	if err == nil || !StartedNothing(err) || !strings.Contains(err.Error(), "sets both OPENCODE_CONFIG and OPENCODE_CONFIG_CONTENT") {
		t.Errorf("err %v", err)
	}
	if runs := ocRuns(t, s); len(runs) != 0 || hasNewSession(t, log) {
		t.Errorf("OpenCode ran %q", runs)
	}
	if left := settingsLeft(t, d); len(left) != 0 {
		t.Errorf("settings left %q", left)
	}
}

func TestAForkOpenCodeMadeButDidNotNameIsFoundInItsListAndDeleted(t *testing.T) {
	for step, want := range map[string]string{
		"noid":     "names no new session",
		"forkmade": "fork of session " + ocParent + " failed",
	} {
		d, log, _, s := openCodeForkDesk(t, step)
		_, err := d.StartRecorded(context.Background(), branchOptions(s.dir))
		if err == nil || !StartedNothing(err) || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "the fork "+ocFork+" it made was found in its list and deleted") {
			t.Errorf("%s: err %v", step, err)
		}
		runs := strings.Join(ocRuns(t, s), "\n")
		for _, w := range []string{"session list --standalone --format json", "session export --standalone " + ocFork, "session delete --standalone " + ocFork} {
			if !strings.Contains(runs, w) {
				t.Errorf("%s: no %q in %q", step, w, runs)
			}
		}
		if strings.Contains(runs, "session import") || strings.Contains(runs, ocParent+"\n") || hasNewSession(t, log) {
			t.Errorf("%s: went on: %q", step, runs)
		}
		if strings.Contains(runs, "session delete --standalone "+ocParent) {
			t.Errorf("%s: the parent was deleted", step)
		}
	}
}

func TestAFailedForkWithNoForkInOpenCodesListSaysSo(t *testing.T) {
	d, _, _, s := openCodeForkDesk(t, "fork")
	_, err := d.StartRecorded(context.Background(), branchOptions(s.dir))
	if err == nil || !strings.Contains(err.Error(), "shows no fork of it, and nothing was started") || strings.Contains(err.Error(), "could not fork") {
		t.Errorf("err %v", err)
	}
	if runs := strings.Join(ocRuns(t, s), "\n"); strings.Contains(runs, "session delete") {
		t.Errorf("deleted something: %q", runs)
	}
}

func TestAnExportThatRunsOutOfTimeStillDeletesTheFork(t *testing.T) {
	d, _, _, s := openCodeForkDesk(t, "slowexport")
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	_, err := d.StartRecorded(ctx, branchOptions(s.dir))
	if err == nil || !StartedNothing(err) {
		t.Fatalf("err %v", err)
	}
	if runs := ocRuns(t, s); len(runs) != 3 || !strings.HasSuffix(runs[2], "|session delete --standalone "+ocFork) {
		t.Errorf("OpenCode ran %q", runs)
	}
}

func TestABranchCopiesTheParentOnlyWhileItsScreenShowsItIdle(t *testing.T) {
	working := "  ┃ fix the build\n\n  ■■⬝⬝⬝⬝⬝⬝  esc interrupt\n"
	asking := "  △ Permission required\n  ← Access external directory ~/x\n\n  Allow once   Allow always   Reject   ctrl+f fullscreen  ⇆ select  enter confirm\n"
	for name, c := range map[string]struct {
		screen string
		want   string
	}{
		"working": {working, "is working right now, so its session is not copied"},
		"asking":  {asking, "is not idle at its box (" + OpenCodeAsksWhy + ")"},
		"idle":    {realOpenCode(t, "session-idle-120").plain(), ""},
	} {
		d, log, _, s := openCodeForkDesk(t, "")
		screen := filepath.Join(t.TempDir(), "screen")
		if err := os.WriteFile(screen, []byte(c.screen), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("FAKE_TMUX_CAPTURE", screen)
		o := branchOptions(s.dir)
		o.Fork.Pane = "%9"
		_, err := d.StartRecorded(context.Background(), o)
		runs := ocRuns(t, s)
		if c.want == "" {
			if err != nil || len(runs) != 4 || !hasNewSession(t, log) {
				t.Errorf("%s: err %v runs %q", name, err, runs)
			}
			continue
		}
		if err == nil || !StartedNothing(err) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v", name, err)
		}
		if len(runs) != 0 || hasNewSession(t, log) {
			t.Errorf("%s: OpenCode ran %q", name, runs)
		}
	}
}
