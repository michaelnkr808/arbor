package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/michaelnkr808/arbor/internal/programs"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/michaelnkr808/arbor/internal/app"
	"github.com/michaelnkr808/arbor/internal/setupscan"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// The first-run offer: bring existing Claude Code work in without having to
// know "arbor setup" exists.
//
// The idea in plain words: the very first time someone runs plain "arbor"
// (no subcommand, in a terminal) in an Arbor home that has never been used,
// Arbor runs setup's scan, and when it finds something to bring in it says
// so in a few lines before the full-screen app starts and asks once. y goes
// through the same checklist "arbor setup" shows; n or Enter is "not now".
// The answer is remembered in setup-offer.json in Arbor's home once the flow
// has ended (n at once, y once the checklist has ended), so the offer never
// shows again; Ctrl-C at the question or in the checklist quits and
// remembers nothing. A scan that finds nothing, fails or is slow skips the
// offer with no word on screen (a slow or failed one writes one daily-log
// line): the offer never stands between a person and Arbor. The scan only
// reads: no PATH repair, no shell; given up on, it is cancelled and starts
// nothing more.
//
// The offer needs a person at the terminal "arbor" was typed in. Started
// outside tmux, Arbor starts itself again in a new tmux session, whose pane
// is a terminal whatever the first one was: the first start decides, and
// hands its answer to the second in OfferEnv.

// OfferFile is where the answer to the first-run offer is remembered, in
// Arbor's home.
const OfferFile = "setup-offer.json"

// offerScanWait is how long the offer waits for setup's scan before it gives
// up and Arbor starts as usual (a scenario build may lengthen it).
var offerScanWait = 3 * time.Second

// OfferEnv carries the first start's finding into the Arbor it starts in a
// new tmux session: "ask" when its input and output were a terminal (and the
// pane closes when that Arbor ends), "skip" when not. Main reads it and
// removes it from its own environment, so nothing Arbor starts inherits it.
const OfferEnv = "ARBOR_SETUP_OFFER"

// takeOfferEnv reads OfferEnv and removes it from this process's
// environment, so nothing Arbor starts inherits it.
func takeOfferEnv() string {
	v := os.Getenv(OfferEnv)
	_ = os.Unsetenv(OfferEnv)
	return v
}

// offerHandoff is the OfferEnv value a first start hands on.
func offerHandoff(stdinTerminal, stdoutTerminal bool) string {
	if stdinTerminal && stdoutTerminal {
		return "ask"
	}
	return "skip"
}

// offerAllowed reports whether this start may make the offer: wantsOffer,
// unless the start that relaunched it found no person at its terminal
// (handoff "skip"). relaunched says a first start started this one in a new
// tmux session (handoff set), whose pane closes when Arbor ends.
func offerAllowed(handoff string, args []string, stdinTerminal, stdoutTerminal bool) (ok, relaunched bool) {
	switch handoff {
	case "skip":
		return false, true
	case "ask":
		relaunched = true
	}
	return wantsOffer(args, stdinTerminal, stdoutTerminal), relaunched
}

// offerAnswer is the JSON of setup-offer.json.
type offerAnswer struct {
	Answer string    `json:"answer"` // "yes" or "no"
	At     time.Time `json:"at"`
}

// freshHome reports whether the Arbor home home has never been used: there
// is no such folder, or it holds nothing at all (a Finder .DS_Store aside).
// That covers every condition of the offer at once: no project on the list
// (projects.json), the offer never answered (setup-offer.json), setup never
// applied (setup.json), and no earlier Arbor start of any version (each one
// writes its roles folder), so someone who already uses Arbor, also with no
// project of their own, never sees it.
func freshHome(home string) bool {
	entries, err := os.ReadDir(home)
	if errors.Is(err, fs.ErrNotExist) {
		return true
	}
	if err != nil {
		return false // can't tell: don't ask
	}
	for _, e := range entries {
		if e.Name() != ".DS_Store" {
			return false
		}
	}
	return true
}

// wantsOffer reports whether this start may make the offer at all: plain
// "arbor" (args are the words left after the flags: none) with both its
// input and its output a terminal.
func wantsOffer(args []string, stdinTerminal, stdoutTerminal bool) bool {
	return len(args) == 0 && stdinTerminal && stdoutTerminal
}

// saveOfferAnswer remembers the answer in setup-offer.json: written through
// a temporary file linked into place (an answer already there is kept), readable by the user only, as Arbor's
// other files are.
func saveOfferAnswer(home string, yes bool, now time.Time) error {
	a := offerAnswer{Answer: "no", At: now}
	if yes {
		a.Answer = "yes"
	}
	data, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(home, "setup-offer-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // gone once linked; removes it on a failure
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Link(tmp.Name(), filepath.Join(home, OfferFile)); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	return nil
}

// firstRunOffer is the offer with everything it touches given, so a test can
// drive it.
type firstRunOffer struct {
	home     string // Arbor's home
	userHome string // the user's home folder (paths are written as ~/...)
	in       *bufio.Reader
	out      io.Writer
	// scan is setup's scan (setupscan.Scan of this computer, tied to ctx:
	// once ctx is cancelled it starts no program any more); wait is how long
	// the offer waits for it.
	scan func(ctx context.Context) (setupscan.Report, error)
	wait time.Duration
	// repair is setup's PATH repair (it may start the login shell), made
	// after a y right before the checklist, as "arbor setup" makes it.
	repair func()
	// checklist is setup's own checklist, run after a y and the repair: it
	// scans again (the whole scan, with the checks of the programs Arbor
	// needs, on the repaired PATH) and asks. It reports whether the person
	// decided there (y, whatever was ticked); q or the end of the input is
	// leaving without deciding. A Ctrl-C in it quits the program, as in
	// "arbor setup".
	checklist func(in *bufio.Reader) (decided bool)
	// scanning is called right before the quick scan and returns its undo:
	// the program makes Ctrl-C end what the scan started and quit there
	// (nil: nothing).
	scanning func() (undo func())
	// asking is called right before the question and returns its undo,
	// which reports whether Ctrl-C was pressed meanwhile and Arbor must quit
	// (nil: nothing). The program makes Ctrl-C quit there.
	asking func() (done func() (quit bool))
	log    func(text string) // one daily-log line
	now    func() time.Time
	// found is called when the scan found nothing to bring in (nil: nothing).
	found func()
}

// run makes the offer when the home is fresh and the scan finds something to
// bring in, and returns once Arbor may start; quit says Ctrl-C was pressed at
// the question and Arbor must quit instead (nothing was written).
func (o firstRunOffer) run() (quit bool) {
	if !freshHome(o.home) {
		return false
	}
	undoScan := func() {}
	if o.scanning != nil {
		undoScan = o.scanning()
	}
	r, err := scanWithin(o.scan, o.wait)
	undoScan()
	if err != nil {
		o.log("The offer to bring in existing Claude Code work was skipped: " + err.Error() + ". \"arbor setup\" shows it.")
		return false
	}
	if len(setupscan.Items(r)) == 0 {
		if o.found != nil {
			o.found()
		}
		return false // nothing to bring in: no offer
	}
	writeOffer(o.out, r, o.userHome)
	done := func() bool { return false }
	if o.asking != nil {
		done = o.asking()
	}
	yes, answered := askOffer(o.in, o.out)
	if done() { // from here on Ctrl-C is the checklist's, or Arbor's own
		return true
	}
	if !answered {
		return false // the input ended: nothing to remember
	}
	if !yes {
		o.save(false)
		return false
	}
	// The PATH repair and the whole scan can take a few seconds.
	fmt.Fprintln(o.out, lookingAgain)
	o.repair()
	if o.checklist(o.in) {
		o.save(true) // left with q: nothing decided, nothing remembered
	}
	// The checklist's last lines say what it changed and how to undo it:
	// they stay readable until Enter (the full screen would cover them).
	fmt.Fprintln(o.out)
	fmt.Fprint(o.out, "Press Enter to open Arbor. ")
	if _, err := o.in.ReadString('\n'); err != nil {
		fmt.Fprintln(o.out)
	}
	return false
}

// lookingAgain is said after y, while the PATH repair and the whole scan
// run, so the wait does not look like a hang.
const lookingAgain = "Looking again, for the whole checklist: this can take a few seconds."

// save remembers the answer; a failure is a log line, never a stop.
func (o firstRunOffer) save(yes bool) {
	if err := saveOfferAnswer(o.home, yes, o.now()); err != nil {
		o.log("Could not remember the answer to the offer to bring in existing Claude Code work: " + err.Error())
	}
}

// scanWithin runs scan, and gives up after wait: then the scan's context is
// cancelled, so it starts no program any more and one still running is
// stopped (what is left of it only reads files, and its result is dropped).
// A panic in the scan is an error.
func scanWithin(scan func(ctx context.Context) (setupscan.Report, error), wait time.Duration) (setupscan.Report, error) {
	type result struct {
		r   setupscan.Report
		err error
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan result, 1) // buffered: a scan that ends late never blocks
	go func() {
		defer func() {
			if p := recover(); p != nil {
				done <- result{err: fmt.Errorf("the scan failed (%v)", p)}
			}
		}()
		r, err := scan(ctx)
		if err != nil {
			err = fmt.Errorf("the scan failed (%w)", err)
		}
		done <- result{r: r, err: err}
	}()
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case res := <-done:
		return res.r, res.err
	case <-timer.C:
		return setupscan.Report{}, fmt.Errorf("the scan took longer than %s", wait)
	}
}

// maxOfferFolders is how many folders the offer names before "and N more".
const maxOfferFolders = 5

// writeOffer is the offer's few lines before the question: what the scan
// found, in setup's own words (its checklist's headings), and that nothing
// changes before a yes in the checklist.
func writeOffer(w io.Writer, r setupscan.Report, home string) {
	p := func(format string, a ...any) { fmt.Fprintf(w, format+"\n", a...) }
	p("Welcome to Arbor. It found Claude Code work on this computer that it can bring in:")
	p("  %s", programs.Without(programs.SetupScan))
	if line := setupscan.ClaudeFolderLine(r, home); line != "" {
		p("  %s", line)
	}
	if len(r.Folders) > 0 {
		p("  %s", setupscan.FoldersHeading(r))
		for i, f := range r.Folders {
			if i == maxOfferFolders {
				p("    and %d more", len(r.Folders)-maxOfferFolders)
				break
			}
			if f.Tick {
				p("    %s", setupscan.Tilde(f.Path, home))
			} else {
				// The checklist's own reason, so the count above adds up.
				p("    %s: %s, so not ticked", setupscan.Tilde(f.Path, home), f.Why)
			}
		}
	}
	if len(r.Sessions) > 0 {
		p("  %s", setupscan.SessionsHeading(r, false))
	}
	p("%s", setupscan.CodexReviewLine(false))
	p("Nothing changes until you say yes in the checklist.")
}

// offerQuestion is the question after the offer's lines.
const offerQuestion = "Go through the checklist now? y: yes; n or Enter: not now (\"arbor setup\" shows it any time) [y/N] "

// askOffer asks the offer's question until it gets an answer: y is yes, n
// or an empty line is no. answered is false when the input ended first.
func askOffer(in *bufio.Reader, out io.Writer) (yes, answered bool) {
	for {
		fmt.Fprint(out, offerQuestion)
		line, err := in.ReadString('\n')
		answer := strings.ToLower(strings.TrimSpace(line))
		switch {
		case answer == "y" || answer == "yes":
			return true, true
		case answer == "n" || answer == "no":
			return false, true
		case answer == "" && err != nil:
			fmt.Fprintln(out)
			return false, false
		case answer == "":
			return false, true
		}
		if err != nil {
			fmt.Fprintln(out)
			return false, false
		}
		fmt.Fprintln(out, "Type y or n (Enter: not now).")
	}
}

// offerSetupOnFirstRun is the offer of this process, on its own terminal:
// called by main right before Arbor's screen starts. relaunched says the pane
// it runs in closes when Arbor ends (a first start made it). It returns
// whether Arbor must quit instead (Ctrl-C at the question), and a line for
// Arbor's first screen when there was nothing to offer ("" for none).
func offerSetupOnFirstRun(configDir string, relaunched bool) (quit bool, note string) {
	home, err := arborHome(configDir)
	if err != nil || !freshHome(home) {
		return false, ""
	}
	userHome, _ := os.UserHomeDir()
	o := realFirstRunOffer(configDir, home, userHome, relaunched, bufio.NewReader(os.Stdin), os.Stdout, os.Stderr)
	o.found = func() { note = firstRunNote() }
	return o.run(), note
}

func firstRunNote() string {
	var here []string
	unscanned := 0
	for _, k := range programs.All() {
		if k.OnPath(nil) {
			here = append(here, k.Name)
			if !k.Has(programs.SetupScan) {
				unscanned++
			}
		}
	}
	if unscanned == 0 {
		return ""
	}
	where := "there"
	if unscanned < len(here) {
		where = "on the others"
	}
	return "Press c to start an agent on " + programs.JoinNames(here, "or") + ". Earlier work " + where + " isn't listed: setup looks for " + programs.With(programs.SetupScan) + " work only"
}

// offerSystem is the System the offer scans (a test swaps in a stand-in);
// offerPathRepair is setup's PATH repair (it may start the login shell).
var (
	offerSystem     = realSetupSystemContext
	offerPathRepair = func() { _ = repairPath(append(startNeeds(os.Getenv), "claude")) }
)

// realFirstRunOffer is the offer of this program for the Arbor home home.
func realFirstRunOffer(configDir, home, userHome string, relaunched bool, in *bufio.Reader, out, errOut io.Writer) firstRunOffer {
	return firstRunOffer{
		home:     home,
		userHome: userHome,
		in:       in,
		out:      out,
		scan: func(ctx context.Context) (setupscan.Report, error) {
			// Only reads, and only what there is to bring in: no PATH
			// repair (it can start the login shell) and no check of the
			// programs Arbor needs (no claude or git run before a yes), so
			// nothing of it touches the terminal or the environment, also
			// once it is given up on.
			sys, err := offerSystem(ctx, configDir)
			if err != nil {
				return setupscan.Report{}, err
			}
			return setupscan.ScanFound(sys), nil
		},
		wait: offerScanWait,
		// The same PATH repair "arbor setup" makes, so the checklist finds
		// what Arbor itself would find.
		repair: offerPathRepair,
		checklist: func(in *bufio.Reader) bool {
			// A new, whole scan on the repaired PATH: the checklist's lines
			// about tmux, claude, git and gh are what "arbor setup" says.
			sys, err := offerSystem(context.Background(), configDir)
			if err != nil {
				fmt.Fprintln(errOut, "arbor setup:", err)
				return false
			}
			defer catchSetupInterrupt(out)()
			_, decided := setupChecklist(setupscan.Scan(sys), false, in, out, errOut, sys)
			return decided
		},
		scanning: endOnInterrupt,
		asking:   func() func() bool { return quitOnInterrupt(out, relaunched) },
		log: func(text string) {
			_ = workspace.Open(home).Append(app.PersonalProject().Name, text)
		},
		now: time.Now,
	}
}

// endOnInterrupt makes Ctrl-C while the offer's quick scan runs end what
// the scan started (its programs run in groups of their own, which a
// terminal's Ctrl-C does not reach) and quit with status 130, as a Ctrl-C
// before Arbor's screen always did. It returns its undo.
func endOnInterrupt() func() {
	ints := make(chan os.Signal, 1)
	signal.Notify(ints, os.Interrupt)
	return watchScanInterrupt(ints, func() { signal.Stop(ints) }, setupscan.EndStarted, os.Exit)
}

func watchScanInterrupt(ints <-chan os.Signal, stopNotify, end func(), exit func(int)) func() {
	stopped := make(chan struct{})
	done := make(chan struct{})
	var once sync.Once
	quit := func() {
		end()
		exit(130)
	}
	go func() {
		defer close(done)
		select {
		case <-ints:
			quit()
		case <-stopped:
			select {
			case <-ints:
				quit()
			default:
			}
		}
	}()
	return func() {
		once.Do(func() {
			stopNotify()
			close(stopped)
			<-done
		})
	}
}

// quitLine is what Ctrl-C at the offer's question says.
const quitLine = "Quit: nothing was changed. \"arbor setup\" shows the checklist any time."

// quitOnInterrupt makes Ctrl-C at the offer's question quit Arbor with
// quitLine and exit status 130, before anything is written. It returns its
// undo, which reports whether Arbor must quit. In a pane that closes when
// Arbor ends (relaunched), the line would vanish at once: there the first
// Ctrl-C says it and asks for Enter, and the undo then reports quit (a second
// Ctrl-C quits at once). The lock makes it either quit before the undo
// returns or not at all, so an answer is never saved by a quitting Arbor.
func quitOnInterrupt(out io.Writer, relaunched bool) func() bool {
	ints := make(chan os.Signal, 1)
	signal.Notify(ints, os.Interrupt)
	var (
		mu                   sync.Mutex
		stopped, interrupted bool
	)
	go func() {
		for range ints {
			mu.Lock()
			if stopped {
				mu.Unlock()
				return
			}
			if !interrupted {
				fmt.Fprintln(out)
				fmt.Fprintln(out, quitLine)
			}
			if !relaunched || interrupted {
				setupscan.EndStarted()
				os.Exit(130) // under the lock: the undo never returns
			}
			interrupted = true
			fmt.Fprint(out, "Press Enter to close. ")
			mu.Unlock()
		}
	}()
	return func() bool {
		mu.Lock()
		defer mu.Unlock()
		stopped = true
		signal.Stop(ints)
		close(ints)
		return interrupted
	}
}

// realSetupSystemContext is realSetupSystem with every program the scan
// starts tied to ctx (setupscan.RealContext).
func realSetupSystemContext(ctx context.Context, configDir string) (setupscan.System, error) {
	home, err := arborHome(configDir)
	if err != nil {
		return setupscan.System{}, err
	}
	userHome, err := os.UserHomeDir()
	if err != nil {
		return setupscan.System{}, err
	}
	sys := setupscan.RealContext(ctx, userHome, home)
	sys.Now = time.Now
	return sys, nil
}
