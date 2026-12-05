package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/michaelnkr808/arbor/internal/app"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// `arbor attach <pane>`: the other half of machines. The laptop runs
// `ssh -t this-mac arbor attach %12` to open a remote agent: this finds the
// tmux session that holds that pane now and runs `tmux attach-session` on it,
// in this terminal. It does not select the pane or the window: the session is
// shown as its owner left it.
//
// The status line: tmux draws a session's status line for every client of it,
// so the laptop would see this computer's status line under the agent, above
// its own, and tmux has no status line per client. So while the viewer is
// attached and nobody at this computer is on that session, the session's own
// "status" option is off; while someone here is on it too, it stays as it
// was (their screen wins), and when the last viewer of that session goes it
// is put back exactly as it was (tmuxdesk/statusnote.go). attach decides
// which when it starts; the running Arbor's poll moves it as people come and
// go. That is why attach stays the parent of the tmux
// client instead of becoming it: something has to put the bar back after.
// The terminal, size changes and the client's exit status pass through as
// before: the client gets this terminal itself (stdin, stdout and stderr are
// the same files), size changes reach it from the terminal directly (it is in
// the same process group), the signals attach is sent (hangup, terminate,
// interrupt, quit) are passed on to it, and attach ends the way it ended: with
// its exit status, or killed by the same signal once the bar is back.
//
// What attach sets on this computer's tmux server, and nothing else: the
// viewed session's "status" option and Arbor's three notes on that same
// session (@arbor-status-prev, @arbor-status-viewers, @arbor-status-shown),
// each change aimed at the session's id. Nothing is made, linked, renamed or killed. It leaves the
// status alone when it is already off and on Arbor's own session, and before
// it attaches it puts the bar back on any session whose viewers all died
// without doing it (a kill -9, say).
//
// One case needs more: while the Arbor here shows that agent beside itself,
// the pane sits in Arbor's own window (it carries Arbor's @arbor-origin
// mark), and attaching there would show the laptop this Arbor's whole window,
// its list and the agent. So attach first asks that Arbor to put the agent
// back, the same put-back Esc does, through a small request note in Arbor's
// home (app/putback_request.go), and waits a few seconds for the pane to be
// back in its own session. When no Arbor answers in time it attaches to
// Arbor's session as before, changes nothing there (its status stays), and
// says in one line why the list is there too.

// attachOps is what runAttach needs; tests replace the parts.
type attachOps struct {
	// Repair makes sure tmux is on PATH (repairPath).
	Repair func(need []string) error
	// Tmux runs one tmux command and returns its output.
	Tmux func(args ...string) (string, error)
	// LookPath finds tmux for Client.
	LookPath func(string) (string, error)
	// Client runs the tmux client in this terminal until it ends (runClient)
	// and says how it ended: its exit status, or the signal that killed it.
	Client func(path string, argv, env []string) (status int, sig syscall.Signal, err error)
	// Starts reads the start times of arbor attach processes
	// (tmuxdesk.ViewerStarts).
	Starts func(pids []int) (map[int]int64, error)
	// Parents reads the parent process of tmux clients, to tell a viewer's
	// client from someone's at this computer (tmuxdesk.ParentsOf).
	Parents func(pids []int) (map[int]int, error)
	// Raise ends this process with sig, the way the client ended.
	Raise func(sig syscall.Signal)
	// PID is this process's id: the viewer as the status note knows it.
	PID int

	// Home is Arbor's home folder here ("" when it can't be found: no put-back
	// is asked for).
	Home string
	// Now and Sleep are the clock.
	Now   func() time.Time
	Sleep func(time.Duration)
	// ArborRunning reports whether an Arbor runs with that home (its status
	// note is fresh: workspace.ReadWaiting).
	ArborRunning func(home string, now time.Time) bool
	// Request leaves the put-back request; Cancel removes it again and reports
	// whether it was already taken (app.RequestPutBack, app.CancelPutBack).
	Request func(home, pane string, now time.Time) error
	Cancel  func(home, pane string) (taken bool)
	// Busy reports whether Arbor answered the request with "busy": a reply
	// box, a prompt or the Settings page is open there (app.PutBackBusy).
	Busy func(home, pane string) bool
}

func realAttachOps(home string) attachOps {
	return attachOps{
		Repair: repairPath,
		Tmux: func(args ...string) (string, error) {
			out, err := exec.Command("tmux", args...).Output()
			return string(out), err
		},
		LookPath: exec.LookPath,
		Client:   runClient,
		Starts: func(pids []int) (map[int]int64, error) {
			return tmuxdesk.ViewerStarts(context.Background(), pids)
		},
		Parents: func(pids []int) (map[int]int, error) {
			return tmuxdesk.ParentsOf(context.Background(), pids)
		},
		Raise: raise,
		PID:   os.Getpid(),
		Home:  home,
		Now:   time.Now,
		Sleep: time.Sleep,
		ArborRunning: func(home string, now time.Time) bool {
			_, ok := workspace.ReadWaiting(home, now)
			return ok
		},
		Request: app.RequestPutBack,
		Cancel:  app.CancelPutBack,
		Busy:    app.PutBackBusy,
	}
}

const (
	// attachAskWait is how long attach waits for the Arbor here to put the
	// agent back. Arbor looks for a request about three times a second, and
	// the put-back is a few quick tmux calls. It is shorter than
	// app.PutBackRequestFreshFor, so a request is never acted on after attach
	// gave up on it.
	attachAskWait = 4 * time.Second
	// attachTakenWait is the extra time given when Arbor took the request just
	// as attach stopped waiting: the put-back is under way.
	attachTakenWait = 3 * time.Second
	// attachLookEvery is how often attach looks where the pane is meanwhile.
	attachLookEvery = 100 * time.Millisecond
	// attachNoteFor keeps the one-line note on screen before tmux draws over it.
	attachNoteFor = 2 * time.Second
)

// runAttach is `arbor attach <pane>`. It returns the exit status (the tmux
// client's, once it ran).
func runAttach(args []string, stderr io.Writer, ops attachOps) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, "arbor attach: give one tmux pane id, such as %12")
		return 2
	}
	pane := args[0]
	if !machines.ValidPane(pane) { // checked before tmux ever sees it
		fmt.Fprintln(stderr, "arbor attach: not a tmux pane id:", fmt.Sprintf("%q", pane))
		return 2
	}
	if err := ops.Repair([]string{"tmux"}); err != nil {
		fmt.Fprintln(stderr, "arbor attach:", err)
		return 1
	}
	session, shown, ok := attachLook(ops, pane)
	if !ok {
		fmt.Fprintln(stderr, "arbor attach: pane "+pane+" is gone")
		return 1
	}
	inArbors := false // the pane is still in Arbor's window: its session is Arbor's
	if shown {
		var note string
		session, note, ok = attachPutBack(ops, pane, session)
		if !ok {
			fmt.Fprintln(stderr, "arbor attach: pane "+pane+" is gone")
			return 1
		}
		if note != "" {
			inArbors = true
			fmt.Fprintln(stderr, "arbor attach: "+note)
			ops.Sleep(attachNoteFor)
		}
	}
	bin, err := ops.LookPath("tmux")
	if err != nil {
		fmt.Fprintln(stderr, "arbor attach:", err)
		return 1
	}
	status := attachStatus(ops)
	// Bars that viewers which died left off go back first (any session).
	if out, err := status.Tmux("list-sessions", "-F", tmuxdesk.StatusNotedFormat); err == nil {
		status.StatusHeal(tmuxdesk.StatusNoted(out))
	}
	var self *tmuxdesk.StatusViewer
	if !inArbors {
		if starts, err := ops.Starts([]int{ops.PID}); err == nil && starts[ops.PID] > 0 {
			v := tmuxdesk.StatusViewer{PID: ops.PID, Start: starts[ops.PID]}
			if on, _ := status.StatusOff(session, v); on {
				self = &v
			}
		}
	}
	// -u: the viewer is always a UTF-8 terminal pane; without it, in a C
	// locale, the agent's screen would be drawn with "_" for every non-ASCII
	// character. The session is named by its id, which a rename can't change.
	code, sig, err := ops.Client(bin, []string{"tmux", "-u", "attach-session", "-t", session}, os.Environ())
	if self != nil {
		status.StatusBack(session, self)
	}
	if err != nil {
		fmt.Fprintln(stderr, "arbor attach: could not start tmux:", err)
		return 1
	}
	if sig != 0 {
		ops.Raise(sig)
		return 128 + int(sig)
	}
	return code
}

// attachStatus is the status note's way to tmux and to the process table.
// Every call runs with -u: the note's fields are split on tabs, which tmux
// prints as "_" in a C locale, as a plain ssh session often has.
func attachStatus(ops attachOps) tmuxdesk.StatusRunner {
	return tmuxdesk.StatusRunner{
		Tmux:    func(args ...string) (string, error) { return ops.Tmux(append([]string{"-u"}, args...)...) },
		Starts:  ops.Starts,
		Parents: ops.Parents,
	}
}

// runClient runs the tmux client in this terminal: it gets this process's
// own stdin, stdout and stderr (the terminal itself, not a copy), stays in
// this process group (so the terminal's size changes and hangup reach it
// directly), and gets every hangup, terminate, interrupt and quit attach is
// sent. It returns when the client ends, with its exit status or the signal
// that ended it. When the client stops itself (the tmux prefix and Ctrl-z),
// attach stops too (waitClient), so a shell gets its terminal back as it does
// for a plain tmux client.
func runClient(path string, argv, env []string) (int, syscall.Signal, error) {
	cmd := exec.Command(path)
	cmd.Args, cmd.Env = argv, env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	sigs := make(chan os.Signal, 8)
	signal.Notify(sigs, syscall.SIGHUP, syscall.SIGTERM, syscall.SIGINT, syscall.SIGQUIT)
	defer signal.Stop(sigs)
	// The SIGCONT that wakes attach after it stopped itself, asked for before
	// any stop so it can't be missed (stopAndResume).
	wake := make(chan os.Signal, 1)
	signal.Notify(wake, syscall.SIGCONT)
	defer signal.Stop(wake)
	if err := cmd.Start(); err != nil {
		return 0, 0, err
	}
	defer cmd.Process.Release()
	done := make(chan struct{})
	go func() {
		for {
			select {
			case s := <-sigs:
				cmd.Process.Signal(s)
			case <-done:
				return
			}
		}
	}()
	defer close(done)
	pid := cmd.Process.Pid
	return waitClient(
		func() (syscall.WaitStatus, error) {
			var ws syscall.WaitStatus
			for {
				_, err := syscall.Wait4(pid, &ws, syscall.WUNTRACED, nil)
				if err != syscall.EINTR {
					return ws, err
				}
			}
		},
		// SIGTSTP keeps its default action here (attach never asks for it), so
		// this stops attach until a shell continues it (fg). With no shell
		// doing job control (under sshd, say) the system drops it, as it drops
		// the client's own; then stopAndResume gives up waiting after
		// attachStopGrace.
		func() {
			stopAndResume(func() { syscall.Kill(os.Getpid(), syscall.SIGTSTP) }, wake, attachStopGrace)
		},
		func() { cmd.Process.Signal(syscall.SIGCONT) },
	)
}

// attachStopGrace is how long stopAndResume waits for a stop that may never
// come (the system drops SIGTSTP in a process group no shell controls). A
// stop that does come lands within a moment.
const attachStopGrace = time.Second

// stopAndResume stops attach (stop sends it SIGTSTP) and returns only once it
// runs again: when the SIGCONT that continued it has arrived on wake (set up
// with signal.Notify before the stop), or, when no stop came, after grace.
// It does not return as soon as the signal is sent: on Linux a stop sent to
// this process lands on one of its threads, maybe after kill returned, so the
// client would be continued before attach had stopped, and would run on in
// the background of a shell that has the terminal back. It reports whether
// the wake came.
func stopAndResume(stop func(), wake <-chan os.Signal, grace time.Duration) bool {
	for drained := false; !drained; {
		select {
		case <-wake: // an old one, from before this stop
		default:
			drained = true
		}
	}
	stop()
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-wake:
		return true
	case <-timer.C:
		// No stop came (or attach was stopped and continued and the timer
		// fired as it woke): either way attach runs now.
		return false
	}
}

// waitClient waits for the client to end. wait is one wait for it that also
// reports a stop (WUNTRACED). Each time the client stops itself, stopSelf stops
// attach the same way and returns only once attach runs again
// (stopAndResume); then cont makes sure the client runs too (a shell's fg
// continues both; a lone SIGCONT to attach would not).
// It returns the client's exit status, or the signal that ended it.
func waitClient(wait func() (syscall.WaitStatus, error), stopSelf, cont func()) (int, syscall.Signal, error) {
	for {
		ws, err := wait()
		switch {
		case err != nil:
			return 1, 0, err
		case ws.Stopped():
			stopSelf()
			cont()
		case ws.Signaled():
			return 0, ws.Signal(), nil
		case ws.Exited():
			return ws.ExitStatus(), 0, nil
		}
	}
}

// raise ends this process with sig, its default action restored first, so
// ssh and the laptop see attach end the way the client did.
func raise(sig syscall.Signal) {
	signal.Reset(sig)
	syscall.Kill(os.Getpid(), sig)
	time.Sleep(time.Second) // the signal arrives; runAttach's 128+sig is only the fallback
}

// attachLook asks tmux where the pane is: the session that holds it now (its
// id, "$3"), and whether an Arbor here moved it beside itself (the pane
// carries Arbor's @arbor-origin mark, tmuxdesk sidebar.go). ok is false when
// the pane is gone.
func attachLook(ops attachOps, pane string) (session string, shown, ok bool) {
	// tmux answers for some other pane when the target is gone, so the answer
	// starts with the pane's own id, which must be the one asked. -u keeps the
	// tab as it is: a plain ssh session often has no UTF-8 locale, and tmux
	// would then print "_" for it. The mark comes last: it ends with a window
	// name, which may hold any character.
	out, err := ops.Tmux("-u", "display-message", "-p", "-t", pane, "#{pane_id}\t#{session_id}\t#{@arbor-origin}")
	f := strings.SplitN(strings.TrimRight(out, "\n"), "\t", 3)
	if err != nil || len(f) < 2 || f[0] != pane || !validTmuxID(f[1], '$') {
		return "", false, false
	}
	return f[1], len(f) == 3 && f[2] != "", true
}

// attachPutBack asks the Arbor here to put the pane back and waits for it to
// be in its own session again. It returns the session to attach to and, when
// the pane is still beside Arbor, the line that says why the list shows too.
// ok is false when the pane went away meanwhile.
func attachPutBack(ops attachOps, pane, session string) (string, string, bool) {
	const shownNote = "the Arbor here shows this agent beside itself"
	if ops.Home == "" || !ops.ArborRunning(ops.Home, ops.Now()) {
		return session, shownNote + " and is not answering, so its list is shown too", true
	}
	if err := ops.Request(ops.Home, pane, ops.Now()); err != nil {
		return session, shownNote + " and could not be asked to put it back (" + err.Error() + "), so its list is shown too", true
	}
	busy := false
	back := func(wait time.Duration) (string, bool, bool) {
		for deadline := ops.Now().Add(wait); ops.Now().Before(deadline); {
			ops.Sleep(attachLookEvery)
			now, shown, ok := attachLook(ops, pane)
			if !ok {
				return "", false, false
			}
			if !shown {
				return now, true, true
			}
			if busy = ops.Busy(ops.Home, pane); busy {
				return "", false, true
			}
		}
		return "", false, true
	}
	now, done, ok := back(attachAskWait)
	if !ok || done || busy {
		ops.Cancel(ops.Home, pane)
		if busy {
			return attachStill(ops, pane, "someone at this computer is in the middle of typing something in its Arbor (a reply, a prompt or Settings is open), so the agent stays beside it and its list is shown too")
		}
		return now, "", ok
	}
	if ops.Cancel(ops.Home, pane) { // Arbor took it just now: the put-back is under way
		if now, done, ok = back(attachTakenWait); !ok || done {
			return now, "", ok
		}
	}
	return attachStill(ops, pane, shownNote+" and did not put it back in time, so its list is shown too")
}

// attachStill is the fallback: the pane is still beside Arbor, so attach goes
// where it is now (Arbor's session), with the note that says why. The caller
// changes nothing there.
func attachStill(ops attachOps, pane, note string) (string, string, bool) {
	now, _, ok := attachLook(ops, pane)
	if !ok {
		return "", "", false
	}
	return now, note, true
}
