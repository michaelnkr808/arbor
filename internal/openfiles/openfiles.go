package openfiles

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	probeTimeout = 2 * time.Second
	hungFor      = 30 * time.Second
)

var errHung = errors.New("lsof does not answer")

type prober struct {
	mu      sync.Mutex
	hungAt  time.Time
	timeout time.Duration
	run     func(ctx context.Context, program string) ([]byte, error)
}

var probe = &prober{timeout: probeTimeout, run: runLsof}

func (p *prober) read(ctx context.Context, program string) ([]byte, error) {
	p.mu.Lock()
	hung := !p.hungAt.IsZero() && time.Since(p.hungAt) < hungFor
	p.mu.Unlock()
	if hung {
		return nil, errHung
	}
	type answer struct {
		out []byte
		err error
	}
	limited, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	done := make(chan answer, 1)
	go func() {
		out, err := p.run(limited, program)
		done <- answer{out, err}
	}()
	select {
	case a := <-done:
		if limited.Err() == nil {
			return a.out, a.err
		}
	case <-limited.Done():
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	p.mu.Lock()
	p.hungAt = time.Now()
	p.mu.Unlock()
	return nil, errHung
}

func runLsof(ctx context.Context, program string) ([]byte, error) {
	return exec.CommandContext(ctx, lsofPath(), "-w", "-n", "-P", "-c", program, "-F", "pcRfn").Output()
}

type Proc struct {
	PID, PPID int
	Cwd       string
	Open      []string
}

func Of(ctx context.Context, program string, named func(string) bool) ([]Proc, error) {
	if runtime.GOOS == "linux" {
		return FromProc("/proc", named)
	}
	out, err := probe.read(ctx, program)
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1 && len(bytes.TrimSpace(out)) == 0) {
		return nil, err
	}
	return FromLsof(out, named), nil
}

// lsofPath is lsof where macOS keeps it, else the one on the PATH.
func lsofPath() string {
	if info, err := os.Stat("/usr/sbin/lsof"); err == nil && info.Mode().IsRegular() {
		return "/usr/sbin/lsof"
	}
	return "lsof"
}

// FromLsof reads lsof's field output (-F pcRfn): the processes whose
// name named takes, each with its parent, its working folder and the
// files it holds open.
func FromLsof(out []byte, named func(string) bool) []Proc {
	var procs []Proc
	var cur *Proc
	keep := false
	fd := ""
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			continue
		}
		v := line[1:]
		switch line[0] {
		case 'p':
			if cur != nil && keep {
				procs = append(procs, *cur)
			}
			pid, _ := strconv.Atoi(v)
			cur, keep, fd = &Proc{PID: pid}, false, ""
		case 'c':
			keep = named(v)
		case 'R':
			if cur != nil {
				cur.PPID, _ = strconv.Atoi(v)
			}
		case 'f':
			fd = v
		case 'n':
			switch {
			case cur == nil:
			case fd == "cwd":
				cur.Cwd = v
			case fd != "" && fd[0] >= '0' && fd[0] <= '9':
				cur.Open = append(cur.Open, v)
			}
		}
	}
	if cur != nil && keep {
		procs = append(procs, *cur)
	}
	return procs
}

// FromProc reads the processes whose name named takes from Linux's /proc in root.
func FromProc(root string, named func(string) bool) ([]Proc, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var procs []Proc
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		dir := filepath.Join(root, e.Name())
		comm, err := os.ReadFile(filepath.Join(dir, "comm"))
		if err != nil || !named(strings.TrimSpace(string(comm))) {
			continue
		}
		p := Proc{PID: pid}
		if stat, err := os.ReadFile(filepath.Join(dir, "stat")); err == nil {
			if i := bytes.LastIndexByte(stat, ')'); i >= 0 {
				if f := strings.Fields(string(stat[i+1:])); len(f) > 1 {
					p.PPID, _ = strconv.Atoi(f[1])
				}
			}
		}
		p.Cwd, _ = os.Readlink(filepath.Join(dir, "cwd"))
		fds, _ := os.ReadDir(filepath.Join(dir, "fd"))
		for _, fd := range fds {
			if target, err := os.Readlink(filepath.Join(dir, "fd", fd.Name())); err == nil && filepath.IsAbs(target) {
				p.Open = append(p.Open, target)
			}
		}
		procs = append(procs, p)
	}
	return procs, nil
}
