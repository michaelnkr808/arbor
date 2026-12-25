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
	"slices"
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
	args    map[int]string
	titles  map[string]string
	named   map[string]string
	held    map[string][]string
	left    map[string][]string
}

func lookOpenCode(ctx context.Context, desk *tmuxdesk.Desk, named map[string]string, held map[string][]string) *openCodeSeen {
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
	pids := make([]int, 0, len(procs))
	for _, p := range procs {
		pids = append(pids, p.PID)
	}
	args, err := desk.ProcessArgs(ctx, pids)
	if err != nil {
		args = nil
	}
	titles, err := desk.PaneTitles(ctx)
	if err != nil {
		titles = nil
	}
	seen := &openCodeSeen{titles: titles, procs: procs, parents: parents, panes: map[string]int{}, args: args, named: named, held: held}
	for pid, o := range owners {
		if pid > 1 && o.PaneID != "" {
			seen.panes[o.PaneID] = pid
		}
	}
	return seen
}

func (s *openCodeSeen) sessionsOf(panes []CodexPane) map[string]string {
	out := map[string]string{}
	count := map[string]int{}
	for _, p := range panes {
		id, read := s.startedWith(s.panes[p.PaneID])
		if !read {
			id = s.named[p.Name]
		}
		if id != "" {
			out[p.Name] = id
			count[id]++
		}
	}
	for name, id := range out {
		if count[id] > 1 {
			delete(out, name)
		}
	}
	return out
}

func (s *openCodeSeen) startedWith(pane int) (id string, read bool) {
	if pane <= 1 {
		return "", false
	}
	running := map[int]bool{}
	for _, p := range s.procs {
		running[p.PID] = true
	}
	inPane := map[int]bool{pane: true}
	found := 0
	for _, p := range s.procs {
		if p.PID != pane && (!tmuxdesk.HasAncestor(s.parents, p.PID, inPane) || running[pane] || tmuxdesk.HasAncestor(s.parents, p.PID, running)) {
			continue
		}
		args, ok := s.args[p.PID]
		if !ok || args == "" {
			return "", false
		}
		id = openCodeLineSession(args)
		found++
	}
	if found > 1 {
		return "", true
	}
	return id, found == 1
}

func openCodeLineSession(line string) string {
	found := ""
	words := strings.Fields(line)
	for i, w := range words {
		id := ""
		switch {
		case w == "--session" || w == "-s":
			if i+1 < len(words) {
				id = words[i+1]
			}
		case strings.HasPrefix(w, "--session="):
			id = strings.TrimPrefix(w, "--session=")
		case strings.HasPrefix(w, "-s"):
			id = strings.TrimPrefix(strings.TrimPrefix(w, "-s"), "=")
		}
		if !tmuxdesk.OpenCodeSessionID(id) || id == found {
			continue
		}
		if found != "" {
			return ""
		}
		found = id
	}
	return found
}

func (s *openCodeSeen) outsideSessions(ours map[int]bool) []string {
	var out []string
	for _, p := range s.procs {
		if ours[p.PID] || tmuxdesk.HasAncestor(s.parents, p.PID, ours) {
			continue
		}
		if id := openCodeLineSession(s.args[p.PID]); id != "" {
			out = append(out, id)
		}
	}
	return out
}

func (s *openCodeSeen) takenFrom(name string, sessions map[string]string, outside []string) []string {
	out := slices.Clone(outside)
	for other, id := range sessions {
		if other != name {
			out = append(out, id)
		}
	}
	for id, holders := range s.held {
		if slices.ContainsFunc(holders, func(h string) bool { return h != name }) {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func (s *openCodeSeen) heldBy(name string) []string {
	var out []string
	for id, holders := range s.held {
		if slices.Contains(holders, name) && !slices.Contains(s.left[name], id) {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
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
