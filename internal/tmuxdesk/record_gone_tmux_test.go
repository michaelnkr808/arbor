package tmuxdesk

import (
	"context"
	"errors"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestAReplyReachesTheProgramStartedAgainByHandOnceTheOneOnRecordIsGone(t *testing.T) {
	const text = "hello from arbor, a short reply"
	for name, reused := range map[string]bool{"its process ended": false, "its number was used again": true} {
		t.Run(name, func(t *testing.T) {
			eachFrontRig(t, func(t *testing.T, r *frontRig) {
				ctx := context.Background()
				first, _ := r.begin(0)
				group, err := syscall.Getpgid(first.PID)
				if err != nil || group == r.pid {
					t.Fatalf("group %d of %d: %v", group, first.PID, err)
				}
				if err := syscall.Kill(-group, syscall.SIGKILL); err != nil {
					t.Fatal(err)
				}
				for deadline := time.Now().Add(10 * time.Second); !errors.Is(syscall.Kill(-group, 0), syscall.ESRCH); time.Sleep(50 * time.Millisecond) {
					if time.Now().After(deadline) {
						t.Fatal("its children still run")
					}
				}
				r.find(r.k, "no "+r.k.Name+" process runs in its pane now")
				r.run("send-keys", "-R", "-t", r.pane)
				r.typed("stty sane")
				second, dir := r.begin(first.PID)
				target := Target{PaneID: r.pane, Session: "keen", RecordPID: first.PID, RecordStart: first.Start}
				if reused {
					target.RecordPID, target.RecordStart = second.PID, "Tue Dec  1 10:00:00 2020"
				}
				_, err = r.d.Reply(ctx, target, r.k.Program, text)
				for deadline := time.Now().Add(5 * time.Second); !strings.Contains(took(t, dir), text); time.Sleep(50 * time.Millisecond) {
					if time.Now().After(deadline) {
						t.Fatalf("it took %q: %v", took(t, dir), err)
					}
				}
				r.shellStays()
			})
		})
	}
}

func TestAReplyWaitsWhenArborCannotReadTheProcessOnRecord(t *testing.T) {
	const text = "hello from arbor, a short reply"
	eachFrontRig(t, func(t *testing.T, r *frontRig) {
		first, dir := r.begin(0)
		target := Target{PaneID: r.pane, Session: "keen", RecordPID: first.PID, RecordStart: first.Start}
		table, start, job := r.d.ReadProcessTable, r.d.ReadStart, r.d.ReadJob
		slow := errors.New("ps timed out")
		for name, fail := range map[string]func(){
			"the process table": func() { r.d.ReadProcessTable = func(context.Context) (map[int]int, error) { return nil, slow } },
			"an empty table":    func() { r.d.ReadProcessTable = func(context.Context) (map[int]int, error) { return nil, nil } },
			"its start":         func() { r.d.ReadStart = func(int) (string, error) { return "", slow } },
			"its terminal":      func() { r.d.ReadJob = func(context.Context, int) (Job, error) { return Job{}, slow } },
		} {
			fail()
			_, err := r.d.Reply(context.Background(), target, r.k.Program, text)
			if !errors.Is(err, ErrProcessUnread) || errors.Is(err, ErrOtherInFront) {
				t.Errorf("%s: %v", name, err)
			}
			r.d.ReadProcessTable, r.d.ReadStart, r.d.ReadJob = table, start, job
		}
		time.Sleep(300 * time.Millisecond)
		if got := took(t, dir); strings.Contains(got, text) {
			t.Errorf("it took %q", got)
		}
	})
}
