package claudecode

import (
	"testing"
	"time"
)

func TestTheBootInstantFallsInTheSecondBtimeNames(t *testing.T) {
	btime, ok := bootTime("/proc")
	if !ok {
		t.Fatal("no btime in /proc/stat")
	}
	boot, ok := bootInstant()
	if !ok {
		t.Fatal("no time since boot")
	}
	if boot.Before(time.Unix(btime, 0).Add(-10*time.Millisecond)) || !boot.Before(time.Unix(btime+1, 0)) {
		t.Errorf("boot instant %v is outside the second of btime %d", boot, btime)
	}
}
