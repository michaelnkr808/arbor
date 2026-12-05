package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/app"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// recordingOps is attachOps that only record what they were asked. Its tmux
// answers the look at the pane with tmux; a question about a session ("-t $3",
// the status note's read) with a status that is already off, so the note
// changes nothing; anything else with nothing.
type recordingOps struct {
	tmuxCalls [][]string
	repairs   int
	execPath  string
	execArgv  []string
	tmux      func(args ...string) (string, error)
	// what the client ends with
	code   int
	sig    syscall.Signal
	err    error
	raised syscall.Signal
}

func (r *recordingOps) ops() attachOps {
	return attachOps{
		Repair: func([]string) error { r.repairs++; return nil },
		Tmux: func(args ...string) (string, error) {
			r.tmuxCalls = append(r.tmuxCalls, args)
			if i := slices.Index(args, "-t"); i >= 0 && strings.HasPrefix(args[i+1], "$") && slices.Contains(args, "display-message") {
				return args[i+1] + "\toff\t\t\t\t0\t\n", nil
			}
			if r.tmux == nil || !slices.Contains(args, "display-message") {
				return "", nil
			}
			return r.tmux(args...)
		},
		LookPath: func(string) (string, error) { return "/fake/tmux", nil },
		Client: func(path string, argv, env []string) (int, syscall.Signal, error) {
			r.execPath, r.execArgv = path, argv
			return r.code, r.sig, r.err
		},
		Starts:  func(pids []int) (map[int]int64, error) { return map[int]int64{4242: 1_700_000_000}, nil },
		Parents: func(pids []int) (map[int]int, error) { return map[int]int{}, nil },
		Raise:   func(sig syscall.Signal) { r.raised = sig },
		PID:     4242,
	}
}

func TestAttachRefusesBadPanesBeforeTmux(t *testing.T) {
	for _, args := range [][]string{
		{}, {"%1", "%2"},
		{""}, {"%"}, {"12"}, {"%a"}, {"-t"}, {"=arbor"}, {"%12;kill-server"}, {"%12 "}, {"%12\n"}, {"%1 2"}, {"$(touch x)"},
	} {
		r := &recordingOps{}
		var errOut bytes.Buffer
		if code := runAttach(args, &errOut, r.ops()); code == 0 {
			t.Errorf("%q: exit 0", args)
		}
		if len(r.tmuxCalls) != 0 || r.repairs != 0 || r.execPath != "" {
			t.Errorf("%q: tmux was asked %v (repairs %d, exec %q)", args, r.tmuxCalls, r.repairs, r.execPath)
		}
		if strings.Count(errOut.String(), "\n") != 1 {
			t.Errorf("%q: want one line on stderr, got %q", args, errOut.String())
		}
	}
}

func TestAttachRunsTmuxOnTheSessionById(t *testing.T) {
	r := &recordingOps{tmux: func(args ...string) (string, error) { return "%7\t$2\n", nil }}
	var errOut bytes.Buffer
	runAttach([]string{"%7"}, &errOut, r.ops())
	want := []string{"tmux", "-u", "attach-session", "-t", "$2"}
	if r.execPath != "/fake/tmux" || strings.Join(r.execArgv, "|") != strings.Join(want, "|") {
		t.Fatalf("client %q %q, want %q", r.execPath, r.execArgv, want)
	}
	onlyReads(t, r.tmuxCalls)
}

// The client's exit status is attach's; a client killed by a signal makes
// attach end by the same signal.
func TestAttachEndsTheWayTheClientEnded(t *testing.T) {
	r := &recordingOps{tmux: func(args ...string) (string, error) { return "%7\t$2\n", nil }, code: 3}
	var errOut bytes.Buffer
	if code := runAttach([]string{"%7"}, &errOut, r.ops()); code != 3 || r.raised != 0 {
		t.Errorf("exit %d raised %v, want 3 and no signal", code, r.raised)
	}
	r = &recordingOps{tmux: func(args ...string) (string, error) { return "%7\t$2\n", nil }, sig: syscall.SIGHUP}
	if code := runAttach([]string{"%7"}, &errOut, r.ops()); r.raised != syscall.SIGHUP || code != 128+int(syscall.SIGHUP) {
		t.Errorf("exit %d raised %v, want SIGHUP", code, r.raised)
	}
	r = &recordingOps{tmux: func(args ...string) (string, error) { return "%7\t$2\n", nil }, err: os.ErrPermission}
	errOut.Reset()
	if code := runAttach([]string{"%7"}, &errOut, r.ops()); code != 1 || !strings.Contains(errOut.String(), "could not start tmux") {
		t.Errorf("exit %d stderr %q", code, errOut.String())
	}
}

// A session that is not an id is never attached to or changed.
func TestAttachRefusesASessionThatIsNotAnId(t *testing.T) {
	for _, answer := range []string{"%7\twork\n", "%7\t$2;x\n", "%7\t\n", "%7\n"} {
		r := &recordingOps{tmux: func(args ...string) (string, error) { return answer, nil }}
		var errOut bytes.Buffer
		if code := runAttach([]string{"%7"}, &errOut, r.ops()); code != 1 || r.execPath != "" {
			t.Errorf("%q: exit %d, client %q", answer, code, r.execArgv)
		}
	}
}

func TestAttachSaysAnotherPaneIsNotThisOne(t *testing.T) {
	// tmux answers for some other pane when the one asked is gone.
	r := &recordingOps{tmux: func(args ...string) (string, error) { return "%3\t$9\n", nil }}
	var errOut bytes.Buffer
	if code := runAttach([]string{"%7"}, &errOut, r.ops()); code != 1 || r.execPath != "" {
		t.Fatalf("exit %d, exec %q", code, r.execPath)
	}
	if got := errOut.String(); got != "arbor attach: pane %7 is gone\n" {
		t.Fatalf("stderr %q", got)
	}
}

// putBackFake is the put-back side of attachOps: a clock that moves only when
// attach sleeps, an Arbor that runs or not, and the requests it was left.
type putBackFake struct {
	now      time.Time
	start    time.Time
	running  bool
	taken    bool        // what Cancel answers: Arbor took the request
	busy     func() bool // what Busy answers (nil: never busy)
	requests []string
	cancels  int
}

func newPutBackFake(running bool) *putBackFake {
	t := time.Unix(1_700_000_000, 0)
	return &putBackFake{now: t, start: t, running: running}
}

func (f *putBackFake) apply(ops *attachOps) {
	ops.Home = "/home/arbor"
	ops.Now = func() time.Time { return f.now }
	ops.Sleep = func(d time.Duration) { f.now = f.now.Add(d) }
	ops.ArborRunning = func(string, time.Time) bool { return f.running }
	ops.Request = func(_, pane string, _ time.Time) error { f.requests = append(f.requests, pane); return nil }
	ops.Cancel = func(string, string) bool { f.cancels++; return f.taken }
	ops.Busy = func(string, string) bool { return f.busy != nil && f.busy() }
}

// elapsed is how long attach waited, by the fake clock.
func (f *putBackFake) elapsed() time.Duration { return f.now.Sub(f.start) }

// shownAnswer is tmux's answer for %7 while an Arbor shows it beside itself
// in its session "arbor" ($1; the pane carries Arbor's mark), and backAnswer
// once it is back in its own session "work" ($3).
const (
	shownAnswer = "%7\t$1\t4242|%12|$3|work|@4|0|0|abcd,80x24,0,0,7|main\n"
	backAnswer  = "%7\t$3\t\n"
)

// beforeExec is what attach said before it ran tmux.
func beforeExec(s string) string { return s }

// onlyReads fails when attach asked tmux for anything but reads (display-message
// -p, list-sessions, show-options), all with -u.
func onlyReads(t *testing.T, calls [][]string) {
	t.Helper()
	for _, c := range calls {
		if len(c) >= 3 && c[0] == "-u" && (c[1] == "display-message" && c[2] == "-p" || c[1] == "list-sessions" || c[1] == "show-options") {
			continue
		}
		t.Errorf("tmux was asked %q: attach only reads here", c)
	}
}

// neverAsksAbout fails when attach asked tmux anything about session (the
// status note's read, or a change).
func neverAsksAbout(t *testing.T, calls [][]string, session string) {
	t.Helper()
	for _, c := range calls {
		if slices.Contains(c, session) {
			t.Errorf("tmux was asked %q about %s", c, session)
		}
	}
}

func TestAttachToAPaneShownBesideAnArborThatDoesNotRun(t *testing.T) {
	r := &recordingOps{tmux: func(args ...string) (string, error) { return shownAnswer, nil }}
	f := newPutBackFake(false)
	ops := r.ops()
	f.apply(&ops)
	var errOut bytes.Buffer
	runAttach([]string{"%7"}, &errOut, ops)
	if got := strings.Join(r.execArgv, " "); got != "tmux -u attach-session -t $1" {
		t.Fatalf("exec %q", got)
	}
	if len(f.requests) != 0 {
		t.Errorf("asked an Arbor that does not run: %v", f.requests)
	}
	if got := beforeExec(errOut.String()); strings.Count(got, "\n") != 1 || !strings.Contains(got, "shows this agent beside itself and is not answering") {
		t.Errorf("stderr %q: want one line that says why the list is shown", got)
	}
	if f.elapsed() != attachNoteFor || len(r.tmuxCalls) != 2 {
		t.Errorf("waited %v, %d tmux calls: want only the pause for the note, one look and the list of notes", f.elapsed(), len(r.tmuxCalls))
	}
	onlyReads(t, r.tmuxCalls)
	neverAsksAbout(t, r.tmuxCalls, "$1") // Arbor's session: its status is never touched
}

func TestAttachAsksArborToPutTheAgentBackAndAttachesToItsOwnSession(t *testing.T) {
	looks := 0
	r := &recordingOps{tmux: func(args ...string) (string, error) {
		looks++
		if looks <= 3 { // Arbor puts it back on its next look
			return shownAnswer, nil
		}
		return backAnswer, nil
	}}
	f := newPutBackFake(true)
	ops := r.ops()
	f.apply(&ops)
	var errOut bytes.Buffer
	runAttach([]string{"%7"}, &errOut, ops)
	if got := strings.Join(r.execArgv, " "); got != "tmux -u attach-session -t $3" {
		t.Fatalf("exec %q (stderr %q)", got, errOut.String())
	}
	if strings.Join(f.requests, " ") != "%7" || f.cancels != 1 {
		t.Errorf("requests %v, cancels %d: want one request, removed after", f.requests, f.cancels)
	}
	if got := beforeExec(errOut.String()); got != "" {
		t.Errorf("stderr %q", got)
	}
	onlyReads(t, r.tmuxCalls)
}

func TestAttachWhenNoArborAnswersInTime(t *testing.T) {
	r := &recordingOps{tmux: func(args ...string) (string, error) { return shownAnswer, nil }}
	f := newPutBackFake(true) // runs, but never takes the request (another home, or busy)
	ops := r.ops()
	f.apply(&ops)
	var errOut bytes.Buffer
	runAttach([]string{"%7"}, &errOut, ops)
	if got := strings.Join(r.execArgv, " "); got != "tmux -u attach-session -t $1" {
		t.Fatalf("exec %q", got)
	}
	if got := beforeExec(errOut.String()); strings.Count(got, "\n") != 1 || !strings.Contains(got, "did not put it back in time, so its list is shown too") {
		t.Errorf("stderr %q", got)
	}
	if f.cancels != 1 {
		t.Errorf("cancels %d: the request must be removed when attach gives up", f.cancels)
	}
	if want := attachAskWait + attachNoteFor; f.elapsed() < want || f.elapsed() > want+time.Second {
		t.Errorf("waited %v, want about %v", f.elapsed(), want)
	}
	onlyReads(t, r.tmuxCalls)
}

func TestAttachStopsWaitingWhenArborIsInTheMiddleOfTyping(t *testing.T) {
	r := &recordingOps{tmux: func(args ...string) (string, error) { return shownAnswer, nil }}
	f := newPutBackFake(true)
	f.busy = func() bool { return f.elapsed() >= 300*time.Millisecond } // Arbor answers on its next look
	ops := r.ops()
	f.apply(&ops)
	var errOut bytes.Buffer
	runAttach([]string{"%7"}, &errOut, ops)
	if got := strings.Join(r.execArgv, " "); got != "tmux -u attach-session -t $1" {
		t.Fatalf("exec %q", got)
	}
	if got := beforeExec(errOut.String()); strings.Count(got, "\n") != 1 || !strings.Contains(got, "in the middle of typing something") {
		t.Errorf("stderr %q", got)
	}
	if f.cancels != 1 {
		t.Errorf("cancels %d: the answered request must be removed", f.cancels)
	}
	if f.elapsed() > time.Second+attachNoteFor {
		t.Errorf("waited %v: a busy answer ends the wait at once", f.elapsed())
	}
	onlyReads(t, r.tmuxCalls)
}

func TestAttachWaitsOnWhenArborTookTheRequestAtTheLastMoment(t *testing.T) {
	f := newPutBackFake(true)
	f.taken = true
	r := &recordingOps{tmux: func(args ...string) (string, error) {
		if f.elapsed() < attachAskWait+time.Second { // the put-back ends a second after attach stopped waiting
			return shownAnswer, nil
		}
		return backAnswer, nil
	}}
	ops := r.ops()
	f.apply(&ops)
	var errOut bytes.Buffer
	runAttach([]string{"%7"}, &errOut, ops)
	if got := strings.Join(r.execArgv, " "); got != "tmux -u attach-session -t $3" {
		t.Fatalf("exec %q (stderr %q)", got, errOut.String())
	}
	if got := beforeExec(errOut.String()); got != "" {
		t.Errorf("stderr %q", got)
	}
}

func TestAttachToAPaneThatGoesAwayWhileArborIsAsked(t *testing.T) {
	looks := 0
	r := &recordingOps{tmux: func(args ...string) (string, error) {
		looks++
		if looks == 1 {
			return shownAnswer, nil
		}
		return "%3\t$9\t\n", nil // tmux answers for another pane: %7 is gone
	}}
	f := newPutBackFake(true)
	ops := r.ops()
	f.apply(&ops)
	var errOut bytes.Buffer
	if code := runAttach([]string{"%7"}, &errOut, ops); code != 1 || r.execPath != "" {
		t.Fatalf("exit %d, exec %q", code, r.execPath)
	}
	if got := errOut.String(); got != "arbor attach: pane %7 is gone\n" {
		t.Errorf("stderr %q", got)
	}
	if f.cancels != 1 {
		t.Errorf("cancels %d: the request must not stay behind", f.cancels)
	}
}

// A request is never acted on after attach gave up on it: Arbor takes only
// requests younger than attach waits.
func TestAttachWaitsLessThanARequestStaysFresh(t *testing.T) {
	if attachAskWait >= app.PutBackRequestFreshFor {
		t.Errorf("attach waits %v, a request stays fresh %v", attachAskWait, app.PutBackRequestFreshFor)
	}
}

// TestAttachGonePaneOnARealServer asks a private tmux server for a pane that
// does not exist.
func TestAttachGonePaneOnARealServer(t *testing.T) {
	run, _ := privateServer(t, "keeper")
	ops := (&recordingOps{}).ops()
	ops.Tmux = run
	var errOut bytes.Buffer
	if code := runAttach([]string{"%999999"}, &errOut, ops); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if got := errOut.String(); got != "arbor attach: pane %999999 is gone\n" {
		t.Fatalf("stderr %q", got)
	}
	// The keeper's own pane is found, and its session is the one attached,
	// by its id.
	f := strings.Fields(must(run("display-message", "-p", "-t", "=keeper:", "#{pane_id} #{session_id}")))
	r := &recordingOps{}
	ops2 := r.ops()
	ops2.Tmux = run
	runAttach([]string{f[0]}, &errOut, ops2)
	if got := strings.Join(r.execArgv, " "); got != "tmux -u attach-session -t "+f[1] {
		t.Fatalf("client %q", got)
	}
}

// TestAttachInACLocale runs attach the way a plain ssh session does, with no
// UTF-8 locale, against a private server whose session name has an accent:
// the status note still reads its tab-separated answers.
func TestAttachInACLocale(t *testing.T) {
	t.Setenv("LC_ALL", "C")
	t.Setenv("LANG", "")
	t.Setenv("LC_CTYPE", "")
	run, _ := privateServer(t, "wörk")
	f := strings.Fields(must(run("-u", "list-panes", "-a", "-F", "#{pane_id} #{session_id}")))
	r := &recordingOps{}
	ops := r.ops()
	ops.Tmux = run
	during := ""
	ops.Client = func(path string, argv, env []string) (int, syscall.Signal, error) {
		r.execArgv = argv
		during = ownStatus(run, f[1])
		return 0, 0, nil
	}
	var errOut bytes.Buffer
	runAttach([]string{f[0]}, &errOut, ops)
	if got := strings.Join(r.execArgv, " "); got != "tmux -u attach-session -t "+f[1] {
		t.Fatalf("client %q (stderr %q)", got, errOut.String())
	}
	if after := ownStatus(run, f[1]); during != "off" || after != "" {
		t.Errorf("status while viewed %q, after %q: want off, then not set", during, after)
	}
}

// privateServer is a private tmux server (its own socket, no config file)
// with one session called name, and its runner.
func privateServer(t *testing.T, name string) (func(...string) (string, error), string) {
	t.Helper()
	tmuxBin, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux is not installed")
	}
	socket := fmt.Sprintf("arbor-attach-test-%d", rand.Intn(1_000_000))
	run := func(args ...string) (string, error) {
		cmd := exec.Command(tmuxBin, append([]string{"-L", socket, "-f", "/dev/null"}, args...)...)
		cmd.Env = envWithoutTmux()
		out, err := cmd.Output()
		return string(out), err
	}
	if _, err := run("-u", "new-session", "-d", "-s", name, "sleep", "600"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { run("kill-server") })
	return run, socket
}

func must(out string, err error) string {
	if err != nil {
		panic(err)
	}
	return strings.TrimSpace(out)
}

// ownStatus is a session's own status option ("" when not set on it).
func ownStatus(run func(...string) (string, error), session string) string {
	return must(run("-u", "show-options", "-q", "-v", "-t", session, "status"))
}

// optionsOf is every option table that matters for a session: its own, its
// window's, and the global session and window ones.
func optionsOf(run func(...string) (string, error), session string) string {
	return must(run("-u", "show-options", "-t", session)) + "\n--\n" + must(run("-u", "show-options", "-w", "-t", session)) + "\n--\n" +
		must(run("-u", "show-options", "-g")) + "\n--\n" + must(run("-u", "show-options", "-gw"))
}

// statusAttach is attach on a private server for viewer pid, whose client
// calls during and then returns. alive is the fake process table (pid to
// start time) both the viewer and the cleanup read.
type statusAttach struct {
	run    func(...string) (string, error)
	socket string
	mu     sync.Mutex
	alive  map[int]int64
}

func (s *statusAttach) ops(pid int, during func()) attachOps {
	s.mu.Lock()
	s.alive[pid] = 1_700_000_000 + int64(pid)
	s.mu.Unlock()
	r := &recordingOps{}
	ops := r.ops()
	ops.Tmux = s.run
	ops.PID = pid
	ops.Starts = func(pids []int) (map[int]int64, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		res := map[int]int64{}
		for _, p := range pids {
			if v, ok := s.alive[p]; ok {
				res[p] = v
			}
		}
		return res, nil
	}
	ops.Parents = func(pids []int) (map[int]int, error) { return tmuxdesk.ParentsOf(context.Background(), pids) }
	ops.Client = func(string, []string, []string) (int, syscall.Signal, error) {
		if during != nil {
			during()
		}
		return 0, 0, nil
	}
	return ops
}

func (s *statusAttach) kill(pid int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.alive, pid)
}

// newStatusAttach is a private server with a session "agent" and its pane and
// id.
func newStatusAttach(t *testing.T) (*statusAttach, string, string) {
	run, socket := privateServer(t, "agent")
	f := strings.Fields(must(run("display-message", "-p", "-t", "=agent:", "#{pane_id} #{session_id}")))
	return &statusAttach{run: run, socket: socket, alive: map[int]int64{}}, f[0], f[1]
}

// here attaches someone at this computer to session id: a real control-mode
// tmux client (no terminal needed) whose parent is this test, not a viewer.
// The returned func detaches it and waits until tmux let it go.
func (s *statusAttach) here(t *testing.T, id string) func() {
	t.Helper()
	tmuxBin, _ := exec.LookPath("tmux")
	cmd := exec.Command(tmuxBin, "-L", s.socket, "-f", "/dev/null", "-C", "attach-session", "-t", id)
	cmd.Env = envWithoutTmux()
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	attached := func() string { return must(s.run("display-message", "-p", "-t", id, "#{session_attached}")) }
	n := attached()
	for i := 0; n == "0"; i++ {
		if i > 200 {
			t.Fatal("the client never attached")
		}
		time.Sleep(10 * time.Millisecond)
		n = attached()
	}
	done := false
	stop := func() {
		if done {
			return
		}
		done = true
		in.Close()
		cmd.Wait()
		for i := 0; attached() == n; i++ {
			if i > 200 {
				t.Fatal("the client never left")
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	t.Cleanup(stop)
	return stop
}

// A viewer that arrives while someone at this computer is on the session
// leaves its bar as it is (their screen wins); after it, everything is as
// before. While nobody is here, it turns the bar off as before.
func TestAttachLeavesTheBarForSomeoneHere(t *testing.T) {
	for _, own := range []string{"", "2"} {
		s, pane, id := newStatusAttach(t)
		if own != "" {
			must(s.run("set-option", "-t", id, "status", own))
		}
		before := optionsOf(s.run, id)
		here := s.here(t, id)
		during, shown := "", ""
		runAttach([]string{pane}, &bytes.Buffer{}, s.ops(100, func() {
			during = ownStatus(s.run, id)
			shown = must(s.run("display-message", "-p", "-t", id, "#{"+tmuxdesk.StatusShownOption+"}"))
		}))
		if during != own || shown != "1" {
			t.Errorf("own %q: someone here, while viewed the status is %q (shown note %q), want %q", own, during, shown, own)
		}
		if after := optionsOf(s.run, id); after != before {
			t.Errorf("own %q: options differ:\nbefore:\n%s\nafter:\n%s", own, before, after)
		}
		here()
	}
}

// While the viewer is attached the session's status is off; after, it is
// exactly as before (not set, or set to its own value), and no other option
// anywhere changed.
func TestAttachTurnsTheBarOffWhileViewedAndPutsItBack(t *testing.T) {
	for _, own := range []string{"", "on", "2"} {
		s, pane, id := newStatusAttach(t)
		if own != "" {
			must(s.run("set-option", "-t", id, "status", own))
		}
		before := optionsOf(s.run, id)
		during := ""
		var errOut bytes.Buffer
		runAttach([]string{pane}, &errOut, s.ops(100, func() { during = ownStatus(s.run, id) }))
		if during != "off" {
			t.Errorf("own %q: status while viewed %q", own, during)
		}
		if after := optionsOf(s.run, id); after != before {
			t.Errorf("own %q: options differ:\nbefore:\n%s\nafter:\n%s", own, before, after)
		}
	}
}

// Two viewers on one session: the bar comes back only when the last one goes,
// in either order, and the second never writes "off" over the note.
func TestAttachTwoViewersInBothOrders(t *testing.T) {
	for _, firstOut := range []bool{true, false} {
		s, pane, id := newStatusAttach(t)
		before := optionsOf(s.run, id)
		release := map[int]chan struct{}{1: make(chan struct{}), 2: make(chan struct{})}
		in := make(chan int, 2)
		var wg sync.WaitGroup
		for _, n := range []int{1, 2} {
			wg.Add(1)
			go func(n int) {
				defer wg.Done()
				var errOut bytes.Buffer
				runAttach([]string{pane}, &errOut, s.ops(100+n, func() { in <- n; <-release[n] }))
			}(n)
			<-in // one at a time in: the second finds the first's note
		}
		if got := must(s.run("display-message", "-p", "-t", id, "#{"+tmuxdesk.StatusPrevOption+"} #{"+tmuxdesk.StatusViewersOption+"}")); got != "- .101-1700000101.102-1700000102" {
			t.Errorf("notes with two viewers: %q", got)
		}
		first, second := 1, 2
		if !firstOut {
			first, second = 2, 1
		}
		close(release[first])
		for i := 0; i < 50 && strings.Count(must(s.run("display-message", "-p", "-t", id, "#{"+tmuxdesk.StatusViewersOption+"}")), ".") != 1; i++ {
			time.Sleep(20 * time.Millisecond)
		}
		if got := ownStatus(s.run, id); got != "off" {
			t.Errorf("one of two gone: status %q, want still off", got)
		}
		close(release[second])
		wg.Wait()
		if after := optionsOf(s.run, id); after != before {
			t.Errorf("options differ:\nbefore:\n%s\nafter:\n%s", before, after)
		}
	}
}

// A viewer that died without putting the bar back (kill -9) does not hold it
// off: the next attach, to any session, puts it back.
func TestAttachHealsABarADeadViewerLeft(t *testing.T) {
	s, pane, id := newStatusAttach(t)
	before := optionsOf(s.run, id)
	must(s.run("new-session", "-d", "-s", "other", "sleep", "600"))
	other := must(s.run("display-message", "-p", "-t", "=other:", "#{pane_id}"))
	// A viewer turned the bar off and died before it could put it back.
	ops := s.ops(100, nil)
	if on, err := attachStatus(ops).StatusOff(id, tmuxdesk.StatusViewer{PID: 100, Start: 1_700_000_100}); !on || err != nil {
		t.Fatalf("StatusOff = %v %v", on, err)
	}
	s.kill(100)
	var errOut bytes.Buffer
	runAttach([]string{other}, &errOut, s.ops(200, func() {
		if got := ownStatus(s.run, id); got != "" {
			t.Errorf("the dead viewer's bar is still %q while another session is viewed", got)
		}
	}))
	if after := optionsOf(s.run, id); after != before {
		t.Errorf("options differ:\nbefore:\n%s\nafter:\n%s", before, after)
	}
	// A live viewer's bar is not put back by another attach.
	release := make(chan struct{})
	in := make(chan struct{})
	done := make(chan struct{})
	go func() {
		runAttach([]string{pane}, &bytes.Buffer{}, s.ops(300, func() { close(in); <-release }))
		close(done)
	}()
	<-in
	runAttach([]string{other}, &errOut, s.ops(400, nil))
	if got := ownStatus(s.run, id); got != "off" {
		t.Errorf("a live viewer's bar was put back by another attach: %q", got)
	}
	close(release)
	<-done
}

// The owner changed the status while it was viewed: theirs stays, only the
// notes go.
func TestAttachLeavesTheOwnersChange(t *testing.T) {
	s, pane, id := newStatusAttach(t)
	before := optionsOf(s.run, id)
	runAttach([]string{pane}, &bytes.Buffer{}, s.ops(100, func() { must(s.run("set-option", "-t", id, "status", "3")) }))
	if got := ownStatus(s.run, id); got != "3" {
		t.Errorf("status %q, want the owner's 3", got)
	}
	must(s.run("set-option", "-u", "-t", id, "status"))
	if after := optionsOf(s.run, id); after != before {
		t.Errorf("notes left behind:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// A session whose status is already off gets nothing set and no note.
func TestAttachAlreadyOffSetsNothing(t *testing.T) {
	s, pane, id := newStatusAttach(t)
	must(s.run("set-option", "-t", id, "status", "off"))
	before := optionsOf(s.run, id)
	during := ""
	runAttach([]string{pane}, &bytes.Buffer{}, s.ops(100, func() { during = optionsOf(s.run, id) }))
	if during != before {
		t.Errorf("options changed while viewed:\nbefore:\n%s\nduring:\n%s", before, during)
	}
}

// A rename while it is viewed: the bar goes back on the same session (by its
// id), and a new session that took the old name is not touched.
func TestAttachPutsTheBarBackThroughARename(t *testing.T) {
	s, pane, id := newStatusAttach(t)
	runAttach([]string{pane}, &bytes.Buffer{}, s.ops(100, func() {
		must(s.run("rename-session", "-t", id, "renamed"))
		must(s.run("new-session", "-d", "-s", "agent", "sleep", "600"))
	}))
	if got := ownStatus(s.run, id); got != "" {
		t.Errorf("the renamed session's status %q", got)
	}
	if got := ownStatus(s.run, "=agent:"); got != "" {
		t.Errorf("the new session called agent: status %q", got)
	}
}

// Arbor's own session is never changed: not when the pane is still in
// Arbor's window because no Arbor answered the put-back, and not when the
// session carries Arbor's mark.
func TestAttachNeverChangesArborsSession(t *testing.T) {
	s, pane, id := newStatusAttach(t)
	must(s.run("set-option", "-p", "-t", pane, "@arbor-origin", "4242|%12|$9|work|@4|0|0|abcd,80x24,0,0,7|main"))
	before := optionsOf(s.run, id)
	during := ""
	ops := s.ops(100, func() { during = optionsOf(s.run, id) })
	newPutBackFake(false).apply(&ops) // no Arbor answers
	ops.Sleep = func(time.Duration) {}
	runAttach([]string{pane}, &bytes.Buffer{}, ops)
	if during != before {
		t.Errorf("Arbor's session changed while viewed:\n%s\n%s", before, during)
	}
	must(s.run("set-option", "-p", "-u", "-t", pane, "@arbor-origin"))
	must(s.run("set-option", "-t", id, "@arbor-desk", "1"))
	before = optionsOf(s.run, id)
	runAttach([]string{pane}, &bytes.Buffer{}, s.ops(101, func() { during = optionsOf(s.run, id) }))
	if during != before {
		t.Errorf("a session with Arbor's mark changed while viewed:\n%s\n%s", before, during)
	}
}

// envWithoutTmux is this process's environment without TMUX and TMUX_PANE, so
// a tmux started from a test inside the owner's tmux talks only to its own -L
// server. (Even an empty TMUX makes tmux assume a UTF-8 terminal, which would
// hide the C locale the tests want.)
func envWithoutTmux() []string {
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "TMUX=") && !strings.HasPrefix(kv, "TMUX_PANE=") {
			env = append(env, kv)
		}
	}
	return env
}

// TestAttachLive opens agents the way a laptop does, with real clients: the
// "far side" is a private tmux server (its own TMUX_TMPDIR, no config file),
// and each viewer is a pane of a second private server (-L, same folder) that
// runs a freshly built `arbor attach`, as ssh -t would. Nothing here reaches
// the owner's tmux: both servers are private and killed at the end.
//
//	ARBOR_LIVE_TMUX=1 go test ./cmd/arbor -run TestAttachLive -count=3 -v
func TestAttachLive(t *testing.T) {
	if os.Getenv("ARBOR_LIVE_TMUX") != "1" {
		t.Skip("set ARBOR_LIVE_TMUX=1 to drive real tmux clients")
	}
	realTmux, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux is not installed")
	}
	sockDir, err := os.MkdirTemp("/tmp", "arba")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(sockDir) })
	home, bin := t.TempDir(), t.TempDir()
	arbor := filepath.Join(bin, "arbor")
	if out, err := exec.Command("go", "build", "-o", arbor, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	path := filepath.Dir(realTmux) + ":/usr/bin:/bin:/usr/sbin:/sbin"
	farEnv := []string{"PATH=" + path, "HOME=" + home, "TMUX_TMPDIR=" + sockDir}
	tmuxIn := func(env, pre []string) func(args ...string) (string, error) {
		return func(args ...string) (string, error) {
			cmd := exec.Command(realTmux, append(append([]string{}, pre...), args...)...)
			cmd.Env = env
			out, err := cmd.CombinedOutput()
			return string(out), err
		}
	}
	farRun := tmuxIn(farEnv, []string{"-u"})
	nearSock := fmt.Sprintf("arbor-attach-near-%d", rand.Intn(1_000_000))
	nearRun := tmuxIn(append(envWithoutTmux(), "TMUX_TMPDIR="+sockDir), []string{"-u", "-L", nearSock, "-f", "/dev/null"})
	fatalOn := func(run func(...string) (string, error)) func(args ...string) string {
		return func(args ...string) string {
			t.Helper()
			out, err := run(args...)
			if err != nil {
				t.Fatalf("tmux %v: %v %s", args, err, out)
			}
			return strings.TrimRight(out, "\n")
		}
	}
	far, near := fatalOn(farRun), fatalOn(nearRun)
	t.Cleanup(func() {
		nearRun("kill-server")
		farRun("kill-server")
	})
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(50 * time.Millisecond) {
			if time.Now().After(deadline) {
				out, _ := nearRun("list-panes", "-a", "-F", "#{session_name}")
				var screens []string
				for _, s := range strings.Fields(out) {
					sc, _ := nearRun("capture-pane", "-p", "-t", "="+s+":")
					screens = append(screens, s+":\n"+strings.TrimSpace(sc))
				}
				fs, _ := farRun("list-sessions", "-F", "#{session_name} #{session_id} [#{status}] [#{"+tmuxdesk.StatusPrevOption+"}] [#{"+tmuxdesk.StatusViewersOption+"}]")
				t.Fatalf("timed out waiting for %s\nfar sessions:\n%s\nviewers' screens:\n%s", what, fs, strings.Join(screens, "\n"))
			}
		}
	}
	nearUp := func() {
		near("new-session", "-d", "-s", "keeper", "sleep 600")
		near("set-option", "-g", "remain-on-exit", "on") // a client that fails says why on its screen
	}
	nearUp()
	screen := func(view string) string { return near("capture-pane", "-p", "-t", "="+view+":") }

	// The far side: the agent in a session with a status line of its own
	// (SR-MARK on the right, a global of this private server), an unrelated
	// session "other", and options of the agent's own.
	far("-f", "/dev/null", "new-session", "-d", "-s", "agent", "-x", "100", "-y", "30", "printf 'AGENT-READY\\n'; exec sleep 600")
	far("new-session", "-d", "-s", "other", "printf 'OTHER-READY\\n'; exec sleep 600")
	far("set-option", "-g", "status-right", "SR-MARK")
	far("set-option", "-t", "=agent:", "status-left", "[AGENT-SL] ")
	far("set-option", "-t", "=agent:", "@arbor-project", "p1")
	f := strings.Fields(far("display-message", "-p", "-t", "=agent:", "#{pane_id} #{session_id}"))
	pane, id := f[0], f[1]
	otherID := far("display-message", "-p", "-t", "=other:", "#{session_id}")
	snapshot := func(session string) string { return optionsOf(farRun, session) }
	before, beforeOther := snapshot(id), snapshot(otherID)
	unchanged := func(how string) {
		t.Helper()
		waitFor("the bar back after "+how, func() bool { return snapshot(id) == before })
		if got := snapshot(otherID); got != beforeOther {
			t.Errorf("after %s the unrelated session changed:\n%s\n%s", how, beforeOther, got)
		}
	}
	q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
	clientEnv := "env -i PATH=" + q(path) + " HOME=" + q(home) + " TERM=xterm-256color TMUX_TMPDIR=" + q(sockDir) + " LANG=C "
	clientsOf := func(session string) []string {
		var pids []string
		for _, line := range strings.Split(far("list-clients", "-F", "#{client_pid} #{session_id}"), "\n") {
			if p, s, _ := strings.Cut(line, " "); s == session {
				pids = append(pids, p)
			}
		}
		return pids
	}
	parentOf := func(pid string) int {
		out, _ := exec.Command("ps", "-o", "ppid=", "-p", pid).Output()
		n, _ := strconv.Atoi(strings.TrimSpace(string(out)))
		return n
	}
	// open starts a viewer in the near pane view and waits for its client on
	// the far side; it returns the client's pid and attach's.
	open := func(view, target, session string) (client string, attach int) {
		t.Helper()
		n := len(clientsOf(session))
		near("new-session", "-d", "-s", view, "-x", "100", "-y", "30", clientEnv+q(arbor)+" --config-dir "+q(home)+" attach "+target)
		waitFor("the viewer "+view+" attached", func() bool { return len(clientsOf(session)) == n+1 && strings.Contains(screen(view), "READY") })
		cs := clientsOf(session)
		client = cs[len(cs)-1]
		return client, parentOf(client)
	}
	gone := func(pid int) bool { return syscall.Kill(pid, 0) == syscall.ESRCH }

	// A plain attach draws the far status line: the check below can see one.
	near("new-session", "-d", "-s", "control", "-x", "100", "-y", "30", clientEnv+q(realTmux)+" attach-session -t "+q(id))
	waitFor("the plain attach to draw the status line", func() bool { return strings.Contains(screen("control"), "SR-MARK") })
	near("kill-session", "-t", "=control")
	waitFor("the plain client to go", func() bool { return len(clientsOf(id)) == 0 })

	// 1. The viewer: no status line at all; the session's own status is off
	// while it looks, and nothing else changed.
	_, a := open("v1", pane, id)
	s := screen("v1")
	t.Logf("the viewer's screen:\n%s", s)
	if strings.Contains(s, "SR-MARK") || strings.Contains(s, "[AGENT-SL]") {
		t.Errorf("the viewer draws a status line:\n%s", s)
	}
	if got := ownStatus(farRun, id); got != "off" {
		t.Errorf("status while viewed %q", got)
	}
	if got := far("display-message", "-p", "-t", id, "#{"+tmuxdesk.StatusPrevOption+"} #{"+tmuxdesk.StatusViewersOption+"}"); !strings.HasPrefix(got, "- ."+strconv.Itoa(a)+"-") {
		t.Errorf("notes %q, want the unset status and attach %d", got, a)
	}
	// Each way a viewer ends puts the bar back as it was.
	near("kill-session", "-t", "=v1") // the laptop closed the pane
	unchanged("its pane closed")

	client, _ := open("v2", pane, id)
	far("detach-client", "-t", far("list-clients", "-F", "#{client_name}"))
	unchanged("its client detached")
	_ = client

	client, _ = open("v3", pane, id)
	n, _ := strconv.Atoi(client)
	syscall.Kill(n, syscall.SIGKILL)
	unchanged("its client killed")

	_, a = open("v4", pane, id)
	syscall.Kill(a, syscall.SIGHUP)
	unchanged("attach sent a hangup")
	waitFor("attach to end", func() bool { return gone(a) })

	_, _ = open("v5", pane, id)
	nearRun("kill-server")
	unchanged("the whole near tmux server gone")
	nearUp()

	// 2. attach killed outright: the bar stays off (no one put it back), and
	// the next attach, to another session, puts it back.
	client, a = open("v6", pane, id)
	syscall.Kill(a, syscall.SIGKILL)
	waitFor("attach to die", func() bool { return gone(a) })
	if got := ownStatus(farRun, id); got != "off" {
		t.Fatalf("status after attach was killed %q, want still off", got)
	}
	otherPane := far("display-message", "-p", "-t", "=other:", "#{pane_id}")
	far("set-option", "-t", otherID, "status", "on") // so other's own options are as before after its viewer
	beforeOther = snapshot(otherID)
	open("v7", otherPane, otherID)
	waitFor("the next attach to heal the agent's bar", func() bool { return snapshot(id) == before })
	near("kill-session", "-t", "=v7")
	near("kill-session", "-t", "=v6")
	waitFor("the orphaned client to go", func() bool { return len(clientsOf(id)) == 0 })
	waitFor("other's bar back", func() bool { return snapshot(otherID) == beforeOther })

	// ...and separately, Arbor's poll puts it back: the same list-sessions it
	// makes every poll says which session carries the note
	// (agentsview/agents_desk.go askTmux).
	_, a = open("v8", pane, id)
	syscall.Kill(a, syscall.SIGKILL)
	waitFor("attach to die", func() bool { return gone(a) })
	t.Setenv("TMUX_TMPDIR", sockDir)
	d := tmuxdesk.New()
	d.TmuxBin, d.Socket = realTmux, "default"
	ctx := context.Background()
	_, _, noted, err := d.ServerStartNotes(ctx)
	if err != nil || strings.Join(noted, " ") != id {
		t.Fatalf("the poll's list says %q %v, want %s", noted, err, id)
	}
	d.HealStatus(ctx, noted)
	unchanged("Arbor's poll healed it")
	near("kill-session", "-t", "=v8")
	waitFor("the orphaned client to go", func() bool { return len(clientsOf(id)) == 0 })

	// 3. The viewer's client suspended with the far prefix and Ctrl-z: the
	// server survives, the bar stays off while it is stopped, and comes back
	// once the viewer ends.
	// (The client may not stop itself: in a process group with no parent
	// outside it, as under sshd, the system drops its SIGTSTP. tmux marks it
	// suspended either way, which is what crashed tmux 3.6b before.)
	client, _ = open("v9", pane, id)
	near("send-keys", "-t", "=v9:", "C-b")
	near("send-keys", "-t", "=v9:", "C-z")
	waitFor("tmux to mark the client suspended", func() bool {
		return strings.Contains(far("list-clients", "-F", "#{client_flags}"), "suspended")
	})
	time.Sleep(300 * time.Millisecond)
	if got := far("list-sessions", "-F", "#{session_name}"); got != "agent\nother" {
		t.Errorf("sessions while the client is suspended: %q", got)
	}
	if got := ownStatus(farRun, id); got != "off" {
		t.Errorf("status while suspended %q", got)
	}
	n, _ = strconv.Atoi(client)
	syscall.Kill(n, syscall.SIGCONT)
	waitFor("the client to wake up", func() bool {
		return !strings.Contains(far("list-clients", "-F", "#{client_flags}"), "suspended") && strings.Contains(screen("v9"), "AGENT-READY")
	})
	if got := ownStatus(farRun, id); got != "off" {
		t.Errorf("status after the resume %q", got)
	}
	near("kill-session", "-t", "=v9")
	unchanged("a suspended and resumed viewer ended")

	// 3b. attach run by hand from a shell with job control: the far prefix and
	// Ctrl-z stop the client, attach stops with it and the shell has the
	// terminal back, as with a plain tmux client; fg brings the viewer back.
	// The bar stays off throughout, and is back when it ends.
	near("new-session", "-d", "-s", "sh", "-x", "100", "-y", "30",
		"env -i PATH="+q(path)+" HOME="+q(home)+" TERM=xterm-256color TMUX_TMPDIR="+q(sockDir)+" LANG=C PS1='SH-PROMPT> ' /bin/bash --noprofile --norc -i")
	waitFor("the shell", func() bool { return strings.Contains(screen("sh"), "SH-PROMPT>") })
	near("send-keys", "-t", "=sh:", "-l", q(arbor)+" --config-dir "+q(home)+" attach "+pane)
	near("send-keys", "-t", "=sh:", "Enter")
	waitFor("the viewer from the shell", func() bool { return len(clientsOf(id)) == 1 && strings.Contains(screen("sh"), "AGENT-READY") })
	client = clientsOf(id)[0]
	a = parentOf(client)
	stat := func(pid string) string {
		out, _ := exec.Command("ps", "-o", "stat=", "-p", pid).Output()
		return strings.TrimSpace(string(out))
	}
	near("send-keys", "-t", "=sh:", "C-b")
	near("send-keys", "-t", "=sh:", "C-z")
	waitFor("the shell's prompt back, attach stopped", func() bool {
		s := screen("sh")
		return strings.Contains(s, "Stopped") && strings.HasSuffix(strings.TrimSpace(s), "SH-PROMPT>") &&
			strings.HasPrefix(stat(strconv.Itoa(a)), "T") && strings.HasPrefix(stat(client), "T")
	})
	if got := ownStatus(farRun, id); got != "off" {
		t.Errorf("status while attach is stopped %q", got)
	}
	if got := far("list-sessions", "-F", "#{session_name}"); got != "agent\nother" {
		t.Errorf("sessions while stopped: %q", got)
	}
	near("send-keys", "-t", "=sh:", "fg", "Enter")
	waitFor("the viewer back after fg", func() bool {
		return !strings.HasPrefix(stat(strconv.Itoa(a)), "T") && !strings.HasPrefix(stat(client), "T") &&
			!strings.Contains(far("list-clients", "-F", "#{client_flags}"), "suspended") && strings.Contains(screen("sh"), "AGENT-READY")
	})
	if got := ownStatus(farRun, id); got != "off" {
		t.Errorf("status after fg %q", got)
	}
	far("detach-client", "-t", far("list-clients", "-F", "#{client_name}"))
	unchanged("a viewer from a shell, stopped and continued, detached")
	waitFor("attach to end and the shell's prompt", func() bool {
		return gone(a) && strings.HasSuffix(strings.TrimSpace(screen("sh")), "SH-PROMPT>")
	})
	near("kill-session", "-t", "=sh")

	// 4. Two viewers, in both closing orders.
	for _, firstOut := range []string{"w1", "w2"} {
		open("w1", pane, id)
		open("w2", pane, id)
		near("kill-session", "-t", "="+firstOut)
		time.Sleep(500 * time.Millisecond)
		if got := ownStatus(farRun, id); got != "off" {
			t.Errorf("%s gone, the other still viewing: status %q", firstOut, got)
		}
		last := "w2"
		if firstOut == "w2" {
			last = "w1"
		}
		near("kill-session", "-t", "="+last)
		unchanged("both viewers gone, " + firstOut + " first")
	}

	// 4b. Someone at this computer on the viewed session: a real second
	// client (a plain tmux attach, not a viewer's). Arbor's poll (the same
	// list-sessions and heal as askTmux) shows the bar while they are there,
	// exactly as it was before viewing, and hides it again when they go.
	poll := func() {
		t.Helper()
		_, _, noted, err := d.ServerStartNotes(ctx)
		if err != nil {
			t.Fatalf("the poll's list: %v", err)
		}
		d.HealStatus(ctx, noted)
	}
	shownNote := func(session string) string {
		return far("display-message", "-p", "-t", session, "#{"+tmuxdesk.StatusShownOption+"}")
	}
	hidden := func(what, session, view string) {
		t.Helper()
		waitFor(what+": the bar hidden", func() bool {
			poll()
			return ownStatus(farRun, session) == "off" && shownNote(session) == "" && !strings.Contains(screen(view), "SR-MARK")
		})
	}
	shown := func(what, session, view, local string) {
		t.Helper()
		waitFor(what+": the bar shown", func() bool {
			poll()
			return ownStatus(farRun, session) == "" && shownNote(session) == "1" &&
				(local == "" || strings.Contains(screen(local), "SR-MARK"))
		})
	}
	// localOpen attaches someone at this computer to session (in the near
	// pane view, a plain tmux client) and returns its pid.
	localOpen := func(view, session string) string {
		t.Helper()
		had := clientsOf(session)
		near("new-session", "-d", "-s", view, "-x", "100", "-y", "30", clientEnv+q(realTmux)+" attach-session -t "+q(session))
		var pid string
		waitFor("someone here on "+session, func() bool {
			for _, p := range clientsOf(session) {
				if !slices.Contains(had, p) {
					pid = p
				}
			}
			return pid != "" && strings.Contains(screen(view), "READY")
		})
		return pid
	}
	clientName := func(pid string) string {
		for _, line := range strings.Split(far("list-clients", "-F", "#{client_pid} #{client_name}"), "\n") {
			if p, name, _ := strings.Cut(line, " "); p == pid {
				return name
			}
		}
		t.Fatalf("no client %s", pid)
		return ""
	}
	open("v10", pane, id)
	hidden("a viewer alone", id, "v10")
	localOpen("h1", id)
	shown("someone here", id, "v10", "h1")
	near("kill-session", "-t", "=h1")
	hidden("they left", id, "v10")
	// A client that got there with switch-client counts the same.
	sw := localOpen("h2", otherID)
	poll()
	if got := ownStatus(farRun, id); got != "off" {
		t.Errorf("someone on another session showed the agent's bar: %q", got)
	}
	far("switch-client", "-c", clientName(sw), "-t", id)
	shown("someone switched to it", id, "v10", "h2")
	far("switch-client", "-c", clientName(sw), "-t", otherID)
	hidden("they switched away", id, "v10")
	near("kill-session", "-t", "=h2")
	// Someone here suspends their client (the prefix and Ctrl-z): tmux does
	// not count a suspended client as attached, and neither does Arbor, so the
	// bar is hidden while it is suspended and back once it runs again. The
	// server survives it.
	sus := localOpen("h3", id)
	shown("someone here again", id, "v10", "h3")
	near("send-keys", "-t", "=h3:", "C-b")
	near("send-keys", "-t", "=h3:", "C-z")
	waitFor("tmux to mark their client suspended", func() bool {
		return strings.Contains(far("list-clients", "-F", "#{client_pid} #{client_flags}"), sus+" ") &&
			strings.Contains(far("list-clients", "-F", "#{client_pid} #{client_flags}"), "suspended")
	})
	if got := far("display-message", "-p", "-t", id, "#{session_attached}"); got != "1" {
		t.Errorf("tmux counts %s clients attached with one of two suspended, want 1", got)
	}
	hidden("their client suspended", id, "v10")
	if got := far("list-sessions", "-F", "#{session_name}"); got != "agent\nother" {
		t.Errorf("sessions while their client is suspended: %q", got)
	}
	n, _ = strconv.Atoi(sus)
	syscall.Kill(n, syscall.SIGCONT)
	waitFor("their client to wake up", func() bool {
		return !strings.Contains(far("list-clients", "-F", "#{client_flags}"), "suspended")
	})
	shown("their client woke up", id, "v10", "h3")
	// The last viewer goes while the bar is shown: everything as before.
	near("kill-session", "-t", "=v10")
	unchanged("the last viewer left while the bar was shown")
	near("kill-session", "-t", "=h3")
	waitFor("their client to go", func() bool { return len(clientsOf(id)) == 0 })

	// 5. Arbor's own session (it carries @arbor-desk) is never changed.
	far("new-session", "-d", "-s", "arbor", "printf 'ARBOR-READY\\n'; exec sleep 600")
	arborID := far("display-message", "-p", "-t", "=arbor:", "#{session_id}")
	far("set-option", "-t", arborID, "@arbor-desk", "1")
	beforeArbor := snapshot(arborID)
	open("x1", far("display-message", "-p", "-t", "=arbor:", "#{pane_id}"), arborID)
	if got := snapshot(arborID); got != beforeArbor {
		t.Errorf("Arbor's session changed while viewed:\n%s\n%s", beforeArbor, got)
	}
	near("kill-session", "-t", "=x1")
	waitFor("the viewer of Arbor's session to go", func() bool { return len(clientsOf(arborID)) == 0 })
	if got := snapshot(arborID); got != beforeArbor {
		t.Errorf("Arbor's session changed:\n%s\n%s", beforeArbor, got)
	}
	far("kill-session", "-t", arborID)

	// 6. The agent's pane ends while viewed, its window the last in its
	// session: on its own, stopped by Arbor, killed by the owner (the pane,
	// or the whole session). The server and the unrelated session stay,
	// nothing is left, and the viewer shows nothing but tmux's own end.
	type ending struct {
		how string
		end func(pane string, pid int)
	}
	for _, e := range []ending{
		{"its program ends", func(_ string, pid int) { syscall.Kill(pid, syscall.SIGTERM) }},
		{"Arbor stops it", func(pane string, pid int) {
			if got, err := d.StopStarted(ctx, "solo", pane, pid); err != nil || got != tmuxdesk.Stopped {
				t.Errorf("StopStarted = %v %v", got, err)
			}
		}},
		{"the owner kills its pane", func(pane string, _ int) { far("kill-pane", "-t", pane) }},
		{"the owner kills its session", func(string, int) { far("kill-session", "-t", "=solo") }},
	} {
		far("new-session", "-d", "-s", "solo", "printf 'SOLO-READY\\n'; exec sleep 600")
		g := strings.Fields(far("list-panes", "-t", "=solo:", "-F", "#{pane_id} #{pane_pid} #{session_id}"))
		pid, _ := strconv.Atoi(g[1])
		view := "s-" + strings.ReplaceAll(e.how, " ", "-")
		_, a := open(view, g[0], g[2])
		e.end(g[0], pid)
		waitFor("attach to end after "+e.how, func() bool { return gone(a) })
		if got := far("list-sessions", "-F", "#{session_name} #{"+tmuxdesk.StatusPrevOption+"}#{"+tmuxdesk.StatusViewersOption+"}"); got != "agent \nother " {
			t.Errorf("after %s the server has %q, want agent and other, no notes", e.how, got)
		}
		if s := screen(view); strings.Contains(s, "arbor attach") {
			t.Errorf("after %s the viewer says:\n%s", e.how, s)
		}
		near("kill-session", "-t", "="+view)
	}
	// 7. While the bar is shown for someone here: the viewed session is
	// killed, or its agent's pane ends. The server and the unrelated session
	// stay, attach ends, and nothing is left behind.
	for _, e := range []ending{
		{"its program ends", func(_ string, pid int) { syscall.Kill(pid, syscall.SIGTERM) }},
		{"the owner kills its session", func(string, int) { far("kill-session", "-t", "=solo") }},
	} {
		far("new-session", "-d", "-s", "solo", "printf 'SOLO-READY\\n'; exec sleep 600")
		g := strings.Fields(far("list-panes", "-t", "=solo:", "-F", "#{pane_id} #{pane_pid} #{session_id}"))
		pid, _ := strconv.Atoi(g[1])
		view := "t-" + strings.ReplaceAll(e.how, " ", "-")
		_, a := open(view, g[0], g[2])
		localOpen(view+"-here", g[2])
		shown("someone here on solo", g[2], view, view+"-here")
		e.end(g[0], pid)
		waitFor("attach to end after "+e.how+" while shown", func() bool { return gone(a) })
		if got := far("list-sessions", "-F", "#{session_name} #{"+tmuxdesk.StatusPrevOption+"}#{"+tmuxdesk.StatusViewersOption+"}#{"+tmuxdesk.StatusShownOption+"}"); got != "agent \nother " {
			t.Errorf("after %s while shown the server has %q, want agent and other, no notes", e.how, got)
		}
		if s := screen(view); strings.Contains(s, "arbor attach") {
			t.Errorf("after %s while shown the viewer says:\n%s", e.how, s)
		}
		near("kill-session", "-t", "="+view)
		near("kill-session", "-t", "="+view+"-here")
	}
	unchanged("all of it")
}

// waitClient follows the client's stops: each time the client stops itself,
// it calls stopSelf and then cont, in that order, and it ends with the
// client's exit status or signal. That stopSelf returns only once attach has
// really been stopped and continued (so cont never reaches the client before
// attach stopped) is TestStopAndResumeWaitsForTheWake, and on a real system
// TestAttachLive's step 3b (run under Linux too).
func TestWaitClientFollowsTheClientsStops(t *testing.T) {
	const (
		stopped = syscall.WaitStatus(0x7f | int(syscall.SIGTSTP)<<8)
		exited3 = syscall.WaitStatus(3 << 8)
		killed  = syscall.WaitStatus(syscall.SIGHUP)
	)
	if !stopped.Stopped() || !exited3.Exited() || !killed.Signaled() {
		t.Fatal("the wait statuses are not built the way this system reads them")
	}
	for _, c := range []struct {
		seq       []syscall.WaitStatus
		code      int
		sig       syscall.Signal
		stopsSeen string
	}{
		{[]syscall.WaitStatus{exited3}, 3, 0, ""},
		{[]syscall.WaitStatus{stopped, exited3}, 3, 0, "stop cont "},
		{[]syscall.WaitStatus{stopped, stopped, killed}, 0, syscall.SIGHUP, "stop cont stop cont "},
	} {
		i := 0
		var seen strings.Builder
		code, sig, err := waitClient(
			func() (syscall.WaitStatus, error) { i++; return c.seq[i-1], nil },
			func() { seen.WriteString("stop ") },
			func() { seen.WriteString("cont ") },
		)
		if err != nil || code != c.code || sig != c.sig || seen.String() != c.stopsSeen || i != len(c.seq) {
			t.Errorf("%v: code %d sig %v err %v, did %q after %d waits", c.seq, code, sig, err, seen.String(), i)
		}
	}
	if code, _, err := waitClient(func() (syscall.WaitStatus, error) { return 0, syscall.ECHILD }, func() {}, func() {}); err == nil || code != 1 {
		t.Errorf("a failed wait: %d %v", code, err)
	}
}

// stopAndResume returns only once attach was woken (the SIGCONT after its
// stop), never as soon as the stop is sent; an old wake from before is not
// taken for this one; and when no stop comes at all (no shell controls the
// process group, as under sshd) it gives up after the grace instead of
// hanging.
func TestStopAndResumeWaitsForTheWake(t *testing.T) {
	wake := make(chan os.Signal, 1)
	wake <- syscall.SIGCONT // from an earlier stop
	var woke time.Time
	start := time.Now()
	ok := stopAndResume(func() {
		go func() { time.Sleep(100 * time.Millisecond); woke = time.Now(); wake <- syscall.SIGCONT }()
	}, wake, 10*time.Second)
	if !ok || woke.IsZero() || time.Since(start) < 100*time.Millisecond {
		t.Errorf("returned %v after %v, before the wake (woke %v)", ok, time.Since(start), woke)
	}
	start = time.Now()
	if ok := stopAndResume(func() {}, wake, 200*time.Millisecond); ok || time.Since(start) < 200*time.Millisecond || time.Since(start) > 5*time.Second {
		t.Errorf("no stop came: returned %v after %v, want false after the grace", ok, time.Since(start))
	}
}
