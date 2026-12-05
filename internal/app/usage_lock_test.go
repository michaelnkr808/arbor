package app

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/llm"
)

// Arbor's own usage save (:usage) takes the lock the agents' status lines
// take (claude_usage.lock), in the turn's command, and merges under it: a
// newer, higher figure a status line saved while Arbor waited is never
// replaced by Arbor's older one (the autopilot's hard stop reads it), and the
// screen thread never waits for the lock.
func TestArborsUsageSaveWaitsForTheStatusLinesLock(t *testing.T) {
	sc := oneScene(t, 160, 45)
	m := sc.m
	m.usage = nil
	home := m.ws.Home()
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	far := time.Now().Add(72 * time.Hour).UTC().Truncate(time.Second)
	older := time.Now().Add(-time.Minute).UTC().Truncate(time.Second)
	oldProbe := runUsageProbe
	runUsageProbe = func(context.Context) ([]llm.UsageWindow, error) {
		return []llm.UsageWindow{{Key: windowWeek, Label: "week", Used: 0.30, ResetsAt: far, SeenAt: older}}, nil
	}
	t.Cleanup(func() { runUsageProbe = oldProbe })

	// A status line's save holds the lock.
	f, err := os.OpenFile(filepath.Join(home, "claude_usage.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	cmd := m.commandUsage()
	if cmd == nil {
		t.Fatal("no usage turn was started")
	}
	got := make(chan usageProbeMsg, 1)
	go func() { got <- cmd().(usageProbeMsg) }()
	var msg usageProbeMsg
	select {
	case msg = <-got:
		t.Error("Arbor saved its figure while a status line held claude_usage.lock")
	case <-time.After(300 * time.Millisecond):
	}
	// Meanwhile the status line writes its newer, higher figure, then lets go.
	newer := older.Add(30 * time.Second)
	data := []byte(`{"seven_day": {"label": "week", "used": 0.55, "resets_at": "` + far.Format(time.RFC3339) +
		`", "seen_at": "` + newer.Format(time.RFC3339) + `"}}`)
	if err := os.WriteFile(filepath.Join(home, "claude_usage.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if msg.windows == nil {
		msg = <-got
	}
	// The answer is taken in on the screen thread without touching the lock.
	start := time.Now()
	m.handleUsageProbe(msg)
	if d := time.Since(start); d > time.Second {
		t.Errorf("taking the answer in waited %v on the screen thread", d.Round(100*time.Millisecond))
	}
	saved, err := m.ws.ClaudeUsage()
	if err != nil {
		t.Fatal(err)
	}
	if saved[windowWeek].Used != 0.55 {
		t.Errorf("saved week %v, want the status line's newer 0.55", saved[windowWeek].Used)
	}
	if m.usage[windowWeek].Used != 0.55 {
		t.Errorf("Arbor holds week %v, want the newer 0.55", m.usage[windowWeek].Used)
	}
}
