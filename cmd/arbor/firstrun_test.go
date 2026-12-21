package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/setupscan"
)

// offerWorld is a firstRunOffer on a temp Arbor home with a fake scan; it
// counts scans and checklists and keeps the log lines.
type offerWorld struct {
	home      string
	out       bytes.Buffer
	scans     int
	checklist int
	repairs   int
	steps     []string // "repair", "checklist" in the order they ran
	decided   bool     // what the checklist reports (a y there)
	quit      bool     // what the Ctrl-C undo reports
	logs      []string
	asked     int
	undone    int
}

func (w *offerWorld) offer(input string, r setupscan.Report, scanErr error, scanTakes time.Duration) firstRunOffer {
	return firstRunOffer{
		home:     w.home,
		userHome: "/Users/someone",
		in:       bufio.NewReader(strings.NewReader(input)),
		out:      &w.out,
		scan: func(context.Context) (setupscan.Report, error) {
			w.scans++
			time.Sleep(scanTakes)
			return r, scanErr
		},
		wait: 200 * time.Millisecond,
		repair: func() {
			w.repairs++
			w.steps = append(w.steps, "repair")
		},
		checklist: func(*bufio.Reader) bool {
			w.checklist++
			w.steps = append(w.steps, "checklist")
			return w.decided
		},
		asking: func() func() bool {
			w.asked++
			return func() bool { w.undone++; return w.quit }
		},
		log: func(text string) { w.logs = append(w.logs, text) },
		now: func() time.Time { return time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC) },
	}
}

func newOfferWorld(t *testing.T) *offerWorld {
	return &offerWorld{home: filepath.Join(t.TempDir(), "arbor"), decided: true}
}

// somethingToBring is a report with one folder to add and one session.
func somethingToBring() setupscan.Report {
	return setupscan.Report{
		Folders:  []setupscan.Folder{{Path: "/Users/someone/code/web-app", Git: true, Tick: true}},
		Sessions: []setupscan.Session{{PID: 7, Start: "x", SessionID: "s1", Cwd: "/Users/someone/code/web-app", Action: setupscan.MoveWhenQuit}},
	}
}

func (w *offerWorld) remembered(t *testing.T) (string, bool) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(w.home, OfferFile))
	if errors.Is(err, os.ErrNotExist) {
		return "", false
	}
	if err != nil {
		t.Fatal(err)
	}
	var a offerAnswer
	if err := json.Unmarshal(data, &a); err != nil {
		t.Fatal(err)
	}
	return a.Answer, true
}

func TestOfferYesRunsTheChecklistAndIsRemembered(t *testing.T) {
	w := newOfferWorld(t)
	o := w.offer("y\n\n", somethingToBring(), nil, 0)
	if quit := o.run(); quit {
		t.Error("y made Arbor quit")
	}
	// The PATH repair runs after the y, right before the checklist, never
	// during the scan.
	if !strings.Contains(w.out.String(), lookingAgain) {
		t.Errorf("nothing said while the repair and the scan run:\n%s", w.out.String())
	}
	if strings.Join(w.steps, " ") != "repair checklist" {
		t.Errorf("after y: %v, want the repair, then the checklist", w.steps)
	}
	// The checklist's result stays readable until Enter, and Enter was read.
	if !strings.HasSuffix(w.out.String(), "Press Enter to open Arbor. ") {
		t.Errorf("after the checklist:\n%s", w.out.String())
	}
	if rest, _ := o.in.ReadString('\n'); rest != "" {
		t.Errorf("the Enter after the checklist was not read: %q left", rest)
	}
	out := w.out.String()
	for _, want := range []string{
		"It found Claude Code work on this computer that it can bring in",
		"Folders you worked in over the last 14 days: 1 would become a project",
		"~/code/web-app",
		"Claude sessions running now: 1",
		"Nothing changes until you say yes in the checklist.",
		"n or Enter: not now (\"arbor setup\" shows it any time)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the offer does not say %q:\n%s", want, out)
		}
	}
	if w.checklist != 1 {
		t.Errorf("y ran the checklist %d times, want 1", w.checklist)
	}
	if a, ok := w.remembered(t); !ok || a != "yes" {
		t.Errorf("remembered %q (%v), want yes", a, ok)
	}
	if w.asked != 1 || w.undone != 1 {
		t.Errorf("Ctrl-C at the question: set %d, undone %d, want 1 and 1", w.asked, w.undone)
	}
	if info, err := os.Stat(filepath.Join(w.home, OfferFile)); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("setup-offer.json: %v %v, want mode 0600", info, err)
	}
}

func TestOfferNoOrEnterIsRememberedAndNeverAskedAgain(t *testing.T) {
	for _, input := range []string{"n\n", "\n", "no\n", "maybe\nn\n"} {
		w := newOfferWorld(t)
		w.offer(input, somethingToBring(), nil, 0).run()
		if w.checklist != 0 || w.repairs != 0 {
			t.Errorf("%q ran the checklist %d times, the PATH repair %d times", input, w.checklist, w.repairs)
		}
		if strings.Contains(w.out.String(), "Press Enter") {
			t.Errorf("%q asks for Enter before Arbor:\n%s", input, w.out.String())
		}
		if a, ok := w.remembered(t); !ok || a != "no" {
			t.Errorf("%q: remembered %q (%v), want no", input, a, ok)
		}
		// A second start: the home is not fresh, so no scan and no word.
		w.out.Reset()
		w.offer("y\n", somethingToBring(), nil, 0).run()
		if w.scans != 1 || w.out.Len() != 0 {
			t.Errorf("%q: the second start scanned %d times in all and said %q", input, w.scans, w.out.String())
		}
	}
	w := newOfferWorld(t)
	w.offer("maybe\nn\n", somethingToBring(), nil, 0).run()
	if !strings.Contains(w.out.String(), "Type y or n (Enter: not now).") {
		t.Errorf("an unknown answer is not asked again:\n%s", w.out.String())
	}
}

func TestOfferEndOfInputRemembersNothing(t *testing.T) {
	w := newOfferWorld(t)
	w.offer("", somethingToBring(), nil, 0).run()
	if _, ok := w.remembered(t); ok || w.checklist != 0 {
		t.Errorf("the input ended: remembered %v, checklist %d", ok, w.checklist)
	}
	if !freshHome(w.home) {
		t.Errorf("the input ended, but the home is not fresh any more")
	}
}

func TestNoOfferWhenTheScanFindsNothing(t *testing.T) {
	w := newOfferWorld(t)
	w.offer("y\n", setupscan.Report{Problems: []string{"x"}}, nil, 0).run()
	if w.out.Len() != 0 || len(w.logs) != 0 || w.checklist != 0 {
		t.Errorf("nothing found: said %q, logged %v, checklist %d", w.out.String(), w.logs, w.checklist)
	}
	if _, ok := w.remembered(t); ok {
		t.Errorf("nothing found, but an answer was remembered")
	}
}

func TestOfferSkippedOnASlowOrFailingScan(t *testing.T) {
	cases := []struct {
		name  string
		err   error
		takes time.Duration
		want  string
	}{
		{"slow", nil, 2 * time.Second, "took longer than"},
		{"failing", errors.New("no home"), 0, "the scan failed (no home)"},
	}
	for _, c := range cases {
		w := newOfferWorld(t)
		start := time.Now()
		w.offer("y\n", somethingToBring(), c.err, c.takes).run()
		if took := time.Since(start); took > time.Second {
			t.Errorf("%s: the offer held Arbor up for %s", c.name, took)
		}
		if w.out.Len() != 0 || w.checklist != 0 {
			t.Errorf("%s: said %q on screen, checklist %d", c.name, w.out.String(), w.checklist)
		}
		if len(w.logs) != 1 || !strings.Contains(w.logs[0], c.want) {
			t.Errorf("%s: logged %q, want one line with %q", c.name, w.logs, c.want)
		}
		if _, ok := w.remembered(t); ok {
			t.Errorf("%s: an answer was remembered", c.name)
		}
	}
	// A scan that panics is a failing scan.
	w := newOfferWorld(t)
	o := w.offer("y\n", somethingToBring(), nil, 0)
	o.scan = func(context.Context) (setupscan.Report, error) { panic("boom") }
	o.run()
	if w.out.Len() != 0 || len(w.logs) != 1 || !strings.Contains(w.logs[0], "boom") {
		t.Errorf("panicking scan: said %q, logged %q", w.out.String(), w.logs)
	}
}

func TestNoOfferInAUsedHome(t *testing.T) {
	for _, file := range []string{"projects.json", "setup.json", OfferFile, "settings.json", "roles"} {
		w := newOfferWorld(t)
		if err := os.MkdirAll(w.home, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(w.home, file), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		w.offer("y\n", somethingToBring(), nil, 0).run()
		if w.scans != 0 || w.out.Len() != 0 {
			t.Errorf("home with %s: scanned %d times, said %q", file, w.scans, w.out.String())
		}
	}
	w := newOfferWorld(t)
	if !freshHome(w.home) {
		t.Errorf("a missing home is not fresh")
	}
	if err := os.MkdirAll(w.home, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.home, ".DS_Store"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if !freshHome(w.home) {
		t.Errorf("an empty home (a .DS_Store aside) is not fresh")
	}
}

func TestOfferOnlyForPlainArborInATerminal(t *testing.T) {
	cases := []struct {
		args        []string
		stdin, tout bool
		want        bool
	}{
		{nil, true, true, true},
		{nil, false, true, false},
		{nil, true, false, false},
		{[]string{"setup"}, true, true, false},
		{[]string{"desk"}, true, true, false},
		{[]string{"attach", "%1"}, true, true, false},
		{[]string{"list"}, true, true, false},
	}
	for _, c := range cases {
		if got := wantsOffer(c.args, c.stdin, c.tout); got != c.want {
			t.Errorf("wantsOffer(%v, %v, %v) = %v, want %v", c.args, c.stdin, c.tout, got, c.want)
		}
	}
}

func TestOfferNamesAtMostFiveFolders(t *testing.T) {
	var r setupscan.Report
	for _, name := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		r.Folders = append(r.Folders, setupscan.Folder{Path: "/Users/someone/" + name})
	}
	var b bytes.Buffer
	writeOffer(&b, r, "/Users/someone")
	if !strings.Contains(b.String(), "~/e") || strings.Contains(b.String(), "~/f") || !strings.Contains(b.String(), "and 2 more") {
		t.Errorf("seven folders:\n%s", b.String())
	}
	if strings.Contains(b.String(), "sessions running") {
		t.Errorf("no session, but a sessions line:\n%s", b.String())
	}
}

func TestOfferNamesTheClaudeFolderWhenElsewhere(t *testing.T) {
	r := setupscan.Report{ClaudeDir: "/Users/someone/work/claude", Folders: []setupscan.Folder{{Path: "/Users/someone/a"}}}
	var b bytes.Buffer
	writeOffer(&b, r, "/Users/someone")
	if !strings.Contains(b.String(), "Claude Code's files are read from ~/work/claude (CLAUDE_CONFIG_DIR).") {
		t.Errorf("the offer does not name the folder:\n%s", b.String())
	}
	r.ClaudeDir = "/Users/someone/.claude"
	b.Reset()
	writeOffer(&b, r, "/Users/someone")
	if strings.Contains(b.String(), "CLAUDE_CONFIG_DIR") {
		t.Errorf("the offer names ~/.claude:\n%s", b.String())
	}
}

// q in the checklist after y leaves without deciding: nothing is remembered.
func TestOfferYesThenQuitInTheChecklistRemembersNothing(t *testing.T) {
	w := newOfferWorld(t)
	w.decided = false
	w.offer("y\n\n", somethingToBring(), nil, 0).run()
	if w.checklist != 1 {
		t.Fatalf("checklist ran %d times", w.checklist)
	}
	if a, ok := w.remembered(t); ok {
		t.Errorf("left the checklist with q, but remembered %q", a)
	}
}

// Ctrl-C at the question: Arbor quits, nothing is remembered, nothing runs.
func TestOfferCtrlCAtTheQuestionQuits(t *testing.T) {
	w := newOfferWorld(t)
	w.quit = true
	if quit := w.offer("\n", somethingToBring(), nil, 0).run(); !quit {
		t.Error("Ctrl-C at the question did not make Arbor quit")
	}
	if _, ok := w.remembered(t); ok || w.checklist != 0 || w.repairs != 0 {
		t.Errorf("Ctrl-C: remembered %v, checklist %d, repair %d", ok, w.checklist, w.repairs)
	}
}

// A scan given up on is cancelled: its context ends right after the wait.
func TestOfferCancelsASlowScan(t *testing.T) {
	cancelled := make(chan time.Duration, 1)
	start := time.Now()
	_, err := scanWithin(func(ctx context.Context) (setupscan.Report, error) {
		<-ctx.Done()
		cancelled <- time.Since(start)
		return setupscan.Report{}, ctx.Err()
	}, 100*time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "took longer than") {
		t.Fatalf("err = %v", err)
	}
	select {
	case took := <-cancelled:
		if took > 2*time.Second {
			t.Errorf("the scan was cancelled only after %s", took)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the slow scan's context was never cancelled")
	}
}

// The start outside tmux hands what it found about its terminal to the Arbor
// it starts in tmux, and that one follows it.
func TestOfferHandoffThroughTheTmuxStart(t *testing.T) {
	if offerHandoff(true, true) != "ask" || offerHandoff(false, true) != "skip" || offerHandoff(true, false) != "skip" {
		t.Error("offerHandoff")
	}
	cases := []struct {
		handoff        string
		in, out        bool
		ok, relaunched bool
	}{
		{"", true, true, true, false},
		{"ask", true, true, true, true},
		{"skip", true, true, false, true}, // "arbor </dev/null" outside tmux: the pane is a terminal, the person was not
		{"ask", false, true, false, true},
	}
	for _, c := range cases {
		ok, relaunched := offerAllowed(c.handoff, nil, c.in, c.out)
		if ok != c.ok || relaunched != c.relaunched {
			t.Errorf("offerAllowed(%q, %v, %v) = %v, %v; want %v, %v", c.handoff, c.in, c.out, ok, relaunched, c.ok, c.relaunched)
		}
	}
	if ok, _ := offerAllowed("ask", []string{"setup"}, true, true); ok {
		t.Error("a subcommand may make the offer")
	}
	cmd := strings.Join(selfStart{Exe: "/bin/arbor", Offer: "skip"}.arborCommand(), " ")
	if !strings.Contains(cmd, OfferEnv+"=skip /bin/arbor") {
		t.Errorf("the tmux pane's command does not hand the finding on: %s", cmd)
	}
	if cmd := strings.Join(selfStart{Exe: "/bin/arbor"}.arborCommand(), " "); strings.Contains(cmd, OfferEnv) {
		t.Errorf("nothing to hand on, but: %s", cmd)
	}
}

// Every folder the offer names either counts as one that would become a
// project or says the checklist's reason why not.
func TestOfferSaysWhyAFolderIsNotTicked(t *testing.T) {
	r := setupscan.Report{Folders: []setupscan.Folder{
		{Path: "/Users/someone/web", Git: true, Tick: true},
		{Path: "/Users/someone/notes", Why: "not a git repository"},
	}}
	var b bytes.Buffer
	writeOffer(&b, r, "/Users/someone")
	s := b.String()
	if !strings.Contains(s, "1 would become a project") || !strings.Contains(s, "    ~/web\n") || !strings.Contains(s, "~/notes: not a git repository, so not ticked") {
		t.Errorf("the offer:\n%s", s)
	}
}

// syncBuffer is a bytes.Buffer safe for the signal goroutine.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// In a pane that closes when Arbor ends, Ctrl-C at the question says so and
// waits for Enter (the undo then reports quit); with no Ctrl-C it reports
// none.
func TestQuitOnInterruptInAClosingPane(t *testing.T) {
	var out syncBuffer
	done := quitOnInterrupt(&out, false)
	if done() {
		t.Error("no Ctrl-C, but quit")
	}
	done = quitOnInterrupt(&out, true)
	if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(out.String(), "Press Enter to close.") {
		if time.Now().After(deadline) {
			t.Fatalf("after Ctrl-C:\n%s", out.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !done() {
		t.Error("Ctrl-C, but no quit")
	}
	if !strings.Contains(out.String(), quitLine) {
		t.Errorf("after Ctrl-C:\n%s", out.String())
	}
}

// standInSystem is a setup System on temp folders that finds one folder
// worked in lately and counts every program it is asked to look up or run.
type standInSystem struct {
	mu                   sync.Mutex
	lookups, runs, close int
}

func (s *standInSystem) system(t *testing.T, arborHome string) setupscan.System {
	t.Helper()
	user := t.TempDir()
	claudeDir := filepath.Join(user, ".claude")
	worked := t.TempDir()
	transcript := filepath.Join(claudeDir, "projects", "proj", "a1.jsonl")
	if err := os.MkdirAll(filepath.Dir(transcript), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(transcript, []byte("{\"type\":\"user\",\"cwd\":\""+worked+"\"}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return setupscan.System{
		UserHome: user, ClaudeDir: claudeDir, ArborHome: arborHome, Now: time.Now,
		LookPath: func(name string) (string, error) {
			s.mu.Lock()
			s.lookups++
			s.mu.Unlock()
			return exec.LookPath(name)
		},
		Run: func(bin string, args ...string) (string, error) {
			s.mu.Lock()
			s.runs++
			s.mu.Unlock()
			out, err := exec.Command(bin, args...).CombinedOutput()
			return string(out), err
		},
		Procs: func() ([]setupscan.Proc, error) { return nil, nil },
		Argv:  func(int) ([]string, error) { return nil, errors.New("none") },
		Cwd:   func(int) (string, error) { return "", errors.New("none") },
	}
}

func (s *standInSystem) counts() (int, int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lookups, s.runs, s.close
}

// swapOfferSystem makes the offer scan sys and use repair, for one test.
func swapOfferSystem(t *testing.T, sys setupscan.System, repair func()) {
	oldSys, oldRepair := offerSystem, offerPathRepair
	offerSystem = func(context.Context, string) (setupscan.System, error) { return sys, nil }
	offerPathRepair = repair
	t.Cleanup(func() { offerSystem, offerPathRepair = oldSys, oldRepair })
}

// The offer's own scan only counts what there is to bring in: it looks up
// and runs no program (no claude or git --version before a yes).
func TestOfferScanChecksNoProgram(t *testing.T) {
	home := filepath.Join(t.TempDir(), "arbor")
	var stand standInSystem
	swapOfferSystem(t, stand.system(t, home), func() { t.Error("the offer's scan repaired PATH") })
	o := realFirstRunOffer("", home, "/Users/someone", false, bufio.NewReader(strings.NewReader("")), io.Discard, io.Discard)
	r, err := o.scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Folders) != 1 || len(r.Requirements) != 0 {
		t.Errorf("the offer's scan found %d folders and %d program checks, want 1 and 0", len(r.Folders), len(r.Requirements))
	}
	if l, runs, c := stand.counts(); l+runs+c != 0 {
		t.Errorf("the offer's scan looked up %d programs, ran %d, checked /close %d times", l, runs, c)
	}
}

// In a pane whose PATH has no claude, the repair after y finds it, and the
// checklist (a new scan on the repaired PATH) says claude is there.
func TestOfferChecklistSeesTheRepairedPath(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\necho '2.1.0 (Claude Code)'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "/usr/bin:/bin")
	if _, err := exec.LookPath("claude"); err == nil {
		t.Skip("this computer has a claude in /usr/bin or /bin")
	}
	home := filepath.Join(t.TempDir(), "arbor")
	var stand standInSystem
	repaired := 0
	swapOfferSystem(t, stand.system(t, home), func() {
		repaired++
		os.Setenv("PATH", bin+":/usr/bin:/bin") // t.Setenv above puts it back
	})
	var out bytes.Buffer
	// y at the offer, q in the checklist, Enter to open Arbor.
	o := realFirstRunOffer("", home, "/Users/someone", false, bufio.NewReader(strings.NewReader("y\nq\n\n")), &out, io.Discard)
	o.wait = 10 * time.Second
	o.run()
	if repaired != 1 {
		t.Errorf("PATH repaired %d times, want 1", repaired)
	}
	if s := out.String(); !strings.Contains(s, "ok       claude: 2.1.0 (Claude Code)") || strings.Contains(s, "missing  claude") {
		t.Errorf("the checklist after the repair:\n%s", s)
	}
}

// Main reads the first start's finding and removes it from Arbor's own
// environment, so nothing Arbor starts inherits it.
func TestTakeOfferEnvRemovesIt(t *testing.T) {
	t.Setenv(OfferEnv, "skip")
	if v := takeOfferEnv(); v != "skip" {
		t.Errorf("takeOfferEnv() = %q, want skip", v)
	}
	if _, set := os.LookupEnv(OfferEnv); set {
		t.Errorf("%s is still in the environment", OfferEnv)
	}
	if v := takeOfferEnv(); v != "" {
		t.Errorf("a second read gave %q", v)
	}
}

// The start main makes outside tmux hands what it found about its terminal
// to the pane's Arbor.
func TestMainSelfStartHandsTheOfferOn(t *testing.T) {
	for _, c := range []struct {
		in, out bool
		want    string
	}{{true, true, "ask"}, {false, true, "skip"}, {true, false, "skip"}} {
		s := mainSelfStart([]string{"--session", "x"}, true, "/w", "/bin/arbor", c.in, c.out)
		if strings.Join(s.Args, " ") != "--session x" || !s.NoTmux || s.Cwd != "/w" || s.Exe != "/bin/arbor" || s.LookPath == nil {
			t.Errorf("mainSelfStart = %+v", s)
		}
		cmd := strings.Join(s.arborCommand(), " ")
		if !strings.Contains(cmd, OfferEnv+"="+c.want+" /bin/arbor --session x") {
			t.Errorf("terminal in %v, out %v: %s", c.in, c.out, cmd)
		}
	}
}
