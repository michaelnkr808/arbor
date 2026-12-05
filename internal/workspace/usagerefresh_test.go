package workspace

import (
	"testing"
	"time"
)

func TestTheUsageRefreshLimitIsSharedByEveryWindow(t *testing.T) {
	home := t.TempDir()
	a, b := Open(home), Open(home)
	now := time.Date(2026, 11, 18, 22, 0, 0, 0, time.UTC)
	if due, _, err := a.ClaimUsageRefresh(now, 30*time.Minute); err != nil || !due {
		t.Fatalf("first: %v %v", due, err)
	}
	if due, last, _ := b.ClaimUsageRefresh(now.Add(10*time.Minute), 30*time.Minute); due || !last.Equal(now) {
		t.Errorf("the other window could refresh 10 minutes later (last %v)", last)
	}
	if due, _, _ := b.ClaimUsageRefresh(now.Add(30*time.Minute), 30*time.Minute); !due {
		t.Error("not due after 30 minutes")
	}
	// A last time in the future (the clock stepped back) does not hold refreshes off.
	if due, _, _ := a.ClaimUsageRefresh(now.Add(-2*time.Hour), 30*time.Minute); !due {
		t.Error("a future-dated last refresh held the refresh off")
	}
}
