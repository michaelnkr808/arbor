package scenario

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"
)

func TestTheDeskIsItsServersTheirDescendantsAndTheirGroups(t *testing.T) {
	table := map[int]proc{
		100: {100, 1, 100, "s"},
		101: {101, 100, 101, "s"},
		102: {102, 101, 101, "s"},
		103: {103, 102, 103, "s"},
		200: {200, 1, 101, "s"},
		201: {201, 1, 103, "s"},
		300: {300, 1, 300, "s"},
		400: {400, 100, 77, "s"},
		401: {401, 1, 77, "s"},
		500: {500, 100, 500, "s"},
	}
	var got []int
	for _, p := range deskTree(table, []int{100}, 500, 77) {
		got = append(got, p.pid)
	}
	if want := []int{100, 101, 102, 103, 200, 201, 400}; !slices.Equal(got, want) {
		t.Errorf("desk processes %v, want %v", got, want)
	}
}

func TestTheSweepLeavesAProcessThatOnlyNamesTheDeskFolder(t *testing.T) {
	root, err := os.MkdirTemp(rootParent(), "arbsc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	reader := exec.Command("/bin/sh", "-c", "sleep 600; exit 0", filepath.Join(root, "home", "calls.log"))
	reader.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := reader.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(-reader.Process.Pid, syscall.SIGKILL); _ = reader.Wait() })
	if _, err := sweep(root, bins.tmux, 0); err != nil {
		t.Fatal(err)
	}
	if !running(reader.Process.Pid) {
		t.Errorf("the sweep of %s killed process %d, which only names the folder and was never the desk's", root, reader.Process.Pid)
	}
}

func TestTheSweepEndsAProcessThatLeftItsPane(t *testing.T) {
	d := New(t, bins)
	d.Tmux("new-session", "-d", "-s", "esc", "--", "/bin/sh", "-c", "(sleep 607 &); exec sleep 606")
	pane := 0
	for _, p := range d.Panes() {
		if p.Session == "esc" {
			pane = p.PID
		}
	}
	if pane <= 1 {
		t.Fatalf("no pane in session esc\n%s", d.Dump())
	}
	var esc proc
	d.Wait("the process that left its pane", Timeout, func() bool {
		table, err := processTable()
		if err != nil {
			t.Fatal(err)
		}
		for pid, p := range table {
			if p.pgid == pane && pid != pane && !below(parentsOf(table), pid, pane) {
				esc = p
				return true
			}
		}
		return false
	})
	t.Cleanup(func() {
		if esc.same() {
			_ = syscall.Kill(esc.pid, syscall.SIGKILL)
		}
	})
	if _, err := sweep(d.Root, d.bins.tmux, Budget(5*time.Second)); err != nil {
		t.Fatal(err)
	}
	if running(esc.pid) {
		t.Errorf("process %d (started %s), which left the desk's pane %d but kept its group, outlived the sweep", esc.pid, esc.start, pane)
	}
}

func TestOnlyADeskFolderIsSwept(t *testing.T) {
	parent := t.TempDir()
	if real, err := filepath.EvalSymlinks(parent); err == nil {
		parent = real
	}
	desk := filepath.Join(parent, "arbsc123")
	if err := os.Mkdir(desk, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(parent, "arbsc456")
	if err := os.Symlink(desk, link); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		root string
		ok   bool
	}{
		{desk, true},
		{filepath.Join(parent, "arbprobe9"), true},
		{"", false},
		{"/", false},
		{"arbsc123", false},
		{desk + "/", false},
		{parent, false},
		{filepath.Join(parent, "home"), false},
		{link, false},
	} {
		if err := deskRoot(c.root); (err == nil) != c.ok {
			t.Errorf("deskRoot(%q) = %v, want ok %v", c.root, err, c.ok)
		}
	}
	if _, err := sweep("/", bins.tmux, 0); err == nil {
		t.Error("a sweep of / went ahead")
	}
}

func TestTheWatchdogRefusesAFolderThatIsNoDesk(t *testing.T) {
	for _, root := range []string{"", "/", "/tmp", "relative/arbsc1"} {
		spec, err := json.Marshal(watchSpec{Root: root, Tmux: bins.tmux})
		if err != nil {
			t.Fatal(err)
		}
		if got := RunWatchdog(string(spec)); got != 2 {
			t.Errorf("RunWatchdog with root %q = %d, want 2 at once", root, got)
		}
	}
}
