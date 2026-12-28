package tmuxdesk

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

// This file is the live view: an agent's real terminal pane
// shown next to Arbor, in Arbor's own tmux window.
//
// The idea in plain words: tmux can swap two panes, even across windows. To
// show an agent, Arbor splits its own window to make a small stand-in pane,
// then swaps the agent's pane with the stand-in. The agent's pane (and the
// program in it, with its screen and scrollback) now sits beside Arbor, and
// the stand-in sits in the agent's old place, so that window and its session
// stay alive. Putting it back is the same swap again. Nothing is restarted,
// killed or typed into, and the agent keeps running the whole time. Swap was
// chosen over join-pane and a nested tmux client.
//
// Every pane Arbor moves carries a pane option, @arbor-origin, that says where
// it came from, so a pane can be put back even after Arbor crashed.

const (
	// originOption is the pane option Arbor sets on an agent pane it moved.
	originOption = "@arbor-origin"
	// holderOption is set on the stand-in pane; its value is the id of the
	// agent pane the stand-in holds the place of.
	holderOption = "@arbor-holder"
	// labelOption holds the text of the border label on the shown pane;
	// the pane's border format reads it.
	labelOption = "@arbor-label"
	// borderPrevOption is a window option on Arbor's window that remembers what
	// its own pane-border-status was ("-" for not set) while a label is shown.
	borderPrevOption = "@arbor-border-prev"
	// sidebarSize is how much of Arbor's window the agent's pane takes.
	sidebarSize = "60%"
	// holderDone is the line the stand-in program waits for and then exits on.
	holderDone = "arbor-done"
	// putBackWait is how long Arbor waits for the stand-in to exit.
	putBackWait = time.Second
)

// NotInTmuxText is what Arbor says when the live view is asked for outside tmux.
const NotInTmuxText = "start Arbor inside tmux for the live view (tmux new -s desk, then arbor)"

// ErrNotInTmux is the refusal when Arbor does not run inside tmux.
var ErrNotInTmux = errors.New(NotInTmuxText)

// holderProgram is what runs in the stand-in pane: it prints a note for anyone
// who looks at that window, then waits for the "done" line. A stray key or an
// Enter does nothing; only the exact line makes it exit. Ctrl-C, Ctrl-\ and
// Ctrl-Z are ignored, and Ctrl-D (end of input) only makes it wait a second
// and read again, so a key press in the wrong pane cannot end it (ending it
// would end the window, and maybe the session, the agent is going back to).
// It is not an agent and not a shell the owner is meant to use.
//
// One more way out: Arbor tags the stand-in with the agent pane it holds the
// place of (holderOption) right after making it. When a few seconds later the
// pane has no tag (tagging failed, or Arbor's call timed out after tmux ran
// it), nothing will ever tell it to exit, so it ends itself. When tmux can't be
// asked, it stays.
//
// It is started through env with every key variable removed, like an agent
// pane (startArgs), so a key in the tmux server's environment never reaches it.
var holderProgram = holderScript(5)

// holderScript is holderProgram with the seconds it waits for its tag.
func holderScript(graceSeconds int) string {
	// exec: the shell tmux starts it through (default-shell) must not stay
	// behind as a second process. A shell that does (dash does, bash does not)
	// would get Ctrl-\ itself and die, and the pane with it.
	strip := "exec " + envProgram
	for _, key := range keyVariables {
		strip += " -u " + key
	}
	check := `[ -n "$TMUX" ] && [ -n "$TMUX_PANE" ] && ( sleep ` + strconv.Itoa(graceSeconds) + `; v=$(tmux display-message -p -t "$TMUX_PANE" "#{` + holderOption + `}" 2>/dev/null) && [ -z "$v" ] && kill $$ ) >/dev/null 2>&1 &`
	return strip + ` sh -c 'trap "" INT QUIT TSTP; ` + check + ` echo "Arbor is showing the agent that lives here beside itself."; echo "Press Enter on it in Arbor to put it back."; while :; do read x || { sleep 1; continue; }; [ "$x" = ` + holderDone + ` ] && exit 0; done'`
}

// Outcome says what Toggle did.
type Outcome int

const (
	// Shown: the agent's pane is now beside Arbor.
	Shown Outcome = iota
	// Switched: another agent was shown, it was put back and this one shown.
	Switched
	// PutBack: the agent was shown, and is back where it came from.
	PutBack
)

// LayoutError says a pane was put back where it came from, but tmux would not
// give that window its old layout, so the panes may sit differently than before.
// The put-back itself worked: the functions that return it (Toggle, Hide,
// RestoreMarked) have done their job, and a caller only needs to tell the
// owner. Find it with errors.As.
type LayoutError struct{ Err error }

// Error words the problem for a notice.
func (e *LayoutError) Error() string {
	return "tmux would not restore the window's layout (" + e.Err.Error() + ")"
}

// Unwrap lets errors.Is and errors.As see the tmux error inside.
func (e *LayoutError) Unwrap() error { return e.Err }

// IsWarning marks this error as a warning: the work it came with was done.
// Code that must not import this package (internal/agentops) finds it with
// errors.As and an interface that has just this method.
func (e *LayoutError) IsWarning() bool { return true }

// firstProblem picks which of two errors to report: the first one, unless it
// is only a layout warning and the next is a real failure.
func firstProblem(first, next error) error {
	if next == nil {
		return first
	}
	if first == nil || (isLayoutError(first) && !isLayoutError(next)) {
		return next
	}
	return first
}

// isLayoutError reports whether err is only a LayoutError (a warning, not a
// failure to put the pane back).
func isLayoutError(err error) bool {
	var le *LayoutError
	return errors.As(err, &le)
}

// Sidebar shows one agent pane beside Arbor. Make one with NewSidebar. It
// lives as long as Arbor runs and remembers which pane it moved; the pane's
// own marker (see originOption) is what survives a crash.
type Sidebar struct {
	Desk *Desk
	// OwnPID is Arbor's process id (os.Getpid except in tests). It goes into
	// the marker so a later Arbor can tell a pane left by a dead Arbor from
	// one that a live Arbor is showing.
	OwnPID func() int
	// ProcName gives the program name of a process id ("" when unknown); it is
	// ps except in tests. A marker's owner only counts as alive when its
	// program is the same as this Arbor's, so a reused process id does not
	// keep a dead Arbor's pane from being put back.
	ProcName func(ctx context.Context, pid int) string

	mu    sync.Mutex // the poll reads Origins while Update moves panes
	shown *shownPane
	wide  *widened   // Arbor's pane was widened for a panel (sidebar_widen.go)
	sized *sizedFrom // the width Arbor's pane had before Size (sidebar_widen.go)
	share listShare  // the list's share of the window, to open the split at it (sidebar_widen.go)
	// ownW and ownH are Arbor's pane's size after the last layout change Arbor
	// made, read back from tmux in the same call; ownNew says TakeOwnSize has
	// not handed it on yet (sidebar_widen.go).
	ownW, ownH int
	ownNew     bool
	moved      []string
}

// shownPane is what Arbor remembers about the pane it moved.
type shownPane struct {
	PaneID  string
	Session string // the agent's tmux session before it was moved
	Holder  string
	// Arbor's own window as it was, to give it back when the pane leaves.
	ArborWindow string
	ArborLayout string
	ArborPanes  int
}

// NewSidebar makes a Sidebar that moves panes with the given Desk.
func NewSidebar(d *Desk) *Sidebar {
	return &Sidebar{Desk: d, OwnPID: os.Getpid, ProcName: psProgramName}
}

// psProgramName is the program name of a process, from ps ("" on any trouble).
func psProgramName(ctx context.Context, pid int) string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ps", "-o", "comm=", "-p", strconv.Itoa(pid))
	cmd.Env = cleanEnv()
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return filepath.Base(strings.TrimSpace(string(out)))
}

// ownerAlive reports whether the Arbor that wrote a marker still runs: its
// process id is in the table and its program is the same as this Arbor's.
func (s *Sidebar) ownerAlive(ctx context.Context, table map[int]int, owner int) bool {
	if _, ok := table[owner]; !ok {
		return false
	}
	if s.ProcName == nil {
		return true
	}
	mine, theirs := s.ProcName(ctx, s.ownPID()), s.ProcName(ctx, owner)
	if mine == "" || theirs == "" {
		return true // can't tell: leave the pane alone rather than move it from under a live Arbor
	}
	return mine == theirs
}

func (s *Sidebar) TakeMoved() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	moved := s.moved
	s.moved = nil
	return moved
}

// Origins maps the id of the pane Arbor is showing to the session it came
// from. While a pane sits in Arbor's window tmux says it belongs to Arbor's
// own session, so the poll uses this to keep calling the agent by its real
// session. It is empty when nothing is shown.
func (s *Sidebar) Origins() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.shown == nil {
		return nil
	}
	return map[string]string{s.shown.PaneID: s.shown.Session}
}

// ShownPane is the id of the pane being shown, "" when none is.
func (s *Sidebar) ShownPane() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.shown == nil {
		return ""
	}
	return s.shown.PaneID
}

// ---- the marker ----

// marker is where a moved pane came from. It is written into the pane option
// as one line: owner|holder|session id|session|window id|window index|pane
// index|layout|window name. The window name comes last because it can hold any
// character. The session id ($3) is what is targeted; a session name can be
// taken by another session after the first one ended, an id never is.
type marker struct {
	Owner       int
	Holder      string
	SessionID   string
	Session     string
	WindowID    string
	WindowIndex int
	PaneIndex   int
	Layout      string
	WindowName  string
}

var (
	windowIDPattern  = regexp.MustCompile(`^@[0-9]+$`)
	sessionIDPattern = regexp.MustCompile(`^\$[0-9]+$`)
)

func (m marker) String() string {
	return fmt.Sprintf("%d|%s|%s|%s|%s|%d|%d|%s|%s", m.Owner, m.Holder, m.SessionID, m.Session, m.WindowID, m.WindowIndex, m.PaneIndex, m.Layout, m.WindowName)
}

// parseMarker reads a marker back. It refuses anything that does not look
// exactly like one, because the fields end up in tmux commands.
func parseMarker(text string) (marker, bool) {
	f := strings.SplitN(strings.TrimSpace(text), "|", 9)
	if len(f) != 9 {
		return marker{}, false
	}
	owner, err1 := strconv.Atoi(f[0])
	winIndex, err2 := strconv.Atoi(f[5])
	paneIndex, err3 := strconv.Atoi(f[6])
	if err1 != nil || err2 != nil || err3 != nil || winIndex < 0 || paneIndex < 0 {
		return marker{}, false
	}
	if !paneIDPattern.MatchString(f[1]) || !sessionIDPattern.MatchString(f[2]) || !ValidName(f[3]) || !windowIDPattern.MatchString(f[4]) {
		return marker{}, false
	}
	return marker{Owner: owner, Holder: f[1], SessionID: f[2], Session: f[3], WindowID: f[4], WindowIndex: winIndex, PaneIndex: paneIndex, Layout: f[7], WindowName: f[8]}, true
}

// OriginSession reads the @arbor-origin option of a pane and gives the name of
// the session the pane came from. ok is false when the text is empty or not a
// well-formed marker.
func OriginSession(text string) (string, bool) {
	mk, ok := parseMarker(text)
	if !ok {
		return "", false
	}
	return mk.Session, true
}

// ---- reading a pane ----

// paneFacts is what Arbor reads about a pane before it moves it.
type paneFacts struct {
	SessionID   string
	Session     string
	WindowID    string
	WindowIndex int
	PaneIndex   int
	WindowPanes int
	Layout      string
	Marker      string // the @arbor-origin option, "" when not set
	WindowName  string
}

func (d *Desk) readPane(ctx context.Context, pane string) (paneFacts, error) {
	// display-message does not fail for a target that is gone: it answers for
	// some other pane instead (found in a live run). So the answer starts with
	// the pane's own id, which must be the one asked about.
	out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", pane,
		"#{pane_id}\t#{session_name}\t#{window_id}\t#{window_index}\t#{pane_index}\t#{window_panes}\t#{window_layout}\t#{"+originOption+"}\t#{session_id}\t#{window_name}")
	if err != nil {
		return paneFacts{}, err
	}
	id, rest, _ := strings.Cut(strings.TrimRight(out, "\n"), "\t")
	if id != pane {
		return paneFacts{}, errors.New("can't find pane " + pane)
	}
	f := strings.SplitN(rest, "\t", 9)
	if len(f) != 9 {
		return paneFacts{}, errors.New("tmux gave an unexpected answer about pane " + pane)
	}
	winIndex, err1 := strconv.Atoi(f[2])
	paneIndex, err2 := strconv.Atoi(f[3])
	panes, err3 := strconv.Atoi(f[4])
	if err1 != nil || err2 != nil || err3 != nil || !windowIDPattern.MatchString(f[1]) || !sessionIDPattern.MatchString(f[7]) {
		return paneFacts{}, errors.New("tmux gave an unexpected answer about pane " + pane)
	}
	return paneFacts{Session: f[0], SessionID: f[7], WindowID: f[1], WindowIndex: winIndex, PaneIndex: paneIndex, WindowPanes: panes, Layout: f[5], Marker: f[6], WindowName: f[8]}, nil
}

// ---- showing ----

// Toggle is v on an agent: show its pane beside Arbor; when that pane is the
// one shown already, put it back; when another agent's pane is shown, put that
// one back first. t is the agent as the poll identified it, and program says
// how to check it (ProgramClaude by the process id, ProgramCodex by the pane's
// program).
//
// Nothing is moved unless every check passes right now: not outside tmux, not
// Arbor's own pane, not a shell, and the agent still running in
// that pane (the same checks as typing into an agent). When a check fails the
// pane stays where it is and any pane already shown stays shown.
//
// A *LayoutError next to an outcome is a warning, not a failure: the outcome
// happened (for a put-back, or when the pane that was shown before was put
// back and this one shown), only the old window's layout could not be restored.
func (s *Sidebar) Toggle(ctx context.Context, t Target, program string) (Outcome, error) {
	return s.toggle(ctx, t.PaneID, func(ctx context.Context) error { return s.Desk.checkShown(ctx, t, programs.ByProgram(program)) })
}

func (d *Desk) checkShown(ctx context.Context, t Target, k programs.Kind) error {
	runs, ok := paneRunners()[k.Program]
	if k.Allows(programs.Reply) || !k.ShowsBeside() || !ok {
		_, _, err := d.agentIn(ctx, t, k)
		return err
	}
	if !paneIDPattern.MatchString(t.PaneID) || !ValidName(t.Session) {
		return errors.New("not a pane Arbor can show")
	}
	ownPane := d.Getenv("TMUX_PANE")
	if ownPane != "" && ownPane == t.PaneID {
		return errors.New("that is Arbor's own pane")
	}
	ownSession, inOwn, err := d.OwnSession(ctx)
	if err != nil {
		return err
	}
	if inOwn && ownPane == "" && ownSession == t.Session {
		return errors.New("that is Arbor's own session, and tmux does not say which pane Arbor is")
	}
	out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", t.PaneID,
		"#{pane_id}\t#{session_name}\t#{pane_current_command}\t#{pane_pid}\t#{pane_start_command}")
	if err != nil {
		return err
	}
	id, rest, _ := strings.Cut(strings.TrimRight(out, "\n"), "\t")
	f := strings.SplitN(rest, "\t", 4)
	if id != t.PaneID || len(f) != 4 || f[0] != t.Session {
		return ErrNotAgent
	}
	if shells[filepath.Base(strings.TrimPrefix(strings.TrimSpace(f[1]), "-"))] || !runs(f[1], f[3]) {
		return ErrNotAgent
	}
	return nil
}

// toggle is Toggle for the pane paneID, with check as the test that it may be
// shown (run only for a show, never for the put-back).
func (s *Sidebar) toggle(ctx context.Context, paneID string, check func(context.Context) error) (Outcome, error) {
	d := s.Desk
	if !d.InTmux() {
		return 0, ErrNotInTmux
	}
	own := d.Getenv("TMUX_PANE")
	if !paneIDPattern.MatchString(own) {
		return 0, errors.New("Arbor can't tell which tmux pane it is in")
	}
	if paneID == own {
		return 0, errors.New("that is Arbor's own pane")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.shown != nil && s.shown.PaneID == paneID {
		return PutBack, s.hideLocked(ctx)
	}
	if err := check(ctx); err != nil {
		return 0, err
	}
	facts, err := d.readPane(ctx, paneID)
	if err != nil {
		return 0, err
	}
	if facts.Marker != "" {
		return 0, errors.New("that pane is already shown by another Arbor window")
	}
	if !ValidName(facts.Session) {
		return 0, errors.New("not a pane Arbor can move: its session name is unusual")
	}
	ownFacts, err := d.readPane(ctx, own)
	if err != nil {
		return 0, err
	}
	if facts.WindowID == ownFacts.WindowID {
		return 0, errors.New("that agent is already in Arbor's window")
	}
	outcome := Shown
	var warn error // a layout warning from putting the other pane back, handed on with the show
	var arbor *shownPane
	var holder string
	var from *sizedFrom
	var ownNow ownSize // Arbor's pane's size after the split, read back in the same call
	fast := false
	if s.shown != nil {
		// The common switch: the other pane goes back and this one's split
		// opens in the same tmux call, so Arbor's pane goes from one share to
		// the other without the full-width step between.
		h, a, f, sz, done, err := s.switchLocked(ctx, paneID, own)
		if err != nil {
			return 0, err
		}
		if done {
			fast, holder, arbor, from, ownNow = true, h, a, f, sz
			arbor.Session = facts.Session
			outcome = Switched
		}
	}
	if !fast {
		if s.shown != nil {
			// Only one thing is shown beside Arbor: put the other pane back
			// first, then read Arbor's window again: it is
			// back to what it was.
			if err := s.hideAllLocked(ctx); err != nil {
				if !isLayoutError(err) {
					return 0, err
				}
				warn = err
			}
			outcome = Switched
			if ownFacts, err = d.readPane(ctx, own); err != nil {
				return 0, err
			}
		}
		arbor = &shownPane{PaneID: paneID, Session: facts.Session,
			ArborWindow: ownFacts.WindowID, ArborLayout: ownFacts.Layout, ArborPanes: ownFacts.WindowPanes}
		// Opening the split is what resizes Arbor's pane, and each resize makes
		// Arbor redraw, so it is done once: the split already has the list's final
		// width, and the border switch (which costs a row) rides in the same tmux
		// call. Size and SetLabel then find nothing left to change.
		var size string
		size, from = s.openingSize(ctx, own, paneID)
		var opened ownSize
		holder, opened, err = d.splitHolder(ctx, own, size, ownFacts.WindowID)
		if err != nil {
			d.restoreArborWindow(ctx, arbor)
			return 0, err
		}
		ownNow = opened
	}
	arbor.Holder = holder
	// undo takes back what was done so far: the agent pane loses its marker,
	// the stand-in goes and Arbor's window gets its layout back. It runs on a
	// fresh short context (the caller's may be the very thing that ran out)
	// and first looks where the agent pane really is: when it already left its
	// window the swap happened (the error was a timeout, say) and nothing is
	// undone; the pane is then shown, and the answer is true.
	undo := func() (swapped bool) {
		fresh, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if now, err := d.readPane(fresh, paneID); err == nil && now.WindowID != facts.WindowID {
			return true
		}
		d.unmark(fresh, paneID)
		// The owner may have remain-on-exit on, and the chain may not have got
		// as far as turning it off for the stand-in: without this an ended
		// stand-in stays behind as a dead pane in Arbor's window. Best effort.
		d.tmux(fresh, d.Timeout, "set-option", "-p", "-t", holder, "remain-on-exit", "off")
		d.endHolder(fresh, holder, paneID)
		d.restoreArborWindow(fresh, arbor)
		return false
	}
	mk := marker{Owner: s.ownPID(), Holder: holder, SessionID: facts.SessionID, Session: facts.Session, WindowID: facts.WindowID,
		WindowIndex: facts.WindowIndex, PaneIndex: facts.PaneIndex, Layout: facts.Layout, WindowName: facts.WindowName}
	// The tag on the stand-in, the marker on the agent pane and the swap are one
	// tmux call: Arbor's pane was resized by the split, and until Arbor has
	// drawn at its new size the pane shows the old frame cut to the new width,
	// so every call that is left to make here is time spent on a cut frame. A
	// failing command ends the list, and undo looks at where the agent pane
	// really is, so it does not matter which command failed. The stand-in's
	// remain-on-exit goes off right after the tag, before the marker and the
	// swap: when one of those fails the stand-in is ended, and with the owner's
	// remain-on-exit on it would stay behind as a dead pane.
	chain := holderTagChain(holder, paneID)
	chain = append(chain, ";", "set-option", "-p", "-t", holder, "remain-on-exit", "off",
		";", "set-option", "-p", "-t", paneID, originOption, mk.String(),
		";", "swap-pane", "-d", "-s", paneID, "-t", holder)
	if _, err := d.tmux(ctx, d.Timeout, chain...); err != nil {
		if !undo() {
			return 0, err
		}
	}
	s.shown = arbor
	s.moved = append(s.moved, paneID)
	if from != nil {
		s.sized = from
	}
	if ownNow.ok {
		s.noteOwn(ownNow.w, ownNow.h)
	} else {
		s.readOwn(ctx)
	}
	return outcome, warn
}

func (s *Sidebar) ownPID() int {
	if s.OwnPID != nil {
		return s.OwnPID()
	}
	return os.Getpid()
}

// splitHolder splits Arbor's window and starts the stand-in pane there. The new
// pane is not made the active one, so the keyboard stays in Arbor. It returns
// the id of the new stand-in. The caller tags it with the id of the agent pane
// it stands in for (holderTagChain), in a tmux call it shares with other
// commands. size is the new pane's share ("60%") or its column count.
//
// When window is Arbor's window id, the same tmux call also turns on the top
// border line that the label (SetLabel) needs. Doing it afterwards would take
// a row from every pane in the window a second time, and Arbor would redraw
// twice. The window's old border setting is written down first (borderPrevOption),
// exactly as setBorder does, so a failed show and a put-back give it back.
func (d *Desk) splitHolder(ctx context.Context, own, size, window string) (string, ownSize, error) {
	var args []string
	if windowIDPattern.MatchString(window) {
		prep, err := d.borderPrep(ctx, window, own)
		if err != nil {
			return "", ownSize{}, err
		}
		args = prep
	}
	// Arbor's pane's size is read in the same call, after the split and the
	// border row (see sizeProbe).
	args = append(args, "split-window", "-d", "-h", "-l", size, "-t", own, "-P", "-F", "#{pane_id}", holderProgram, ";")
	args = append(args, sizeProbe(own)...)
	out, err := d.tmux(ctx, d.Timeout, args...)
	if err != nil {
		return "", ownSize{}, err
	}
	w, h, printed, ok := parseSizeProbe(out)
	holder := strings.TrimSpace(printed)
	if !paneIDPattern.MatchString(holder) {
		return "", ownSize{}, errors.New("tmux did not say which pane it made")
	}
	return holder, ownSize{w, h, ok}, nil
}

// ownSize is Arbor's pane's size as a tmux call read it back; ok is false when
// the call did not carry the read.
type ownSize struct {
	w, h int
	ok   bool
}

// holderTagChain is the tmux command that tags the stand-in with the agent
// pane it stands in for (a list of one, to which the caller appends the
// commands that go in the same tmux call).
func holderTagChain(holder, agent string) []string {
	return []string{"set-option", "-p", "-t", holder, holderOption, agent}
}

// switchLocked is the switch from the shown pane to another agent pane in one
// tmux call: the shown pane goes back (swapBackChain) and the split for the new
// one opens at the list's share, as one command list, so Arbor's pane goes
// from its share straight to its share, with no full-width step between (each
// size change makes Arbor redraw a half-finished frame). Arbor's border stays
// on through it, and the window's layout needs no restoring (it holds only
// Arbor's pane, and the panes that were beside it before the first show).
//
// It also applies when Arbor's window holds other panes, as long as the stand-in
// sits right beside Arbor's pane in the same row (same top, same height, next
// to it): killing the stand-in then gives its columns back to Arbor's pane, so
// Arbor's pane is as wide as before the first show, and the new split is cut
// from that. When the stand-in sits any other way the two-step path is taken.
//
// done is false, with nothing changed, when this way does not apply (the
// stand-in is no longer in place, the window is not as it was, the panes are
// not laid out as described...): the caller then puts the pane back and shows
// the next one in two steps. An error means nothing changed or, when the old
// pane went back before the call failed, that it is back and nothing is shown.
// ownNow is Arbor's pane's size after the call, read in it. The caller holds
// s.mu.
func (s *Sidebar) switchLocked(ctx context.Context, agent, own string) (holder string, arbor *shownPane, from *sizedFrom, ownNow ownSize, done bool, err error) {
	d := s.Desk
	sh := s.shown
	if sh == nil {
		return "", nil, nil, ownSize{}, false, nil
	}
	facts, rerr := d.readPane(ctx, sh.PaneID)
	if rerr != nil {
		return "", nil, nil, ownSize{}, false, nil
	}
	mk, ok := parseMarker(facts.Marker)
	if !ok || facts.WindowID == mk.WindowID || facts.WindowID != sh.ArborWindow || mk.Holder != sh.Holder || !d.holderStands(ctx, mk.Holder, sh.PaneID) {
		return "", nil, nil, ownSize{}, false, nil
	}
	if now, rerr := d.readPane(ctx, own); rerr != nil || now.WindowID != sh.ArborWindow || now.WindowPanes != sh.ArborPanes+1 {
		return "", nil, nil, ownSize{}, false, nil
	}
	og, rerr1 := d.paneGeom(ctx, own)
	hg, rerr2 := d.paneGeom(ctx, sh.PaneID) // the shown pane sits where the stand-in was made
	if rerr1 != nil || rerr2 != nil {
		return "", nil, nil, ownSize{}, false, nil
	}
	if sh.ArborPanes > 1 && (og.top != hg.top || og.height != hg.height || hg.left != og.left+og.width+1) {
		return "", nil, nil, ownSize{}, false, nil
	}
	// The shown pane's columns and its divider go back to Arbor's pane.
	total := og.width + hg.width + 1
	size := sidebarSize
	if s.share.percent > 0 {
		if cols, ok := agentCols(total, og.window, s.share.percent, s.share.minCols); ok {
			size = strconv.Itoa(cols)
		}
	}
	chain := swapBackChain(sh.PaneID, mk)
	chain = append(chain, ";", "split-window", "-d", "-h", "-l", size, "-t", own, "-P", "-F", "#{pane_id}", holderProgram, ";")
	chain = append(chain, sizeProbe(own)...)
	out, cerr := d.tmux(ctx, d.Timeout, chain...)
	if cerr != nil {
		// Nothing changed when the swap itself failed. When it happened, the old
		// pane is back (the stand-in goes, the window gets its old setting):
		// nothing is shown, as after a put-back followed by a failed show.
		if now, rerr := d.readPane(ctx, sh.PaneID); rerr != nil || now.WindowID != mk.WindowID {
			return "", nil, nil, ownSize{}, false, cerr
		}
		s.shown = nil
		s.moved = append(s.moved, sh.PaneID)
		s.wide = nil
		d.unmark(ctx, sh.PaneID)
		d.endHolder(ctx, mk.Holder, sh.PaneID)
		d.restoreArborWindow(ctx, sh)
		return "", nil, nil, ownSize{}, false, cerr
	}
	// Arbor's pane has the share of the window the split gave it; the width it
	// had before the first show is still what RestoreSize gives back.
	s.shown = nil
	s.moved = append(s.moved, sh.PaneID)
	s.wide = nil
	from = &sizedFrom{Shown: agent, widened: widened{Pane: own, Width: og.width, Window: og.window}}
	if s.sized != nil && s.sized.Shown == sh.PaneID {
		from.widened = s.sized.widened
	} else {
		from.Width = total // before the first show Arbor's pane had all of it
	}
	w, h, printed, got := parseSizeProbe(out)
	holder = strings.TrimSpace(printed)
	if !paneIDPattern.MatchString(holder) {
		d.restoreArborWindow(ctx, sh)
		return "", nil, nil, ownSize{}, false, errors.New("tmux did not say which pane it made")
	}
	arbor = &shownPane{PaneID: agent, ArborWindow: sh.ArborWindow, ArborLayout: sh.ArborLayout, ArborPanes: sh.ArborPanes}
	return holder, arbor, from, ownSize{w, h, got}, true, nil
}

// ---- putting back ----

// Hide puts the shown pane back. It is what quitting calls.
func (s *Sidebar) Hide(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hideAllLocked(ctx)
}

// hideAllLocked clears the space beside Arbor: the swapped agent pane goes
// back.
func (s *Sidebar) hideAllLocked(ctx context.Context) error {
	return s.hideLocked(ctx)
}

func (s *Sidebar) hideLocked(ctx context.Context) error {
	sh := s.shown
	if sh == nil {
		return nil
	}
	// Arbor's pane takes the whole window when the stand-in goes, so a pane
	// that was widened for a panel needs no resize of its own first (it would
	// be one more size change, one more redraw). With other panes in the
	// window the widened pane goes back before the layout is restored.
	fast := s.wide != nil && sh.ArborPanes == 1
	if !fast {
		s.restoreLocked(ctx)
	}
	facts, err := s.Desk.readPane(ctx, sh.PaneID)
	if err != nil {
		// The pane is gone (the agent ended): nothing to put back, but the
		// stand-in that held its place must not be left behind.
		s.shown = nil
		if fast {
			s.wide = nil
		}
		s.Desk.endHolder(ctx, sh.Holder, sh.PaneID)
		s.Desk.restoreArborWindow(ctx, sh)
		s.readOwn(ctx)
		return nil
	}
	mk, ok := parseMarker(facts.Marker)
	if !ok {
		// Someone cleared the marker; the pane is no longer Arbor's to move.
		// The stand-in still goes, and the border label comes off.
		s.shown = nil
		if fast {
			s.wide = nil
		}
		s.Desk.clearBorder(ctx, sh.PaneID)
		s.Desk.endHolder(ctx, sh.Holder, sh.PaneID)
		s.Desk.restoreArborWindow(ctx, sh)
		s.readOwn(ctx)
		return nil
	}
	// A failed put-back keeps the state, so v or quitting can try again. A
	// LayoutError is not a failure: the pane is back, so Arbor lets go of it
	// and hands the warning on.
	windowDone, ownNow, err := s.Desk.putBack(ctx, sh.PaneID, mk, sh)
	if err != nil && !isLayoutError(err) {
		return err
	}
	s.shown = nil
	s.moved = append(s.moved, sh.PaneID)
	if fast {
		s.wide = nil
	}
	if !windowDone {
		s.Desk.restoreArborWindow(ctx, sh)
	}
	// Arbor's pane has its new size now; the same call that put the pane back
	// read it when it could (the window's layout was restored in it too).
	if ownNow.ok && windowDone {
		s.noteOwn(ownNow.w, ownNow.h)
	} else {
		s.readOwn(ctx)
	}
	return err
}

// RestoreMarked puts back every pane that carries Arbor's marker and was left
// by an Arbor that no longer runs (or by this one). It runs when Arbor starts,
// which is how a crash while showing is repaired. A pane that a live Arbor
// (another window) is showing is left alone. It returns how many were put
// back.
func (s *Sidebar) RestoreMarked(ctx context.Context) (int, error) {
	d := s.Desk
	if !d.InTmux() {
		return 0, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// A border label a crashed Arbor left on this window goes first.
	if own := d.Getenv("TMUX_PANE"); paneIDPattern.MatchString(own) {
		if f, err := d.readPane(ctx, own); err == nil {
			d.restoreBorder(ctx, f.WindowID, own)
		}
	}
	out, err := d.tmux(ctx, d.Timeout, "list-panes", "-a", "-F", "#{pane_id}\t#{"+originOption+"}")
	if err != nil {
		if noServer(err) {
			return 0, nil
		}
		return 0, err
	}
	var table map[int]int
	count := 0
	var firstErr error
	for _, line := range strings.Split(out, "\n") {
		id, text, found := strings.Cut(line, "\t")
		if !found || strings.TrimSpace(text) == "" || !paneIDPattern.MatchString(id) {
			continue
		}
		mk, ok := parseMarker(text)
		if !ok {
			continue // not a marker Arbor wrote
		}
		if mk.Owner != s.ownPID() {
			if table == nil {
				if table, err = d.ParentTable(ctx); err != nil {
					return count, err
				}
			}
			if s.ownerAlive(ctx, table, mk.Owner) {
				continue // another Arbor is showing it right now
			}
		}
		if s.shown != nil && s.shown.PaneID == id {
			s.shown = nil
		}
		if _, _, err := d.putBack(ctx, id, mk, nil); err != nil {
			firstErr = firstProblem(firstErr, err)
			if !isLayoutError(err) {
				continue
			}
			// Only the window's layout is off: the pane is back, so it counts.
		}
		count++
	}
	return count, firstErr
}

// putBack moves a marked pane back to where its marker says. It tries, in
// order: swap with the stand-in (the pane lands exactly where it was); join
// the window it came from, when the stand-in is gone but the window is not;
// a new window in the original session; a new window in Arbor's own session
// (the original session is gone). Then the marker is removed. When the pane is
// back but its window's layout could not be restored, the pane is put back all
// the same and the result is a *LayoutError (not a failure).
//
// sh is what Arbor remembers about its own window (nil when a crashed Arbor's
// pane is repaired). With it, the swap path gives Arbor's window its border
// setting and layout back in the same tmux call as the swap, so Arbor's pane
// changes size once; windowDone says so and the caller has nothing left to
// restore.
func (d *Desk) putBack(ctx context.Context, pane string, mk marker, sh *shownPane) (windowDone bool, ownNow ownSize, err error) {
	// A crash between writing the marker and the swap leaves the pane at home
	// with a stand-in that holds nothing: swapping would move it away. Only
	// the marker and the stand-in need to go.
	if now, err := d.readPane(ctx, pane); err == nil && now.WindowID == mk.WindowID {
		d.unmark(ctx, pane)
		d.endHolder(ctx, mk.Holder, pane)
		return false, ownSize{}, nil
	}
	var layoutErr error
	switch {
	case d.holderStands(ctx, mk.Holder, pane):
		chain := swapBackChain(pane, mk)
		own := d.Getenv("TMUX_PANE")
		if sh != nil {
			chain = joinChain(chain, d.windowTail(ctx, sh))
			if paneIDPattern.MatchString(own) {
				// Arbor's pane takes the window back in this call: read its size
				// in it (see sizeProbe).
				chain = append(chain, ";")
				chain = append(chain, sizeProbe(own)...)
			}
		}
		out, err := d.tmux(ctx, d.Timeout, chain...)
		if err != nil {
			// Nothing was changed when the swap itself failed. When it did
			// happen (a later command failed, or the call timed out after tmux
			// acted), the rest is done one step at a time.
			if now, rerr := d.readPane(ctx, pane); rerr != nil || now.WindowID != mk.WindowID {
				return false, ownSize{}, err
			}
			d.unmark(ctx, pane)
			d.endHolder(ctx, mk.Holder, pane)
			return false, ownSize{}, nil
		}
		// The chain removed the stand-in; when its guard found another tag
		// (nothing of ours) the stand-in is left, and this ends it the
		// careful way, or does nothing.
		d.endHolder(ctx, mk.Holder, pane)
		w, h, _, got := parseSizeProbe(out)
		return sh != nil, ownSize{w, h, got}, nil
	case d.exists(ctx, mk.WindowID):
		// The pane is back even when the layout could not be restored, so the
		// work below still runs; the layout problem is handed on at the end.
		if err := d.joinBack(ctx, pane, mk); err != nil {
			if !isLayoutError(err) {
				return false, ownSize{}, err
			}
			layoutErr = err
		}
	default:
		if err := d.breakOut(ctx, pane, mk); err != nil {
			return false, ownSize{}, err
		}
	}
	d.unmark(ctx, pane)
	// A stand-in that is still around but no longer in its place (someone
	// moved it) has nothing to hold any more.
	if d.holderStands(ctx, mk.Holder, pane) {
		d.endHolder(ctx, mk.Holder, pane)
	}
	return false, ownSize{}, layoutErr
}

// swapBackChain is the tmux commands that put an agent pane back by swapping
// it with its stand-in, take the marker and the border label off the pane and
// remove the stand-in, as one list (commands separated by ";"). A failing
// command ends the list, so when the swap fails nothing else ran. The stand-in
// is removed with kill-pane, guarded by tmux itself: only a pane that still
// carries the tag naming this agent pane is killed (the way Stop does it), and
// after the swap it sits in Arbor's window, never in the agent's.
func swapBackChain(pane string, mk marker) []string {
	return []string{
		"swap-pane", "-d", "-s", pane, "-t", mk.Holder, ";",
		"set-option", "-p", "-u", "-t", pane, originOption, ";",
		"set-option", "-p", "-u", "-t", pane, "pane-border-format", ";",
		"set-option", "-p", "-u", "-t", pane, labelOption, ";",
		"if-shell", "-F", "-t", mk.Holder, "#{==:#{" + holderOption + "}," + pane + "}", "kill-pane -t " + mk.Holder,
	}
}

// joinChain appends more commands to a command list.
func joinChain(chain []string, more [][]string) []string {
	for _, c := range more {
		chain = append(chain, ";")
		chain = append(chain, c...)
	}
	return chain
}

// exists reports whether tmux knows the target (a window id such as @3 or a
// pane id such as %5). display-message answers for some other target when this
// one is gone, so the answer must be the target's own id.
func (d *Desk) exists(ctx context.Context, target string) bool {
	format := "#{window_id}"
	if strings.HasPrefix(target, "%") {
		format = "#{pane_id}"
	}
	out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", target, format)
	return err == nil && strings.TrimSpace(out) == target
}

// holderStands reports whether holder is still the stand-in of the agent pane:
// it exists and carries the tag that names that pane.
func (d *Desk) holderStands(ctx context.Context, holder, agent string) bool {
	if !paneIDPattern.MatchString(holder) {
		return false
	}
	out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", holder, "#{pane_id}\t#{"+holderOption+"}")
	return err == nil && strings.TrimSpace(out) == holder+"\t"+agent
}

// endHolder tells the stand-in to exit (it exits on one exact line, and only
// Arbor's own stand-in, tagged for this agent pane, is ever sent it), then
// waits briefly for it to go. Nothing is killed.
//
// The target check before the keys is the stand-in's own version of
// checkTarget (which refuses a shell, and the stand-in is one): never Arbor's
// own pane, and the pane must still carry the tag for this agent. The tag is
// read again by tmux in the same call that types the line (if-shell -F), so
// nothing can change the pane between the check and the keys.
func (d *Desk) endHolder(ctx context.Context, holder, agent string) {
	if !paneIDPattern.MatchString(agent) || holder == d.Getenv("TMUX_PANE") || !d.holderStands(ctx, holder, agent) {
		return
	}
	cond := "#{==:#{" + holderOption + "}," + agent + "}"
	if _, err := d.tmux(ctx, d.Timeout, "if-shell", "-F", "-t", holder, cond, "send-keys -t "+holder+" "+holderDone+" Enter"); err != nil {
		return
	}
	deadline := time.Now().Add(putBackWait)
	for time.Now().Before(deadline) {
		if !d.exists(ctx, holder) {
			return
		}
		if !sleepCtx(ctx, 20*time.Millisecond) {
			return
		}
	}
}

// unmark removes the marker from a pane, and the border label with it: the
// label belongs to a pane while it is shown beside Arbor and goes the moment
// it is swapped out.
func (d *Desk) unmark(ctx context.Context, pane string) {
	d.tmux(ctx, d.Timeout, "set-option", "-p", "-u", "-t", pane, originOption)
	d.clearBorder(ctx, pane)
}

// SetLabel writes a label on the top border of the pane shown beside Arbor, so
// you can see which agent you are typing to. It is an error when nothing
// is shown.
//
// The idea in plain words: the label text goes in a pane option of its own and
// the pane's border format just prints it, so only the shown pane carries it.
// tmux has one switch for "draw a border line at all" and it belongs to the
// window, so Arbor's own window gets that switch while an agent is shown (its
// own pane's border line is then blank: the list's own box title names Arbor
// just below it, arborFormat). Everything is set by id on the shown
// pane and on Arbor's own window and pane, never on the server's global
// options and never on another session or window. What the window had before
// is written down (borderPrevOption) and given back the moment the pane
// leaves, and the pane options go with the pane's marker (unmark).
func (s *Sidebar) SetLabel(ctx context.Context, label string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.shown == nil {
		return errors.New("nothing is shown beside Arbor")
	}
	return s.Desk.setBorder(ctx, s.shown.PaneID, label, s.shown.ArborWindow, s.Desk.Getenv("TMUX_PANE"))
}

// windowOwn reads an option as set on the window itself (not inherited from a
// session or the server). ok is false when the window does not set it.
func (d *Desk) windowOwn(ctx context.Context, window, name string) (value string, ok bool) {
	out, err := d.tmux(ctx, d.Timeout, "show-options", "-w", "-t", window, name)
	if err != nil {
		return "", false
	}
	line := strings.TrimSpace(out)
	rest, found := strings.CutPrefix(line, name)
	if !found {
		return "", false
	}
	return strings.TrimSpace(rest), true
}

// setBorder gives the shown pane a top border that prints label, and Arbor's
// own pane a blank one (arborFormat). The label is stored in a pane option and read
// back by the format, so no character in it is ever taken for format syntax.
// The window's own "pane-border-status" is written down first, so
// restoreBorder can put it back.
func (d *Desk) setBorder(ctx context.Context, pane, label, window, own string) error {
	if !paneIDPattern.MatchString(pane) || !windowIDPattern.MatchString(window) {
		return errors.New("not a pane or window id: " + pane + " " + window)
	}
	fail := func(err error) error {
		d.clearBorder(ctx, pane)
		d.restoreBorder(ctx, window, own)
		return err
	}
	if err := d.rememberBorder(ctx, window); err != nil {
		return err
	}
	// One tmux call for all of it: the label is set right after a show, while
	// Arbor's pane still shows the frame it had before the split, and every call
	// made here is time on that cut frame.
	chain := []string{
		"set-option", "-w", "-t", window, "pane-border-status", "top", ";",
		"set-option", "-p", "-t", pane, labelOption, label, ";",
		"set-option", "-p", "-t", pane, "pane-border-format", d.labelFormat(),
	}
	if paneIDPattern.MatchString(own) {
		chain = append(chain, ";", "set-option", "-p", "-t", own, "pane-border-format", d.arborFormat())
	}
	chain = joinChain(chain, d.styleCmds(ctx, window))
	if _, err := d.tmux(ctx, d.Timeout, chain...); err != nil {
		return fail(err)
	}
	return nil
}

// rememberBorder writes down the window's own pane-border-status, once, so
// restoreBorder can give it back. It does nothing when it is written down
// already.
func (d *Desk) rememberBorder(ctx context.Context, window string) error {
	if _, saved := d.windowOwn(ctx, window, borderPrevOption); saved {
		return nil
	}
	prev := "-" // the window did not set it itself
	if v, ok := d.windowOwn(ctx, window, "pane-border-status"); ok && v != "" {
		prev = v
	}
	_, err := d.tmux(ctx, d.Timeout, "set-option", "-w", "-t", window, borderPrevOption, prev)
	return err
}

// borderPrep writes the window's border setting down (rememberBorder) and returns the tmux commands that switch the top border on and
// give Arbor's own pane its blank border text (arborFormat), each ended by ";" so they can
// lead another command in the same tmux call. Run with the split, the window
// changes size once instead of once for the split and again for the border.
func (d *Desk) borderPrep(ctx context.Context, window, own string) ([]string, error) {
	if err := d.rememberBorder(ctx, window); err != nil {
		return nil, err
	}
	prep := []string{"set-option", "-w", "-t", window, "pane-border-status", "top", ";"}
	if paneIDPattern.MatchString(own) {
		prep = append(prep, "set-option", "-p", "-t", own, "pane-border-format", d.arborFormat(), ";")
	}
	for _, c := range d.styleCmds(ctx, window) {
		prep = append(prep, c...)
		prep = append(prep, ";")
	}
	return prep, nil
}

// clearBorder takes the border label off a pane. It is harmless on a pane that
// has none.
func (d *Desk) clearBorder(ctx context.Context, pane string) {
	for _, opt := range []string{"pane-border-format", labelOption} {
		d.tmux(ctx, d.Timeout, "set-option", "-p", "-u", "-t", pane, opt)
	}
}

// restoreBorder gives Arbor's window the border setting it had before
// setBorder, and takes the border format (arborFormat) off Arbor's own pane. It does
// nothing when setBorder never ran for that window.
func (d *Desk) restoreBorder(ctx context.Context, window, own string) {
	for _, c := range d.restoreBorderCmds(ctx, window, own) {
		d.tmux(ctx, d.Timeout, c...)
	}
}

// restoreBorderCmds is the tmux commands restoreBorder runs (none when
// setBorder never ran for that window), so they can ride in another call.
func (d *Desk) restoreBorderCmds(ctx context.Context, window, own string) [][]string {
	if !windowIDPattern.MatchString(window) {
		return nil
	}
	prev, ok := d.windowOwn(ctx, window, borderPrevOption)
	if !ok {
		return nil
	}
	var cmds [][]string
	if prev == "-" || prev == "" {
		cmds = append(cmds, []string{"set-option", "-w", "-u", "-t", window, "pane-border-status"})
	} else {
		cmds = append(cmds, []string{"set-option", "-w", "-t", window, "pane-border-status", prev})
	}
	cmds = append(cmds, d.styleRestoreCmds(ctx, window)...)
	cmds = append(cmds, []string{"set-option", "-w", "-u", "-t", window, borderPrevOption})
	if paneIDPattern.MatchString(own) {
		cmds = append(cmds, []string{"set-option", "-p", "-u", "-t", own, "pane-border-format"})
	}
	return cmds
}

// joinBack puts the pane into the window it came from, at its old position,
// and gives that window its old layout. It is used when the window is still
// there but the stand-in is not. When the pane is joined but the layout cannot
// be applied, the error is a *LayoutError.
func (d *Desk) joinBack(ctx context.Context, pane string, mk marker) error {
	out, err := d.tmux(ctx, d.Timeout, "list-panes", "-t", mk.WindowID, "-F", "#{pane_index}\t#{pane_id}")
	if err != nil {
		return err
	}
	var ids []string // by pane index
	for _, line := range strings.Split(out, "\n") {
		if _, id, found := strings.Cut(line, "\t"); found && paneIDPattern.MatchString(id) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return d.breakOut(ctx, pane, mk)
	}
	args := []string{"join-pane", "-d", "-h", "-s", pane}
	switch {
	case mk.PaneIndex >= len(ids):
		args = append(args, "-t", ids[len(ids)-1])
	case mk.PaneIndex == 0:
		args = append(args, "-b", "-t", ids[0])
	default:
		args = append(args, "-t", ids[mk.PaneIndex-1])
	}
	if _, err := d.tmux(ctx, d.Timeout, args...); err != nil {
		return err
	}
	// The window is as it was when the layout can be applied (same panes).
	if _, err := d.tmux(ctx, d.Timeout, "select-layout", "-t", mk.WindowID, mk.Layout); err != nil {
		return &LayoutError{Err: err}
	}
	return nil
}

// breakOut gives the pane a window of its own: in its original session at its
// old window number if that is free, else at the end of that session; when the
// session is gone too, at the end of Arbor's own session.
func (d *Desk) breakOut(ctx context.Context, pane string, mk marker) error {
	name := []string{}
	if mk.WindowName != "" {
		name = []string{"-n", mk.WindowName}
	}
	try := func(target string, after bool) error {
		args := append([]string{"break-pane", "-d", "-s", pane}, name...)
		if after {
			args = append(args, "-a")
		}
		_, err := d.tmux(ctx, d.Timeout, append(args, "-t", target)...)
		return err
	}
	// The session is found by its id; the name is only the fallback.
	for _, session := range []string{mk.SessionID, "=" + mk.Session} {
		if d.sessionExists(ctx, session) {
			if err := try(session+":"+strconv.Itoa(mk.WindowIndex), false); err == nil {
				return nil
			}
			return try(session+":", true)
		}
	}
	// The session ended with its last window. Make a session with the old name
	// (detached) and put the agent in it, so it is filed under its own name
	// again and not under Arbor's session.
	if err := d.recreateSession(ctx, pane, mk); err == nil {
		return nil
	}
	own, ok, err := d.OwnSession(ctx)
	if err != nil {
		return err
	}
	if !ok || !ValidName(own) {
		return errors.New("the session the pane came from is gone and Arbor's own session is not known")
	}
	return try("="+own+":", true)
}

// recreateSession starts a detached session called as the old one, whose first
// window holds a stand-in, and swaps the agent pane into that place (the same
// move as showing). The stand-in then goes to Arbor's window, where it exits.
func (d *Desk) recreateSession(ctx context.Context, pane string, mk marker) error {
	args := []string{"new-session", "-d", "-s", mk.Session}
	if mk.WindowName != "" {
		args = append(args, "-n", mk.WindowName)
	}
	out, err := d.tmux(ctx, d.Timeout, append(args, "-P", "-F", "#{pane_id}", holderProgram)...)
	if err != nil {
		return err
	}
	holder := strings.TrimSpace(out)
	if !paneIDPattern.MatchString(holder) {
		return errors.New("tmux did not say which pane it made")
	}
	if _, err := d.tmux(ctx, d.Timeout, "set-option", "-p", "-t", holder, holderOption, pane); err != nil {
		return err
	}
	d.tmux(ctx, d.Timeout, "set-option", "-p", "-t", holder, "remain-on-exit", "off")
	if _, err := d.tmux(ctx, d.Timeout, "swap-pane", "-d", "-s", pane, "-t", holder); err != nil {
		d.endHolder(ctx, holder, pane) // the new session ends with its only pane
		return err
	}
	d.endHolder(ctx, holder, pane)
	return nil
}

// sessionExists reports whether tmux knows the session (an id such as $3, or
// "=name" for an exact name).
func (d *Desk) sessionExists(ctx context.Context, target string) bool {
	_, err := d.tmux(ctx, d.Timeout, "has-session", "-t", target)
	return err == nil
}

// restoreArborWindow gives Arbor's window its old layout once the stand-in is
// gone, when it has the same number of panes as before.
func (d *Desk) restoreArborWindow(ctx context.Context, sh *shownPane) {
	d.restoreBorder(ctx, sh.ArborWindow, d.Getenv("TMUX_PANE")) // the border label
	if sh.ArborLayout == "" || sh.ArborWindow == "" {
		return
	}
	out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", sh.ArborWindow, "#{window_id}\t#{window_panes}")
	if err != nil || strings.TrimSpace(out) != sh.ArborWindow+"\t"+strconv.Itoa(sh.ArborPanes) {
		return
	}
	d.tmux(ctx, d.Timeout, "select-layout", "-t", sh.ArborWindow, sh.ArborLayout)
}

// windowTail is what restoreArborWindow would run once the stand-in is gone,
// worked out while it is still there (the window then has one pane more), as
// commands to ride in the same tmux call as the put-back: the border setting
// back, and the old layout when the window holds the same panes as before.
func (d *Desk) windowTail(ctx context.Context, sh *shownPane) [][]string {
	cmds := d.restoreBorderCmds(ctx, sh.ArborWindow, d.Getenv("TMUX_PANE"))
	if sh.ArborLayout == "" || sh.ArborWindow == "" {
		return cmds
	}
	out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", sh.ArborWindow, "#{window_id}\t#{window_panes}")
	if err != nil || strings.TrimSpace(out) != sh.ArborWindow+"\t"+strconv.Itoa(sh.ArborPanes+1) {
		return cmds
	}
	return append(cmds, []string{"select-layout", "-t", sh.ArborWindow, sh.ArborLayout})
}
