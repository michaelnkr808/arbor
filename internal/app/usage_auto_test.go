package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type autoRig struct {
	m      *Model
	now    time.Time
	probes *atomic.Int32
}

func newAutoRig(t *testing.T) *autoRig {
	t.Helper()
	m := oneScene(t, 160, 45).m
	r := &autoRig{m: m, now: time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC), probes: &atomic.Int32{}}
	m.one.now = func() time.Time { return r.now }
	m.usage = nil
	oldPath, oldProbe, oldAuto := usageClaudeOnPath, runUsageProbe, usageAuto
	usageClaudeOnPath = func() bool { return true }
	usageAuto = true
	r.setProbe(func(context.Context) ([]llm.UsageWindow, error) {
		return []llm.UsageWindow{
			{Key: windowFiveHour, Label: "5 hours", Used: 0.1, ResetsAt: r.now.Add(3 * time.Hour), SeenAt: r.now},
			{Key: windowWeek, Label: "week", Used: 0.4, ResetsAt: r.now.Add(72 * time.Hour), SeenAt: r.now},
		}, nil
	})
	t.Cleanup(func() { usageClaudeOnPath, runUsageProbe, usageAuto = oldPath, oldProbe, oldAuto })
	return r
}

func (r *autoRig) setProbe(f func(context.Context) ([]llm.UsageWindow, error)) {
	runUsageProbe = func(ctx context.Context) ([]llm.UsageWindow, error) {
		r.probes.Add(1)
		return f(ctx)
	}
}

func (r *autoRig) run(t *testing.T) bool {
	t.Helper()
	cmd := r.m.usageAutoCmd()
	if cmd == nil {
		return false
	}
	r.m.handleUsageAuto(cmd().(usageAutoMsg))
	return true
}

func TestUsageAutoProbesAStaleFigureOnce(t *testing.T) {
	r := newAutoRig(t)
	if !r.run(t) || r.probes.Load() != 1 {
		t.Fatalf("a missing figure should be probed once, probes %d", r.probes.Load())
	}
	if r.m.usage[windowWeek].Used != 0.4 {
		t.Errorf("the figure was not kept: %+v", r.m.usage)
	}
	saved, _ := r.m.ws.ClaudeUsage()
	if saved[windowWeek].Used != 0.4 {
		t.Errorf("the figure was not saved: %+v", saved)
	}
	if r.m.usageAutoCmd() != nil {
		t.Error("a fresh figure needs no probe")
	}
}

func TestUsageAutoProbesAtMostEveryFifteenMinutes(t *testing.T) {
	r := newAutoRig(t)
	r.run(t)
	r.now = r.now.Add(14 * time.Minute)
	r.m.usage = nil
	if r.run(t); r.probes.Load() != 1 {
		t.Errorf("a second probe after 14 minutes: %d", r.probes.Load())
	}
	r.now = r.now.Add(2 * time.Minute)
	r.m.usageAutoNext = time.Time{}
	if r.run(t); r.probes.Load() != 2 {
		t.Errorf("no probe after 16 minutes: %d", r.probes.Load())
	}
}

func TestUsageAutoTwoWindowsProbeOnce(t *testing.T) {
	r := newAutoRig(t)
	ws := r.m.ws
	cmd1 := r.m.usageAutoCmd()
	r.m.usageAutoBusy, r.m.usageAutoNext = false, time.Time{}
	cmd2 := r.m.usageAutoCmd()
	if cmd1 == nil || cmd2 == nil {
		t.Fatal("both windows should want a probe")
	}
	var wg sync.WaitGroup
	for _, c := range []func() any{func() any { return cmd1() }, func() any { return cmd2() }} {
		wg.Add(1)
		go func() { defer wg.Done(); c() }()
	}
	wg.Wait()
	if r.probes.Load() != 1 {
		t.Errorf("two windows probed %d times", r.probes.Load())
	}
	if due, _, err := ws.ClaimUsageRefresh(r.now.Add(time.Minute), 30*time.Minute); err != nil || due {
		t.Errorf("the autopilot's claim must see the automatic probe: due %v err %v", due, err)
	}
}

func TestUsageAutoSkipsWhenAStatusLineFigureIsFresh(t *testing.T) {
	r := newAutoRig(t)
	fresh := r.now.Add(-2 * time.Minute)
	if _, err := r.m.ws.MergeClaudeUsage(map[string]workspace.UsageFigure{
		windowFiveHour: {Label: "5 hours", Used: 0.2, ResetsAt: r.now.Add(time.Hour), SeenAt: fresh},
		windowWeek:     {Label: "week", Used: 0.5, ResetsAt: r.now.Add(48 * time.Hour), SeenAt: fresh},
	}); err != nil {
		t.Fatal(err)
	}
	r.run(t)
	if r.probes.Load() != 0 {
		t.Errorf("probed although the status line had a fresh figure: %d", r.probes.Load())
	}
	if r.m.usage[windowWeek].Used != 0.5 {
		t.Errorf("the status line's figure was not taken in: %+v", r.m.usage)
	}
}

func TestUsageAutoBacksOffAfterAFailure(t *testing.T) {
	r := newAutoRig(t)
	r.setProbe(func(context.Context) ([]llm.UsageWindow, error) { return nil, errors.New("boom") })
	r.run(t)
	r.now = r.now.Add(29 * time.Minute)
	if r.m.usageAutoCmd() != nil {
		t.Error("probing again inside the backoff")
	}
	r.now = r.now.Add(2 * time.Minute)
	if !r.run(t) || r.probes.Load() != 2 {
		t.Errorf("no probe after the backoff, probes %d", r.probes.Load())
	}
}

func TestUsageAutoWaitsLongWhenNotSignedIn(t *testing.T) {
	r := newAutoRig(t)
	r.setProbe(func(context.Context) ([]llm.UsageWindow, error) {
		return nil, errors.New("Not logged in · Please run /login")
	})
	r.run(t)
	r.now = r.now.Add(5 * time.Hour)
	if r.m.usageAutoCmd() != nil {
		t.Error("probing again while signed out")
	}
	r.now = r.now.Add(2 * time.Hour)
	if r.m.usageAutoCmd() == nil {
		t.Error("never trying again")
	}
}

func TestUsageAutoNeverProbesWithoutClaudeOrWhenOff(t *testing.T) {
	r := newAutoRig(t)
	usageClaudeOnPath = func() bool { return false }
	if r.run(t) || r.probes.Load() != 0 {
		t.Error("probed without claude installed")
	}
	usageClaudeOnPath = func() bool { return true }
	r.m.usageAutoBusy, r.m.usageAutoNext = false, time.Time{}
	r.m.keys.Settings.UsageAutoOff = true
	if r.run(t) || r.probes.Load() != 0 {
		t.Error("probed with the setting off")
	}
	r.m.keys.Settings.UsageAutoOff = false
	if !r.run(t) || r.probes.Load() != 1 {
		t.Error("the setting back on did not probe")
	}
}

func TestUsageAutoNeedsBothWindowsAndFollowsAReset(t *testing.T) {
	now := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	week := workspace.UsageFigure{Used: 0.4, ResetsAt: now.Add(time.Hour * 48), SeenAt: now.Add(-time.Minute)}
	five := workspace.UsageFigure{Used: 0.1, ResetsAt: now.Add(time.Hour), SeenAt: now.Add(-time.Minute)}
	if usageStale(map[string]workspace.UsageFigure{windowWeek: week, windowFiveHour: five}, now, true) {
		t.Error("fresh figures read as stale")
	}
	if !usageStale(map[string]workspace.UsageFigure{windowWeek: week}, now, true) || usageStale(map[string]workspace.UsageFigure{windowWeek: week}, now, false) {
		t.Error("a missing window should read as stale")
	}
	five.ResetsAt = now.Add(-time.Minute)
	if !usageStale(map[string]workspace.UsageFigure{windowWeek: week, windowFiveHour: five}, now, true) {
		t.Error("a window that reset since should read as stale")
	}
}

func TestUsageAgeWords(t *testing.T) {
	for d, want := range map[time.Duration]string{
		10 * time.Second: "just now",
		3 * time.Minute:  "3 min ago",
		59 * time.Minute: "59 min ago",
		61 * time.Minute: "old",
		30 * time.Hour:   "old",
	} {
		if got := usageAge(d); got != want {
			t.Errorf("%v = %q, want %q", d, got, want)
		}
	}
}

func TestHomeFigureAndUsagePageShowTheClaudeFigureAge(t *testing.T) {
	m := oneScene(t, 160, 45).m
	now := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	m.one.now = func() time.Time { return now }
	withUsage(m)
	set := func(age time.Duration) {
		for k, w := range m.usage {
			w.SeenAt, w.ResetsAt = now.Add(-age), now.Add(48*time.Hour)
			m.usage[k] = w
		}
	}
	set(5 * time.Minute)
	forms, _ := m.oneUsageFigure()
	if forms[0] != "Claude wk 42% used, 5 min ago · Codex 5h 3% used" {
		t.Errorf("fresh form: %q", forms[0])
	}
	if got := m.oneUsageDetails(80); !strings.Contains(got, "seen 5 minutes ago") || strings.Contains(got, "old") {
		t.Errorf("usage page: %s", got)
	}
	set(3 * time.Hour)
	forms, _ = m.oneUsageFigure()
	if forms[0] != "Claude wk 42% used, old · Codex 5h 3% used" {
		t.Errorf("old form: %q", forms[0])
	}
	if got := m.oneUsageDetails(80); !strings.Contains(got, "seen 3 hours ago · old") {
		t.Errorf("usage page: %s", got)
	}
}

func TestUsageAutoOneWindowAnswerSettles(t *testing.T) {
	r := newAutoRig(t)
	r.setProbe(func(context.Context) ([]llm.UsageWindow, error) {
		return []llm.UsageWindow{{Key: windowWeek, Label: "week", Used: 0.4, ResetsAt: r.now.Add(72 * time.Hour), SeenAt: r.now}}, nil
	})
	r.run(t)
	r.now = r.now.Add(5 * time.Minute)
	r.m.usageAutoNext = time.Time{}
	if r.m.usageAutoCmd() != nil {
		t.Error("a one-window answer left the figure stale")
	}
	r.now = r.now.Add(11 * time.Minute)
	if !r.run(t) || r.probes.Load() != 2 {
		t.Errorf("an old one-window figure was not probed again, probes %d", r.probes.Load())
	}
}

func TestUsageAutoBackoffIsSharedThroughTheClaim(t *testing.T) {
	r := newAutoRig(t)
	r.setProbe(func(context.Context) ([]llm.UsageWindow, error) {
		return nil, errors.New("Not logged in · Please run /login")
	})
	r.run(t)
	r.now = r.now.Add(time.Hour)
	r.m.usageAutoBusy, r.m.usageAutoNext, r.m.usageAutoOK = false, time.Time{}, time.Time{}
	if r.run(t); r.probes.Load() != 1 {
		t.Errorf("another window or a restart probed during the signed-out pause: %d", r.probes.Load())
	}
	if due, _, err := r.m.ws.ClaimUsageRefresh(r.now, 30*time.Minute); err != nil || due {
		t.Errorf("the autopilot's claim ignored the pause: due %v err %v", due, err)
	}
	r.now = r.now.Add(6 * time.Hour)
	r.m.usageAutoBusy, r.m.usageAutoNext = false, time.Time{}
	if !r.run(t) || r.probes.Load() != 2 {
		t.Errorf("no probe after the pause, probes %d", r.probes.Load())
	}
}

func TestUsageSavedFigureClearsTheSharedPause(t *testing.T) {
	r := newAutoRig(t)
	r.setProbe(func(context.Context) ([]llm.UsageWindow, error) { return nil, errors.New("boom") })
	r.run(t)
	if due, _, _ := r.m.ws.ClaimUsageRefresh(r.now.Add(20*time.Minute), 15*time.Minute); due {
		t.Fatal("the failed probe set no pause")
	}
	if _, err := saveUsage(r.m.ws, []llm.UsageWindow{{Key: windowWeek, Label: "week", Used: 0.3, SeenAt: r.now}}); err != nil {
		t.Fatal(err)
	}
	if due, _, err := r.m.ws.ClaimUsageRefresh(r.now.Add(20*time.Minute), 15*time.Minute); err != nil || !due {
		t.Errorf("a saved figure left the pause in place: due %v err %v", due, err)
	}
}
