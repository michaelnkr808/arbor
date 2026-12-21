package setupscan

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// The pending moves: what setup writes, what "arbor setup" again and
// --undo do with them, and how a running Arbor window carries them out
// (Mover). Processes, cards and transcripts are the fake world of
// scan_test.go; the start is a fake that only counts.

const conv = "0a4b2298-7890-4313"

// moveWorld is a home with one repository that is an Arbor project and a
// claude session in it, in a terminal tab, started with a model, a
// permission mode and a name, which setup was told to move in.
type moveWorld struct {
	*world
	repo    string
	project workspace.Project
	clock   time.Time

	mu       sync.Mutex
	launches []MoveLaunch
	startErr error
	during   func() // runs inside the fake start (two windows at once)
}

const self = 1000 // the Arbor window's own process

func newMoveWorld(t *testing.T) *moveWorld {
	w := newWorld(t)
	mw := &moveWorld{world: w, clock: now}
	mw.repo = w.repo("code/shop")
	mw.project = w.project(mw.repo)
	w.procs = []Proc{
		{PID: self, PPID: 1, TTY: "ttys000", Start: startA, Command: "arbor"},
		{PID: 90, PPID: 1, TTY: "ttys001", Start: startA, Command: "-zsh"},
		{PID: 100, PPID: 90, TTY: "ttys001", Start: startA, Command: "claude --model opus --permission-mode plan --name worker"},
	}
	w.argv[100] = []string{"claude", "--model", "opus", "--permission-mode", "plan", "--name", "worker"}
	w.card(100, conv, mw.repo, startA, "")
	w.transcript(mw.slug(), conv, mw.repo, now.Add(-time.Minute))
	return mw
}

// slug is the name of the folder Claude Code keeps the repository's
// conversations in.
func (mw *moveWorld) slug() string { return filepath.Base(conversationDir(mw.claude, mw.repo)) }

// convPath is a conversation's transcript among the repository's.
func (mw *moveWorld) convPath(id string) string {
	return filepath.Join(conversationDir(mw.claude, mw.repo), id+".jsonl")
}

// sysNow is the world's System on the test's clock.
func (mw *moveWorld) sysNow() System {
	sys := mw.sys()
	sys.Now = func() time.Time { return mw.clock }
	return sys
}

// ask runs setup on the world: scan, tick the session, y.
func (mw *moveWorld) ask() Result {
	mw.t.Helper()
	r := Scan(mw.sysNow())
	s, ok := sessionOf(r, 100)
	if !ok || s.Action != MoveWhenQuit {
		mw.t.Fatalf("session 100 = %+v (found %v), want one to move", s, ok)
	}
	res, err := ApplyChoice(workspace.Open(mw.arbor), mw.sysNow(), Choice{Move: []Session{s}})
	if err != nil {
		mw.t.Fatal(err)
	}
	return res
}

func (mw *moveWorld) mover() *Mover {
	return &Mover{Sys: mw.sysNow(), WS: workspace.Open(mw.arbor), Self: self,
		Start: func(ctx context.Context, l MoveLaunch) (MoveRunning, error) {
			if mw.during != nil {
				mw.during()
			}
			mw.mu.Lock()
			defer mw.mu.Unlock()
			mw.launches = append(mw.launches, l)
			return MoveRunning{Session: l.Name, Pane: "%9", PID: 4242}, mw.startErr
		}}
}

func (mw *moveWorld) started() int {
	mw.mu.Lock()
	defer mw.mu.Unlock()
	return len(mw.launches)
}

// end ends the session's process: it leaves the table and its card goes.
func (mw *moveWorld) end(pid int) {
	var keep []Proc
	for _, p := range mw.procs {
		if p.PID != pid {
			keep = append(keep, p)
		}
	}
	mw.procs = keep
	_ = os.Remove(filepath.Join(mw.claude, "sessions", itoa(pid)+".json"))
}

// grow appends a line to the conversation's transcript.
func (mw *moveWorld) grow() {
	mw.t.Helper()
	path := mw.convPath(conv)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		mw.t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString("{\"type\":\"user\"}\n"); err != nil {
		mw.t.Fatal(err)
	}
}

func (mw *moveWorld) moves() []Move {
	mw.t.Helper()
	m, err := LoadMoves(mw.arbor)
	if err != nil {
		mw.t.Fatal(err)
	}
	return m
}

// carryOut ends the session and runs passes until the move has had its
// chance: the first look after the end notes it, a later one past the
// settle starts it.
func (mw *moveWorld) carryOut(mv *Mover) []MoveOutcome {
	mw.end(100)
	out := mv.Pass(context.Background())
	mw.clock = mw.clock.Add(DefaultSettle + time.Second)
	return append(out, mv.Pass(context.Background())...)
}

// TestSetupWritesAPendingMove: y on a session elsewhere writes exactly one
// pending move, with what it carries over, and nothing outside Arbor's home.
func TestSetupWritesAPendingMove(t *testing.T) {
	mw := newMoveWorld(t)
	homeBefore := Snapshot(t, mw.home)
	res := mw.ask()
	sameSnapshot(t, "a move", homeBefore, Snapshot(t, mw.home))
	if len(res.Moving) != 1 || res.Moving[0].Project.ID != mw.project.ID {
		t.Fatalf("result = %+v", res)
	}
	moves := mw.moves()
	if len(moves) != 1 {
		t.Fatalf("moves = %+v", moves)
	}
	m := moves[0]
	if m.SessionID != conv || m.PID != 100 || m.Start != startA || m.Cwd != mw.repo || !m.Asked.Equal(now) || m.Starting != nil {
		t.Errorf("move = %+v", m)
	}
	if c := m.Carry; !c.Read || c.Model != "opus" || !c.ModelKnown || c.Permission != "plan" || !c.PermissionKnown || c.Name != "worker" {
		t.Errorf("carry = %+v", c)
	}
	if m.Watch.AliveSize == 0 || !m.Watch.AliveAt.Equal(now) {
		t.Errorf("watch = %+v, want the transcript's size at the ask", m.Watch)
	}
	info, err := os.Stat(MovesPath(mw.arbor))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("pending-moves.json: %v %v, want mode 0600", info, err)
	}
	var b strings.Builder
	WriteApplied(&b, res, mw.home, mw.arbor)
	for _, want := range []string{"waiting  \"worker\" in ~/code/shop, running in a terminal tab: moves in when you quit it, into project shop",
		"carries over: model opus, plan mode (proposes changes, makes none), its name \"worker\"",
		"Setup never stops a session or types into it."} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("the result lacks %q:\n%s", want, b.String())
		}
	}
}

// TestSessionsArborCannotIdentify: no conversation, no start time or a
// folder that is gone: listed as "can't be moved: why", never numbered.
func TestSessionsArborCannotIdentify(t *testing.T) {
	w := newWorld(t)
	repo := w.repo("code/shop")
	gone := filepath.Join(w.home, "code", "gone")
	w.procs = []Proc{
		{PID: 90, PPID: 1, TTY: "ttys001", Start: startA, Command: "-zsh"},
		{PID: 100, PPID: 90, TTY: "ttys001", Start: startA, Command: "claude"},        // no conversation
		{PID: 101, PPID: 90, TTY: "ttys002", Start: "", Command: "claude"},            // no start time
		{PID: 102, PPID: 90, TTY: "ttys003", Start: startA, Command: "claude -r abc"}, // its folder is gone
	}
	w.argv[100], w.argv[101], w.argv[102] = []string{"claude"}, []string{"claude"}, []string{"claude", "-r", "abc"}
	w.cwd[100], w.cwd[101], w.cwd[102] = repo, repo, gone
	w.card(101, "conv-101", repo, "", "")
	r := Scan(w.sys())
	for pid, want := range map[int]string{100: "which conversation", 101: "when its process started", 102: "is gone"} {
		s, ok := sessionOf(r, pid)
		if !ok || s.Action != CannotMove || !strings.Contains(s.Why, want) || Tickable(s) {
			t.Errorf("pid %d = %+v (found %v), want CannotMove: %s", pid, s, ok, want)
		}
	}
	for _, it := range Items(r) {
		if it.Kind == ItemSession {
			t.Errorf("a session Arbor can't identify got a numbered line: %+v", it.Session)
		}
	}
	var b strings.Builder
	Write(&b, r, w.home, now, WriteOptions{Asking: true})
	if !strings.Contains(b.String(), "can't be moved: Arbor can't tell which conversation it is") || strings.Contains(b.String(), "[ ] ~/code/shop, running") {
		t.Errorf("checklist:\n%s", b.String())
	}
	// ApplyChoice refuses one even when handed it.
	s, _ := sessionOf(r, 100)
	s.Action = MoveWhenQuit
	res, err := ApplyChoice(workspace.Open(w.arbor), w.sys(), Choice{Move: []Session{s}})
	if err != nil || len(res.SessionFailed) != 1 || len(res.Moving) != 0 {
		t.Errorf("apply of an unidentified session: %+v %v", res, err)
	}
	if moves, _ := LoadMoves(w.arbor); len(moves) != 0 {
		t.Errorf("a move was written: %+v", moves)
	}
}

// TestChooseSessionsAndPending: sessions are numbered after the folders,
// unticked; a pending move is ticked, and unticking it cancels it.
func TestChooseSessionsAndPending(t *testing.T) {
	mw := newMoveWorld(t)
	r := Scan(mw.sysNow())
	items := Items(r)
	if len(items) != 1 || items[0].Kind != ItemSession || items[0].Tick {
		t.Fatalf("items = %+v", items)
	}
	var out strings.Builder
	c, ok := ChooseAll(bufio.NewReader(strings.NewReader("1\ny\n")), &out, items, mw.home)
	if !ok || len(c.Move) != 1 || c.Move[0].PID != 100 || len(c.Adopt)+len(c.Folders)+len(c.Cancel) != 0 {
		t.Fatalf("choice = %+v:\n%s", c, out.String())
	}
	if !strings.Contains(out.String(), " 1 [x] \"worker\" in ~/code/shop, running in a terminal tab: moves in when you quit it") || !strings.Contains(out.String(), "Now y brings in 1 session.") {
		t.Errorf("the question:\n%s", out.String())
	}
	mw.ask()

	// Setup again: the session waits already, so it is listed once, with
	// the pending moves; unticking it cancels the move.
	r = Scan(mw.sysNow())
	if s, _ := sessionOf(r, 100); !s.Waiting {
		t.Errorf("the session is not marked as waiting: %+v", s)
	}
	items = Items(r)
	if len(items) != 1 || items[0].Kind != ItemPending || !items[0].Tick {
		t.Fatalf("items again = %+v", items)
	}
	var b strings.Builder
	Write(&b, r, mw.home, now, WriteOptions{Asking: true})
	for _, want := range []string{"Sessions waiting to move in: 1 (untick one to cancel it)", " 1 [x] \"worker\" in ~/code/shop (conversation 0a4b2298)", "it expires in 7 days", "1 more session waits to move in already (below)."} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("setup again lacks %q:\n%s", want, b.String())
		}
	}
	out.Reset()
	c, ok = ChooseAll(bufio.NewReader(strings.NewReader("1\ny\n")), &out, items, mw.home)
	if !ok || len(c.Cancel) != 1 || !strings.Contains(out.String(), "Now y cancels 1 waiting move.") {
		t.Fatalf("cancel choice = %+v:\n%s", c, out.String())
	}
	res, err := ApplyChoice(workspace.Open(mw.arbor), mw.sysNow(), c)
	if err != nil || len(res.Cancelled) != 1 {
		t.Fatalf("cancel: %+v %v", res, err)
	}
	if moves := mw.moves(); len(moves) != 0 {
		t.Errorf("moves after the cancel: %+v", moves)
	}
	if _, err := os.Stat(MovesPath(mw.arbor)); !os.IsNotExist(err) {
		t.Errorf("an empty pending-moves.json stays: %v", err)
	}
}

// TestUndoCancelsEveryMove: --undo cancels every pending move (one a
// window is starting right now excepted, and said), and says sessions
// already moved in or taken over stay, and how to stop one by hand.
func TestUndoCancelsEveryMove(t *testing.T) {
	mw := newMoveWorld(t)
	mw.ask()
	homeBefore := Snapshot(t, mw.home)
	res, err := UndoAll(workspace.Open(mw.arbor), mw.sysNow(), func(workspace.Project, []string) bool { return true })
	if err != nil || res.Nothing || len(res.Cancelled) != 1 || len(mw.moves()) != 0 {
		t.Fatalf("undo: %+v %v, moves %+v", res, err, mw.moves())
	}
	sameSnapshot(t, "undo", homeBefore, Snapshot(t, mw.home))
	var b strings.Builder
	WriteUndone(&b, res, mw.home, mw.arbor)
	for _, want := range []string{"cancelled \"worker\" in ~/code/shop (conversation 0a4b2298): it will not move in",
		"Sessions that already moved in or were taken over stay as they are: undo never stops a session or takes it back out.",
		"quit it in its own pane (/exit), or select it in Arbor and press w"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("undo lacks %q:\n%s", want, b.String())
		}
	}

	// A move a running window is starting can't be cancelled; one marked by
	// a window that has gone can.
	mw.ask()
	ws := workspace.Open(mw.arbor)
	mark := func(pid int, start string) {
		if err := changeMoves(ws, func(m []Move) []Move { m[0].Starting = &Starting{PID: pid, Start: start, At: now}; return m }); err != nil {
			t.Fatal(err)
		}
	}
	mark(self, startA)
	res, err = UndoAll(ws, mw.sysNow(), func(workspace.Project, []string) bool { return true })
	if err != nil || len(res.StillStarting) != 1 || len(res.Cancelled) != 0 || len(mw.moves()) != 1 {
		t.Fatalf("undo of a starting move: %+v %v", res, err)
	}
	mark(self, "Mon Jan 5 08:00:00 2026") // that pid is another process now
	if res, err = UndoAll(ws, mw.sysNow(), func(workspace.Project, []string) bool { return true }); err != nil || len(res.Cancelled) != 1 {
		t.Errorf("undo of a move marked by a process whose pid was reused: %+v %v", res, err)
	}
	mw.ask()
	mark(31337, startA) // no such process
	if res, err = UndoAll(ws, mw.sysNow(), func(workspace.Project, []string) bool { return true }); err != nil || len(res.Cancelled) != 1 {
		t.Errorf("undo of a move marked by a gone window: %+v %v", res, err)
	}
	if res, _ := UndoAll(ws, mw.sysNow(), nil); !res.Nothing {
		t.Errorf("a second undo did something: %+v", res)
	}
}

// TestMoverWaitsWhileItRuns: nothing starts while the process runs, and the
// file is not written while it only grows; a /clear is followed.
func TestMoverWaitsWhileItRuns(t *testing.T) {
	mw := newMoveWorld(t)
	mw.ask()
	mv := mw.mover()
	mw.grow()
	mw.clock = mw.clock.Add(time.Second)
	if out := mv.Pass(context.Background()); len(out) != 0 || mw.started() != 0 {
		t.Fatalf("a pass while it runs: %+v, %d starts", out, mw.started())
	}
	if m := mw.moves()[0]; !m.Watch.AliveAt.Equal(now) {
		t.Errorf("watch = %+v, want it as setup wrote it", m.Watch)
	}
	// A /clear: the process's card names another conversation, which the
	// move follows once Claude Code has saved some of it.
	mw.card(100, "conv-after-clear", mw.repo, startA, "")
	mw.clock = mw.clock.Add(time.Second)
	mv.Pass(context.Background())
	if m := mw.moves()[0]; m.SessionID != conv {
		t.Errorf("the move followed a /clear with nothing saved yet: %q", m.SessionID)
	}
	mw.saved("conv-after-clear", mw.repo, now)
	mw.clock = mw.clock.Add(time.Second)
	mv.Pass(context.Background())
	if m := mw.moves()[0]; m.SessionID != "conv-after-clear" {
		t.Errorf("after a /clear the move is for %q", m.SessionID)
	}
}

// TestMoverStartsOnce: once the process has ended (and the move has
// settled) the window starts it once, in the folder's project, with what is
// carried over; the move is gone afterwards.
func TestMoverStartsOnce(t *testing.T) {
	mw := newMoveWorld(t)
	mw.ask()
	mv := mw.mover()
	mw.end(100)
	homeBefore := Snapshot(t, mw.home)
	if out := mv.Pass(context.Background()); len(out) != 0 || mw.started() != 0 {
		t.Fatalf("the first look after the end started it: %+v", out)
	}
	if m := mw.moves()[0]; !m.Watch.EndedAt.Equal(now) || m.Watch.EndedSize == 0 {
		t.Errorf("the end was not noted: %+v", m.Watch)
	}
	mw.clock = mw.clock.Add(DefaultSettle / 2)
	if out := mv.Pass(context.Background()); len(out) != 0 || mw.started() != 0 {
		t.Fatalf("it started before it settled: %+v", out)
	}
	mw.clock = mw.clock.Add(DefaultSettle)
	out := mv.Pass(context.Background())
	if len(out) != 1 || out[0].Kind != MoveMoved || mw.started() != 1 {
		t.Fatalf("outcome %+v, %d starts", out, mw.started())
	}
	l := mw.launches[0]
	if l.Move.SessionID != conv || l.Move.Cwd != mw.repo || l.Project.ID != mw.project.ID || l.Name != "worker" || l.OwnerName != "worker" ||
		l.Model != "opus" || l.Permission != "plan" {
		t.Errorf("launch = %+v", l)
	}
	if len(mw.moves()) != 0 {
		t.Errorf("the move stays after its start: %+v", mw.moves())
	}
	for i := 0; i < 3; i++ {
		mw.clock = mw.clock.Add(time.Minute)
		if out := mv.Pass(context.Background()); len(out) != 0 || mw.started() != 1 {
			t.Fatalf("a later pass did something: %+v", out)
		}
	}
	sameSnapshot(t, "a move carried out", homeBefore, Snapshot(t, mw.home))
}

// TestMoverDrops: every reason a move is dropped for good, each with its
// reason, never with a start, never retried.
func TestMoverDrops(t *testing.T) {
	for _, tc := range []struct {
		name string
		// before runs after the process ended and the end was noted, right
		// before the pass that would start it.
		before func(mw *moveWorld)
		want   string
	}{
		{"resumed elsewhere, card", func(mw *moveWorld) {
			mw.procs = append(mw.procs, Proc{PID: 200, PPID: 90, TTY: "ttys001", Start: startA, Command: "claude --resume " + conv})
			mw.card(200, conv, mw.repo, startA, "")
		}, "Claude process 200 is running that conversation now: it was resumed somewhere else"},
		{"a headless claude -p on it", func(mw *moveWorld) {
			mw.procs = append(mw.procs, Proc{PID: 204, PPID: 1, TTY: "??", Start: startA, Command: "claude -p --resume " + conv + " summarize"})
		}, "Claude process 204 was started on that conversation: it is running somewhere else"},
		{"resumed from inside another claude", func(mw *moveWorld) {
			mw.procs = append(mw.procs,
				Proc{PID: 205, PPID: 90, TTY: "ttys001", Start: startA, Command: "claude"},
				Proc{PID: 206, PPID: 205, TTY: "ttys001", Start: startA, Command: "claude --resume " + conv})
			mw.card(205, "another-conversation", mw.repo, startA, "")
		}, "Claude process 206 was started on that conversation: it is running somewhere else"},
		{"its pid reused by a claude on it", func(mw *moveWorld) {
			mw.procs = append(mw.procs, Proc{PID: 100, PPID: 90, TTY: "ttys001", Start: "Sat Dec 5 09:00:00 2026", Command: "claude --resume " + conv})
		}, "Claude process 100 was started on that conversation: it is running somewhere else"},
		{"resumed elsewhere, no card", func(mw *moveWorld) {
			mw.procs = append(mw.procs, Proc{PID: 201, PPID: 90, TTY: "ttys001", Start: startA, Command: "claude"})
			mw.argv[201] = []string{"claude", "--resume=" + conv}
		}, "Claude process 201 was started on that conversation: it is running somewhere else"},
		{"transcript still written after the end", func(mw *moveWorld) { mw.grow() }, "its conversation is still being written after its process ended: something else is continuing it"},
		{"continued under a new id", func(mw *moveWorld) {
			// Claude Code's resume that gives a conversation a new id copies its
			// lines, with their session id, into the new transcript.
			mw.write(mw.convPath("f0110w0n-0000"),
				`{"type":"user","sessionId":"`+conv+`","message":{"role":"user","content":"hi"}}`+"\n")
		}, "another conversation (f0110w0n) was made from it after you ticked it"},
		{"no transcript", func(mw *moveWorld) {
			_ = os.Remove(mw.convPath(conv))
		}, "Claude Code has no saved conversation of it in its folder to continue, and a move never starts a new one"},
		{"folder gone", func(mw *moveWorld) {
			if err := os.RemoveAll(mw.repo); err != nil {
				mw.t.Fatal(err)
			}
		}, "is gone"},
		{"not a project any more", func(mw *moveWorld) {
			if err := workspace.Open(mw.arbor).RemoveProject(mw.project.ID); err != nil {
				mw.t.Fatal(err)
			}
		}, "its folder is not in an Arbor project any more"},
		{"the start fails", func(mw *moveWorld) { mw.startErr = errors.New("tmux said no") }, "Arbor could not start it (tmux said no)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mw := newMoveWorld(t)
			mw.ask()
			mv := mw.mover()
			mw.end(100)
			mv.Pass(context.Background()) // notes the end
			mw.clock = mw.clock.Add(DefaultSettle + time.Second)
			tc.before(mw)
			out := mv.Pass(context.Background())
			if len(out) != 1 || out[0].Kind != MoveDropped || !strings.Contains(out[0].Why, tc.want) {
				t.Fatalf("outcome = %+v, want dropped: %s", out, tc.want)
			}
			wantStarts := 0
			if mw.startErr != nil {
				wantStarts = 1 // the start was tried, and failed
			}
			if mw.started() != wantStarts {
				t.Errorf("%d starts, want %d", mw.started(), wantStarts)
			}
			if len(mw.moves()) != 0 {
				t.Errorf("a dropped move stays: %+v", mw.moves())
			}
			mw.startErr = nil
			mw.clock = mw.clock.Add(time.Minute)
			if out := mv.Pass(context.Background()); len(out) != 0 || mw.started() != wantStarts {
				t.Errorf("a dropped move was tried again: %+v", out)
			}
		})
	}
}

// TestMoverUnclearWaitsThenDrops: a Claude process without a session file
// in that folder (or one whose folder can't be read) may be one that has
// not written its file yet: the move waits, and is dropped when that stays
// so; one that writes its file in time is judged by it.
func TestMoverUnclearWaitsThenDrops(t *testing.T) {
	for _, tc := range []struct {
		name string
		add  func(mw *moveWorld)
		want string
	}{
		{"another session in that folder without a card", func(mw *moveWorld) {
			mw.procs = append(mw.procs, Proc{PID: 202, PPID: 90, TTY: "ttys001", Start: startA, Command: "claude --continue"})
			mw.cwd[202] = mw.repo
		}, "Claude process 202 runs in that folder without a session file"},
		{"a session without a card whose folder can't be read", func(mw *moveWorld) {
			mw.procs = append(mw.procs, Proc{PID: 203, PPID: 90, TTY: "ttys001", Start: startA, Command: "claude"})
		}, "Claude process 203 has no session file and Arbor can't read its folder"},
		// A resume by name, by a prefix, or through the picker may end on
		// this conversation: without a card it is unclear, like --continue.
		{"a resume by name without a card", func(mw *moveWorld) {
			mw.procs = append(mw.procs, Proc{PID: 207, PPID: 90, TTY: "ttys001", Start: startA, Command: "claude --resume worker"})
			mw.cwd[207] = mw.repo
		}, "Claude process 207 runs in that folder without a session file"},
		{"a resume by a prefix without a card", func(mw *moveWorld) {
			mw.procs = append(mw.procs, Proc{PID: 208, PPID: 90, TTY: "ttys001", Start: startA, Command: "claude -r 0a4b2298"})
			mw.cwd[208] = mw.repo
		}, "Claude process 208 runs in that folder without a session file"},
		{"the picker with a search without a card", func(mw *moveWorld) {
			mw.procs = append(mw.procs, Proc{PID: 209, PPID: 90, TTY: "ttys001", Start: startA, Command: "claude --resume auth"})
			mw.cwd[209] = mw.repo
		}, "Claude process 209 runs in that folder without a session file"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mw := newMoveWorld(t)
			mw.ask()
			mv := mw.mover()
			mw.end(100)
			mv.Pass(context.Background())
			tc.add(mw)
			mw.clock = mw.clock.Add(DefaultSettle + time.Second)
			if out := mv.Pass(context.Background()); len(out) != 0 || mw.started() != 0 || len(mw.moves()) != 1 || mw.moves()[0].Starting != nil {
				t.Fatalf("an unclear process at once: %+v, %d starts, moves %+v", out, mw.started(), mw.moves())
			}
			mw.clock = mw.clock.Add(DefaultUnclearWait)
			out := mv.Pass(context.Background())
			if len(out) != 1 || out[0].Kind != MoveDropped || !strings.Contains(out[0].Why, tc.want) || mw.started() != 0 {
				t.Fatalf("still unclear after the wait: %+v, want dropped: %s", out, tc.want)
			}
		})
	}

	// It writes its file in time, for another conversation: the move goes on.
	mw := newMoveWorld(t)
	mw.ask()
	mv := mw.mover()
	mw.end(100)
	mv.Pass(context.Background())
	mw.procs = append(mw.procs, Proc{PID: 202, PPID: 90, TTY: "ttys001", Start: startA, Command: "claude"})
	mw.cwd[202] = mw.repo
	mw.clock = mw.clock.Add(DefaultSettle + time.Second)
	mv.Pass(context.Background())
	mw.card(202, "another-conversation", mw.repo, startA, "")
	mw.clock = mw.clock.Add(time.Second)
	if out := mv.Pass(context.Background()); len(out) != 1 || out[0].Kind != MoveMoved || mw.started() != 1 {
		t.Fatalf("after the file was written: %+v", out)
	}
}

// TestMoverIgnoresAStartOnAnotherConversation: a claude in that folder
// started on another whole conversation id, with no session file yet, can't
// be continuing this one: the move goes on.
func TestMoverIgnoresAStartOnAnotherConversation(t *testing.T) {
	mw := newMoveWorld(t)
	mw.ask()
	mv := mw.mover()
	mw.end(100)
	mv.Pass(context.Background())
	mw.procs = append(mw.procs, Proc{PID: 210, PPID: 90, TTY: "ttys001", Start: startA, Command: "claude --resume 7a7a7a7a-0000-4000-8000-000000000002"})
	mw.cwd[210] = mw.repo
	mw.clock = mw.clock.Add(DefaultSettle + time.Second)
	if out := mv.Pass(context.Background()); len(out) != 1 || out[0].Kind != MoveMoved || mw.started() != 1 {
		t.Fatalf("a start on another conversation held the move: %+v", out)
	}
}

// TestMoverUnwatchedWorkMovesIn: the main use. Setup was asked, no Arbor
// window was open while the user kept working in the session (its
// transcript grew a lot) and quit it, then an Arbor window opened: what the
// old process wrote is its own work, and the move goes ahead, once. A
// conversation in that folder that does not name this one, or one written
// before setup asked, changes nothing.
func TestMoverUnwatchedWorkMovesIn(t *testing.T) {
	mw := newMoveWorld(t)
	mw.ask()
	mw.clock = mw.clock.Add(3 * time.Hour)
	mw.grow()
	mw.grow()
	mw.end(100)
	mw.write(mw.convPath("other-0000"), `{"type":"user","sessionId":"other-0000"}`+"\n")
	old := mw.convPath("older-0000")
	mw.write(old, `{"type":"user","sessionId":"`+conv+`"}`+"\n")
	if err := os.Chtimes(old, now.Add(-time.Hour), now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	mv := mw.mover()
	if out := mv.Pass(context.Background()); len(out) != 0 || mw.started() != 0 {
		t.Fatalf("the first look after the end: %+v", out)
	}
	mw.clock = mw.clock.Add(DefaultSettle + time.Second)
	out := mv.Pass(context.Background())
	if len(out) != 1 || out[0].Kind != MoveMoved || mw.started() != 1 {
		t.Fatalf("outcome = %+v, %d starts", out, mw.started())
	}
	mw.clock = mw.clock.Add(time.Minute)
	if out := mv.Pass(context.Background()); len(out) != 0 || mw.started() != 1 {
		t.Errorf("a later pass did something: %+v", out)
	}
}

// TestMoverRecheckUnderTheClaim: right before the start, under the claim,
// the old process is looked at again; one that runs after all (the table
// said otherwise a moment ago) starts nothing and drops nothing.
func TestMoverRecheckUnderTheClaim(t *testing.T) {
	mw := newMoveWorld(t)
	mw.ask()
	mv := mw.mover()
	mw.end(100)
	mv.Pass(context.Background())
	mw.clock = mw.clock.Add(DefaultSettle + time.Second)
	// The first look of the pass sees it ended; the look under the claim
	// sees it again.
	calls := 0
	all := mw.procs
	back := append(append([]Proc(nil), all...), Proc{PID: 100, PPID: 90, TTY: "ttys001", Start: startA, Command: "claude"})
	mv.Sys.Procs = func() ([]Proc, error) {
		calls++
		if calls == 1 {
			return all, nil
		}
		return back, nil
	}
	if out := mv.Pass(context.Background()); len(out) != 0 || mw.started() != 0 {
		t.Fatalf("outcome = %+v, %d starts", out, mw.started())
	}
	if moves := mw.moves(); len(moves) != 1 || moves[0].Starting != nil {
		t.Errorf("the move should wait as it was: %+v", moves)
	}
	// A table that can't be read decides nothing either.
	mv.Sys.Procs = func() ([]Proc, error) { return nil, errors.New("ps failed") }
	if out := mv.Pass(context.Background()); len(out) != 0 || mw.started() != 0 || len(mw.moves()) != 1 {
		t.Errorf("a pass without a process table: %+v", out)
	}
	// So does one that does not list the window itself.
	mv.Sys.Procs = func() ([]Proc, error) { return nil, nil }
	if out := mv.Pass(context.Background()); len(out) != 0 || mw.started() != 0 || len(mw.moves()) != 1 {
		t.Errorf("a pass with an empty process table: %+v", out)
	}
}

// TestTwoWindowsOneLaunch: two windows carry out the same move at the same
// moment; the conversation's claim lets exactly one of them start it.
func TestTwoWindowsOneLaunch(t *testing.T) {
	for round := 0; round < 5; round++ {
		mw := newMoveWorld(t)
		mw.ask()
		a, b := mw.mover(), mw.mover() // the same process: only the claim keeps them apart
		mw.end(100)
		a.Pass(context.Background())
		mw.clock = mw.clock.Add(DefaultSettle + time.Second)
		gate := make(chan struct{})
		mw.during = func() { <-gate }
		var wg sync.WaitGroup
		results := make([][]MoveOutcome, 2)
		for i, mv := range []*Mover{a, b} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				results[i] = mv.Pass(context.Background())
			}()
		}
		time.Sleep(50 * time.Millisecond) // both passes are under way; one waits in its start
		close(gate)
		wg.Wait()
		if mw.started() != 1 {
			t.Fatalf("round %d: %d starts, want 1 (%+v)", round, mw.started(), results)
		}
		for _, mv := range []*Mover{a, b} {
			mw.clock = mw.clock.Add(time.Minute)
			if out := mv.Pass(context.Background()); len(out) != 0 {
				t.Errorf("round %d: a later pass did something: %+v", round, out)
			}
		}
		if mw.started() != 1 {
			t.Fatalf("round %d: %d starts after more passes", round, mw.started())
		}
	}
}

// TestMoveExpires: a move older than MoveExpiry is dropped with its own
// outcome, whether or not its process still runs; setup no longer lists it.
func TestMoveExpires(t *testing.T) {
	mw := newMoveWorld(t)
	mw.ask()
	mw.clock = now.Add(MoveExpiry + time.Hour)
	if r := Scan(mw.sysNow()); len(r.Pending) != 0 {
		t.Errorf("setup lists an expired move: %+v", r.Pending)
	}
	out := mw.mover().Pass(context.Background())
	if len(out) != 1 || out[0].Kind != MoveExpired || out[0].Why != "it waited 7 days for the session to end" || mw.started() != 0 {
		t.Fatalf("outcome = %+v", out)
	}
	if len(mw.moves()) != 0 {
		t.Errorf("an expired move stays: %+v", mw.moves())
	}
}

// TestDamagedMovesFile: a damaged file is said once and left as it is;
// setup and undo stop on it rather than write over it.
func TestDamagedMovesFile(t *testing.T) {
	mw := newMoveWorld(t)
	mw.write(MovesPath(mw.arbor), "{not json")
	mv := mw.mover()
	out := mv.Pass(context.Background())
	if len(out) != 1 || out[0].Kind != MoveProblem || !strings.Contains(out[0].Why, "is damaged") {
		t.Fatalf("outcome = %+v", out)
	}
	if out := mv.Pass(context.Background()); len(out) != 0 {
		t.Errorf("the same problem was said twice: %+v", out)
	}
	if _, err := ApplyChoice(workspace.Open(mw.arbor), mw.sysNow(), Choice{}); err == nil {
		t.Errorf("setup wrote over a damaged pending-moves.json")
	}
	if _, err := UndoAll(workspace.Open(mw.arbor), mw.sysNow(), nil); err == nil {
		t.Errorf("undo wrote over a damaged pending-moves.json")
	}
	if data, _ := os.ReadFile(MovesPath(mw.arbor)); string(data) != "{not json" {
		t.Errorf("the damaged file changed: %q", data)
	}
}

// writeMoves puts moves in the file as they are, as a hand edit would.
func (mw *moveWorld) writeMoves(moves ...Move) {
	mw.t.Helper()
	if err := saveMoves(mw.arbor, moves); err != nil {
		mw.t.Fatal(err)
	}
}

// TestStartingMarks: a move another running window marked as starting (its
// pid and start time) is left to it, and not expired under it; a mark whose
// window is gone, or whose pid is another process now, is cleared and the
// move goes on.
func TestStartingMarks(t *testing.T) {
	mw := newMoveWorld(t)
	mw.ask()
	mv := mw.mover()
	mw.end(100)
	mv.Pass(context.Background())
	mw.clock = mw.clock.Add(DefaultSettle + time.Second)
	other := Proc{PID: 1001, PPID: 1, TTY: "ttys002", Start: startA, Command: "arbor"}
	mw.procs = append(mw.procs, other)
	if err := changeMoves(workspace.Open(mw.arbor), func(m []Move) []Move {
		m[0].Starting = &Starting{PID: 1001, Start: startA, At: mw.clock}
		return m
	}); err != nil {
		t.Fatal(err)
	}
	if out := mv.Pass(context.Background()); len(out) != 0 || mw.started() != 0 || mw.moves()[0].Starting == nil {
		t.Fatalf("a move another window is starting: %+v, %d starts", out, mw.started())
	}
	mw.clock = now.Add(MoveExpiry + time.Hour)
	if out := mv.Pass(context.Background()); len(out) != 0 || len(mw.moves()) != 1 {
		t.Fatalf("a move another window is starting expired under it: %+v", out)
	}
	mw.clock = now.Add(DefaultSettle + time.Minute)

	// The other window's pid is another process now: the mark is stale.
	for i := range mw.procs {
		if mw.procs[i].PID == 1001 {
			mw.procs[i].Start = "Sat Dec 5 11:00:00 2026"
		}
	}
	out := mv.Pass(context.Background())
	if len(out) != 1 || out[0].Kind != MoveMoved || mw.started() != 1 {
		t.Fatalf("after the window's pid was reused: %+v, %d starts", out, mw.started())
	}

	// A stale mark on a move whose session still runs is cleared from the
	// file at once.
	mw = newMoveWorld(t)
	mw.ask()
	if err := changeMoves(workspace.Open(mw.arbor), func(m []Move) []Move {
		m[0].Starting = &Starting{PID: 1001, Start: startA, At: now} // no such window
		return m
	}); err != nil {
		t.Fatal(err)
	}
	mw.mover().Pass(context.Background())
	if m := mw.moves(); len(m) != 1 || m[0].Starting != nil {
		t.Errorf("a stale mark stays: %+v", m)
	}

	// The window is gone: the same.
	mw = newMoveWorld(t)
	mw.ask()
	mv = mw.mover()
	mw.end(100)
	mv.Pass(context.Background())
	mw.clock = mw.clock.Add(DefaultSettle + time.Second)
	if err := changeMoves(workspace.Open(mw.arbor), func(m []Move) []Move {
		m[0].Starting = &Starting{PID: 1001, Start: startA, At: mw.clock}
		return m
	}); err != nil {
		t.Fatal(err)
	}
	if out := mv.Pass(context.Background()); len(out) != 1 || out[0].Kind != MoveMoved {
		t.Fatalf("after the window that marked it ended: %+v", out)
	}
}

// TestCancelWhileStarting: unticking a move in setup while a running window
// starts it does not say "cancelled": the start goes on, and setup says so.
func TestCancelWhileStarting(t *testing.T) {
	mw := newMoveWorld(t)
	mw.ask()
	if err := changeMoves(workspace.Open(mw.arbor), func(m []Move) []Move {
		m[0].Starting = &Starting{PID: self, Start: startA, At: now}
		return m
	}); err != nil {
		t.Fatal(err)
	}
	res, err := ApplyChoice(workspace.Open(mw.arbor), mw.sysNow(), Choice{Cancel: mw.moves()})
	if err != nil || len(res.StillStarting) != 1 || len(res.Cancelled) != 0 || len(mw.moves()) != 1 {
		t.Fatalf("cancel of a move being started: %+v %v", res, err)
	}
	var b strings.Builder
	WriteApplied(&b, res, mw.home, mw.arbor)
	if strings.Contains(b.String(), "cancelled ") {
		t.Errorf("setup says cancelled:\n%s", b.String())
	}
}

// TestForgedEntriesDropped: the pending-moves file is trusted no more than
// the command line setup read: an entry setup could not have written is
// dropped with that reason, and nothing starts.
func TestForgedEntriesDropped(t *testing.T) {
	mw := newMoveWorld(t)
	good := Move{SessionID: conv, PID: 100, Start: startA, Cwd: mw.repo, Asked: now,
		Carry: Carry{Read: true, Model: "opus", ModelKnown: true, Permission: "plan", PermissionKnown: true}}
	if why := good.bound(now); why != "" {
		t.Fatalf("a good entry: %s", why)
	}
	for name, change := range map[string]func(m *Move){
		"future asked":         func(m *Move) { m.Asked = now.Add(24 * time.Hour) },
		"no asked":             func(m *Move) { m.Asked = time.Time{} },
		"id with a path":       func(m *Move) { m.SessionID = "../x" },
		"relative folder":      func(m *Move) { m.Cwd = "code/shop" },
		"unclean folder":       func(m *Move) { m.Cwd = mw.repo + "/../shop" },
		"model free text":      func(m *Move) { m.Carry.Model = "opus; rm -rf ~" },
		"model not read":       func(m *Move) { m.Carry.ModelKnown = false },
		"permission free text": func(m *Move) { m.Carry.Permission = "yolo" },
		"permission not read":  func(m *Move) { m.Carry.PermissionKnown = false },
		"name free text":       func(m *Move) { m.Carry.Name = "a name; with words" },
		"a flag that is text":  func(m *Move) { m.Carry.Left = []string{"rm -rf"} },
		"no process":           func(m *Move) { m.PID = 0 },
	} {
		m := good
		change(&m)
		if why := m.bound(now); why == "" {
			t.Errorf("%s: accepted %+v", name, m)
		}
	}

	bad := good
	bad.Carry.Model = "opus`whoami`"
	gone := good
	gone.PID, gone.SessionID = 101, "no-such-conversation"
	elsewhere := good
	elsewhere.PID, elsewhere.Cwd = 102, mw.home // a real folder, but the conversation is not one of its
	mw.writeMoves(bad, gone, elsewhere)
	out := mw.mover().Pass(context.Background())
	if len(out) != 3 || mw.started() != 0 || len(mw.moves()) != 0 {
		t.Fatalf("outcomes %+v, %d starts, left %+v", out, mw.started(), mw.moves())
	}
	if !strings.Contains(out[0].Why, "is not one arbor setup could have written: its model") {
		t.Errorf("the forged model: %q", out[0].Why)
	}
	for _, o := range out[1:] {
		if !strings.Contains(o.Why, "no saved conversation of it in its folder") {
			t.Errorf("an entry with no conversation for its folder: %q", o.Why)
		}
	}
}

// TestSkipPermissionsNotCarried: a session started with
// --dangerously-skip-permissions (or the bypass mode) says before y that
// this is not carried over, and the move starts in the default mode.
func TestSkipPermissionsNotCarried(t *testing.T) {
	for _, flag := range [][]string{{"--dangerously-skip-permissions"}, {"--permission-mode", "bypassPermissions"}} {
		mw := newMoveWorld(t)
		mw.argv[100] = append([]string{"claude", "--model", "opus"}, flag...)
		r := Scan(mw.sysNow())
		var b strings.Builder
		Write(&b, r, mw.home, now, WriteOptions{Asking: true})
		if !strings.Contains(b.String(), "permission mode not carried over: it skips every permission check now; moved in, it starts in your own Claude default mode") {
			t.Errorf("%v: the checklist does not say the bypass stays behind:\n%s", flag, b.String())
		}
		mw.ask()
		out := mw.carryOut(mw.mover())
		if len(out) != 1 || out[0].Kind != MoveMoved {
			t.Fatalf("%v: %+v", flag, out)
		}
		if l := mw.launches[0]; l.Permission != "" || l.Model != "opus" {
			t.Errorf("%v: launch = %+v, want the default mode", flag, l)
		}
	}
}

// TestNothingSavedYetCannotMove: a session that has saved nothing of its
// conversation can't be ticked: there is nothing to continue.
func TestNothingSavedYetCannotMove(t *testing.T) {
	mw := newMoveWorld(t)
	_ = os.Remove(mw.convPath(conv))
	s, ok := sessionOf(Scan(mw.sysNow()), 100)
	if !ok || s.Action != CannotMove || s.Why != noConversationYet || Tickable(s) {
		t.Errorf("session = %+v", s)
	}
}

// TestTakenOverIsNoted: a session taken over where it runs is noted in
// setup.json: the next setup shows it as taken over already and offers it
// no more; it is filed under its project (as m files a session) when its
// pane is the only one of its tmux session; --undo asks before it removes
// that project while the session runs, and forgets it once its process
// has ended.
func TestTakenOverIsNoted(t *testing.T) {
	w := newWorld(t)
	repo := w.repo("code/api")
	w.procs = []Proc{
		{PID: 10, PPID: 1, TTY: "??", Start: startA, Command: "tmux"},
		{PID: 399, PPID: 10, TTY: "ttys009", Start: startA, Command: "-zsh"},
		{PID: 400, PPID: 399, TTY: "ttys009", Start: startA, Command: "claude --name api-work"},
	}
	w.argv[400] = []string{"claude", "--name", "api-work"}
	w.card(400, "conv-400", repo, startA, "work:@1.%5")
	w.server = "1764900000:10"
	w.panes[399] = tmuxdesk.PaneOwner{Session: "work", PaneID: "%5"}
	s, ok := sessionOf(Scan(w.sys()), 400)
	if !ok || s.Action != AdoptInPlace || !s.PaneAlone || !Tickable(s) {
		t.Fatalf("session = %+v", s)
	}
	ws := workspace.Open(w.arbor)
	// An earlier take-over whose process has ended is forgotten at this write.
	if err := saveRecord(w.arbor, Record{Taken: []TakenSession{{PID: 555, Start: startA, Cwd: repo, ProjectID: "gone", At: now}}}); err != nil {
		t.Fatal(err)
	}
	res, err := ApplyChoice(ws, w.sys(), Choice{Adopt: []Session{s}})
	if err != nil || len(res.Adopted) != 1 || len(res.Added) != 1 {
		t.Fatalf("take-over: %+v %v", res, err)
	}
	rec, _, _ := LoadRecord(w.arbor)
	if len(rec.Taken) != 1 || rec.Taken[0].PID != 400 || rec.Taken[0].ProjectID != res.Added[0].ID || rec.Taken[0].Filed != "work" {
		t.Fatalf("record = %+v", rec)
	}
	filings, _ := ws.AgentFilings()
	if f, ok := filings["work"]; !ok || f.ProjectID != res.Added[0].ID {
		t.Errorf("filings = %+v, want work filed under %s", filings, res.Added[0].ID)
	}

	again, _ := sessionOf(Scan(w.sys()), 400)
	if again.Action != NothingToDo || Tickable(again) || again.Why != "already taken over by arbor setup" {
		t.Errorf("the next setup offers it again: %+v", again)
	}
	var b strings.Builder
	Write(&b, Scan(w.sys()), w.home, now, WriteOptions{Asking: true})
	if !strings.Contains(b.String(), "\"api-work\" in ~/code/api, running in the tmux Arbor uses") || !strings.Contains(b.String(), "already taken over by arbor setup (project api)") {
		t.Errorf("checklist:\n%s", b.String())
	}

	var asked []string
	if _, err := UndoAll(ws, w.sys(), func(p workspace.Project, why []string) bool { asked = append(asked, why...); return false }); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(asked, "; "); got != "1 session setup took over runs in it" {
		t.Errorf("undo asked %q, want the taken-over session counted once", got)
	}
	if rec, _, _ := LoadRecord(w.arbor); len(rec.Taken) != 1 || len(rec.Added) != 1 {
		t.Errorf("after a kept undo: %+v", rec)
	}

	// Its process ended: undo neither asks about it nor keeps it.
	w.procs = w.procs[:2]
	asked = nil
	if _, err := UndoAll(ws, w.sys(), func(p workspace.Project, why []string) bool { asked = append(asked, why...); return true }); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(asked, "; "), "took over") {
		t.Errorf("undo asked about an ended session: %v", asked)
	}
	if _, found, _ := LoadRecord(w.arbor); found {
		t.Errorf("setup.json stays after a full undo")
	}
}

// TestTakenOverNotFiledWithOthers: a pane that shares its tmux session with
// others is taken over but not filed (filing names the whole session).
func TestTakenOverNotFiledWithOthers(t *testing.T) {
	w := newWorld(t)
	repo := w.repo("code/api")
	w.procs = []Proc{
		{PID: 10, PPID: 1, TTY: "??", Start: startA, Command: "tmux"},
		{PID: 399, PPID: 10, TTY: "ttys009", Start: startA, Command: "-zsh"},
		{PID: 400, PPID: 399, TTY: "ttys009", Start: startA, Command: "claude"},
		{PID: 499, PPID: 10, TTY: "ttys010", Start: startA, Command: "-zsh"},
	}
	w.card(400, "conv-400", repo, startA, "work:@1.%5")
	w.server = "1764900000:10"
	w.panes[399] = tmuxdesk.PaneOwner{Session: "work", PaneID: "%5"}
	w.panes[499] = tmuxdesk.PaneOwner{Session: "work", PaneID: "%6"}
	s, _ := sessionOf(Scan(w.sys()), 400)
	if s.PaneAlone {
		t.Fatalf("a pane beside another is alone: %+v", s)
	}
	ws := workspace.Open(w.arbor)
	if _, err := ApplyChoice(ws, w.sys(), Choice{Adopt: []Session{s}}); err != nil {
		t.Fatal(err)
	}
	if filings, _ := ws.AgentFilings(); len(filings) != 0 {
		t.Errorf("filed a shared tmux session: %+v", filings)
	}
}

// TestTakenOverKeepsAnMFiling: a tmux session the person filed under
// another project with m stays filed there; setup says so.
func TestTakenOverKeepsAnMFiling(t *testing.T) {
	w := newWorld(t)
	repo := w.repo("code/api")
	other := w.project(w.repo("code/other"))
	w.procs = []Proc{
		{PID: 10, PPID: 1, TTY: "??", Start: startA, Command: "tmux"},
		{PID: 399, PPID: 10, TTY: "ttys009", Start: startA, Command: "-zsh"},
		{PID: 400, PPID: 399, TTY: "ttys009", Start: startA, Command: "claude"},
	}
	w.card(400, "conv-400", repo, startA, "work:@1.%5")
	w.server = "1764900000:10"
	w.panes[399] = tmuxdesk.PaneOwner{Session: "work", PaneID: "%5"}
	ws := workspace.Open(w.arbor)
	if err := ws.SetAgentFiling("work", other.ID); err != nil {
		t.Fatal(err)
	}
	s, _ := sessionOf(Scan(w.sys()), 400)
	res, err := ApplyChoice(ws, w.sys(), Choice{Adopt: []Session{s}})
	if err != nil || len(res.Adopted) != 1 {
		t.Fatalf("take-over: %+v %v", res, err)
	}
	if f, _ := ws.AgentFilings(); f["work"].ProjectID != other.ID {
		t.Errorf("setup refiled a session the person filed with m: %+v", f)
	}
	if !strings.Contains(strings.Join(res.Warnings, "; "), "is filed under another project already (with m), and setup left that as it is") {
		t.Errorf("warnings = %v", res.Warnings)
	}
	if rec, _, _ := LoadRecord(w.arbor); len(rec.Taken) != 1 || rec.Taken[0].Filed != "" {
		t.Errorf("record = %+v", rec)
	}
}

// TestApplyChoiceChecksAMoveItself: ApplyChoice does not trust the scan: a
// session with nothing saved, or whose carried values setup would not have
// read, is not written as a move.
func TestApplyChoiceChecksAMoveItself(t *testing.T) {
	mw := newMoveWorld(t)
	s, _ := sessionOf(Scan(mw.sysNow()), 100)
	if s.Action != MoveWhenQuit {
		t.Fatalf("session = %+v", s)
	}
	bad := s
	bad.Carry.Name = "work; rm -rf"
	empty := s
	empty.SessionID = "c0ffee00-0000-4000"
	res, err := ApplyChoice(workspace.Open(mw.arbor), mw.sysNow(), Choice{Move: []Session{bad, empty}})
	if err != nil || len(res.Moving) != 0 || len(res.SessionFailed) != 2 {
		t.Fatalf("result = %+v %v", res, err)
	}
	if got := res.SessionFailed[1].Err.Error(); got != noConversationYet {
		t.Errorf("nothing saved: %q", got)
	}
	if len(mw.moves()) != 0 {
		t.Errorf("moves written: %+v", mw.moves())
	}
}

// TestApplyChoiceSaveFails: when pending-moves.json can't be written,
// nothing is said to wait or to be cancelled.
func TestApplyChoiceSaveFails(t *testing.T) {
	mw := newMoveWorld(t)
	s, _ := sessionOf(Scan(mw.sysNow()), 100)
	ws := workspace.Open(mw.arbor)
	lock, err := ws.LockSetup() // the lock file exists before the home is made read-only
	if err != nil {
		t.Fatal(err)
	}
	lock.Release()
	if err := os.Chmod(mw.arbor, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(mw.arbor, 0o755) })
	res, _ := ApplyChoice(ws, mw.sysNow(), Choice{Move: []Session{s}, Cancel: []Move{{SessionID: conv, PID: 7, Start: startA, Cwd: mw.repo}}})
	if len(res.Moving) != 0 || len(res.Cancelled) != 0 || len(res.StillStarting) != 0 {
		t.Errorf("a failed save is reported as done: %+v", res)
	}
	if len(res.SessionFailed) != 1 {
		t.Errorf("the session is not said to have failed: %+v", res.SessionFailed)
	}
}

// TestStartingMarkNamesTheWindow: the mark written before a start names
// the window by pid and start time (a mark without the start time is
// taken for stale by another window).
func TestStartingMarkNamesTheWindow(t *testing.T) {
	mw := newMoveWorld(t)
	mw.ask()
	var seen *Starting
	mw.during = func() {
		if m := mw.moves(); len(m) == 1 {
			seen = m[0].Starting
		}
	}
	mv := mw.mover()
	mw.end(100)
	mv.Pass(context.Background())
	mw.clock = mw.clock.Add(DefaultSettle + time.Second)
	mv.Pass(context.Background())
	if mw.started() != 1 {
		t.Fatalf("started %d times", mw.started())
	}
	if seen == nil || seen.PID != self || seen.Start != startA {
		t.Errorf("the mark during the start = %+v, want pid %d start %q", seen, self, startA)
	}
}

func TestUntilRoundsUp(t *testing.T) {
	if got := until(now.Add(MoveExpiry), now); got != "in 7 days" {
		t.Errorf("right after asking: %q", got)
	}
	if got := until(now.Add(MoveExpiry-time.Minute), now); got != "in 7 days" {
		t.Errorf("a minute after asking: %q", got)
	}
}

// TestDroppedMovesListed: a dropped move is listed by the next "arbor
// setup" with the whole command that continues it, conversation id
// readable (the daily log hides ids); ticking it again unlists it; it is
// listed for DroppedKept.
func TestDroppedMovesListed(t *testing.T) {
	mw := newMoveWorld(t)
	mw.ask()
	mw.end(100)
	mw.card(300, conv, mw.repo, startA, "") // resumed somewhere else
	mw.procs = append(mw.procs, Proc{PID: 300, PPID: 90, TTY: "ttys001", Start: startA, Command: "claude --resume " + conv})
	mv := mw.mover()
	mv.Pass(context.Background())
	mw.clock = mw.clock.Add(DefaultSettle + time.Second)
	out := mv.Pass(context.Background())
	if len(out) != 1 || out[0].Kind != MoveDropped || len(mw.moves()) != 0 {
		t.Fatalf("outcomes %+v, moves %+v", out, mw.moves())
	}
	var b strings.Builder
	Write(&b, Scan(mw.sysNow()), mw.home, mw.clock, WriteOptions{})
	text := b.String()
	for _, want := range []string{
		"Moves dropped lately: 1 (listed for 7 days",
		"\"worker\" in ~/code/shop (conversation 0a4b2298), dropped today: Claude process 300",
		"      cd " + mw.repo + " && claude --resume " + conv + "\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("setup lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "[hidden]") {
		t.Errorf("the command is masked:\n%s", text)
	}

	// Listed for DroppedKept only.
	mw.clock = mw.clock.Add(DroppedKept)
	if d, _ := LoadDropped(mw.arbor, mw.clock); len(d) != 0 {
		t.Errorf("listed after %v: %+v", DroppedKept, d)
	}
}

// TestDroppedTickedAgainUnlisted: ticking the conversation again takes it
// off the dropped list.
func TestDroppedTickedAgainUnlisted(t *testing.T) {
	mw := newMoveWorld(t)
	const other = "11112222-3333-4444"
	if err := noteDropped(workspace.Open(mw.arbor), []DroppedMove{{SessionID: conv, Cwd: mw.repo, Why: "x", At: now}, {SessionID: other, Cwd: mw.repo, Why: "y", At: now}}, now); err != nil {
		t.Fatal(err)
	}
	if d, _ := LoadDropped(mw.arbor, now); len(d) != 2 {
		t.Fatalf("dropped = %+v", d)
	}
	mw.ask()
	// Writing the moves keeps the other conversation's entry.
	if d, _ := LoadDropped(mw.arbor, now); len(d) != 1 || d[0].SessionID != other {
		t.Errorf("after ticking %s again, dropped = %+v", conv, d)
	}
	if len(mw.moves()) != 1 {
		t.Errorf("moves = %+v", mw.moves())
	}
}

// TestDroppedEntriesChecked: a dropped entry setup could not have written
// is not listed; its reason is printed without control characters.
func TestDroppedEntriesChecked(t *testing.T) {
	mw := newMoveWorld(t)
	ws := workspace.Open(mw.arbor)
	bad := []DroppedMove{
		{SessionID: "../x", Cwd: mw.repo, Why: "x", At: now},
		{SessionID: conv, Cwd: "shop", Why: "x", At: now},
		{SessionID: conv, Cwd: mw.repo + "/\x1b[2J", Why: "x", At: now},
		{SessionID: conv, Cwd: mw.repo, Name: "a b;c", Why: "x", At: now},
		{SessionID: conv, Cwd: mw.repo, Why: "x", At: now.Add(time.Hour)},
	}
	if err := noteDropped(ws, bad, now); err != nil {
		t.Fatal(err)
	}
	if d, _ := LoadDropped(mw.arbor, now); len(d) != 0 {
		t.Errorf("forged entries listed: %+v", d)
	}
	if err := noteDropped(ws, []DroppedMove{{SessionID: conv, Cwd: mw.repo, Why: "bad\x1b[31m red\nline", At: now}}, now); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	Write(&b, Scan(mw.sysNow()), mw.home, now, WriteOptions{})
	if strings.Contains(b.String(), "\x1b") || !strings.Contains(b.String(), "bad [31m red line") {
		t.Errorf("the reason was not made safe:\n%s", b.String())
	}
}

// TestHomeFolderSessionNotAProject: a session in the home folder never
// makes the home folder a project (the folder list leaves it out too): it
// can't be ticked, with the reason, and ApplyChoice refuses it.
func TestHomeFolderSessionNotAProject(t *testing.T) {
	w := newWorld(t)
	w.procs = []Proc{
		{PID: 90, PPID: 1, TTY: "ttys001", Start: startA, Command: "-zsh"},
		{PID: 100, PPID: 90, TTY: "ttys001", Start: startA, Command: "claude"},
		{PID: 10, PPID: 1, TTY: "??", Start: startA, Command: "tmux"},
		{PID: 399, PPID: 10, TTY: "ttys009", Start: startA, Command: "-zsh"},
		{PID: 400, PPID: 399, TTY: "ttys009", Start: startA, Command: "claude"},
	}
	w.argv[100] = []string{"claude"}
	w.card(100, conv, w.home, startA, "")
	w.transcript(filepath.Base(conversationDir(w.claude, w.home)), conv, w.home, now)
	w.card(400, "conv-400", w.home, startA, "work:@1.%5")
	w.server = "1764900000:10"
	w.panes[399] = tmuxdesk.PaneOwner{Session: "work", PaneID: "%5"}
	r := Scan(w.sys())
	moved, _ := sessionOf(r, 100)
	taken, _ := sessionOf(r, 400)
	if moved.Action != CannotMove || !strings.HasPrefix(moved.Why, "it runs in your home folder, which setup never makes a project, and a move needs one; once you quit it, continue it yourself: cd "+w.home+" && claude --resume "+conv) {
		t.Errorf("a move from the home folder = %+v", moved)
	}
	if taken.Action != CannotMove || taken.Why != "it runs in your home folder, which setup never makes a project; Arbor lists it under Other as it is" {
		t.Errorf("a take-over in the home folder = %+v", taken)
	}
	var b strings.Builder
	Write(&b, r, w.home, now, WriteOptions{Asking: true})
	if !strings.Contains(b.String(), "can't be moved: it runs in your home folder") {
		t.Errorf("checklist:\n%s", b.String())
	}
	ws := workspace.Open(w.arbor)
	taken.Action, taken.Why = AdoptInPlace, ""
	res, err := ApplyChoice(ws, w.sys(), Choice{Adopt: []Session{taken}})
	if err != nil || len(res.Adopted) != 0 || len(res.SessionFailed) != 1 {
		t.Errorf("ApplyChoice took it over: %+v %v", res, err)
	}
	if _, found, _ := ws.FindProject(w.home); found {
		t.Errorf("the home folder became a project")
	}
}

// TestUndoClearsDropped: --undo clears the list of dropped moves, also when
// no move waits.
func TestUndoClearsDropped(t *testing.T) {
	mw := newMoveWorld(t)
	ws := workspace.Open(mw.arbor)
	if err := noteDropped(ws, []DroppedMove{{SessionID: conv, Cwd: mw.repo, Why: "x", At: now}}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := UndoAll(ws, mw.sysNow(), func(workspace.Project, []string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	if d, _ := LoadDropped(mw.arbor, now); len(d) != 0 {
		t.Errorf("undo kept the dropped list: %+v", d)
	}
	if _, err := os.Stat(MovesPath(mw.arbor)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("pending-moves.json stays after undo: %v", err)
	}

	// With a move waiting as well.
	mw.ask()
	if err := noteDropped(ws, []DroppedMove{{SessionID: "11112222-3333-4444", Cwd: mw.repo, Why: "x", At: now}}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := UndoAll(ws, mw.sysNow(), func(workspace.Project, []string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	if d, _ := LoadDropped(mw.arbor, now); len(d) != 0 || len(mw.moves()) != 0 {
		t.Errorf("after undo: dropped %+v, moves %+v", d, mw.moves())
	}
}

// TestDroppedCapped: a file with more dropped entries than setup keeps (a
// forged one) is read and printed only up to maxDropped, the newest.
func TestDroppedCapped(t *testing.T) {
	mw := newMoveWorld(t)
	var many []DroppedMove
	for i := 0; i < maxDropped+10; i++ {
		many = append(many, DroppedMove{SessionID: fmt.Sprintf("%08d-0000-4000", i), Cwd: mw.repo, Why: "x", At: now})
	}
	data, _ := json.Marshal(movesFile{Dropped: many})
	if err := os.MkdirAll(mw.arbor, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(MovesPath(mw.arbor), data, 0o600); err != nil {
		t.Fatal(err)
	}
	d, err := LoadDropped(mw.arbor, now)
	if err != nil || len(d) != maxDropped || d[0].SessionID != many[len(many)-1].SessionID {
		t.Fatalf("read %d entries (%v), want the newest %d", len(d), err, maxDropped)
	}
	var b strings.Builder
	Write(&b, Report{Dropped: many}, mw.home, now, WriteOptions{})
	if n := strings.Count(b.String(), "claude --resume "); n != maxDropped || !strings.Contains(b.String(), fmt.Sprintf("Moves dropped lately: %d", maxDropped)) {
		t.Errorf("printed %d commands, want %d:\n%s", n, maxDropped, b.String())
	}
}

// TestPrintableDropsFormatCharacters: text from the file loses format and
// separator characters (U+202E turns the text after it around, U+2028 and
// U+2029 break lines), and a path with one is not listed.
func TestPrintableDropsFormatCharacters(t *testing.T) {
	for _, r := range []rune{0x202e, 0x200b, 0x2066, 0xfeff, 0x2028, 0x2029, 0x1b, 0x9b} {
		s := "a" + string(r) + "b"
		if got := printable(s); got != "a b" {
			t.Errorf("printable(%U) = %q", r, got)
		}
		if plainPath("/home/x" + string(r) + "y") {
			t.Errorf("a path with %U is plain", r)
		}
	}
	if got := printable("café ok"); got != "café ok" {
		t.Errorf("plain text changed: %q", got)
	}
}

func TestDroppedMoveKeptWhileTheSetupLockIsBusy(t *testing.T) {
	mw := newMoveWorld(t)
	mw.ask()
	mw.startErr = errors.New("tmux said no")
	var lock *workspace.Lock
	mw.during = func() {
		var err error
		if lock, err = workspace.Open(mw.arbor).LockSetup(); err != nil {
			t.Error(err)
		}
	}
	mv := mw.mover()
	out := mw.carryOut(mv)
	if len(out) != 1 || out[0].Kind != MoveDropped {
		t.Fatalf("outcomes %+v", out)
	}
	if d, _ := LoadDropped(mw.arbor, mw.clock); len(d) != 0 {
		t.Fatalf("listed while the lock was busy: %+v", d)
	}
	if !mv.HasUnnoted() {
		t.Fatal("a dropped move that could not be listed is forgotten")
	}
	lock.Release()
	mw.during = nil
	mv.Pass(context.Background())
	d, _ := LoadDropped(mw.arbor, mw.clock)
	if len(d) != 1 || d[0].SessionID != conv {
		t.Errorf("the dropped list after the lock was free: %+v", d)
	}
	if mv.HasUnnoted() {
		t.Error("still waiting to be listed")
	}
}

func TestKeptDroppedMoveIsListedWhenNoMoveIsPending(t *testing.T) {
	mw := newMoveWorld(t)
	mv := mw.mover()
	d := DroppedMove{SessionID: conv, Cwd: mw.repo, Why: "x", At: mw.clock}
	mv.unnoted = []DroppedMove{d}
	mv.hasUnnoted.Store(true)
	if Pending(mw.arbor) {
		t.Fatal("a pending file exists")
	}
	if !mv.HasUnnoted() {
		t.Fatal("a kept entry does not make a pass due")
	}
	mv.Pass(context.Background())
	if got, _ := LoadDropped(mw.arbor, mw.clock); len(got) != 1 || got[0].SessionID != conv {
		t.Errorf("dropped list = %+v", got)
	}
	if mv.HasUnnoted() {
		t.Error("still kept after it was listed")
	}
}
