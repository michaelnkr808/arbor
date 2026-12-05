package tmuxdesk

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The size Arbor is told is the width tmux really gave the pane, not the one asked for:
// when tmux holds the pane at another width Arbor must draw at that one.
func TestOwnSizeIsWhatTmuxGaveNotWhatWasAsked(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	sc.srv.reload()
	sc.srv.model.MaxW = 60 // tmux will not give more than 60
	sc.srv.save()
	sc.srv.forgetBatches()
	sc.sb.TakeOwnSize() // the split's
	if err := sc.sb.Size(context.Background(), 35, 30); err != nil {
		t.Fatal(err)
	}
	if w, _, ok := sc.sb.TakeOwnSize(); !ok || w != 60 {
		t.Errorf("own width = %d, want the 60 tmux gave (70 was asked for)", w)
	}
	// the size is read back in the same call as the resize
	if one := sc.srv.batchesWith("resize-pane"); len(one) != 1 || !strings.Contains(one[0], "display-message -p -t "+sc.arbor+" arbor-size #{pane_width} #{pane_height}") {
		t.Errorf("want the resize and the read-back in one call, got %v", one)
	}
}

// The fast switch only applies when the shown pane sits in Arbor's window.
func TestSwitchTakesTheTwoStepWayWhenTheShownPaneIsNotInArborsWindow(t *testing.T) {
	sc := newScene(t)
	sc.start(sc.arbor)
	sc.sb.SetShare(35, 30)
	mustToggle(t, sc, sc.claudeTarget(), ProgramClaude, Shown)
	sc.srv.reload()
	// Somebody swapped the shown pane out and another one in: Arbor's window
	// still holds two panes, but the shown one is no longer among them.
	c, sh, a := sc.srv.model.paneIdx(sc.claude), sc.srv.model.paneIdx(sc.shell), sc.srv.model.paneIdx(sc.arbor)
	sc.srv.model.Panes[c].Win, sc.srv.model.Panes[sh].Win = sc.srv.model.Panes[sh].Win, sc.srv.model.Panes[a].Win
	sc.srv.save()
	sc.srv.forgetBatches()
	sc.toggle(sc.codexTarget(), ProgramCodex)
	for _, b := range sc.srv.batches() {
		if strings.Contains(b, "swap-pane") && strings.Contains(b, "split-window") {
			t.Errorf("the put-back and the split were chained although the shown pane is not in Arbor's window: %s", b)
		}
	}
}

// A stand-in nobody tagged ends itself; a tagged one stays. (tmux is a stand-in
// script that answers the tag question.)
func TestHolderProgramEndsItselfWhenItIsNeverTagged(t *testing.T) {
	for _, c := range []struct {
		name, answer string
		ends         bool
	}{{"untagged", "", true}, {"tagged", "%7", false}, {"tmux can't be asked", "FAIL", false}} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			script := "#!/bin/sh\necho '" + c.answer + "'\n"
			if c.answer == "FAIL" {
				script = "#!/bin/sh\nexit 1\n"
			}
			if err := os.WriteFile(dir+"/tmux", []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("sh", "-c", holderScript(1))
			cmd.Env = []string{"PATH=" + dir + ":/usr/bin:/bin", "TMUX=/x,1,0", "TMUX_PANE=%9"}
			cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			stdin, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			defer stdin.Close()
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- cmd.Wait() }()
			defer syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			select {
			case <-done:
				if !c.ends {
					t.Error("the stand-in ended itself although it should stay")
				}
			case <-time.After(3 * time.Second):
				if c.ends {
					t.Error("an untagged stand-in did not end itself")
				}
			}
		})
	}
}
