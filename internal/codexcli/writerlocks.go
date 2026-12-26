package codexcli

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/openfiles"
)

const (
	programName    = "codex"
	writerLocks    = "thread-writer-locks"
	writerLockName = ".lock"
)

func Processes(ctx context.Context) ([]openfiles.Proc, error) {
	return openfiles.Of(ctx, programName, func(name string) bool { return strings.HasPrefix(name, programName) })
}

func OpenThreads(procs []openfiles.Proc, home string, pids ...int) []string {
	if home == "" {
		return nil
	}
	dir := filepath.Join(home, writerLocks)
	real, _ := filepath.EvalSymlinks(dir)
	var out []string
	for _, p := range procs {
		if !slices.ContainsFunc(pids, func(pid int) bool { return runsAgent(procs, p, pid) }) {
			continue
		}
		for _, f := range p.Open {
			id, isLock := strings.CutSuffix(filepath.Base(f), writerLockName)
			if parent := filepath.Dir(f); isLock && ThreadIDShaped(id) && (parent == dir || parent == real) && !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	return out
}

func runsAgent(procs []openfiles.Proc, p openfiles.Proc, pid int) bool {
	switch {
	case pid <= 1:
		return false
	case p.PID == pid:
		return true
	}
	return p.PPID == pid && !slices.ContainsFunc(procs, func(o openfiles.Proc) bool { return o.PID == pid })
}

func OnScreen(home, dir, own string, open []string) (id, why string) {
	var here, elsewhere, blank []string
	folder := ""
	for _, o := range open {
		if o == own {
			continue
		}
		t, ok := threadOf(home, o, time.Time{}, time.Now())
		switch {
		case !ok:
			blank = append(blank, o)
		case t.AgentIn(dir):
			here = append(here, o)
		case t.AgentIn(t.Cwd):
			elsewhere, folder = append(elsewhere, o), t.Cwd
		}
	}
	others := slices.Concat(here, elsewhere, blank)
	switch {
	case len(others) == 0:
		return own, ""
	case slices.Contains(open, own):
		return "", "try again in a minute: Codex keeps the conversation you left open for about a minute, and until then Arbor can't tell which is on its screen (it has " + strings.Join(others, ", ") + " open beside " + own + ")"
	case len(others) > 1:
		return "", "try again in a minute: Codex keeps the conversations you left open for about a minute, and until then Arbor can't tell which is on its screen (it has " + strconv.Itoa(len(others)) + " open: " + strings.Join(others, ", ") + ")"
	case len(blank) == 1:
		return "", "it is in a new Codex conversation with no message yet, and Codex keeps nothing of it to bring back: send it a message, or open the old one again with /resume, then try again"
	case len(elsewhere) == 1:
		return "", "it is in Codex conversation " + elsewhere[0] + ", which belongs to another folder, " + folder + ": open one of its own folder with /resume, then try again"
	}
	return here[0], ""
}
