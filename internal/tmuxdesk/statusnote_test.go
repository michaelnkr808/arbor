package tmuxdesk

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// The status note on a real tmux (a private server, no config file): attach
// turns a viewed session's status line off and puts it back as it was.

// statusSetup is a private server with a session "agent", its id, a runner
// whose processes are those in alive, and a snapshot of every option table
// that matters (the session's own, its window's, the global session and
// window ones).
func statusSetup(t *testing.T) (r StatusRunner, run func(...string) string, id string, alive *statusAlive, snapshot func() string) {
	t.Helper()
	d, run := privateDesk(t)
	run("new-session", "-d", "-s", "agent", "sleep", "600")
	id = strings.TrimSpace(run("display-message", "-p", "-t", "=agent:", "#{session_id}"))
	alive = &statusAlive{m: map[int]int64{}, parents: map[int]int{}, desk: d}
	r = StatusRunner{
		Tmux:    func(args ...string) (string, error) { return d.tmux(context.Background(), d.Timeout, args...) },
		Starts:  alive.starts,
		Parents: alive.parentsOf,
	}
	snapshot = func() string {
		return run("show-options", "-t", id) + "--\n" + run("show-options", "-w", "-t", id) + "--\n" +
			run("show-options", "-g") + "--\n" + run("show-options", "-gw")
	}
	return r, run, id, alive, snapshot
}

// statusAlive is the fake process table: pid to start time, and the parent
// of each tmux client a test started (a client missing from it has a parent
// that is no viewer: someone at this computer).
type statusAlive struct {
	mu      sync.Mutex
	m       map[int]int64
	parents map[int]int
	desk    *Desk // the private server, for statusClient
}

func (a *statusAlive) parentsOf(pids []int) (map[int]int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	res := map[int]int{}
	for _, p := range pids {
		if pp, ok := a.parents[p]; ok {
			res[p] = pp
		}
	}
	return res, nil
}

func (a *statusAlive) add(v StatusViewer) StatusViewer {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.m[v.PID] = v.Start
	return v
}

func (a *statusAlive) kill(v StatusViewer) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.m, v.PID)
}

func (a *statusAlive) starts(pids []int) (map[int]int64, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	res := map[int]int64{}
	for _, p := range pids {
		if s, ok := a.m[p]; ok {
			res[p] = s
		}
	}
	return res, nil
}

// own is the session's own status ("" when not set on it).
func own(run func(...string) string, id string) string {
	return strings.TrimSpace(run("show-options", "-q", "-v", "-t", id, "status"))
}

func notes(run func(...string) string, id string) string {
	return strings.TrimSpace(run("display-message", "-p", "-t", id, "[#{"+StatusPrevOption+"}][#{"+StatusViewersOption+"}]"))
}

func TestStatusOffAndBackWhenNotSetOnTheSession(t *testing.T) {
	r, run, id, alive, snapshot := statusSetup(t)
	before := snapshot()
	v := alive.add(StatusViewer{PID: 4242, Start: 1700000000})
	on, err := r.StatusOff(id, v)
	if !on || err != nil {
		t.Fatalf("StatusOff = %v %v", on, err)
	}
	if got := own(run, id); got != "off" {
		t.Errorf("status on the session %q, want off", got)
	}
	if got := notes(run, id); got != "[-][.4242-1700000000]" {
		t.Errorf("notes %q", got)
	}
	if err := r.StatusBack(id, &v); err != nil {
		t.Fatal(err)
	}
	if got := own(run, id); got != "" {
		t.Errorf("status on the session %q, want none (it follows the global one again)", got)
	}
	if after := snapshot(); after != before {
		t.Errorf("options differ:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

func TestStatusBackPutsTheSessionsOwnValueBack(t *testing.T) {
	r, run, id, alive, snapshot := statusSetup(t)
	run("set-option", "-t", id, "status", "2")
	before := snapshot()
	v := alive.add(StatusViewer{PID: 4242, Start: 1700000000})
	if on, err := r.StatusOff(id, v); !on || err != nil {
		t.Fatalf("StatusOff = %v %v", on, err)
	}
	if got := notes(run, id); got != "[2][.4242-1700000000]" {
		t.Errorf("notes %q", got)
	}
	r.StatusBack(id, &v)
	if got := own(run, id); got != "2" {
		t.Errorf("status %q, want 2", got)
	}
	if after := snapshot(); after != before {
		t.Errorf("options differ:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// Two viewers: the second does not write "off" over the note, and the bar
// comes back only when the last one goes, in either order.
func TestStatusTwoViewersInBothOrders(t *testing.T) {
	for _, firstOut := range []bool{true, false} {
		r, run, id, alive, snapshot := statusSetup(t)
		before := snapshot()
		a := alive.add(StatusViewer{PID: 100, Start: 1700000000})
		b := alive.add(StatusViewer{PID: 200, Start: 1700000005})
		r.StatusOff(id, a)
		if on, err := r.StatusOff(id, b); !on || err != nil {
			t.Fatalf("second StatusOff = %v %v", on, err)
		}
		if got := notes(run, id); got != "[-][.100-1700000000.200-1700000005]" {
			t.Errorf("notes %q", got)
		}
		first, second := a, b
		if !firstOut {
			first, second = b, a
		}
		r.StatusBack(id, &first)
		if got := own(run, id); got != "off" {
			t.Errorf("one viewer left: status %q, want still off", got)
		}
		r.StatusBack(id, &second)
		if got, n := own(run, id), notes(run, id); got != "" || n != "[][]" {
			t.Errorf("both gone: status %q notes %q", got, n)
		}
		if after := snapshot(); after != before {
			t.Errorf("options differ:\nbefore:\n%s\nafter:\n%s", before, after)
		}
	}
}

// Many viewers coming and going at once lose nobody and leave nothing.
func TestStatusViewersAtOnce(t *testing.T) {
	r, run, id, alive, snapshot := statusSetup(t)
	before := snapshot()
	var vs []StatusViewer
	for i := 0; i < 8; i++ {
		vs = append(vs, alive.add(StatusViewer{PID: 300 + i, Start: 1700000000 + int64(i)}))
	}
	var wg sync.WaitGroup
	for _, v := range vs {
		wg.Add(1)
		go func(v StatusViewer) { defer wg.Done(); r.StatusOff(id, v) }(v)
	}
	wg.Wait()
	if got := notes(run, id); !strings.HasPrefix(got, "[-][") || strings.Count(got, ".") != len(vs) {
		t.Fatalf("notes after %d at once: %q", len(vs), got)
	}
	for _, v := range vs {
		wg.Add(1)
		go func(v StatusViewer) { defer wg.Done(); r.StatusBack(id, &v) }(v)
	}
	wg.Wait()
	if got, n := own(run, id), notes(run, id); got != "" || n != "[][]" {
		t.Errorf("all gone: status %q notes %q", got, n)
	}
	if after := snapshot(); after != before {
		t.Errorf("options differ:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// A viewer that died without putting the bar back (its process is gone, or
// its pid now belongs to another process) does not hold it off: the heal puts
// it back. A live viewer keeps it off.
func TestStatusHealDropsDeadViewers(t *testing.T) {
	r, run, id, alive, _ := statusSetup(t)
	v := alive.add(StatusViewer{PID: 500, Start: 1700000000})
	r.StatusOff(id, v)
	r.StatusHeal([]string{id})
	if got := own(run, id); got != "off" {
		t.Fatalf("a live viewer's bar was put back: %q", got)
	}
	alive.add(StatusViewer{PID: 500, Start: 1700009999}) // the pid, reused
	r.StatusHeal([]string{id})
	if got, n := own(run, id), notes(run, id); got != "" || n != "[][]" {
		t.Errorf("after the heal: status %q notes %q", got, n)
	}
	v2 := alive.add(StatusViewer{PID: 501, Start: 1700000000})
	r.StatusOff(id, v2)
	alive.kill(v2)
	r.StatusHeal([]string{id})
	if got, n := own(run, id), notes(run, id); got != "" || n != "[][]" {
		t.Errorf("after the heal of a gone viewer: status %q notes %q", got, n)
	}
}

// The owner changed the status while it was viewed: their value stays, only
// the notes go.
func TestStatusBackLeavesTheOwnersChange(t *testing.T) {
	r, run, id, alive, _ := statusSetup(t)
	v := alive.add(StatusViewer{PID: 600, Start: 1700000000})
	r.StatusOff(id, v)
	run("set-option", "-t", id, "status", "3")
	r.StatusBack(id, &v)
	if got, n := own(run, id), notes(run, id); got != "3" || n != "[][]" {
		t.Errorf("status %q notes %q, want the owner's 3 and no notes", got, n)
	}
	r.StatusOff(id, v)
	run("set-option", "-u", "-t", id, "status")
	r.StatusBack(id, &v)
	if got, n := own(run, id), notes(run, id); got != "" || n != "[][]" {
		t.Errorf("status %q notes %q, want none set and no notes", got, n)
	}
}

// A session whose status is already off (on it, or globally) gets nothing.
func TestStatusAlreadyOffWritesNothing(t *testing.T) {
	r, run, id, alive, snapshot := statusSetup(t)
	v := alive.add(StatusViewer{PID: 700, Start: 1700000000})
	run("set-option", "-t", id, "status", "off")
	before := snapshot()
	if on, err := r.StatusOff(id, v); on || err != nil {
		t.Errorf("StatusOff on an off session = %v %v", on, err)
	}
	if after := snapshot(); after != before {
		t.Errorf("options changed:\n%s\n%s", before, after)
	}
	run("set-option", "-u", "-t", id, "status")
	run("set-option", "-g", "status", "off")
	before = snapshot()
	if on, err := r.StatusOff(id, v); on || err != nil {
		t.Errorf("StatusOff with the global status off = %v %v", on, err)
	}
	if after := snapshot(); after != before {
		t.Errorf("options changed:\n%s\n%s", before, after)
	}
}

// Arbor's own session (it carries @arbor-desk) is never changed.
func TestStatusNeverOnArborsSession(t *testing.T) {
	r, run, id, alive, snapshot := statusSetup(t)
	run("set-option", "-t", id, "@arbor-desk", "1")
	before := snapshot()
	v := alive.add(StatusViewer{PID: 800, Start: 1700000000})
	if on, err := r.StatusOff(id, v); on || err != nil {
		t.Errorf("StatusOff on Arbor's session = %v %v", on, err)
	}
	r.StatusBack(id, &v)
	if after := snapshot(); after != before {
		t.Errorf("Arbor's session changed:\n%s\n%s", before, after)
	}
}

// Every change goes to the session by its id: renamed while viewed, it still
// gets its bar back, and nothing else does. Only ids are taken.
func TestStatusFollowsTheSessionIdThroughARename(t *testing.T) {
	r, run, id, alive, _ := statusSetup(t)
	v := alive.add(StatusViewer{PID: 900, Start: 1700000000})
	r.StatusOff(id, v)
	run("rename-session", "-t", id, "renamed")
	run("new-session", "-d", "-s", "agent", "sleep", "600") // a new session takes the old name
	r.StatusBack(id, &v)
	if got := own(run, id); got != "" {
		t.Errorf("the renamed session's status %q", got)
	}
	if got := own(run, "=agent:"); got != "" {
		t.Errorf("the new session called agent got status %q", got)
	}
	for _, bad := range []string{"=agent", "agent", "$1;", "$x", ""} {
		if on, err := r.StatusOff(bad, v); on || err == nil {
			t.Errorf("StatusOff(%q) = %v %v", bad, on, err)
		}
	}
}

// The running Arbor learns of a bar to put back from the list-sessions it
// makes every poll, and a read-only Desk never puts anything back.
func TestServerStartNotesAndHealStatus(t *testing.T) {
	d, run := privateDesk(t)
	run("new-session", "-d", "-s", "agent", "sleep", "600")
	id := strings.TrimSpace(run("display-message", "-p", "-t", "=agent:", "#{session_id}"))
	start, running, noted, err := d.ServerStartNotes(context.Background())
	if err != nil || !running || len(noted) != 0 || !strings.Contains(start, ":") || strings.Contains(start, "\t") {
		t.Fatalf("ServerStartNotes = %q %v %q %v", start, running, noted, err)
	}
	// A viewer that is gone (no such process) left the bar off.
	run("set-option", "-t", id, "status", "off", ";", "set-option", "-t", id, StatusPrevOption, "-", ";",
		"set-option", "-t", id, StatusViewersOption, ".999999-1")
	_, _, noted, _ = d.ServerStartNotes(context.Background())
	if strings.Join(noted, " ") != id {
		t.Fatalf("noted %q, want %s", noted, id)
	}
	d.ReadOnly = true
	d.HealStatus(context.Background(), noted)
	if got := own(run, id); got != "off" {
		t.Errorf("a read-only Desk changed the status: %q", got)
	}
	d.ReadOnly = false
	d.HealStatus(context.Background(), noted)
	if got, n := own(run, id), notes(run, id); got != "" || n != "[][]" {
		t.Errorf("after the heal: status %q notes %q", got, n)
	}
}

// Only an arbor attach run counts as a live viewer: its start time is read,
// a process that is gone or is something else is missing.
func TestViewerStarts(t *testing.T) {
	// A stand-in whose command line ends like arbor attach's.
	viewer := exec.Command("/bin/sh", "-c", "sleep 30; :", "arbor", "attach", "%12") // "; :" keeps sh from becoming sleep
	if err := viewer.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { viewer.Process.Kill(); viewer.Wait() })
	gone := 0
	for p := 99998; p > 1000; p-- { // a pid no process has (macOS ps refuses any above 99999)
		if syscall.Kill(p, 0) == syscall.ESRCH {
			gone = p
			break
		}
	}
	vp := viewer.Process.Pid
	// On Linux the child can still show the test binary's command line for an
	// instant (before it execs the shell), so wait until the stand-in is
	// recognised by its real command line before judging anything.
	deadline := time.Now().Add(10 * time.Second)
	for {
		if one, err := ViewerStarts(context.Background(), []int{vp}); err == nil && one[vp] > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the stand-in %d never showed an arbor attach command line", vp)
		}
		time.Sleep(5 * time.Millisecond)
	}
	m, err := ViewerStarts(context.Background(), []int{vp, os.Getpid(), gone, 999999})
	if err != nil {
		t.Fatal(err)
	}
	if m[vp] <= 0 || len(m) != 1 {
		t.Errorf("ViewerStarts = %v, want only the stand-in %d (not this test, nor processes that do not run)", m, vp)
	}
	again, _ := ViewerStarts(context.Background(), []int{vp})
	if again[vp] != m[vp] {
		t.Errorf("the start time changed between two reads: %v %v", m, again)
	}
	got := parseViewerStarts("  123 Fri Nov 20 09:10:07 2026 /usr/bin/arbor --config-dir /x attach %12\n" +
		"  45 Mon Jan  5 01:02:03 2026 arbor attach %3\n" +
		"  46 Mon Jan  5 01:02:03 2026 vim attach.go\n" +
		"  47 Mon Jan  5 01:02:03 2026 sleep 30\njunk\n")
	if len(got) != 2 || got[123] == 0 || got[45] == 0 {
		t.Errorf("parseViewerStarts = %v", got)
	}
}

// On Linux the start stamp comes from /proc (ticks since boot, which a clock
// step can't move): a fake /proc tree shows how it is read.
func TestProcViewerStarts(t *testing.T) {
	root := t.TempDir()
	put := func(pid, stat, cmdline string) {
		dir := filepath.Join(root, pid)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(dir, "stat"), []byte(stat), 0o644)
		os.WriteFile(filepath.Join(dir, "cmdline"), []byte(cmdline), 0o644)
	}
	// field 22 (the start time) is 98765; the name holds spaces and ")".
	fields := " S 1 100 100 0 -1 4194304 1 0 0 0 0 0 0 0 20 0 1 0 98765 1000 10\n"
	put("self", "1 (go)"+fields, "go\x00test\x00")
	put("123", "123 (arbor) x (y)"+fields, "/usr/bin/arbor\x00--config-dir\x00/h\x00attach\x00%12\x00")
	put("124", "124 (vim)"+fields, "vim\x00attach.go\x00") // not attach
	put("125", "125 (arbor)", "arbor\x00attach\x00%3\x00") // a stat with no start
	got, err := procViewerStarts(root, []int{123, 124, 125, 126})
	if err != nil || len(got) != 1 || got[123] != 98765 {
		t.Errorf("procViewerStarts = %v %v, want only 123 at 98765", got, err)
	}
	if _, err := procViewerStarts(filepath.Join(root, "missing"), []int{123}); err == nil {
		t.Error("no /proc at all is not an error: every viewer would look gone")
	}
	if n, ok := procStart("7 (a b) c) R 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 4242 x"); !ok || n != 4242 {
		t.Errorf("procStart = %d %v", n, ok)
	}
}

// A viewers note not in attach's own format (only a hand could write one) is
// replaced at once by the viewers in it that still run, without retrying.
func TestStatusBackMendsAViewersNoteItDidNotWrite(t *testing.T) {
	r, run, id, alive, _ := statusSetup(t)
	v := alive.add(StatusViewer{PID: 950, Start: 1700000000})
	r.StatusOff(id, v)
	run("set-option", "-t", id, StatusViewersOption, ".950-1700000000,junk}")
	calls := 0
	inner := r.Tmux
	r.Tmux = func(args ...string) (string, error) { calls++; return inner(args...) }
	r.StatusBack(id, &v)
	if got, n := own(run, id), notes(run, id); got != "" || n != "[][]" {
		t.Errorf("status %q notes %q", got, n)
	}
	if calls > 12 {
		t.Errorf("%d tmux calls to mend it", calls)
	}
}

// shownNote is the shown note ("" when not set).
func shownNote(run func(...string) string, id string) string {
	return strings.TrimSpace(run("display-message", "-p", "-t", id, "#{"+StatusShownOption+"}"))
}

// noNotes is true when none of the three notes is left.
func noNotes(run func(...string) string, id string) bool {
	return strings.TrimSpace(run("display-message", "-p", "-t", id,
		"[#{"+StatusPrevOption+"}][#{"+StatusViewersOption+"}][#{"+StatusShownOption+"}]")) == "[][][]"
}

// statusClient attaches a real tmux client to session id on the test's
// private server: a control-mode client, which needs no terminal. parent is
// the viewer whose client it is (its parent process, as the fake process
// table says), or 0 for someone's at this computer. stop detaches it and waits
// until tmux has let it go.
func statusClient(t *testing.T, alive *statusAlive, id string, parent int) (stop func()) {
	t.Helper()
	d := alive.desk
	cmd := exec.Command(d.TmuxBin, "-L", d.Socket, "-f", "/dev/null", "-C", "attach-session", "-t", id)
	for _, kv := range cleanEnv() {
		if !strings.HasPrefix(kv, "TMUX=") && !strings.HasPrefix(kv, "TMUX_PANE=") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	if parent != 0 {
		alive.mu.Lock()
		alive.parents[pid] = parent
		alive.mu.Unlock()
	}
	listed := func() bool {
		out, _ := d.tmux(context.Background(), d.Timeout, "list-clients", "-F", "#{client_pid}")
		return slices.Contains(strings.Fields(out), strconv.Itoa(pid))
	}
	for i := 0; !listed(); i++ {
		if i > 200 {
			t.Fatalf("the client %d never attached", pid)
		}
		time.Sleep(10 * time.Millisecond)
	}
	stopped := false
	stop = func() {
		if stopped {
			return
		}
		stopped = true
		in.Close()
		cmd.Wait()
		for i := 0; listed(); i++ {
			if i > 200 {
				t.Fatalf("the client %d never left", pid)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	t.Cleanup(stop)
	return stop
}

// writes counts the changes a runner sends (if-shell commands).
func writes(r *StatusRunner) *int {
	n := new(int)
	inner := r.Tmux
	r.Tmux = func(args ...string) (string, error) {
		if slices.Contains(args, "if-shell") {
			*n++
		}
		return inner(args...)
	}
	return n
}

// A viewer that arrives while someone at this computer is on the session
// leaves the bar as it is; the notes say it is shown. When that person goes,
// the poll hides it; when they come back, it shows it again; and when the
// viewer goes, everything is as before.
func TestStatusViewerArrivesWhileSomeoneHereLooks(t *testing.T) {
	for _, before := range []string{"", "2"} {
		r, run, id, alive, snapshot := statusSetup(t)
		if before != "" {
			run("set-option", "-t", id, "status", before)
		}
		was := snapshot()
		here := statusClient(t, alive, id, 0)
		v := alive.add(StatusViewer{PID: 1100, Start: 1700000000})
		if on, err := r.StatusOff(id, v); !on || err != nil {
			t.Fatalf("StatusOff = %v %v", on, err)
		}
		mine := statusClient(t, alive, id, v.PID) // the viewer's own client
		if got, s := own(run, id), shownNote(run, id); got != before || s != "1" {
			t.Errorf("own %q: with someone here the status is %q (shown note %q), want %q and shown", before, got, s, before)
		}
		r.StatusHeal([]string{id})
		if got := own(run, id); got != before {
			t.Errorf("own %q: the poll hid the bar with someone here: %q", before, got)
		}
		here()
		r.StatusHeal([]string{id})
		if got, s := own(run, id), shownNote(run, id); got != "off" || s != "" {
			t.Errorf("own %q: they left, the poll left status %q shown %q, want off", before, got, s)
		}
		here = statusClient(t, alive, id, 0)
		r.StatusHeal([]string{id})
		if got, s := own(run, id), shownNote(run, id); got != before || s != "1" {
			t.Errorf("own %q: they came back, status %q shown %q", before, got, s)
		}
		mine()
		r.StatusBack(id, &v)
		here()
		if after := snapshot(); after != was || !noNotes(run, id) {
			t.Errorf("own %q: options differ:\nbefore:\n%s\nafter:\n%s", before, was, after)
		}
	}
}

// Someone at this computer arrives while the bar is hidden for a viewer: the
// poll shows it, exactly as it was, and hides it again when they go. The
// viewer's own client never counts as someone here.
func TestStatusLocalClientArrivesMidView(t *testing.T) {
	for _, before := range []string{"", "on", "2"} {
		r, run, id, alive, snapshot := statusSetup(t)
		if before != "" {
			run("set-option", "-t", id, "status", before)
		}
		was := snapshot()
		v := alive.add(StatusViewer{PID: 1200, Start: 1700000000})
		r.StatusOff(id, v)
		mine := statusClient(t, alive, id, v.PID)
		r.StatusHeal([]string{id})
		if got := own(run, id); got != "off" {
			t.Fatalf("own %q: the viewer's own client showed the bar: %q", before, got)
		}
		here := statusClient(t, alive, id, 0)
		r.StatusHeal([]string{id})
		if got, s := own(run, id), shownNote(run, id); got != before || s != "1" {
			t.Errorf("own %q: someone here, the poll left status %q shown %q", before, got, s)
		}
		here()
		r.StatusHeal([]string{id})
		if got, s := own(run, id), shownNote(run, id); got != "off" || s != "" {
			t.Errorf("own %q: they left, status %q shown %q, want hidden again", before, got, s)
		}
		mine()
		r.StatusBack(id, &v)
		if after := snapshot(); after != was || !noNotes(run, id) {
			t.Errorf("own %q: options differ:\nbefore:\n%s\nafter:\n%s", before, was, after)
		}
	}
}

// The last viewer goes, from either state: the bar is exactly as before and
// all of Arbor's notes are gone. Also when it is killed outright (kill -9),
// from either state: the poll does it, even with its client left behind
// (orphaned, it is nobody's viewer any more).
func TestStatusLastViewerLeavesOrDiesFromEachState(t *testing.T) {
	for _, shown := range []bool{false, true} {
		for _, killed := range []bool{false, true} {
			for _, before := range []string{"", "2"} {
				name := fmt.Sprintf("shown %v killed %v own %q", shown, killed, before)
				r, run, id, alive, snapshot := statusSetup(t)
				if before != "" {
					run("set-option", "-t", id, "status", before)
				}
				was := snapshot()
				v := alive.add(StatusViewer{PID: 1300, Start: 1700000000})
				r.StatusOff(id, v)
				mine := statusClient(t, alive, id, v.PID)
				here := func() {}
				if shown {
					here = statusClient(t, alive, id, 0)
					r.StatusHeal([]string{id})
				}
				if got := own(run, id); (shown && got != before) || (!shown && got != "off") {
					t.Fatalf("%s: status while viewed %q", name, got)
				}
				if killed {
					alive.kill(v)
					r.StatusHeal([]string{id})
				} else {
					mine()
					r.StatusBack(id, &v)
				}
				if after := snapshot(); after != was || !noNotes(run, id) {
					t.Errorf("%s: options differ:\nbefore:\n%s\nafter:\n%s", name, was, after)
				}
				here()
				mine()
			}
		}
	}
}

// The owner changes the status while it is viewed, in either state: it stays
// theirs. The poll moves nothing however people come and go (no tmux write at
// all), and when the last viewer goes only the notes go.
func TestStatusOwnersChangeInEachState(t *testing.T) {
	for _, c := range []struct {
		shown bool
		set   string // the owner's status ("-" unsets it)
		want  string // the session's own status after, as the owner left it
	}{
		{false, "3", "3"}, {false, "-", ""}, {false, "on", "on"},
		{true, "3", "3"}, {true, "off", "off"},
	} {
		name := fmt.Sprintf("shown %v, the owner set %q", c.shown, c.set)
		r, run, id, alive, _ := statusSetup(t)
		n := writes(&r)
		v := alive.add(StatusViewer{PID: 1400, Start: 1700000000})
		var here func()
		if c.shown {
			here = statusClient(t, alive, id, 0)
		}
		r.StatusOff(id, v)
		if got := shownNote(run, id); (got == "1") != c.shown {
			t.Fatalf("%s: shown note %q", name, got)
		}
		if c.set == "-" {
			run("set-option", "-u", "-t", id, "status")
		} else {
			run("set-option", "-t", id, "status", c.set)
		}
		*n = 0
		for i := 0; i < 2; i++ {
			if c.shown {
				here()
			} else {
				here = statusClient(t, alive, id, 0)
			}
			r.StatusHeal([]string{id})
			if c.shown {
				here = statusClient(t, alive, id, 0)
			} else {
				here()
			}
			r.StatusHeal([]string{id})
			if got := own(run, id); got != c.want {
				t.Errorf("%s: the poll changed it to %q", name, got)
			}
		}
		if *n != 0 {
			t.Errorf("%s: the poll wrote %d times", name, *n)
		}
		r.StatusBack(id, &v)
		if got := own(run, id); got != c.want || !noNotes(run, id) {
			t.Errorf("%s: after the viewer: status %q, notes left %v", name, got, !noNotes(run, id))
		}
		if c.shown {
			here()
		}
	}
}

// Two viewers and someone at this computer: neither viewer's client counts
// as someone here; the bar is shown while that person is on the session and
// hidden while only viewers are, whichever viewer goes first.
func TestStatusTwoViewersAndSomeoneHere(t *testing.T) {
	r, run, id, alive, snapshot := statusSetup(t)
	was := snapshot()
	a := alive.add(StatusViewer{PID: 1500, Start: 1700000000})
	b := alive.add(StatusViewer{PID: 1501, Start: 1700000001})
	r.StatusOff(id, a)
	ca := statusClient(t, alive, id, a.PID)
	r.StatusOff(id, b)
	cb := statusClient(t, alive, id, b.PID)
	r.StatusHeal([]string{id})
	if got := own(run, id); got != "off" {
		t.Fatalf("two viewers, nobody here: status %q", got)
	}
	here := statusClient(t, alive, id, 0)
	r.StatusHeal([]string{id})
	if got := own(run, id); got != "" {
		t.Errorf("someone here: status %q, want as before (not set)", got)
	}
	ca()
	r.StatusBack(id, &a)
	r.StatusHeal([]string{id})
	if got, s := own(run, id), shownNote(run, id); got != "" || s != "1" {
		t.Errorf("one viewer gone, someone here: status %q shown %q", got, s)
	}
	here()
	r.StatusHeal([]string{id})
	if got := own(run, id); got != "off" {
		t.Errorf("only a viewer left: status %q, want off", got)
	}
	// A third viewer arriving while someone is here shows the bar at once.
	here = statusClient(t, alive, id, 0)
	c := alive.add(StatusViewer{PID: 1502, Start: 1700000002})
	r.StatusOff(id, c)
	if got := own(run, id); got != "" {
		t.Errorf("a viewer arrived while someone is here: status %q", got)
	}
	cb()
	r.StatusBack(id, &b)
	r.StatusBack(id, &c)
	here()
	if after := snapshot(); after != was || !noNotes(run, id) {
		t.Errorf("options differ:\nbefore:\n%s\nafter:\n%s", was, after)
	}
}

// A move whose check fails inside tmux (something changed between its read
// and its write) is worked out again, not given up and not done blind.
func TestStatusLostCompareAndSetIsRetried(t *testing.T) {
	// The poll's move: another viewer adds itself just before the write.
	r, run, id, alive, _ := statusSetup(t)
	v := alive.add(StatusViewer{PID: 1600, Start: 1700000000})
	w := alive.add(StatusViewer{PID: 1601, Start: 1700000001})
	r.StatusOff(id, v)
	here := statusClient(t, alive, id, 0)
	moves := 0
	inner := r.Tmux
	r.Tmux = func(args ...string) (string, error) {
		if slices.Contains(args, "if-shell") && strings.Contains(args[len(args)-1], StatusShownOption+" 1") {
			moves++
			if moves == 1 {
				run("set-option", "-a", "-t", id, StatusViewersOption, "."+w.String())
			}
		}
		return inner(args...)
	}
	r.StatusHeal([]string{id})
	if got, s, n := own(run, id), shownNote(run, id), notes(run, id); got != "" || s != "1" || !strings.Contains(n, "."+w.String()) {
		t.Errorf("after a lost check: status %q shown %q notes %q", got, s, n)
	}
	if moves != 2 {
		t.Errorf("%d tries of the move, want 2 (the first lost)", moves)
	}
	here()

	// The first viewer's write: someone here attaches just before it, so the
	// check on the clients fails and the second try leaves the bar shown.
	r2, run2, id2, alive2, _ := statusSetup(t)
	v2 := alive2.add(StatusViewer{PID: 1700, Start: 1700000000})
	firsts := 0
	inner2 := r2.Tmux
	r2.Tmux = func(args ...string) (string, error) {
		if slices.Contains(args, "if-shell") && strings.Contains(args[len(args)-1], StatusPrevOption+" -") {
			firsts++
			if firsts == 1 {
				statusClient(t, alive2, id2, 0)
			}
		}
		return inner2(args...)
	}
	if on, err := r2.StatusOff(id2, v2); !on || err != nil {
		t.Fatalf("StatusOff = %v %v", on, err)
	}
	if got, s := own(run2, id2), shownNote(run2, id2); got != "" || s != "1" || firsts != 2 {
		t.Errorf("someone came just before the first write: status %q shown %q after %d tries", got, s, firsts)
	}
}

// The parent of a client comes from the process table: on Linux /proc, a
// fake tree here; elsewhere ps.
func TestParentsOf(t *testing.T) {
	m, err := ParentsOf(context.Background(), []int{os.Getpid(), 999999})
	if err != nil || m[os.Getpid()] != os.Getppid() || len(m) != 1 {
		t.Errorf("ParentsOf = %v %v, want this test's parent %d only", m, err, os.Getppid())
	}
	root := t.TempDir()
	for pid, stat := range map[string]string{"self": "1 (go) S 0 1", "123": "123 (a b) c) S 77 123 0", "124": "124 (x)"} {
		os.MkdirAll(filepath.Join(root, pid), 0o755)
		os.WriteFile(filepath.Join(root, pid, "stat"), []byte(stat), 0o644)
	}
	got, err := procParents(root, []int{123, 124, 125})
	if err != nil || len(got) != 1 || got[123] != 77 {
		t.Errorf("procParents = %v %v, want 123's parent 77 only", got, err)
	}
	if _, err := procParents(filepath.Join(root, "missing"), []int{123}); err == nil {
		t.Error("no /proc at all is not an error")
	}
}

// A shown note left behind with no other note (an older attach or Arbor
// removes only the other two) is not taken for the owner's: the first viewer
// that hides the bar clears it, so the bar comes back when it goes. Nothing
// reads such a note on its own: the poll does not even see the session.
func TestStatusLeftoverShownNote(t *testing.T) {
	r, run, id, alive, snapshot := statusSetup(t)
	run("set-option", "-t", id, StatusShownOption, "1")
	if noted := StatusNoted(run("list-sessions", "-F", StatusNotedFormat)); len(noted) != 0 {
		t.Errorf("a lone shown note is noted: %q", noted)
	}
	run("set-option", "-u", "-t", id, StatusShownOption)
	was := snapshot()
	run("set-option", "-t", id, StatusShownOption, "1")
	v := alive.add(StatusViewer{PID: 1900, Start: 1700000000})
	if on, err := r.StatusOff(id, v); !on || err != nil {
		t.Fatalf("StatusOff = %v %v", on, err)
	}
	if got, s := own(run, id), shownNote(run, id); got != "off" || s != "" {
		t.Errorf("the first viewer, nobody here: status %q shown note %q, want off and none", got, s)
	}
	here := statusClient(t, alive, id, 0)
	r.StatusHeal([]string{id})
	if got := own(run, id); got != "" {
		t.Errorf("someone here: the poll left status %q", got)
	}
	here()
	r.StatusBack(id, &v)
	if after := snapshot(); after != was || !noNotes(run, id) {
		t.Errorf("options differ:\nbefore:\n%s\nafter:\n%s", was, after)
	}
	// With someone here when the first viewer comes, the note is simply its own.
	run("set-option", "-t", id, StatusShownOption, "1")
	here = statusClient(t, alive, id, 0)
	r.StatusOff(id, v)
	if got, s := own(run, id), shownNote(run, id); got != "" || s != "1" {
		t.Errorf("someone here: status %q shown note %q", got, s)
	}
	here()
	r.StatusHeal([]string{id})
	r.StatusBack(id, &v)
	if after := snapshot(); after != was || !noNotes(run, id) {
		t.Errorf("options differ:\nbefore:\n%s\nafter:\n%s", was, after)
	}
}

// Versions mixed: the bar was shown for someone here when an older attach,
// the last viewer, cleaned up (it removes the note and the viewers, and leaves
// the status, which is not the "off" it knows). A new viewer then comes and
// goes: the bar ends as before and no note is left.
func TestStatusAfterAnOlderCleanup(t *testing.T) {
	for _, before := range []string{"", "2"} {
		r, run, id, alive, snapshot := statusSetup(t)
		if before != "" {
			run("set-option", "-t", id, "status", before)
		}
		was := snapshot()
		here := statusClient(t, alive, id, 0)
		old := alive.add(StatusViewer{PID: 2000, Start: 1700000000})
		r.StatusOff(id, old)
		if s := shownNote(run, id); s != "1" {
			t.Fatalf("own %q: not shown: %q", before, s)
		}
		run("set-option", "-u", "-t", id, StatusPrevOption, ";", "set-option", "-u", "-t", id, StatusViewersOption) // the older cleanup
		here()
		v := alive.add(StatusViewer{PID: 2001, Start: 1700000001})
		r.StatusOff(id, v)
		r.StatusHeal([]string{id})
		if got := own(run, id); got != "off" {
			t.Errorf("own %q: the new viewer alone: status %q", before, got)
		}
		r.StatusBack(id, &v)
		if after := snapshot(); after != was || !noNotes(run, id) {
			t.Errorf("own %q: options differ:\nbefore:\n%s\nafter:\n%s", before, was, after)
		}
	}
}

// The owner changes the status between a step's read and its write: the
// write's check inside tmux sees it, and the owner's value stays. Both for a
// move between the states and for the put-back when the last viewer goes.
func TestStatusOwnersChangeJustBeforeTheWrite(t *testing.T) {
	for _, step := range []string{"move", "put back"} {
		r, run, id, alive, _ := statusSetup(t)
		v := alive.add(StatusViewer{PID: 2100, Start: 1700000000})
		here := statusClient(t, alive, id, 0)
		r.StatusOff(id, v) // shown
		if step == "put back" {
			here()
			r.StatusHeal([]string{id}) // hidden
		}
		mark := StatusShownOption // the move to hidden unsets it
		if step == "put back" {
			mark = "-u -t " + q(id) + " " + StatusPrevOption
		}
		changed := false
		inner := r.Tmux
		r.Tmux = func(args ...string) (string, error) {
			if !changed && slices.Contains(args, "if-shell") && strings.Contains(args[len(args)-1], mark) {
				changed = true
				run("set-option", "-t", id, "status", "3")
			}
			return inner(args...)
		}
		if step == "move" {
			here()
			r.StatusHeal([]string{id})
		} else {
			r.StatusBack(id, &v)
		}
		if got := own(run, id); !changed || got != "3" {
			t.Errorf("%s: the owner's change just before it (made %v): status %q, want their 3", step, changed, got)
		}
		r.Tmux = inner
		r.StatusBack(id, &v)
		if got := own(run, id); got != "3" || !noNotes(run, id) {
			t.Errorf("%s: after the viewer: status %q, notes left %v", step, got, !noNotes(run, id))
		}
	}
}
