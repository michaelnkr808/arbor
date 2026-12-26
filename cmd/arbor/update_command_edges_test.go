package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/selfupdate"
	"github.com/michaelnkr808/arbor/internal/testkit"
)

func TestTheUpdateCommandSaysWhenThereIsNoHomeFolder(t *testing.T) {
	asRelease(t, "0.1.0", selfupdate.Mark)
	t.Setenv("HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	_, err := arborHome("")
	if err == nil {
		t.Fatal("a home folder was found")
	}
	var stdout, stderr bytes.Buffer
	if code := runUpdate(nil, "", &stdout, &stderr); code != 1 || stdout.Len() != 0 || stderr.String() != "arbor update: "+err.Error()+"\n" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
}

func TestTheUpdateCommandDoesNotBlameTheNetworkForALock(t *testing.T) {
	b := newUpdateBox(t, "0.2.0")
	f, err := os.Create(filepath.Join(b.home, "update.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	b.want(1, "", "Another Arbor is looking for a new version or updating right now: try again in a moment\n")
	b.installed("0.1.0")
}

func TestTheUpdateCommandHasAShortHelp(t *testing.T) {
	asRelease(t, "", "")
	for _, arg := range []string{"-h", "-help", "--help", "help"} {
		var stdout, stderr bytes.Buffer
		if code := runUpdate([]string{arg}, "", &stdout, &stderr); code != 0 || !strings.HasPrefix(stdout.String(), "usage: arbor update\n") || stderr.Len() != 0 {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", arg, code, stdout.String(), stderr.String())
		}
	}
}

func TestAStoppedArborUpdateLeavesNoTemporaryFolder(t *testing.T) {
	for _, atOnce := range []bool{true, false} {
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		b := newUpdateBox(t, "0.2.0")
		tmp := t.TempDir()
		cmd, _ := b.role(ctx, "update")
		cmd.Env = append(cmd.Env, updateRole+"_TMP="+tmp)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if atOnce {
			b.hold("latest")
			cmd.Env = append(cmd.Env, updateRole+"_STOP=1")
		} else {
			b.hold(testkit.ReleaseArchive())
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		if !atOnce {
			b.asked("/store/" + testkit.ReleaseArchive())
			if left, err := os.ReadDir(tmp); err != nil || len(left) != 1 {
				t.Errorf("while it runs: %v, %v", left, err)
			}
			if err := cmd.Process.Signal(os.Interrupt); err != nil {
				t.Fatal(err)
			}
		}
		_ = cmd.Wait()
		if code := cmd.ProcessState.ExitCode(); code != 130 || stderr.String() != "Stopped. Arbor 0.1.0 stays as it was\n" {
			t.Errorf("at once %v: exit %d, stdout %q, stderr %q", atOnce, code, stdout.String(), stderr.String())
		}
		if left, err := os.ReadDir(tmp); err != nil || len(left) != 0 {
			t.Errorf("at once %v: left in the temporary folder: %v, %v", atOnce, left, err)
		}
		b.installed("0.1.0")
	}
}
