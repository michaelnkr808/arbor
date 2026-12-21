package claudecode

import (
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

var tickRate = sync.OnceValues(func() (int64, bool) { return clockTicks("/proc") })

func ExactStarts(pids []int) (map[int]ExactStart, string) {
	hz, ok := tickRate()
	if !ok {
		return nil, "no tick rate in /proc/self/auxv"
	}
	boot, ok := bootInstant()
	if !ok {
		return nil, "the time since boot can't be read"
	}
	return procExactStarts("/proc", pids, boot, hz)
}

func bootInstant() (time.Time, bool) {
	now := time.Now().Round(0)
	var ts unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_BOOTTIME, &ts); err != nil {
		return time.Time{}, false
	}
	return now.Add(-time.Duration(ts.Nano())), true
}
