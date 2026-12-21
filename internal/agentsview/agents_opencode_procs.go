package agentsview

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

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

const openCodeProgram = "opencode"

type runningProc struct {
	PID, PPID int
	Cwd       string
}

type openCodeSeen struct {
	procs   []runningProc
	parents map[int]int
	panes   map[string]int
}

func lookOpenCode(ctx context.Context, desk *tmuxdesk.Desk) *openCodeSeen {
	if desk == nil || !desk.Available() {
		return nil
	}
	procs, err := openCodeProcesses(ctx)
	if err != nil {
		return nil
	}
	parents, err := desk.ParentTable(ctx)
	if err != nil {
		return nil
	}
	owners, err := desk.PaneOwnerInfo(ctx)
	if err != nil {
		return nil
	}
	seen := &openCodeSeen{procs: procs, parents: parents, panes: map[string]int{}}
	for pid, o := range owners {
		if pid > 1 && o.PaneID != "" {
			seen.panes[o.PaneID] = pid
		}
	}
	return seen
}

func (s *openCodeSeen) outsider(dir string, ours map[int]bool) bool {
	for _, p := range s.procs {
		if p.Cwd == "" || realDir(p.Cwd) != dir {
			continue
		}
		if !ours[p.PID] && !tmuxdesk.HasAncestor(s.parents, p.PID, ours) {
			return true
		}
	}
	return false
}

func realDir(dir string) string {
	dir = filepath.Clean(dir)
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		return real
	}
	return dir
}

func openCodeProcesses(ctx context.Context) ([]runningProc, error) {
	if runtime.GOOS == "linux" {
		return procOpenCode("/proc")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	lsof := "lsof"
	if info, err := os.Stat("/usr/sbin/lsof"); err == nil && info.Mode().IsRegular() {
		lsof = "/usr/sbin/lsof"
	}
	out, err := exec.CommandContext(ctx, lsof, "-w", "-n", "-P", "-a", "-c", openCodeProgram, "-d", "cwd", "-F", "pcRn").Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1 && len(bytes.TrimSpace(out)) == 0) {
		return nil, err
	}
	return parseOpenCodeLsof(out), nil
}

func parseOpenCodeLsof(out []byte) []runningProc {
	var procs []runningProc
	var cur *runningProc
	keep := false
	flush := func() {
		if cur != nil && keep {
			procs = append(procs, *cur)
		}
	}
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
			flush()
			pid, _ := strconv.Atoi(v)
			cur, keep = &runningProc{PID: pid}, false
		case 'c':
			keep = v == openCodeProgram
		case 'R':
			if cur != nil {
				cur.PPID, _ = strconv.Atoi(v)
			}
		case 'n':
			if cur != nil {
				cur.Cwd = v
			}
		}
	}
	flush()
	return procs
}

func procOpenCode(root string) ([]runningProc, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var procs []runningProc
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		dir := filepath.Join(root, e.Name())
		comm, err := os.ReadFile(filepath.Join(dir, "comm"))
		if err != nil || strings.TrimSpace(string(comm)) != openCodeProgram {
			continue
		}
		p := runningProc{PID: pid}
		if stat, err := os.ReadFile(filepath.Join(dir, "stat")); err == nil {
			if i := bytes.LastIndexByte(stat, ')'); i >= 0 {
				if f := strings.Fields(string(stat[i+1:])); len(f) > 1 {
					p.PPID, _ = strconv.Atoi(f[1])
				}
			}
		}
		p.Cwd, _ = os.Readlink(filepath.Join(dir, "cwd"))
		procs = append(procs, p)
	}
	return procs, nil
}
