package setupscan

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// commandTimeout bounds every command the scan runs.
const commandTimeout = 10 * time.Second

// Real is the System of this computer. userHome is the user's home folder,
// arborHome Arbor's home folder.
func Real(userHome, arborHome string) System {
	return RealContext(context.Background(), userHome, arborHome)
}

// RealContext is Real with every program the scan starts (ps, lsof, tmux,
// the --version checks) tied to ctx: once ctx is done, a program still
// running is stopped and no new one starts (the call fails instead), so a
// scan given up on starts nothing more. The rest of the scan only reads
// files.
func RealContext(ctx context.Context, userHome, arborHome string) System {
	return System{
		UserHome:  userHome,
		ClaudeDir: ClaudeDirFor(userHome, os.Getenv),
		ArborHome: arborHome,
		Now:       time.Now,
		LookPath: func(name string) (string, error) {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			return exec.LookPath(name)
		},
		Run:   func(bin string, args ...string) (string, error) { return runShort(ctx, bin, args...) },
		Tmux:  ctxTmux{ctx: ctx, t: ArborTmux("tmux")},
		Procs: func() ([]Proc, error) { return realProcs(ctx) },
		Argv: func(pid int) ([]string, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			return agentsview.ReadArgv(pid)
		},
		Cwd:      func(pid int) (string, error) { return procCwd(ctx, pid) },
		TempDirs: TempFolders(),
	}
}

// ctxTmux is a TmuxReader whose every read also ends when ctx does.
type ctxTmux struct {
	ctx context.Context
	t   TmuxReader
}

// join is the caller's ctx, also cancelled when the reader's own ctx ends.
func (c ctxTmux) join(ctx context.Context) (context.Context, func(), error) {
	if err := c.ctx.Err(); err != nil {
		return nil, nil, err
	}
	joined, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(c.ctx, cancel)
	return joined, func() { stop(); cancel() }, nil
}

func (c ctxTmux) ServerStartNotes(ctx context.Context) (string, bool, []string, error) {
	joined, done, err := c.join(ctx)
	if err != nil {
		return "", false, nil, err
	}
	defer done()
	return c.t.ServerStartNotes(joined)
}

func (c ctxTmux) PaneOwnerInfo(ctx context.Context) (map[int]tmuxdesk.PaneOwner, error) {
	joined, done, err := c.join(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	return c.t.PaneOwnerInfo(joined)
}

// runShort runs a short command without the AI key variables and returns
// what it printed. It is stopped when parent ends (and never started when
// parent has ended).
func runShort(parent context.Context, bin string, args ...string) (string, error) {
	if err := parent.Err(); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(parent, commandTimeout)
	defer cancel()
	cmd := groupCommand(ctx, bin, args...)
	cmd.Env = keys.Environ(nil)
	cmd.Stdin = nil
	out, err := runGroup(cmd, true)
	if parent.Err() != nil {
		return string(out), parent.Err()
	}
	if ctx.Err() != nil {
		return string(out), errors.New("it did not answer within " + commandTimeout.String())
	}
	return string(out), err
}

// ArborTmux is a read-only reader of the tmux server a plain tmux (bin)
// reaches, the one Arbor would use: Arbor's own tmux code, which refuses
// anything but a read, never starts a server, runs tmux with -u and without
// the AI key variables.
func ArborTmux(bin string) *tmuxdesk.Desk {
	d := tmuxdesk.New()
	d.TmuxBin = bin
	d.ReadOnly = true
	d.Timeout = commandTimeout
	return d
}

// realProcs is the process table Real reads (a scenario build may swap it).
var realProcs = readProcs

// readProcs reads this user's processes: pid, parent, terminal, start time
// (UTC, the way a session card writes it) and command line.
func readProcs(parent context.Context) ([]Proc, error) {
	if err := parent.Err(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(parent, commandTimeout)
	defer cancel()
	cmd := groupCommand(ctx, "ps", "-axww", "-o", "uid=,pid=,ppid=,tty=,lstart=,command=")
	cmd.Env = []string{"TZ=UTC", "LC_ALL=C", "PATH=/bin:/usr/bin"}
	out, err := runGroup(cmd, false)
	if err != nil {
		return nil, err
	}
	return parseProcs(string(out), os.Getuid()), nil
}

// parseProcs reads ps output in readProcs' columns and keeps uid's rows.
// lstart is always five words ("Sat Dec  5 08:07:00 2026").
func parseProcs(out string, uid int) []Proc {
	var procs []Proc
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 10 {
			continue
		}
		u, err1 := strconv.Atoi(f[0])
		pid, err2 := strconv.Atoi(f[1])
		ppid, err3 := strconv.Atoi(f[2])
		if err1 != nil || err2 != nil || err3 != nil || u != uid {
			continue
		}
		procs = append(procs, Proc{PID: pid, PPID: ppid, TTY: f[3], Start: strings.Join(f[4:9], " "), Command: strings.Join(f[9:], " ")})
	}
	return procs
}

// procCwd is the folder a process works in: /proc on Linux, else lsof.
func procCwd(parent context.Context, pid int) (string, error) {
	if err := parent.Err(); err != nil {
		return "", err
	}
	if dir, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/cwd"); err == nil {
		return dir, nil
	}
	ctx, cancel := context.WithTimeout(parent, commandTimeout)
	defer cancel()
	cmd := groupCommand(ctx, "lsof", "-a", "-p", strconv.Itoa(pid), "-d", "cwd", "-Fn")
	cmd.Env = []string{"LC_ALL=C", "PATH=/bin:/usr/bin:/usr/sbin:/sbin"}
	out, _ := runGroup(cmd, false) // lsof exits 1 with output when some file is unreadable
	for _, l := range strings.Split(string(out), "\n") {
		if dir, ok := strings.CutPrefix(l, "n"); ok && strings.HasPrefix(dir, "/") {
			return dir, nil
		}
	}
	return "", errors.New("no folder found for process " + strconv.Itoa(pid))
}
