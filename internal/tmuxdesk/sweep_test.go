package tmuxdesk

import (
	"context"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// The sweep (sweep.go): every safety rule on its own must keep a session
// open, and a private tmux server shows the closes and the checked kill.

// sweepLine is one sweepFormat line: an idle zsh in dir, nobody attached.
func sweepLine(id, name, dir string, pane string, pid string) string {
	return id + "\t100\t100\t\t" + printFor(id, pane, pid) + "\t" + name + "\t0\t1\t1\t0\t" + pane + "\t" + pid + "\tzsh\t" + dir + "\t"
}

// printFor is the fingerprint tmux prints for a one-pane idle zsh session.
func printFor(id, pane, pid string) string {
	return id + "/0/100/1/-/@1.100.1[" + pane + "." + pid + ".0.zsh.--_]"
}

func sweepFacts(lines ...string) SweepFacts {
	return SweepFacts{
		List:    strings.Join(lines, "\n") + "\n",
		Parents: map[int]int{500: 1, 501: 1},
		Args:    map[int]string{500: "-zsh", 501: "-zsh"},
		Now:     time.Unix(100, 0).Add(time.Hour),
		Quiet:   SweepQuiet,
	}
}

func knownAt(dir string, names ...string) SweepKnown {
	k := SweepKnown{Agents: map[string][]KnownAgent{}, Complete: true}
	for _, n := range names {
		k.Agents[n] = []KnownAgent{{Dir: dir}}
	}
	return k
}

func onlyItem(t *testing.T, items []SweepItem) SweepItem {
	t.Helper()
	if len(items) != 1 {
		t.Fatalf("items = %+v, want one", items)
	}
	return items[0]
}

func TestPlanSweepClosesOnlyAKnownQuietLeftover(t *testing.T) {
	dir := t.TempDir()
	f := sweepFacts(sweepLine("$1", "agent-a", dir, "%3", "500"))
	it := onlyItem(t, PlanSweep(f, knownAt(dir, "agent-a")))
	if it.Auto || it.Kind != SweepShell || it.Name != "agent-a" || it.ID != "$1" {
		t.Fatalf("known quiet leftover: %+v", it)
	}
}

func TestPlanSweepUnknownNameIsOnlyOffered(t *testing.T) {
	dir := t.TempDir()
	f := sweepFacts(sweepLine("$1", "stranger", dir, "%3", "500"))
	it := onlyItem(t, PlanSweep(f, knownAt(dir, "agent-a")))
	if it.Auto || !strings.Contains(it.Why, "no agent") {
		t.Fatalf("unknown name: %+v", it)
	}
}

func TestPlanSweepUnreadableRecordsCloseNothing(t *testing.T) {
	dir := t.TempDir()
	f := sweepFacts(sweepLine("$1", "agent-a", dir, "%3", "500"))
	k := knownAt(dir, "agent-a")
	k.Complete = false
	it := onlyItem(t, PlanSweep(f, k))
	if it.Auto {
		t.Fatalf("records not all read, still closed: %+v", it)
	}
}

func TestPlanSweepWaitsForQuietAndSkipsRestores(t *testing.T) {
	dir := t.TempDir()
	f := sweepFacts(sweepLine("$1", "agent-a", dir, "%3", "500"))
	f.Now = time.Unix(100, 0).Add(SweepQuiet - time.Second)
	if it := onlyItem(t, PlanSweep(f, knownAt(dir, "agent-a"))); it.Auto {
		t.Errorf("not quiet long enough, still closed: %+v", it)
	}
	f = sweepFacts(sweepLine("$1", "agent-a", dir, "%3", "500"))
	f.Restoring = map[string]bool{"agent-a": true}
	if items := PlanSweep(f, knownAt(dir, "agent-a")); len(items) != 0 {
		t.Errorf("a name being restored was listed: %+v", items)
	}
}

func TestPlanSweepNeverListsWhatIsInUse(t *testing.T) {
	dir := t.TempDir()
	known := knownAt(dir, "agent-a")
	cases := map[string]func(f *SweepFacts){
		"attached":               func(f *SweepFacts) { f.List = strings.Replace(f.List, "\tagent-a\t0\t", "\tagent-a\t1\t", 1) },
		"runs a program":         func(f *SweepFacts) { f.List = strings.Replace(f.List, "\tzsh\t", "\tvim\t", 1) },
		"a child runs":           func(f *SweepFacts) { f.Parents[700] = 500 },
		"process is not a shell": func(f *SweepFacts) { f.Args[500] = "/usr/bin/python3 x.py" },
		"arbor desk mark": func(f *SweepFacts) {
			f.List = strings.Replace(f.List, "\t100\t100\t\t", "\t100\t100\tm\t", 1)
		},
		"started with a command": func(f *SweepFacts) { f.List = strings.TrimSuffix(f.List, "\n") + "claude --resume x\n" },
		"no fingerprint":         func(f *SweepFacts) { f.List = strings.Replace(f.List, printFor("$1", "%3", "500"), "", 1) },
		"unsafe fingerprint":     func(f *SweepFacts) { f.List = strings.Replace(f.List, printFor("$1", "%3", "500"), "$1/0/100,#{x}", 1) },
	}
	for name, change := range cases {
		f := sweepFacts(sweepLine("$1", "agent-a", dir, "%3", "500"))
		change(&f)
		if items := PlanSweep(f, known); len(items) != 0 {
			t.Errorf("%s: listed %+v", name, items)
		}
	}
}

// A session active in the same second as the listing is not listed: tmux's
// activity times are whole seconds, so the kill's check could not see a key
// typed in that second.
func TestPlanSweepSkipsASessionActiveJustNow(t *testing.T) {
	dir := t.TempDir()
	f := sweepFacts(sweepLine("$1", "agent-a", dir, "%3", "500"))
	f.Now = time.Unix(100, 0).Add(500 * time.Millisecond)
	f.Quiet = 0
	if items := PlanSweep(f, knownAt(dir, "agent-a")); len(items) != 0 {
		t.Errorf("a session active this second was listed: %+v", items)
	}
}

func TestPlanSweepDeadPanes(t *testing.T) {
	dir := t.TempDir()
	line := strings.Replace(sweepLine("$1", "agent-a", dir, "%3", "500"), "\t0\t%3", "\t1\t%3", 1)
	line = strings.Replace(line, "\tzsh\t", "\tclaude\t", 1) + "claude"
	f := sweepFacts(line)
	f.Proven = map[string]int{"$1": 500}
	if it := onlyItem(t, PlanSweep(f, knownAt(dir, "agent-a"))); !it.Auto || it.Kind != SweepDead {
		t.Errorf("known dead session: %+v", it)
	}
	f = sweepFacts(line)
	if it := onlyItem(t, PlanSweep(f, knownAt(dir, "other"))); it.Auto {
		t.Errorf("unknown dead session closed: %+v", it)
	}
}

// liveSweepSetup is a private server with a plain sh as the default shell.
func liveSweepSetup(t *testing.T) (*Desk, func(...string) string, string) {
	d, run := privateDesk(t)
	run("set-option", "-g", "default-shell", "/bin/sh")
	run("set-environment", "-g", "ENV", "")
	home := t.TempDir()
	was := leftoverHome
	leftoverHome = func() string { return home }
	t.Cleanup(func() { leftoverHome = was })
	return d, run, t.TempDir()
}

func itemNamed(items []SweepItem, name string) (SweepItem, bool) {
	for _, it := range items {
		if it.Name == name {
			return it, true
		}
	}
	return SweepItem{}, false
}

func TestLiveSweepClosesOnlyKnownEmptySessions(t *testing.T) {
	d, run, dir := liveSweepSetup(t)
	ctx := context.Background()
	bareShellSession(t, run, "agent-a", dir)
	bareShellSession(t, run, "stranger", dir)
	busy := bareShellSession(t, run, "agent-busy", dir)
	run("send-keys", "-t", busy, "sleep 600", "Enter")
	for i := 0; i < 50 && !strings.Contains(run("list-panes", "-t", "=agent-busy", "-F", "#{pane_current_command}"), "sleep"); i++ {
		time.Sleep(50 * time.Millisecond)
	}
	run("set-option", "-g", "remain-on-exit", "on")
	dead, err := d.StartRecorded(ctx, StartOptions{Name: "agent-dead", Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(dead.PID, syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50 && !strings.Contains(run("list-panes", "-t", "=agent-dead", "-F", "#{pane_dead}"), "1"); i++ {
		time.Sleep(50 * time.Millisecond)
	}
	// Off only after the pane is dead: tmux decides at exit time, and on a
	// fast Linux box the quick exit came after an earlier "off" and the
	// session vanished.
	run("set-option", "-g", "remain-on-exit", "off")
	known := knownAt(dir, "agent-a", "agent-busy", "agent-dead")
	known.Agents["agent-dead"] = []KnownAgent{{Dir: dir, PID: dead.PID}}

	// Records not all read: nothing is closed.
	partial := known
	partial.Complete = false
	items, err := d.sweepList(ctx, partial, nil, time.Now().Add(time.Minute), 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.Auto {
			t.Errorf("records not all read, %s would close", it.Name)
		}
	}

	items, err = d.sweepList(ctx, known, nil, time.Now().Add(time.Minute), 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := itemNamed(items, "agent-busy"); ok {
		t.Error("the session running sleep was listed")
	}
	if _, ok := itemNamed(items, "keeper"); ok {
		t.Error("the keeper (runs sleep) was listed")
	}
	if it, ok := itemNamed(items, "stranger"); !ok || it.Auto {
		t.Errorf("stranger = %+v %v, want offered only", it, ok)
	}
	for _, name := range []string{"agent-a", "agent-dead"} {
		it, ok := itemNamed(items, name)
		if !ok || it.Auto != (name == "agent-dead") {
			t.Fatalf("%s = %+v %v, want closed automatically only when proven", name, it, ok)
		}
		closed, err := d.SweepClose(ctx, it)
		if err != nil || !closed {
			t.Fatalf("close %s = %v %v", name, closed, err)
		}
		if hasSessionNamed(run, name) {
			t.Errorf("%s is still there", name)
		}
	}
	for _, name := range []string{"stranger", "agent-busy", "keeper"} {
		if !hasSessionNamed(run, name) {
			t.Errorf("%s was closed", name)
		}
	}
}

func TestLiveSweepLeavesASessionThatChangedBeforeTheKill(t *testing.T) {
	d, run, dir := liveSweepSetup(t)
	ctx := context.Background()
	pane := bareShellSession(t, run, "agent-a", dir)
	// A restore reuses the shell while the listing is still reading (after
	// the pane and process reads): the session now runs sleep. Whatever the
	// listing decided, the kill must leave it alone.
	sweepBetweenReads = func() { run("respawn-pane", "-k", "-t", pane, "sleep", "600") }
	items, err := d.sweepList(ctx, knownAt(dir, "agent-a"), nil, time.Now().Add(time.Minute), 0)
	sweepBetweenReads = nil
	if err != nil {
		t.Fatal(err)
	}
	if it, ok := itemNamed(items, "agent-a"); ok {
		if closed, err := d.SweepClose(ctx, it); err != nil || closed {
			t.Fatalf("close after a change during the listing = %v %v, want left alone", closed, err)
		}
	}
	if !hasSessionNamed(run, "agent-a") {
		t.Fatal("the session that runs sleep now was closed")
	}
	waitFor(t, "the respawned pane of agent-a to run sleep", 5*time.Second, func() bool {
		return strings.Contains(run("list-panes", "-t", "=agent-a", "-F", "#{pane_current_command}"), "sleep")
	})

	// A change after the listing: a respawn, and a new pane.
	pane2 := bareShellSession(t, run, "agent-b", dir)
	items, err = d.sweepList(ctx, knownAt(dir, "agent-b"), nil, time.Now().Add(time.Minute), 0)
	if err != nil {
		t.Fatal(err)
	}
	it, ok := itemNamed(items, "agent-b")
	if !ok || it.Auto {
		t.Fatalf("agent-b = %+v %v", it, ok)
	}
	run("respawn-pane", "-k", "-t", pane2, "sleep", "600")
	if closed, err := d.SweepClose(ctx, it); err != nil || closed || !hasSessionNamed(run, "agent-b") {
		t.Fatalf("close after a respawn = %v %v", closed, err)
	}
	pane3 := bareShellSession(t, run, "agent-c", dir)
	items, _ = d.sweepList(ctx, knownAt(dir, "agent-c"), nil, time.Now().Add(time.Minute), 0)
	it, ok = itemNamed(items, "agent-c")
	if !ok {
		t.Fatal("agent-c not listed")
	}
	run("split-window", "-d", "-t", pane3)
	if closed, err := d.SweepClose(ctx, it); err != nil || closed || !hasSessionNamed(run, "agent-c") {
		t.Fatalf("close after a split = %v %v", closed, err)
	}
}

// A restore and a sweep's check and kill never run at the same time: each
// waits for the other's hold on Desk.restoreMu.
func TestSweepCloseWaitsForARestore(t *testing.T) {
	d, run, dir := liveSweepSetup(t)
	ctx := context.Background()
	bareShellSession(t, run, "agent-a", dir)
	items, err := d.sweepList(ctx, knownAt(dir, "agent-a"), nil, time.Now().Add(time.Minute), 0)
	if err != nil {
		t.Fatal(err)
	}
	it, ok := itemNamed(items, "agent-a")
	if !ok {
		t.Fatal("agent-a not listed")
	}
	d.restoreMu.Lock() // a restore is running
	var done atomic.Bool
	go func() {
		_, _ = d.SweepClose(ctx, it)
		done.Store(true)
	}()
	time.Sleep(300 * time.Millisecond)
	if done.Load() || !hasSessionNamed(run, "agent-a") {
		t.Fatal("the sweep closed a session while a restore held the desk")
	}
	d.restoreMu.Unlock()
	waitFor(t, "the sweep after the restore", 5*time.Second, done.Load)

	// And the other way: a restore waits while the sweep holds it.
	d.restoreMu.Lock()
	var restored atomic.Bool
	go func() {
		_, _, _ = d.RestoreRecorded(ctx, StartOptions{Name: "fresh", Dir: dir}, 0)
		restored.Store(true)
	}()
	time.Sleep(300 * time.Millisecond)
	if restored.Load() || hasSessionNamed(run, "fresh") {
		t.Fatal("a restore ran while the sweep held the desk")
	}
	d.restoreMu.Unlock()
	waitFor(t, "the restore after the sweep", 10*time.Second, restored.Load)

	// The automatic pass holds it for the whole pass, the reads included.
	held := false
	sweepBetweenReads = func() {
		if d.restoreMu.TryLock() {
			d.restoreMu.Unlock()
			return
		}
		held = true
	}
	_, _, err = d.SweepAuto(ctx, knownAt(dir, "agent-a"), nil, time.Now().Add(time.Minute))
	sweepBetweenReads = nil
	if err != nil || !held {
		t.Fatalf("the automatic pass read tmux without holding the desk (held %v, err %v)", held, err)
	}
}

func TestSweepListTakesADeadPaneWithNoPID(t *testing.T) {
	print := "$7/0/100/1/-/@7.100.1[%7..1.sh.--_]"
	line := "$7\t100\t100\t\t" + print + "\tagent-dead\t0\t1\t1\t1\t%7\t\tsh\t/tmp\t"
	s := parseSweepList(line)
	if len(s) != 1 || s[0].Marked || len(s[0].Panes) != 1 || s[0].Panes[0].dead != "1" {
		t.Fatalf("sessions = %+v", s)
	}
	if kind, ok := emptyKind(s[0], SweepFacts{}); !ok || kind != SweepDead {
		t.Fatalf("kind = %v %v", kind, ok)
	}
}
