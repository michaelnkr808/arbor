package agycli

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
	"time"
)

// ProgramName is the name of Antigravity's own process (agy is a script
// that runs it).
const ProgramName = "antigravity"

// probeTimeout is the longest Arbor waits for the list of Antigravity's
// processes.
const probeTimeout = 5 * time.Second

// Proc is one running Antigravity process: its id, its parent's, the folder
// it works in and the files it holds open.
type Proc struct {
	PID, PPID int
	Cwd       string
	Open      []string
}

// Processes lists the running Antigravity processes of this user, read
// from /proc on Linux and with lsof elsewhere, within probeTimeout. An
// error means the list could not be read: nothing may be learned from it.
func Processes(ctx context.Context) ([]Proc, error) {
	if runtime.GOOS == "linux" {
		return procProcesses("/proc")
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, lsofPath(), "-w", "-n", "-P", "-c", ProgramName, "-F", "pcRfn").Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1 && len(bytes.TrimSpace(out)) == 0) {
		return nil, err
	}
	return parseLsof(out), nil
}

// lsofPath is lsof where macOS keeps it, else the one on the PATH.
func lsofPath() string {
	if info, err := os.Stat("/usr/sbin/lsof"); err == nil && info.Mode().IsRegular() {
		return "/usr/sbin/lsof"
	}
	return "lsof"
}

// parseLsof reads lsof's field output (-F pcRfn): the processes named
// exactly ProgramName, each with its parent, its working folder and the
// files it holds open.
func parseLsof(out []byte) []Proc {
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
			keep = v == ProgramName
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

// procProcesses reads the Antigravity processes from Linux's /proc in root.
func procProcesses(root string) ([]Proc, error) {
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
		if err != nil || strings.TrimSpace(string(comm)) != ProgramName {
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

// agentConversations are the conversations whose files in agy (Antigravity's
// own folder) the agent's own Antigravity process holds open: the process
// of its tmux pane (pid pane), or a child of it (agy's script may run it
// without replacing itself). ok is false when no such process runs, or when
// another Antigravity process works in folder dir: then the folder's list
// can't be the agent's alone.
func agentConversations(procs []Proc, agy, dir string, pane int) (ids []string, ok bool) {
	if pane <= 1 {
		return nil, false
	}
	convs := filepath.Join(agy, "conversations")
	realConvs, _ := filepath.EvalSymlinks(convs)
	real, _ := filepath.EvalSymlinks(dir)
	own := false
	for _, p := range procs {
		if p.PID != pane && p.PPID != pane {
			if c := filepath.Clean(p.Cwd); p.Cwd != "" && (c == filepath.Clean(dir) || c == real) {
				return nil, false
			}
			continue
		}
		own = true
		for _, f := range p.Open {
			parent, base := filepath.Dir(f), filepath.Base(f)
			id, isDB := strings.CutSuffix(base, ".db")
			if !isDB || !IDShaped(id) || parent != convs && parent != realConvs {
				continue
			}
			ids = append(ids, id)
		}
	}
	return ids, own
}
