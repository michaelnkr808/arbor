package tmuxdesk

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

type frontRig struct {
	*foundShell
	k    programs.Kind
	bin  string
	args string
}

func eachFrontRig(t *testing.T, run func(t *testing.T, r *frontRig)) {
	t.Helper()
	abs := func(parts ...string) string {
		path, err := filepath.Abs(filepath.Join(append([]string{"testdata"}, parts...)...))
		if err != nil {
			t.Fatal(err)
		}
		return path
	}
	for _, c := range []struct{ id, source, args string }{
		{programs.IDCodex, "fakecodex", ""},
		{programs.IDOpenCode, "fakeopencode", ""},
		{programs.IDGrok, "fakegrok", abs("grok", "idle-empty.txt") + " \"$HOME\"/keys.log 1h"},
		{programs.IDAntigravity, "fakeagy", ""},
		{programs.IDMuse, "fakemuse", ""},
	} {
		t.Run(c.id, func(t *testing.T) {
			k := programs.ByID(c.id)
			bin := filepath.Join(t.TempDir(), k.Process())
			if out, err := exec.Command("go", "build", "-o", bin, "./testdata/"+c.source).CombinedOutput(); err != nil {
				t.Fatalf("building the stand-in: %v %s", err, out)
			}
			f := newFoundShell(t, "STANDIN_SCREENS="+abs("opencode"), "STANDIN_START=home-empty-120")
			run(t, &frontRig{foundShell: f, k: k, bin: bin, args: c.args})
		})
	}
}

func (r *frontRig) begin(not int) (FoundAgent, string) {
	r.t.Helper()
	dir := r.t.TempDir()
	script := filepath.Join(r.t.TempDir(), "run.sh")
	body := fmt.Sprintf("export HOME='%s' STANDIN_DIR='%s' STANDIN_AGY='%s/agy' STANDIN_LOG='%s/keys.log'\nexec '%s' %s\n", dir, dir, dir, dir, r.bin, r.args)
	if err := os.WriteFile(script, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		r.t.Fatal(err)
	}
	r.typed(script)
	var found FoundAgent
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		found, _, _ = r.d.FindAgent(context.Background(), "keen", r.pane, r.k)
		screen := r.run("capture-pane", "-p", "-t", r.pane)
		if ready, _ := ReplyReadiness(screen, r.k.Program); ready == Ready && found.PID > 1 && found.PID != not {
			time.Sleep(300 * time.Millisecond)
			return found, dir
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("the stand-in is not idle; found %+v, screen:\n%s", found, screen)
		}
	}
}

func took(t *testing.T, dir string) string {
	t.Helper()
	all := ""
	err := filepath.WalkDir(dir, func(path string, e os.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		all += string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return strings.NewReplacer("\"", "", "\n", "").Replace(all)
}

func TestAReplyGoesOnlyIntoTheRecordsProcessAndOnlyWhileItIsInFront(t *testing.T) {
	const text = "hello from arbor, a short reply"
	eachFrontRig(t, func(t *testing.T, r *frontRig) {
		ctx := context.Background()
		first, firstDir := r.begin(0)
		target := Target{PaneID: r.pane, Session: "keen", RecordPID: first.PID, RecordStart: first.Start}
		if _, err := r.d.Reply(ctx, target, r.k.Program, text); errors.Is(err, ErrNotAgent) {
			t.Fatalf("in front: %v", err)
		}
		for deadline := time.Now().Add(5 * time.Second); !strings.Contains(took(t, firstDir), text); time.Sleep(50 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("in front, it took %q", took(t, firstDir))
			}
		}
		group, err := syscall.Getpgid(first.PID)
		if err != nil || group == r.pid {
			t.Fatalf("group %d of %d: %v", group, first.PID, err)
		}
		t.Cleanup(func() { _ = syscall.Kill(-group, syscall.SIGKILL) })
		if err := syscall.Kill(-group, syscall.SIGSTOP); err != nil {
			t.Fatal(err)
		}
		r.find(r.k, "no "+r.k.Name+" process runs in its pane now")
		before := took(t, firstDir)
		second, secondDir := r.begin(first.PID)
		if holds, err := r.d.PaneHolds(ctx, r.pane, first.PID); err != nil || !holds {
			t.Fatalf("the stopped one is not below the shell: %v %v", holds, err)
		}
		for name, to := range map[string]Target{
			"stopped":          target,
			"another start":    {PaneID: r.pane, Session: "keen", RecordPID: second.PID, RecordStart: "Tue Dec  1 10:00:00 2020"},
			"not below at all": {PaneID: r.pane, Session: "keen", RecordPID: os.Getpid()},
			"gone":             {PaneID: r.pane, Session: "keen", RecordPID: 99999999},
		} {
			if _, err := r.d.Reply(ctx, to, r.k.Program, text); !errors.Is(err, ErrOtherInFront) {
				t.Errorf("%s: %v", name, err)
			}
		}
		if err := r.d.TypeFirstMessage(ctx, target, text); r.k.IsCodex() && !errors.Is(err, ErrOtherInFront) {
			t.Errorf("a first message: %v", err)
		}
		time.Sleep(500 * time.Millisecond)
		if got := took(t, secondDir); strings.Contains(got, text) || took(t, firstDir) != before {
			t.Errorf("the other one took %q", got)
		}
		if _, err := r.d.Reply(ctx, Target{PaneID: r.pane, Session: "keen", RecordPID: second.PID, RecordStart: second.Start}, r.k.Program, text); errors.Is(err, ErrNotAgent) {
			t.Errorf("the one in front, on record: %v", err)
		}
		r.shellStays()
	})
}

func TestEndingNeverEndsAProcessThatStartedAtAnotherTime(t *testing.T) {
	eachFrontRig(t, func(t *testing.T, r *frontRig) {
		found, _ := r.begin(0)
		if found.Start == "" {
			t.Fatal("no start time")
		}
		asked := found
		asked.Start = "Tue Dec  1 10:00:00 2020"
		if _, err := r.d.EndFound(context.Background(), "keen", r.pane, asked, r.k); err == nil {
			t.Error("ended")
		}
		if syscall.Kill(found.PID, 0) != nil {
			t.Error("the process that was not asked about ended")
		}
		r.shellStays()
	})
}
