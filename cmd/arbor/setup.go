package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/setupscan"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// `arbor setup`: bring existing Claude Code work into Arbor.
//
// The idea in plain words: someone who installs Arbor already has Claude
// sessions running and folders they work in. Setup looks at all of it and
// prints a checklist of what it found and what it would do (internal/
// setupscan), and then, in a terminal, asks which folders to add as projects
// and which running sessions to bring in. Nothing is written before the user
// says yes. What it adds it notes in setup.json in Arbor's home, so "arbor
// setup --undo" can take exactly those projects off the list again. A
// session on Arbor's own tmux server is taken over where it runs (its folder
// becomes a project; a running Arbor adopts it); one elsewhere becomes a
// pending move (pending-moves.json) that a running Arbor carries out once
// the session has ended. Setup itself never stops a session or types into
// it.
//
// It runs before Arbor starts tmux for itself and before it opens a project
// (main.go), so running it never registers the folder it was run in.

// runSetup is `arbor setup [--dry-run] [--verbose] [--undo]` on this
// process's own input. It returns the exit status.
func runSetup(args []string, stdout, stderr io.Writer, sys setupscan.System) int {
	// Ctrl-C while setup waits for an answer ends it with the same line q
	// gives. While it writes (adding or removing a project, saving its
	// record) the interrupt waits until that step is done.
	defer catchSetupInterrupt(stdout)()
	// Answers typed blind (stdout to a file or a pipe) would be a guess: both
	// ends must be a terminal for setup to ask.
	notTerminal := ""
	switch {
	case !isTerminal(os.Stdin):
		notTerminal = "its input"
	case !isTerminal(os.Stdout):
		notTerminal = "its output"
	}
	return runSetupIO(args, os.Stdin, notTerminal, stdout, stderr, sys)
}

// catchSetupInterrupt makes Ctrl-C end setup with setupStopLine's line and
// exit status 130, after any write under way. It returns the undo.
func catchSetupInterrupt(stdout io.Writer) func() {
	ints := make(chan os.Signal, 1)
	signal.Notify(ints, os.Interrupt)
	go stopOnInterrupt(ints, &setupWriting, setupscan.EndStarted, stdout, func() string { return setupStopLine.Load().(func() string)() }, os.Exit)
	return func() { signal.Stop(ints) }
}

func stopOnInterrupt(ints <-chan os.Signal, writing sync.Locker, end func(), stdout io.Writer, stopLine func() string, exit func(int)) {
	if _, ok := <-ints; !ok {
		return
	}
	writing.Lock()
	end()
	fmt.Fprintln(stdout)
	fmt.Fprintln(stdout, stopLine())
	exit(130)
}

// setupWriting is held while setup writes, so an interrupt waits for the
// write to finish; setupStopLine makes what an interrupt says then.
var (
	setupWriting  sync.Mutex
	setupStopLine atomic.Value
)

func init() { setupStopLine.Store(func() string { return "Quit: nothing was changed." }) }

// isTerminal reports whether f is a terminal (not a pipe, a file or
// /dev/null): only a terminal answers the window-size question.
func isTerminal(f *os.File) bool {
	_, err := unix.IoctlGetWinsize(int(f.Fd()), unix.TIOCGWINSZ)
	return err == nil
}

func settingsPathIn(home string) string { return filepath.Join(home, "settings.json") }

func codexReviewOn(home string) bool {
	s, err := keys.LoadSettings(settingsPathIn(home))
	return err == nil && s.CodexAutoReview()
}

// runSetupIO is runSetup with its input given: in is where the answers come
// from; notTerminal is "" when input and output are a terminal, else which
// of them is not ("its input", "its output"). Setup only changes something
// after a question answered in a terminal.
func runSetupIO(args []string, in io.Reader, notTerminal string, stdout, stderr io.Writer, sys setupscan.System) int {
	terminal := notTerminal == ""
	fs := flag.NewFlagSet("arbor setup", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dryRun := fs.Bool("dry-run", false, "print the checklist and exit; nothing is changed")
	verbose := fs.Bool("verbose", false, "also show each session's process id and how it was found")
	undo := fs.Bool("undo", false, "take the projects setup added off Arbor's list again (their data stays), cancel every waiting move and clear the list of dropped moves")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(stderr, "arbor setup: unexpected argument", strconv.Quote(fs.Arg(0)))
		return 2
	}
	if *undo && *dryRun {
		fmt.Fprintln(stderr, "arbor setup: --undo and --dry-run do not go together (run --undo without a terminal to only see what it would remove)")
		return 2
	}
	if *undo {
		return runSetupUndo(in, notTerminal, stdout, stderr, sys)
	}
	r := setupscan.Scan(sys)
	if !terminal || *dryRun {
		setupscan.Write(stdout, r, sys.UserHome, sys.Now(), setupscan.WriteOptions{DryRun: *dryRun, Verbose: *verbose, NotTerminal: notTerminal, CodexReviewOn: codexReviewOn(sys.ArborHome)})
		return 0
	}
	code, _ := setupChecklist(r, *verbose, in, stdout, stderr, sys)
	return code
}

// setupChecklist is setup in a terminal once the scan is made: it prints the
// checklist r, asks which lines to tick and does what is ticked after y. The
// first-run offer (firstrun.go) runs it too, after its own y. It returns
// setup's exit status, and whether the person decided (a y, whatever was
// ticked) rather than leaving with q or the end of the input.
func setupChecklist(r setupscan.Report, verbose bool, in io.Reader, stdout, stderr io.Writer, sys setupscan.System) (code int, decided bool) {
	setupscan.Write(stdout, r, sys.UserHome, sys.Now(), setupscan.WriteOptions{Verbose: verbose, Asking: true, CodexReviewOn: codexReviewOn(sys.ArborHome)})
	items := setupscan.Items(r)
	if len(items) == 0 {
		fmt.Fprintln(stdout, "")
		fmt.Fprintln(stdout, "No new folder to add and no session to bring in, so nothing was changed.")
		return 0, true
	}
	choice, ok := setupscan.ChooseAll(bufio.NewReader(in), stdout, items, sys.UserHome)
	switch {
	case !ok:
		fmt.Fprintln(stdout, "Quit: nothing was changed.")
		return 0, false
	case choice.Empty():
		fmt.Fprintln(stdout, "Nothing was ticked, so nothing was changed.")
		return 0, true
	}
	// A Ctrl-C while it writes waits for the write, then says what it did.
	var applied struct {
		res setupscan.Result
		err error
	}
	setupStopLine.Store(func() string { return applyStopLine(sys.UserHome, sys.ArborHome, applied.res, applied.err) })
	if freshHome(sys.ArborHome) {
		_ = keys.SeedSettings(settingsPathIn(sys.ArborHome))
	}
	setupWriting.Lock()
	res, err := setupscan.ApplyChoice(workspace.Open(sys.ArborHome), sys, choice)
	applied.res, applied.err = res, err // read by the interrupt only under setupWriting
	setupWriting.Unlock()
	setupscan.WriteApplied(stdout, res, sys.UserHome, sys.ArborHome)
	if err != nil {
		fmt.Fprintln(stderr, "arbor setup:", err)
		if len(res.Added) > 0 {
			if addedNoted(sys.ArborHome, res) {
				fmt.Fprintln(stderr, "arbor setup: the projects above were added and noted, so --undo still takes them back; setup failed on something after that (see above)")
			} else {
				fmt.Fprintln(stderr, "arbor setup: the projects above were added, but setup could not note them, so --undo will not take them back; remove them on the Projects page")
			}
		}
		return 1, true
	}
	if len(res.Failed)+len(res.SessionFailed) > 0 {
		return 1, true
	}
	return 0, true
}

// runSetupUndo is `arbor setup --undo`.
func runSetupUndo(in io.Reader, notTerminal string, stdout, stderr io.Writer, sys setupscan.System) int {
	if notTerminal != "" {
		rec, _, err := setupscan.LoadRecord(sys.ArborHome)
		if err != nil {
			fmt.Fprintln(stderr, "arbor setup --undo:", err)
			return 1
		}
		moves, err := setupscan.LoadMoves(sys.ArborHome)
		if err != nil {
			fmt.Fprintln(stderr, "arbor setup --undo:", err)
			return 1
		}
		setupscan.WriteUndoPlanAll(stdout, rec, moves, sys.UserHome, notTerminal)
		return 0
	}
	answers := bufio.NewReader(in)
	ask := func(p workspace.Project, why []string) bool {
		fmt.Fprintf(stdout, "%s (project %s): %s.\n", setupscan.Tilde(p.Path, sys.UserHome), p.Name, strings.Join(why, ", "))
		fmt.Fprintln(stdout, "  Removing it takes it off Arbor's list only: its running agents keep running and move to Other,")
		fmt.Fprintln(stdout, "  its paused and stopped agents leave the list until the folder is added again. Nothing is deleted.")
		setupWriting.Unlock() // an interrupt at the question stops here
		yes := setupscan.AskYesNo(answers, stdout, "  Remove it?")
		setupWriting.Lock()
		return yes
	}
	before, _, _ := setupscan.LoadRecord(sys.ArborHome)
	movesBefore, _ := setupscan.LoadMoves(sys.ArborHome)
	droppedBefore, _ := setupscan.LoadDropped(sys.ArborHome, sys.Now())
	setupStopLine.Store(func() string { return undoStopLine(sys, before, movesBefore, droppedBefore) })
	setupWriting.Lock()
	res, err := setupscan.UndoAll(workspace.Open(sys.ArborHome), sys, ask)
	setupWriting.Unlock()
	if err != nil {
		setupscan.WriteUndone(stdout, res, sys.UserHome, sys.ArborHome)
		fmt.Fprintln(stderr, "arbor setup --undo:", err)
		return 1
	}
	setupscan.WriteUndone(stdout, res, sys.UserHome, sys.ArborHome)
	if len(res.Failed) > 0 {
		return 1
	}
	return 0
}

// applyStopLine is what Ctrl-C while setup writes says, once the write is
// done: what it added, took over, left waiting to move in and cancelled, and
// how to take each back.
func applyStopLine(home, arborHome string, res setupscan.Result, err error) string {
	var b strings.Builder
	b.WriteString("Stopped.")
	if len(res.Added) > 0 {
		var names []string
		for _, p := range res.Added {
			names = append(names, setupscan.Tilde(p.Path, home)+" ("+p.Name+")")
		}
		b.WriteString(" Added to Arbor's list: " + strings.Join(names, ", ") + ";")
		switch {
		case err != nil && !addedNoted(arborHome, res):
			b.WriteString(" setup could not note them, so \"arbor setup --undo\" will not take them back: remove them on the Projects page.")
		case err != nil:
			b.WriteString(" \"arbor setup --undo\" still takes them back, but setup failed on something after that.")
		default:
			b.WriteString(" \"arbor setup --undo\" takes them back.")
		}
	}
	sessions := func(done []setupscan.SessionDone) string {
		var names []string
		for _, s := range done {
			names = append(names, setupscan.SessionLabel(s.Session, home))
		}
		return strings.Join(names, ", ")
	}
	if len(res.Adopted) > 0 {
		b.WriteString(" Taken over where they run (no restart): " + sessions(res.Adopted) + ".")
	}
	if len(res.Moving) > 0 {
		b.WriteString(" Waiting to move in when you quit them: " + sessions(res.Moving) + "; \"arbor setup\" again lets you cancel that, \"arbor setup --undo\" cancels every waiting move.")
	}
	if len(res.Cancelled) > 0 {
		var names []string
		for _, m := range res.Cancelled {
			names = append(names, setupscan.MoveLabel(m, home))
		}
		b.WriteString(" Cancelled, they will not move in: " + strings.Join(names, ", ") + ".")
	}
	if len(res.StillStarting) > 0 {
		var names []string
		for _, m := range res.StillStarting {
			names = append(names, setupscan.MoveLabel(m, home))
		}
		b.WriteString(" Not cancelled, an Arbor window is starting them right now: " + strings.Join(names, ", ") + ".")
	}
	if len(res.SessionFailed) > 0 {
		var names []string
		for _, f := range res.SessionFailed {
			names = append(names, setupscan.SessionLabel(f.Session, home)+" ("+f.Err.Error()+")")
		}
		b.WriteString(" Not brought in: " + strings.Join(names, "; ") + ".")
	}
	if b.Len() == len("Stopped.") {
		return "Quit: nothing was changed."
	}
	return b.String()
}

// addedNoted reports whether setup.json notes every project res says was
// added (each add is written at once, so it is true unless that write failed).
func addedNoted(arborHome string, res setupscan.Result) bool {
	rec, _, err := setupscan.LoadRecord(arborHome)
	if err != nil {
		return false
	}
	noted := map[string]bool{}
	for _, a := range rec.Added {
		noted[a.ID] = true
	}
	for _, p := range res.Added {
		if !noted[p.ID] {
			return false
		}
	}
	return true
}

// undoStopLine is what Ctrl-C during --undo says: which of the projects
// setup had added are off the list now and which are still on it (the
// record is saved after each removal, so it says which are left), and which
// waiting moves were cancelled (movesBefore is the file as --undo started).
func undoStopLine(sys setupscan.System, before setupscan.Record, movesBefore []setupscan.Move, droppedBefore []setupscan.DroppedMove) string {
	now, _, _ := setupscan.LoadRecord(sys.ArborHome)
	left := map[string]bool{}
	for _, a := range now.Added {
		left[a.ID] = true
	}
	listed := map[string]bool{}
	if list, err := workspace.Open(sys.ArborHome).ListProjects(); err == nil {
		for _, p := range list {
			listed[p.ID] = true
		}
	}
	var gone, still []string
	for _, a := range before.Added {
		name := setupscan.Tilde(a.Path, sys.UserHome) + " (" + a.Name + ")"
		switch {
		case listed[a.ID]:
			still = append(still, name)
		case !left[a.ID]:
			gone = append(gone, name)
		}
	}
	var cancelled []string
	if len(movesBefore) > 0 {
		waiting := map[string]bool{}
		movesNow, _ := setupscan.LoadMoves(sys.ArborHome)
		for _, m := range movesNow {
			waiting[m.SessionID] = true
		}
		for _, m := range movesBefore {
			if !waiting[m.SessionID] {
				cancelled = append(cancelled, setupscan.MoveLabel(m, sys.UserHome))
			}
		}
	}
	cleared := false
	if len(droppedBefore) > 0 {
		now, _ := setupscan.LoadDropped(sys.ArborHome, sys.Now())
		cleared = len(now) == 0
	}
	var b strings.Builder
	b.WriteString("Stopped.")
	if cleared {
		b.WriteString(" The list of dropped moves was cleared.")
	}
	if len(cancelled) > 0 {
		b.WriteString(" Cancelled, they will not move in: " + strings.Join(cancelled, ", ") + ".")
	}
	if len(gone) > 0 {
		b.WriteString(" Removed, and they stay removed: " + strings.Join(gone, ", ") + ".")
	}
	if len(still) > 0 {
		b.WriteString(" Still on Arbor's list: " + strings.Join(still, ", ") + "; \"arbor setup --undo\" again takes up the ones setup added.")
	}
	if len(gone) == 0 && len(still) == 0 && len(cancelled) == 0 && !cleared {
		b.WriteString(" Nothing was changed.")
	}
	return b.String()
}

// realSetupSystem is the setup scan of this computer for the Arbor home
// configDir names (the default home when "").
func realSetupSystem(configDir string) (setupscan.System, error) {
	home, err := arborHome(configDir)
	if err != nil {
		return setupscan.System{}, err
	}
	userHome, err := os.UserHomeDir()
	if err != nil {
		return setupscan.System{}, err
	}
	sys := setupscan.Real(userHome, home)
	sys.Now = time.Now
	return sys, nil
}
