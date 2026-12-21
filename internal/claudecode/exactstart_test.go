package claudecode

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"
)

const testBoot = 1796000000

func fakeProc(t *testing.T, btime int64, hz uint64, clockTick bool) string {
	t.Helper()
	root := t.TempDir()
	if btime > 0 {
		stat := "cpu  1 2 3 4\nintr 5\nbtime " + strconv.FormatInt(btime, 10) + "\nprocesses 9\n"
		if err := os.WriteFile(filepath.Join(root, "stat"), []byte(stat), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "self"), 0o755); err != nil {
		t.Fatal(err)
	}
	pairs := [][2]uint64{{6, 4096}}
	if clockTick {
		pairs = append(pairs, [2]uint64{17, hz})
	}
	pairs = append(pairs, [2]uint64{0, 0})
	word := int(unsafe.Sizeof(uintptr(0)))
	var auxv []byte
	for _, p := range pairs {
		for _, v := range p {
			b := make([]byte, word)
			if word == 8 {
				binary.NativeEndian.PutUint64(b, v)
			} else {
				binary.NativeEndian.PutUint32(b, uint32(v))
			}
			auxv = append(auxv, b...)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "self", "auxv"), auxv, 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func fakeStat(t *testing.T, root string, pid int, name string, ticks int64) {
	t.Helper()
	dir := filepath.Join(root, strconv.Itoa(pid))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f := []string{"S", "1", strconv.Itoa(pid), strconv.Itoa(pid), "34816", strconv.Itoa(pid), "4194560", "120", "0", "0", "0", "3", "1", "0", "0", "20", "0", "1", "0",
		strconv.FormatInt(ticks, 10), "4096000", "300"}
	line := strconv.Itoa(pid) + " (" + name + ") " + strings.Join(f, " ") + "\n"
	if err := os.WriteFile(filepath.Join(dir, "stat"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestExactStartsReadTheTicksAfterTheBootTime(t *testing.T) {
	root := fakeProc(t, testBoot, 100, true)
	fakeStat(t, root, 4501, "claude", 123456)
	fakeStat(t, root, 4502, "a) b (c ) d", 7)
	fakeStat(t, root, 4503, "two  words", 199)
	got, why := procExactStarts(root, []int{4501, 4502, 4503, 4501, 1, 0}, time.Unix(testBoot, 0), 100)
	if why != "" {
		t.Fatalf("why %q", why)
	}
	want := map[int]ExactStart{
		4501: {Printed: time.Unix(testBoot+1234, 0).UTC().Format(psLayout), At: time.Unix(testBoot, 0).Add(1234560 * time.Millisecond)},
		4502: {Printed: time.Unix(testBoot, 0).UTC().Format(psLayout), At: time.Unix(testBoot, 0).Add(70 * time.Millisecond)},
		4503: {Printed: time.Unix(testBoot+1, 0).UTC().Format(psLayout), At: time.Unix(testBoot, 0).Add(1990 * time.Millisecond)},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d starts, want %d: %+v", len(got), len(want), got)
	}
	for pid, w := range want {
		g, ok := got[pid]
		if !ok || g.Printed != w.Printed || !g.At.Equal(w.At) {
			t.Errorf("pid %d: got %+v, want %+v", pid, g, w)
		}
	}
}

func TestTheExactStartCountsFromTheBootInstantNotItsWholeSecond(t *testing.T) {
	root := fakeProc(t, testBoot, 100, true)
	fakeStat(t, root, 4501, "claude.real", 123456)
	boot := time.Unix(testBoot, 970*int64(time.Millisecond))
	started := boot.Add(1234560 * time.Millisecond)
	asked := started.Add(40 * time.Millisecond)
	got, _ := procExactStarts(root, []int{4501}, boot, 100)
	if got[4501].Printed != time.Unix(testBoot+1234, 0).UTC().Format(psLayout) {
		t.Errorf("printed %q, want what ps prints: the boot second plus the whole seconds of the ticks", got[4501].Printed)
	}
	if !got[4501].At.Equal(started) {
		t.Errorf("exact start %v, want %v: the ticks counted from the boot instant, not from its whole second", got[4501].At, started)
	}
	if got[4501].At.Before(asked.Add(-time.Second)) {
		t.Errorf("a claude forked 40ms before the ask, on a boot late in its second, reads %v before the ask", asked.Sub(got[4501].At))
	}
}

func TestExactStartPrintsWhatPsPrints(t *testing.T) {
	boot := time.Date(2026, 11, 6, 9, 4, 3, 0, time.UTC).Unix()
	root := fakeProc(t, boot, 250, true)
	fakeStat(t, root, 77, "sh", 250*61+249)
	all, _ := procExactStarts(root, []int{77}, time.Unix(boot, 0), 250)
	got := all[77]
	if got.Printed != "Fri Nov 6 09:05:04 2026" {
		t.Errorf("printed %q, want ps's lstart in UTC with single spaces", got.Printed)
	}
	if got.Printed != normalizeStart("Fri Nov  6 09:05:04 2026") {
		t.Errorf("printed %q does not equal ps's own text once spaces are made one", got.Printed)
	}
	if d := got.At.Sub(time.Unix(boot+61, 0)); d != 996*time.Millisecond {
		t.Errorf("exact start is %v after the printed second, want 996ms", d)
	}
}

func TestExactStartsLeaveOutWhatCantBeRead(t *testing.T) {
	root := fakeProc(t, testBoot, 100, true)
	fakeStat(t, root, 10, "gone mid read", 500)
	if err := os.Remove(filepath.Join(root, "10", "stat")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "11", "stat"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "12"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "12", "stat"), []byte("12 (cut off S 1 1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "13"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "13", "stat"), []byte("13 (short) S 1 1 1"), 0o644); err != nil {
		t.Fatal(err)
	}
	fakeStat(t, root, 14, "bad ticks", -5)
	fakeStat(t, root, 15, "fine", 100)
	got, _ := procExactStarts(root, []int{10, 11, 12, 13, 14, 15, 16}, time.Unix(testBoot, 0), 100)
	if _, ok := got[15]; !ok || len(got) != 1 {
		t.Errorf("got %+v, want only pid 15", got)
	}
}

func TestExactStartsTellAReusedPid(t *testing.T) {
	root := fakeProc(t, testBoot, 100, true)
	fakeStat(t, root, 20, "claude", 1000)
	read := func() ExactStart {
		got, _ := procExactStarts(root, []int{20}, time.Unix(testBoot, 0), 100)
		return got[20]
	}
	first := read()
	fakeStat(t, root, 20, "claude", 1250)
	second := read()
	if first.Printed == second.Printed || first.At.Equal(second.At) {
		t.Errorf("a pid reused between two reads reads the same start: %+v and %+v", first, second)
	}
	again := read()
	if again != second {
		t.Errorf("two reads of one process differ: %+v and %+v", second, again)
	}
}

func TestExactStartsNeedTheBootTimeAndTheTickRate(t *testing.T) {
	root := fakeProc(t, 0, 100, true)
	fakeStat(t, root, 30, "claude", 100)
	if got, why := procExactStarts(root, []int{30}, time.Unix(testBoot, 0), 100); got != nil || why == "" {
		t.Errorf("no boot time: got %+v, %q", got, why)
	}
	if got, why := procExactStarts(filepath.Join(t.TempDir(), "none"), []int{30}, time.Unix(testBoot, 0), 100); got != nil || why == "" {
		t.Errorf("no /proc at all: got %+v, %q", got, why)
	}
	for name, root := range map[string]string{
		"no tick rate":     fakeProc(t, testBoot, 100, false),
		"a zero tick rate": fakeProc(t, testBoot, 0, true),
	} {
		if hz, ok := clockTicks(root); ok {
			t.Errorf("%s: read %d", name, hz)
		}
	}
	if hz, ok := clockTicks(fakeProc(t, testBoot, 250, true)); !ok || hz != 250 {
		t.Errorf("tick rate %d, %v, want 250", hz, ok)
	}
}
