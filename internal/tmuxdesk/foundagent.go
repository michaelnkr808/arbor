package tmuxdesk

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

type FoundAgent struct {
	PanePID int
	PID     int
	Shell   bool
	Start   string
	Stopped bool
}

type readingAgent struct {
	pid     int
	stopped bool
	wrapper bool
	unread  bool
}

func (d *Desk) FindAgent(ctx context.Context, name, pane string, k programs.Kind) (found FoundAgent, why string, err error) {
	if !ValidName(name) || !paneIDRe.MatchString(pane) {
		return FoundAgent{}, "Arbor does not know its tmux pane", nil
	}
	out, err := d.tmux(ctx, d.Timeout, "list-panes", "-a", "-F", "#{session_name}\t#{pane_id}\t"+livePIDFormat)
	if err != nil && !noServer(err) {
		return FoundAgent{}, "", err
	}
	session, panePID, listed := "", 0, false
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Split(line, "\t"); len(f) == 3 && f[1] == pane {
			session, listed = f[0], true
			panePID, _ = strconv.Atoi(f[2])
		}
	}
	if !listed {
		return FoundAgent{}, "its tmux pane is gone", nil
	}
	if session != name {
		if _, shown := d.shownAway(ctx, pane, name); !shown {
			return FoundAgent{}, "its pane is not in its own tmux session now", nil
		}
	}
	if panePID <= 1 {
		return FoundAgent{}, "tmux shows no process in its pane now", nil
	}
	if d.ReadArgv == nil {
		return FoundAgent{}, "Arbor can't read what runs in its pane", nil
	}
	argv, err := d.ReadArgv(panePID)
	if err != nil {
		return FoundAgent{}, "Arbor can't read what runs in its pane", nil
	}
	if runs, _ := k.RunBy(argv); runs {
		return d.startOf(FoundAgent{PanePID: panePID, PID: panePID})
	}
	at, why, err := d.agentAt(ctx, pane, panePID, k)
	switch {
	case why != "" || err != nil:
		return FoundAgent{}, why, err
	case at.stopped:
		return FoundAgent{Stopped: true}, "its " + k.Name + " process is stopped and must be continued first", nil
	}
	return d.startOf(FoundAgent{PanePID: panePID, PID: at.pid, Shell: true})
}

func (d *Desk) startOf(found FoundAgent) (FoundAgent, string, error) {
	if d.ReadStart == nil {
		return found, "", nil
	}
	start, err := d.ReadStart(found.PID)
	if err != nil || start == "" {
		return FoundAgent{}, "Arbor can't read when the process in its pane started", nil
	}
	found.Start = start
	return found, "", nil
}

func (d *Desk) agentAt(ctx context.Context, pane string, panePID int, k programs.Kind) (readingAgent, string, error) {
	parents, err := d.ParentTable(ctx)
	if err != nil {
		return readingAgent{}, "", err
	}
	if len(parents) == 0 {
		return readingAgent{unread: true}, "no " + k.Name + " process runs in its pane now", nil
	}
	var missed []int
	wrappers, stopped := map[int]bool{}, map[int]bool{}
	for pid := range parents {
		if _, below := walkToPane(parents, pid, func(p int) bool { return p == panePID }); !below {
			continue
		}
		argv, err := d.ReadArgv(pid)
		if err != nil {
			missed = append(missed, pid)
			continue
		}
		if runs, wrapped := k.RunBy(argv); runs {
			if holds, still, err := d.holdsTerminal(ctx, pid, pane); err != nil {
				missed = append(missed, pid)
			} else if holds {
				wrappers[pid], stopped[pid] = wrapped, still
			}
		}
	}
	missed = slices.DeleteFunc(missed, func(pid int) bool { return pid == panePID })
	none := func(why string) (readingAgent, string, error) {
		return readingAgent{unread: d.anyRuns(ctx, missed)}, why, nil
	}
	var top []int
	for pid := range wrappers {
		if _, inside := walkToPane(parents, parents[pid], func(p int) bool { _, runs := wrappers[p]; return runs }); !inside {
			top = append(top, pid)
		}
	}
	switch len(top) {
	case 0:
		return none("no " + k.Name + " process runs in its pane now")
	case 1:
	default:
		return none("more than one " + k.Name + " process runs in its pane")
	}
	pid := top[0]
	for seen := []int{}; wrappers[pid] && !slices.Contains(seen, pid); {
		seen = append(seen, pid)
		var running, others []int
		for child, parent := range parents {
			if parent != pid || child == pid {
				continue
			}
			if _, runs := wrappers[child]; runs {
				running = append(running, child)
			} else if holds, _, err := d.holdsTerminal(ctx, child, pane); err != nil {
				missed = append(missed, child)
			} else if holds {
				others = append(others, child)
			}
		}
		switch {
		case len(running) == 1:
			pid = running[0]
		case len(running) > 1 || len(others) > 0:
			return none("Arbor can't tell which process below its wrapper is " + k.Name)
		}
	}
	return readingAgent{pid: pid, stopped: stopped[pid], wrapper: wrappers[pid], unread: wrappers[pid] && d.anyRuns(ctx, missed)}, "", nil
}

func (d *Desk) anyRuns(ctx context.Context, pids []int) bool {
	return slices.ContainsFunc(pids, func(pid int) bool { return !d.processGone(ctx, pid) })
}

func (d *Desk) EndFound(ctx context.Context, name, pane string, found FoundAgent, k programs.Kind) (QuitTry, error) {
	if found.PID <= 1 || found.PanePID <= 1 || found.Shell == (found.PID == found.PanePID) {
		return QuitTry{}, fmt.Errorf("%w: Arbor does not know its process", ErrNotStartedHere)
	}
	var try QuitTry
	if q := k.Quit(); q.Typed != "" {
		try = d.tryQuitAt(ctx, quitAim{name: name, pane: pane, pid: found.PanePID, found: found, kind: k}, q)
	}
	if try.Quit {
		if !found.Shell {
			_, _ = d.StopStarted(ctx, name, pane, found.PanePID)
		}
		return try, nil
	}
	now, why, err := d.FindAgent(ctx, name, pane, k)
	switch {
	case err != nil:
		return try, err
	case try.Entered && d.processGone(ctx, found.PID):
		try.Quit = true
		return try, nil
	case why != "":
		return try, errors.New(why)
	case now != found:
		return try, errors.New("its pane runs another process now than the one Arbor asked about")
	}
	if !found.Shell {
		_, err := d.StopStarted(ctx, name, pane, found.PanePID)
		return try, err
	}
	signal := d.signal
	if signal == nil {
		signal = syscall.Kill
	}
	if err := signal(found.PID, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
		return try, fmt.Errorf("Arbor could not stop its process: %w", err)
	}
	wait := d.stopWait
	if wait == 0 {
		wait = wrappedStopWait
	}
	for deadline := time.Now().Add(wait); !d.processGone(ctx, found.PID); {
		if time.Now().After(deadline) || !sleepCtx(ctx, 50*time.Millisecond) {
			return try, errors.New("it was asked to stop but is still running; it was not touched again")
		}
	}
	return try, nil
}

func (d *Desk) processGone(ctx context.Context, pid int) bool {
	parents, err := d.ParentTable(ctx)
	if err != nil || len(parents) == 0 {
		return false
	}
	_, alive := parents[pid]
	return !alive
}
