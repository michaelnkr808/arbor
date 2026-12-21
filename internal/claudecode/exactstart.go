package claudecode

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unsafe"
)

type ExactStart struct {
	Printed string
	At      time.Time
}

func procExactStarts(root string, pids []int, boot time.Time, hz int64) (map[int]ExactStart, string) {
	btime, ok := bootTime(root)
	if !ok {
		return nil, "no btime in /proc/stat"
	}
	out := map[int]ExactStart{}
	for _, pid := range pids {
		if pid <= 1 {
			continue
		}
		if _, seen := out[pid]; seen {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(root, strconv.Itoa(pid), "stat"))
		if err != nil {
			continue
		}
		ticks, ok := startTicks(string(raw))
		if !ok {
			continue
		}
		whole := btime + ticks/hz
		out[pid] = ExactStart{
			Printed: time.Unix(whole, 0).UTC().Format(psLayout),
			At:      boot.Add(time.Duration(ticks/hz)*time.Second + time.Duration(ticks%hz)*time.Second/time.Duration(hz)),
		}
	}
	return out, ""
}

const psLayout = "Mon Jan 2 15:04:05 2006"

func startTicks(stat string) (int64, bool) {
	i := strings.LastIndexByte(stat, ')')
	if i < 0 {
		return 0, false
	}
	f := strings.Fields(stat[i+1:])
	if len(f) < 20 {
		return 0, false
	}
	n, err := strconv.ParseInt(f[19], 10, 64)
	return n, err == nil && n >= 0
}

func bootTime(root string) (int64, bool) {
	raw, err := os.ReadFile(filepath.Join(root, "stat"))
	if err != nil {
		return 0, false
	}
	for _, line := range strings.Split(string(raw), "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && f[0] == "btime" {
			n, err := strconv.ParseInt(f[1], 10, 64)
			return n, err == nil && n > 0
		}
	}
	return 0, false
}

func clockTicks(root string) (int64, bool) {
	raw, err := os.ReadFile(filepath.Join(root, "self", "auxv"))
	if err != nil {
		return 0, false
	}
	word := int(unsafe.Sizeof(uintptr(0)))
	read := func(b []byte) uint64 {
		if word == 8 {
			return binary.NativeEndian.Uint64(b)
		}
		return uint64(binary.NativeEndian.Uint32(b))
	}
	for len(raw) >= 2*word {
		key, val := read(raw[:word]), read(raw[word:2*word])
		raw = raw[2*word:]
		switch key {
		case 0:
			return 0, false
		case atClockTicks:
			return int64(val), val > 0 && val <= 1<<20
		}
	}
	return 0, false
}

const atClockTicks = 17
