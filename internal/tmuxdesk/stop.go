package tmuxdesk

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// This file is the one place Arbor stops a tmux agent itself, and how it knows
// the agent is one it started.
//
// The idea in plain words: a tmux session name is like a desk label, and labels
// get reused. So when Arbor starts an agent it also writes down the pane's own
// id and the process id running in it, which a later agent can't share. Before
// stopping anything, Arbor looks for exactly that pane, with exactly that
// process, in the session of that name. Anything else and it stops nothing.

// Started is what Arbor records when it starts an agent: the final session
// name, the pane id ("%12") and the pid of the process in the pane.
type Started struct {
	Name string
	Pane string
	PID  int
	// Note is a short line for the log about how the start went, "" for
	// none (RestoreRecorded: a wrapper shell left in the agent's pane was
	// busy, so the agent started under a new name).
	Note string
	// Left is the session that shell was left in, which was the agent's own
	// and no longer is ("" for none): Arbor forgets its start record under
	// that name (agentsview), so no row stays behind for it.
	Left string
	// LeftWhy is what was wrong with that shell, for the owner ("is busy",
	// "was used since the stop", ...).
	LeftWhy  string
	KeptOpen bool
	Running  bool
	// SessionID is the id the new conversation was given (StartOptions
	// SessionID, set by the caller that gave it), "" for none.
	SessionID string
}

// startedFormat is what new-session -P prints about the pane it made.
const startedFormat = "#{pane_id}\t#{pane_pid}"

var paneIDRe = regexp.MustCompile(`^%[0-9]+$`)

// StartRecorded is Start, and also returns the pane id and pid of the new
// session's pane, read from tmux's own answer to new-session (so there is no
// moment in which another session could be read instead).
func (d *Desk) StartRecorded(ctx context.Context, o StartOptions) (Started, error) {
	name, err := checkStartOptions(&o)
	if err != nil {
		return Started{}, NothingStarted(err)
	}
	program, written, err := d.programFor(ctx, &o)
	if err != nil {
		return Started{}, NothingStarted(err)
	}
	ctx = d.giveReport(ctx, o, program)
	st, err := d.startRecordedAs(ctx, o, name, program)
	d.dropReport(ctx, err)
	if StartedNothing(err) {
		dropNewSettings(written)
	}
	return st, err
}

// startRecordedAs is StartRecorded once the options are checked: a free name
// (name, else name-2, ...), the new session, and tmux's answer about its pane.
func (d *Desk) startRecordedAs(outer context.Context, o StartOptions, name, program string) (Started, error) {
	ctx, cancel := context.WithTimeout(outer, d.StartTimeout)
	defer cancel()
	name, err := d.freeName(ctx, name, o.Taken, o.SeriesOf)
	if err != nil {
		return Started{}, NothingStarted(err)
	}
	if o.childEnv() {
		o.unset = d.serverEnvStrip(ctx)
	}
	if o, err = d.besideOwnersOpenCode(ctx, o, program); err != nil {
		return Started{}, NothingStarted(err)
	}
	copied, err := d.copyForFork(outer, program, o)
	if err != nil {
		return Started{}, NothingStarted(err)
	}
	if copied {
		ctx, cancel = context.WithTimeout(outer, d.StartTimeout)
		defer cancel()
	}
	o = withAttemptEnv(ctx, o, name)
	o = d.withOwnEvents(ctx, d.withMail(o, name), name, program)
	args, err := markedArgs(ctx, startArgsWith(name, program, o, givenOf(ctx)), name)
	if err != nil {
		if copied {
			err = NothingStarted(d.dropCopy(outer, program, o, err))
		}
		return Started{}, err
	}
	// "new-session -d" then -P -F: print the pane's facts.
	args = append([]string{args[0], args[1], "-P", "-F", startedFormat}, args[2:]...)
	out, err := d.tmux(ctx, d.StartTimeout, args...)
	if err != nil {
		err = newSessionAnswer(err, out)
		if copied && StartedNothing(err) {
			err = NothingStarted(d.dropCopy(outer, program, o, err))
		}
		if again, ok := o.linesRefused(ctx, err); ok {
			return d.startRecordedAs(outer, again, name, program)
		}
		return Started{}, startError(o, err)
	}
	if o.ProjectID != "" {
		// Right after the session exists (an agent that did start is never
		// failed for this: the pane start folder is the fallback).
		_, _ = d.tmux(ctx, d.Timeout, "set-option", "-t", "="+name+":", ProjectOption, o.ProjectID)
	}
	if len(o.ExtraFlags) > 0 {
		d.setFlagsOption(ctx, name, o)
	}
	if o.Asked != "" {
		d.setAskedOption(ctx, name, o)
	}
	st := Started{Name: name, SessionID: namedSession(o)}
	pane, pid, ok := strings.Cut(strings.TrimSpace(out), "\t")
	if n, err := strconv.Atoi(pid); ok && err == nil && n > 0 && paneIDRe.MatchString(pane) {
		st.Pane, st.PID = pane, n
		_, _ = d.tmux(ctx, d.Timeout, "set-option", "-p", "-F", "-t", pane, pidOption, strconv.Itoa(n)+pidStampRest)
	}
	if st.Pane != "" { // an unknown pane gets no record: the agent is unknown, never flagged
		d.setMCPOption(ctx, st.Pane, o, args) // which list of Arbor's MCP servers it got, on its pane (mcp.go)
	}
	d.rememberReport(st.Pane, st.PID, givenOf(ctx).report)
	d.watchHelpers(o, st.Pane)
	return st, nil
}

// StopOutcome is what StopStarted did.
type StopOutcome int

const (
	// Stopped: the recorded pane was found in the recorded session and killed.
	Stopped StopOutcome = iota + 1
	// AlreadyGone: the recorded pane no longer exists, so the agent Arbor
	// started has ended; nothing was stopped (a session that now has the name
	// is a different agent and is left alone).
	AlreadyGone
	// NameTaken: the recorded pane is gone (the agent Arbor started has ended)
	// and another session now has the name. Nothing was stopped.
	NameTaken
)

// ErrNotStartedHere means the stop was refused: Arbor has no record of
// starting this agent, or what runs under the name is not what it recorded.
var ErrNotStartedHere = errors.New("that is not the agent Arbor started")

// StopStarted stops the agent Arbor started in the tmux session name, pane
// pane, process pid, and nothing else: it kills only that pane (so a pane the
// user added to the session stays), and only if the pane still exists, still
// runs that process and still sits in that session. When the pane is gone the
// agent has already ended (AlreadyGone, or NameTaken when another session now
// has the name, which is left alone). Any other mismatch is refused with
// ErrNotStartedHere and nothing is stopped.
//
// Two cases pass that a plain match would refuse:
//
//   - The agent runs below a wrapper shell in the pane (its record followed the
//     process to a "zsh launch.sh" that runs claude without exec): pid is not
//     the pane's process, but the pane runs a shell and pid is alive, below the
//     pane's process, in the foreground process group on the pane's terminal,
//     and still runs claude (the proof checkTarget asks for, wrappedAgent).
//     Only that process is stopped (SIGTERM, stopWrapped); the wrapper shell
//     and the pane stay.
//   - Another Arbor window shows the pane beside itself, so it sits in that
//     window's session: its marks still name session name (shownAway, shown.go).
//     After the same process proof it is put back into its session, the way a
//     crashed Arbor's pane is (putBack), and then stopped as above. A pane in
//     this Arbor's own tmux window is still refused: the caller puts back what
//     it shows itself first. Another Arbor window in this Arbor's own tmux
//     session is another window, so its shown pane is put back from here.
func (d *Desk) StopStarted(ctx context.Context, name, pane string, pid int) (StopOutcome, error) {
	if !ValidName(name) || !paneIDRe.MatchString(pane) || pid <= 0 {
		return 0, fmt.Errorf("%w: Arbor has no record of starting it (session, pane and process)", ErrNotStartedHere)
	}
	for putBack := false; ; putBack = true {
		out, err := d.tmux(ctx, d.Timeout, "list-panes", "-a", "-F", "#{session_name}\t#{pane_id}\t"+livePIDFormat+"\t#{pane_dead}\t"+deadPaneCond(pid)+"\t#{?#{"+pidOption+"},1,0}")
		if err != nil {
			if noServer(err) {
				return AlreadyGone, nil
			}
			return 0, err
		}
		taken, found := false, false
		var session string
		panePID := 0
		same, dead, stamped := false, false, false
		for _, line := range strings.Split(out, "\n") {
			f := strings.Split(line, "\t")
			if len(f) < 3 {
				continue
			}
			if f[0] == name {
				taken = true
			}
			if f[1] == pane {
				found, session = true, f[0]
				panePID, _ = strconv.Atoi(f[2])
				dead = field(f, 3) == "1"
				stamped = field(f, 5) == "1"
				same = f[2] == strconv.Itoa(pid) || (dead && f[2] == "" && field(f, 4) == "1")
			}
		}
		if !found {
			if taken {
				return NameTaken, nil
			}
			return AlreadyGone, nil
		}
		wrapped := false
		if !same && dead && stamped {
			return 0, fmt.Errorf("%w: pane %s has ended, and the record Arbor left on it when it started the agent does not match that agent's process, so it was left as it is", ErrNotStartedHere, pane)
		}
		if !same && dead {
			return 0, fmt.Errorf("%w: pane %s has ended, it has no record of Arbor's from the start, and tmux does not name the agent's process as the one it ran, so it was left as it is (close it in tmux if you no longer need its last screen)", ErrNotStartedHere, pane)
		}
		if !same {
			// Pane ids are not reused while a server runs; a different process
			// means a new server reused the id, or the agent now runs below a
			// wrapper shell in the pane.
			ok, err := d.wrappedAgent(ctx, pane, panePID, pid)
			if err != nil {
				return 0, err
			}
			if !ok {
				return 0, fmt.Errorf("%w: pane %s now runs another process", ErrNotStartedHere, pane)
			}
			wrapped = true
		}
		if session != name {
			mk, ok := d.shownAway(ctx, pane, name)
			if putBack || !ok || d.inOwnWindow(ctx, pane) {
				return 0, fmt.Errorf("%w: its pane has moved to another session", ErrNotStartedHere)
			}
			if _, _, err := d.putBack(ctx, pane, mk, nil); err != nil && !isLayoutError(err) {
				return 0, fmt.Errorf("%w: it is shown beside another Arbor window and could not be put back (%v)", ErrNotStartedHere, err)
			}
			continue // read it again: everything is checked once more where it is now
		}
		if err := d.endParked(ctx, pid); err != nil {
			return 0, err
		}
		if wrapped {
			return d.stopWrapped(ctx, pane, panePID, pid)
		}
		// The kill itself checks again, inside the tmux server in the same
		// command, so a process that took the pane after the listing is not
		// stopped: if-shell -F tests the format (no shell runs) and kills only
		// when the pane still runs the recorded process in the recorded session.
		// name, pane and pid were validated above, so nothing can be injected.
		cond := fmt.Sprintf("#{&&:%s,#{==:#{session_name},%s}}", agentProcessCond(pid), name)
		others, _ := d.tmux(ctx, d.Timeout, "list-panes", "-s", "-t", "="+name, "-F", "#{pane_id}")
		if _, err := d.tmux(ctx, d.Timeout, "if-shell", "-F", "-t", pane, cond, "kill-pane -t "+pane); err != nil {
			return 0, err
		}
		if d.paneExists(ctx, pane) {
			return 0, fmt.Errorf("%w: pane %s changed just before the stop; nothing was stopped", ErrNotStartedHere, pane)
		}
		if len(strings.Fields(others)) > 1 {
			_, _ = d.tmux(ctx, d.Timeout, "set-option", "-t", "="+name+":", leftOption, pane)
		}
		return Stopped, nil
	}
}

// inOwnWindow reports whether pane sits in the tmux window this Arbor runs
// in: a pane this Arbor shows beside itself, which its caller puts back with
// the sidebar first (so its own layout comes back too). A pane shown beside
// another Arbor window of the same tmux session is not in this window, and
// is put back from here (case "close beside a second window" in agent-tracking.md). When tmux can't say, it counts as
// this window's: nothing is moved. Without a pane of its own (TMUX_PANE
// unset) this Arbor shows nothing beside itself.
func (d *Desk) inOwnWindow(ctx context.Context, pane string) bool {
	own := d.Getenv("TMUX_PANE")
	if !paneIDPattern.MatchString(own) {
		return false
	}
	window := func(p string) (string, bool) {
		// The answer names the pane it is about: a target tmux resolved to
		// another pane (one that is gone, say) is no answer.
		out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", p, "#{pane_id}\t#{window_id}")
		id, w, _ := strings.Cut(strings.TrimSpace(out), "\t")
		return w, err == nil && id == p && w != ""
	}
	ownWin, ok1 := window(own)
	paneWin, ok2 := window(pane)
	return !ok1 || !ok2 || ownWin == paneWin
}

// wrappedAgent reports whether pid is a Claude agent running below a wrapper
// shell in pane, with the proof checkTarget asks for: the pane's program is a
// shell, or its process is a shell with claude typed at the prompt (tmux then
// names claude), and its process is panePID (read now), pid is not that process, pid is
// alive and below it, still runs claude (runsClaude), and is in the foreground
// process group on the pane's terminal (foregroundIn). An error is a failed
// tmux or ps read.
func (d *Desk) wrappedAgent(ctx context.Context, pane string, panePID, pid int) (bool, error) {
	if pid <= 1 || panePID <= 1 || pid == panePID {
		return false, nil
	}
	out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", pane, "#{pane_id}\t#{pane_pid}\t#{pane_current_command}")
	if err != nil {
		return false, err
	}
	f := strings.SplitN(strings.TrimRight(out, "\n"), "\t", 3)
	if len(f) != 3 || f[0] != pane || f[1] != strconv.Itoa(panePID) {
		return false, nil
	}
	if !shells[filepath.Base(strings.TrimPrefix(strings.TrimSpace(f[2]), "-"))] && !d.paneProcessIsShell(ctx, panePID) {
		return false, nil
	}
	parents, err := d.ParentTable(ctx)
	if err != nil {
		return false, err
	}
	if _, alive := parents[pid]; !alive {
		return false, nil
	}
	if _, ok := walkToPane(parents, pid, func(p int) bool { return p == panePID }); !ok {
		return false, nil
	}
	if !d.runsClaude(ctx, pid) {
		return false, nil
	}
	holds, _, err := d.holdsTerminal(ctx, pid, pane)
	return err == nil && holds, nil
}

func (d *Desk) paneProcessIsShell(ctx context.Context, panePID int) bool {
	if d.ReadArgs == nil {
		return false
	}
	args, err := d.ProcessArgs(ctx, []int{panePID})
	if err != nil {
		return false
	}
	words := strings.Fields(args[panePID])
	return len(words) > 0 && shells[filepath.Base(strings.TrimPrefix(words[0], "-"))]
}

// wrappedStopWait is how long stopWrapped waits for the agent to end, and
// wrappedSettleWait how long it then waits for the wrapper to finish too.
const (
	wrappedStopWait   = 8 * time.Second
	wrappedSettleWait = 2 * time.Second
)

// stopWrapped stops only the agent process pid below the wrapper shell in
// pane, right after wrappedAgent proved it: SIGTERM, the polite stop (Claude
// Code ends cleanly and saves its conversation), never the pane, never the
// shell, never a stronger signal. Only a process that is gone counts as
// stopped. Then it waits briefly for the pane's own process to have nothing
// running below it (the wrapper script ends once claude has), so a restart
// right after finds the shell idle, and marks the pane (wrapperOption) so
// that restart may start the agent again in it; that wait changes nothing
// and its outcome does not matter.
func (d *Desk) stopWrapped(ctx context.Context, pane string, panePID, pid int) (StopOutcome, error) {
	signal := d.signal
	if signal == nil {
		signal = func(pid int, sig syscall.Signal) error { return syscall.Kill(pid, sig) }
	}
	// The whole proof again right before the signal (the plain stop's kill
	// checks inside tmux; no such check exists for a signal), so a pid that
	// was reused since the listing is never signalled.
	if ok, err := d.wrappedAgent(ctx, pane, panePID, pid); err != nil || !ok {
		return 0, fmt.Errorf("%w: the agent in pane %s changed just before the stop; nothing was stopped", ErrNotStartedHere, pane)
	}
	if err := signal(pid, syscall.SIGTERM); err != nil {
		if errors.Is(err, syscall.ESRCH) {
			return Stopped, nil // it ended on its own just now
		}
		return 0, fmt.Errorf("could not stop the agent in pane %s: %w", pane, err)
	}
	wait := d.stopWait
	if wait == 0 {
		wait = wrappedStopWait
	}
	deadline := time.Now().Add(wait)
	for {
		parents, err := d.ParentTable(ctx)
		if err == nil {
			if _, alive := parents[pid]; !alive {
				break
			}
		}
		if time.Now().After(deadline) || !sleepCtx(ctx, 50*time.Millisecond) {
			return 0, fmt.Errorf("the agent in pane %s was asked to stop but is still running; it was not touched again", pane)
		}
	}
	settle := time.Now().Add(wrappedSettleWait)
	for time.Now().Before(settle) {
		parents, err := d.ParentTable(ctx)
		if err != nil || !hasChild(parents, panePID) {
			break
		}
		if !sleepCtx(ctx, 50*time.Millisecond) {
			break
		}
	}
	d.markWrapper(ctx, pane, panePID)
	return Stopped, nil
}

// markWrapper marks the pane a wrapped agent was stopped in, so the restart
// right after can start the agent again in it (RestoreRecorded,
// wrapperLeft): the shell's pid, the time, and what the pane looks like now
// (wrapperPrint, read by tmux in the same step). The restart takes the pane
// only while all three still hold, within wrapperMarkTTL: a shell the owner
// has used since, or one left long ago (a pause, a fold), is never taken.
// It first waits briefly for the pane to stop changing (the shell drawing
// its prompt). Only while the pane still runs that shell.
func (d *Desk) markWrapper(ctx context.Context, pane string, panePID int) {
	last := ""
	for i := 0; i < 6; i++ {
		out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", pane, "#{pane_id}\t"+wrapperPrint)
		id, print, _ := strings.Cut(strings.TrimRight(out, "\n"), "\t")
		if err != nil || id != pane {
			return
		}
		if print == last {
			break
		}
		last = print
		if !sleepCtx(ctx, 250*time.Millisecond) {
			return
		}
	}
	cond := fmt.Sprintf("#{==:#{pane_pid},%d}", panePID)
	value := fmt.Sprintf("%d|%d|%s", panePID, wrapperNow().Unix(), wrapperPrint)
	_, _ = d.tmux(ctx, d.Timeout, "if-shell", "-F", "-t", pane, cond,
		tmuxCommand([]string{"set-option", "-p", "-F", "-t", pane, wrapperOption, value}))
}

// hasChild reports whether some process's parent is pid.
func hasChild(parents map[int]int, pid int) bool {
	for child, parent := range parents {
		if parent == pid && child != pid {
			return true
		}
	}
	return false
}

const livePIDFormat = "#{?pane_dead,,#{pane_pid}}"

const pidOption = "@arbor-pid"

const pidStampRest = "|#{pane_start_path}|#{pane_start_command}"

const pidStampFormat = livePIDFormat + pidStampRest

func pidStampCond(pid int) string {
	return fmt.Sprintf("#{==:#{%s},%d|#{pane_start_path}|#{pane_start_command}}", pidOption, pid)
}

var rawPIDFormat = "#{pane_pid}"

func deadPaneCond(pid int) string {
	return fmt.Sprintf("#{?#{%s},%s,#{==:%s,%d}}", pidOption, pidStampCond(pid), rawPIDFormat, pid)
}

func agentProcessCond(pid int) string {
	return fmt.Sprintf("#{||:#{==:%s,%d},#{&&:#{pane_dead},%s}}", livePIDFormat, pid, deadPaneCond(pid))
}

func field(f []string, i int) string {
	if i < len(f) {
		return f[i]
	}
	return ""
}

func samePaneProcess(pidText, dead string, pid int) bool {
	return pidText == strconv.Itoa(pid) || (dead == "1" && pidText == "")
}

func paneProcessCond(pid int) string {
	return fmt.Sprintf("#{||:#{==:%s,%d},#{pane_dead}}", livePIDFormat, pid)
}

// paneExists reports whether a pane with this id is listed.
func (d *Desk) paneExists(ctx context.Context, pane string) bool {
	out, err := d.tmux(ctx, d.Timeout, "list-panes", "-a", "-F", "#{pane_id}")
	if err != nil {
		return false
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) == pane {
			return true
		}
	}
	return false
}

// PanesIn lists the panes on the server (as "session:pane") whose current
// folder is dir or inside it, leaving out the pane except. A worktree is only
// removed when nothing is working in it any more.
func (d *Desk) PanesIn(ctx context.Context, dir, except string) ([]string, error) {
	out, err := d.tmux(ctx, d.Timeout, "list-panes", "-a", "-F", "#{session_name}\t#{pane_id}\t#{pane_current_path}")
	if err != nil {
		if noServer(err) {
			return nil, nil
		}
		return nil, err
	}
	root := realOrClean(dir)
	var hits []string
	for _, line := range strings.Split(out, "\n") {
		f := strings.SplitN(line, "\t", 3)
		if len(f) != 3 || f[1] == except || f[2] == "" {
			continue
		}
		if within(root, realOrClean(f[2])) {
			hits = append(hits, f[0]+":"+f[1])
		}
	}
	return hits, nil
}

// realOrClean resolves symlinks where it can.
func realOrClean(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// within reports whether p is root or below it.
func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
