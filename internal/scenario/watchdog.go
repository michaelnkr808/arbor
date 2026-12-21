package scenario

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const WatchdogEnv = "ARBOR_SCENARIO_WATCHDOG"

type watchSpec struct {
	Root string `json:"root"`
	Tmux string `json:"tmux"`
}

type watchdog struct {
	pid  int
	pipe *os.File
	done chan struct{}
}

func startWatchdog(root, tmux string) (*watchdog, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	spec, err := json.Marshal(watchSpec{Root: root, Tmux: tmux})
	if err != nil {
		return nil, err
	}
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), WatchdogEnv+"="+string(spec))
	cmd.ExtraFiles = []*os.File{r}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	err = cmd.Start()
	r.Close()
	if err != nil {
		w.Close()
		return nil, err
	}
	wd := &watchdog{pid: cmd.Process.Pid, pipe: w, done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(wd.done)
	}()
	return wd, nil
}

func (wd *watchdog) stop(within time.Duration) bool {
	wd.pipe.Close()
	select {
	case <-wd.done:
		return true
	case <-time.After(within):
		return false
	}
}

func RunWatchdog(spec string) int {
	var s watchSpec
	if err := json.Unmarshal([]byte(spec), &s); err != nil || s.Tmux == "" || deskRoot(s.Root) != nil {
		return 2
	}
	pipe := os.NewFile(3, "desk")
	if pipe == nil {
		return 2
	}
	if info, err := pipe.Stat(); err != nil || info.Mode()&os.ModeNamedPipe == 0 {
		return 2
	}
	signal.Ignore(syscall.SIGINT, syscall.SIGHUP, syscall.SIGQUIT, syscall.SIGPIPE)
	_, _ = io.Copy(io.Discard, pipe)
	_, _ = sweep(s.Root, s.Tmux, 5*time.Second)
	if os.Getenv("ARBOR_SCENARIO_KEEP") == "" {
		_ = os.RemoveAll(s.Root)
	}
	return 0
}

func deskRoot(root string) error {
	base := filepath.Base(root)
	if root == "" || !filepath.IsAbs(root) || filepath.Clean(root) != root || !strings.HasPrefix(base, "arbsc") && !strings.HasPrefix(base, "arbprobe") {
		return fmt.Errorf("%q is no desk folder", root)
	}
	if info, err := os.Lstat(root); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%q is a link, no desk folder", root)
	}
	return nil
}

func sweep(root, tmux string, grace time.Duration) ([]string, error) {
	if err := deskRoot(root); err != nil {
		return nil, err
	}
	tracked, err := deskProcesses(root, tmux)
	for _, s := range deskSockets(root) {
		_, _ = runTmux(tmux, tmuxEnv(root), "-S", s, "kill-server")
	}
	alive := func() []proc {
		var left []proc
		for _, p := range tracked {
			if p.same() {
				left = append(left, p)
			}
		}
		return left
	}
	deadline := time.Now().Add(grace)
	for len(alive()) > 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	left := alive()
	if len(left) == 0 {
		return nil, err
	}
	var pids []int
	for _, p := range left {
		pids = append(pids, p.pid)
	}
	said := strings.Split(describe(pids), "; ")
	for _, p := range left {
		if p.same() {
			_ = syscall.Kill(p.pid, syscall.SIGKILL)
		}
	}
	return said, err
}

type proc struct {
	pid, ppid, pgid int
	start           string
}

func (p proc) same() bool {
	if !running(p.pid) {
		return false
	}
	out, err := exec.Command("ps", "-o", "lstart=", "-p", strconv.Itoa(p.pid)).Output()
	return err == nil && strings.Join(strings.Fields(string(out)), " ") == p.start
}

func processTable() (map[int]proc, error) {
	out, err := exec.Command("ps", "-axo", "pid=,ppid=,pgid=,lstart=").Output()
	if err != nil {
		return nil, fmt.Errorf("ps: %w", err)
	}
	table := map[int]proc{}
	for _, l := range strings.Split(string(out), "\n") {
		f := strings.Fields(l)
		if len(f) < 4 {
			continue
		}
		pid, e1 := strconv.Atoi(f[0])
		ppid, e2 := strconv.Atoi(f[1])
		pgid, e3 := strconv.Atoi(f[2])
		if e1 == nil && e2 == nil && e3 == nil {
			table[pid] = proc{pid, ppid, pgid, strings.Join(f[3:], " ")}
		}
	}
	return table, nil
}

func deskProcesses(root, tmux string) ([]proc, error) {
	var servers []int
	for _, s := range deskSockets(root) {
		out, terr := runTmux(tmux, tmuxEnv(root), "-S", s, "display-message", "-p", "#{pid}")
		if pid, _ := strconv.Atoi(strings.TrimSpace(out)); terr == nil && pid > 1 {
			servers = append(servers, pid)
		}
	}
	if len(servers) == 0 {
		return nil, nil
	}
	table, err := processTable()
	if err != nil {
		return nil, err
	}
	return deskTree(table, servers, os.Getpid(), syscall.Getpgrp()), nil
}

func deskTree(table map[int]proc, servers []int, self, ownGroup int) []proc {
	parents := parentsOf(table)
	in := map[int]bool{}
	groups := map[int]bool{}
	for pid, p := range table {
		for _, server := range servers {
			if pid == server || below(parents, pid, server) {
				in[pid] = true
				if p.pgid > 1 && p.pgid != ownGroup {
					groups[p.pgid] = true
				}
			}
		}
	}
	for pid, p := range table {
		if groups[p.pgid] {
			in[pid] = true
		}
	}
	delete(in, self)
	var out []proc
	for pid := range in {
		out = append(out, table[pid])
	}
	slices.SortFunc(out, func(a, b proc) int { return a.pid - b.pid })
	return out
}

func deskSockets(root string) []string {
	var out []string
	_ = filepath.WalkDir(filepath.Join(root, "sock"), func(p string, e fs.DirEntry, err error) error {
		if err == nil && e.Type()&fs.ModeSocket != 0 {
			out = append(out, p)
		}
		return nil
	})
	return out
}

func tmuxEnv(root string) []string {
	return []string{"PATH=/usr/bin:/bin", "TMUX_TMPDIR=" + filepath.Join(root, "sock")}
}

func runTmux(tmux string, env []string, args ...string) (string, error) {
	cmd := exec.Command(tmux, args...)
	cmd.Env = env
	timer := time.AfterFunc(Budget(15*time.Second), func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	})
	defer timer.Stop()
	out, err := cmd.CombinedOutput()
	return strings.TrimRight(string(out), "\n"), err
}

func parentsOf(table map[int]proc) map[int]int {
	up := map[int]int{}
	for pid, p := range table {
		up[pid] = p.ppid
	}
	return up
}
