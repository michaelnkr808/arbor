package tmuxdesk

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func (r *screenRig) readResting(t *testing.T, panes []CodexPane) []string {
	t.Helper()
	r.d.ReadScreens(context.Background(), panes, 20, func(string) func(string) ScreenNote {
		return func(text string) ScreenNote {
			state := strings.TrimSpace(text)
			return ScreenNote{State: state, Rests: state == "idle"}
		}
	})
	all := calls(t, r.log)
	var asked []string
	for _, c := range all[r.seen:] {
		if c[0] == "capture-pane" {
			asked = append(asked, c[3])
		}
	}
	r.seen = len(all)
	return asked
}

func TestWorkingAgentsAreReadBeforeIdleOnesAndEveryIdleOneStillGetsItsTurn(t *testing.T) {
	r := newScreenRig(t)
	panes := screenPanes("grok", 20)
	working := map[string]bool{}
	for i := range panes {
		state := "idle"
		if i >= 16 {
			state = "working"
			working[panes[i].PaneID] = true
		}
		r.show(t, i+1, state)
	}
	r.d.ScreenTime = time.Minute
	r.readResting(t, panes)
	r.readResting(t, panes)
	r.d.ScreenTime = time.Nanosecond
	last := map[string]int{}
	worst := map[bool]int{}
	idle := map[string]bool{}
	for poll := 1; poll <= 80; poll++ {
		asked := r.readResting(t, panes)
		if len(asked) != 1 {
			t.Fatalf("read %v", asked)
		}
		p := asked[0]
		worst[working[p]] = max(worst[working[p]], poll-last[p])
		last[p] = poll
		if !working[p] {
			idle[p] = true
		}
	}
	if worst[true] > 6 {
		t.Errorf("a working agent waited %d single reads, want at most 6 with 4 working and 16 idle", worst[true])
	}
	if len(idle) != 16 || worst[false] > 64 {
		t.Errorf("%d of 16 idle agents had a turn, the longest wait %d", len(idle), worst[false])
	}
}

func TestAgentsNeverReadComeBeforeIdleOnes(t *testing.T) {
	r := newScreenRig(t)
	panes := screenPanes("muse", 6)
	for i := range panes {
		r.show(t, i+1, "idle")
	}
	r.d.ScreenTime = time.Minute
	r.readResting(t, panes[:4])
	r.readResting(t, panes[:4])
	r.d.ScreenTime = time.Nanosecond
	got := r.readResting(t, panes)
	for range 3 {
		got = append(got, r.readResting(t, panes)...)
	}
	if all := strings.Join(got, " "); !strings.Contains(all, "%5") || !strings.Contains(all, "%6") {
		t.Errorf("the first four reads were %s, want both new agents among them", all)
	}
}

func TestMeasureTheWorstWaitOfAHundred(t *testing.T) {
	each := os.Getenv("ARBOR_MEASURE_SCREENS")
	if each == "" {
		t.Skip("set ARBOR_MEASURE_SCREENS to the time one read takes")
	}
	cost, err := time.ParseDuration(each)
	if err != nil {
		t.Fatal(err)
	}
	for _, workers := range []int{10, 30, 50, 100} {
		r := newScreenRig(t)
		slow := filepath.Join(t.TempDir(), "tmux")
		if err := os.WriteFile(slow, []byte(fmt.Sprintf("#!/bin/sh\nsleep %.3f\nexec %q \"$@\"\n", cost.Seconds(), r.d.TmuxBin)), 0o755); err != nil {
			t.Fatal(err)
		}
		panes := screenPanes("grok", 100)
		for i := range panes {
			state := "idle"
			if i%(100/workers) == 0 {
				state = "working"
			}
			r.show(t, i+1, state)
		}
		r.d.ScreenTime = time.Minute
		r.readResting(t, panes)
		r.readResting(t, panes)
		r.d.TmuxBin, r.d.ScreenTime = slow, 0
		last, worst := map[string]int{}, map[bool]int{}
		reads := 0
		for poll := 1; poll <= 30; poll++ {
			for _, p := range r.readResting(t, panes) {
				var n int
				_, _ = fmt.Sscanf(p, "%%%d", &n)
				w := (n-1)%(100/workers) == 0
				worst[w] = max(worst[w], poll-last[p])
				last[p] = poll
				reads++
			}
		}
		t.Logf("%d of 100 at work, %s a read: %d reads a poll, a working agent is read every %d polls at worst, an idle one every %d", workers, each, reads/30, worst[true], worst[false])
	}
}
