package tmuxdesk

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// This file is the status note: how `arbor attach` (cmd/arbor/attach.go)
// turns the status line of an agent's session off while another computer
// looks at it, shows it again while someone at this computer looks too, and
// how it is put back.
//
// The idea in plain words: tmux draws a session's status line for every
// client of it, so a laptop that opens an agent of this computer would see
// this computer's status line under the agent, above its own. tmux has no
// status line per client. So while at least one viewer looks at a session
// and nobody at this computer does, that session's own "status" option is
// off. Your own screen wins: while a client of this computer is on the
// session too, the status is what it was before (the viewer sees this
// computer's bar meanwhile). When the last viewer goes it is put back exactly
// as it was: set on the session to the value it had, or not set at all, so it
// follows the global one again.
//
// A "local client" is a client of the session that is not suspended (tmux
// itself does not count a suspended client as attached) and is not the tmux
// client of a live viewer: attach is the parent of its own client, so a
// client whose parent process is a live viewer is a viewer's, any other one
// (however it got there, switch-client included) is someone's at this
// computer.
//
// So a session with viewers is in one of two states:
//
//   - hidden: no local client; the session's own status is "off", set by
//     attach.
//   - shown: a local client is there; the session's status is exactly as
//     before viewing, and StatusShownOption says Arbor showed it.
//
// The first viewer picks the state when it arrives (one that comes while
// someone at this computer is on the session never hides the bar), and every
// later one moves it, and so does the running Arbor's poll (HealStatus), in
// both directions, every few seconds. When the status the session has is not
// the one its state says (off when hidden, the value from before when shown),
// the owner changed it: nothing moves it again, and when the last viewer goes
// it is left as the owner set it and only the notes go.
//
// Three notes on the session hold what is needed, all Arbor's own session
// options, and every change targets the session by its id ("$3"), so a rename
// while it is viewed changes nothing:
//
//   - StatusPrevOption: the session's own status before ("on", "2", ..., or "-"
//     when it was not set on the session). Written once, by the first viewer;
//     its presence means "attach looks after this bar".
//   - StatusViewersOption: the viewers, each as ".<pid>-<start>": the process
//     id of the `arbor attach` that looks, and a stamp of when that process
//     started (ViewerStarts: clock ticks since boot on Linux, the second on
//     macOS). A process id alone can be reused; with its start stamp, and
//     still running `arbor attach`, it names one process only, so a viewer
//     that died without cleaning up (kill -9, its ssh gone) is told from a
//     live one and dropped.
//   - StatusShownOption: "1" while the bar is shown for a local client (the
//     shown state); not set while it is hidden. It is what tells "Arbor showed
//     the bar again" from "the owner turned it back on".
//
// Each step is one read and one tmux command that checks, inside tmux, that
// nothing changed since the read (if-shell -F on the notes, the status, and
// the number of clients), so two viewers or a viewer and the poll at once
// never lose each other's entries or undo each other: a viewer adds itself
// with "set-option -a" (an append inside tmux), the first one writes the note
// only while there is none, an entry is removed only while the list is
// exactly as read, a move between hidden and shown happens only while the
// notes, the status and the clients are as read, and the bar is put back only
// while the list is empty. A step whose check failed reads again and tries
// again.
//
// Nothing else is ever set: no session or window is made, linked, renamed or
// killed, and Arbor's own session (it carries @arbor-desk) is never touched.
// A session whose status is already off (on the session or globally) gets no
// note.

// The notes, all session options of the viewed session.
const (
	StatusPrevOption    = "@arbor-status-prev"
	StatusViewersOption = "@arbor-status-viewers"
	StatusShownOption   = "@arbor-status-shown"
	// statusUnset is the note's value when the session had no status of its own.
	statusUnset = "-"
)

// StatusViewer is one viewer: the process id of `arbor attach` and the stamp
// of when that process started (ViewerStarts).
type StatusViewer struct {
	PID   int
	Start int64
}

// String is the viewer as the note holds it: "<pid>-<start>".
func (v StatusViewer) String() string {
	return strconv.Itoa(v.PID) + "-" + strconv.FormatInt(v.Start, 10)
}

// valid reports whether the viewer can be written down.
func (v StatusViewer) valid() bool { return v.PID > 1 && v.Start > 0 }

// StatusRunner is what the note steps need: a tmux call (one command, its
// output; the caller makes sure it runs with -u), the start times of the
// viewers' processes (ViewerStarts) and the parents of the session's clients
// (ParentsOf). attach and the Desk each give their own.
type StatusRunner struct {
	Tmux    func(args ...string) (string, error)
	Starts  func(pids []int) (map[int]int64, error)
	Parents func(pids []int) (map[int]int, error)
}

// statusTries is how often a step is tried again when the notes changed
// between its read and its write (another viewer came or went).
const statusTries = 20

// statusState is what one read of a session says.
type statusState struct {
	id        string // the session's id, as tmux answered
	effective string // the status the session uses now ("on", "off", "2" ...)
	prev      string // StatusPrevOption ("" when there is none)
	viewers   string // StatusViewersOption, as it is
	shown     bool   // StatusShownOption is set: the bar is shown for a local client
	attached  string // how many clients tmux counts as attached (not suspended)
	desk      bool   // Arbor's own session (@arbor-desk)
}

var (
	// statusValue is what a status value or the note may look like (tmux's
	// own are on, off and 2 to 5); anything else is never written back.
	statusValue = regexp.MustCompile(`^(-|[a-z0-9]{1,8})$`)
	// viewersText is what the viewers note may look like: nothing tmux would
	// read as anything but text inside a format or a command.
	viewersText = regexp.MustCompile(`^(\.[0-9]+-[0-9]+)*$`)
	// countText is a number of clients.
	countText = regexp.MustCompile(`^[0-9]{1,6}$`)
)

// read asks tmux about the session in one call. A session that is gone is
// answered for by another (display-message does that), so the id must be the
// one asked.
func (r StatusRunner) read(session string) (statusState, bool, error) {
	out, err := r.Tmux("display-message", "-p", "-t", session,
		"#{session_id}\t#{status}\t#{"+StatusPrevOption+"}\t#{"+StatusViewersOption+"}\t#{"+StatusShownOption+"}\t#{session_attached}\t#{@arbor-desk}")
	if err != nil {
		return statusState{}, false, err
	}
	f := strings.Split(strings.TrimRight(out, "\n"), "\t")
	if len(f) != 7 || f[0] != session || !countText.MatchString(f[5]) {
		return statusState{}, false, nil
	}
	return statusState{id: f[0], effective: f[1], prev: f[2], viewers: f[3], shown: f[4] != "", attached: f[5], desk: f[6] != ""}, true, nil
}

// own is the session's own status ("" when it has none and follows the global
// one).
func (r StatusRunner) own(session string) (string, error) {
	out, err := r.Tmux("show-options", "-q", "-v", "-t", session, "status")
	return strings.TrimSpace(out), err
}

// expectedOwn is the session's own status as its state says it is: "off"
// while hidden, the value from before while shown ("" when it had none).
// Anything else means the owner changed it.
func (st statusState) expectedOwn() string {
	if !st.shown {
		return "off"
	}
	if st.prev == statusUnset {
		return ""
	}
	return st.prev
}

// The conditions the steps hand to if-shell -F: true ("1") or false ("0").
func both(a, b string) string           { return "#{&&:" + a + "," + b + "}" }
func absent(option string) string       { return "#{?" + option + ",0,1}" }
func present(option string) string      { return "#{?" + option + ",1,0}" }
func equal(format, value string) string { return "#{==:" + format + "," + value + "}" }

// viewersAsRead is true while the viewers note is exactly st.viewers.
func (st statusState) viewersAsRead() string {
	if st.viewers == "" {
		return absent(StatusViewersOption)
	}
	return equal("#{"+StatusViewersOption+"}", st.viewers)
}

// shownAsRead is true while the shown note is as it was read.
func (st statusState) shownAsRead() string {
	if st.shown {
		return present(StatusShownOption)
	}
	return absent(StatusShownOption)
}

// unchanged is true while the notes, the status and the number of attached
// clients are all as read: the check of a move between hidden and shown.
func (st statusState) unchanged() string {
	return both(st.viewersAsRead(), both(st.shownAsRead(),
		both(equal("#{session_attached}", st.attached), equal("#{status}", st.effective))))
}

// q puts a session id in single quotes for a command tmux parses: a bare "$3"
// would be read as an environment variable.
func q(session string) string { return "'" + session + "'" }

// showCmds are the commands that show the bar again as it was before viewing
// (the shown state).
func showCmds(session, prev string) []string {
	put := "set-option -t " + q(session) + " status " + prev
	if prev == statusUnset {
		put = "set-option -u -t " + q(session) + " status"
	}
	return []string{put, "set-option -t " + q(session) + " " + StatusShownOption + " 1"}
}

// hideCmds are the commands that hide the bar (the hidden state).
func hideCmds(session string) []string {
	return []string{"set-option -t " + q(session) + " status off", "set-option -u -t " + q(session) + " " + StatusShownOption}
}

// localClients is how many clients of the session are someone's at this
// computer: listed on the session, not suspended, and not the client of a
// live viewer (viewers holds the live viewers' process ids; attach is the
// parent of its client). An error means it could not be told.
func (r StatusRunner) localClients(session string, st statusState, viewers map[int]bool) (int, error) {
	if st.attached == "0" {
		return 0, nil
	}
	out, err := r.Tmux("list-clients", "-t", session, "-F", "#{client_pid}\t#{client_flags}")
	if err != nil {
		return 0, err
	}
	var pids []int
	for _, line := range strings.Split(out, "\n") {
		pid, flags, ok := strings.Cut(strings.TrimSpace(line), "\t")
		p, err := strconv.Atoi(pid)
		if !ok || err != nil || p <= 1 || slices.Contains(strings.Split(flags, ","), "suspended") {
			continue
		}
		pids = append(pids, p)
	}
	if len(pids) == 0 || len(viewers) == 0 {
		return len(pids), nil
	}
	if r.Parents == nil {
		return 0, errors.New("no way to read the clients' parents")
	}
	parents, err := r.Parents(pids)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, p := range pids {
		if !viewers[parents[p]] {
			n++
		}
	}
	return n, nil
}

// StatusOff writes viewer v down on the session's notes, and turns the
// session's status line off unless someone at this computer is on the
// session (then it stays as it is and the notes say it is shown). A viewer
// that comes when others are already there only adds itself, then the state
// is moved to what the clients say (settle). on is true when v is now
// written down as a viewer, so StatusBack must run when it leaves; false
// means nothing was changed (Arbor's own session, a status that is already
// off, a session that is gone, or the notes kept changing).
func (r StatusRunner) StatusOff(session string, v StatusViewer) (on bool, err error) {
	if !sessionIDPattern.MatchString(session) || !v.valid() {
		return false, errors.New("not a session id or a viewer")
	}
	entry := "." + v.String()
	for try := 0; try < statusTries; try++ {
		st, ok, err := r.read(session)
		if err != nil || !ok || st.desk {
			return false, err
		}
		if st.prev == "" {
			if st.effective == "off" {
				return false, nil // already off: nothing to do, nothing to put back
			}
			own, err := r.own(session)
			if err != nil {
				return false, err
			}
			if own == "" {
				own = statusUnset
			}
			if !statusValue.MatchString(own) {
				return false, fmt.Errorf("the session's status %q is not one attach can put back", own)
			}
			_, live := r.liveViewers(st.viewers, nil)
			local, err := r.localClients(session, st, live)
			if err != nil {
				local = 1 // can't tell: someone here may be looking, and their screen wins
			}
			cmds := []string{"set-option -t " + q(session) + " " + StatusPrevOption + " " + own}
			if local > 0 {
				cmds = append(cmds, "set-option -t "+q(session)+" "+StatusShownOption+" 1")
			} else {
				// A shown note left behind (an older attach or Arbor removes only
				// the other two notes) would make this "off" read as the owner's.
				cmds = append(cmds, hideCmds(session)...)
			}
			cmds = append(cmds, "set-option -a -t "+q(session)+" "+StatusViewersOption+" "+entry)
			// Only while there is no note (a viewer that got there first wrote
			// down the value from before it turned the bar off), and while the
			// status and the clients are as read.
			cond := both(absent(StatusPrevOption), both(equal("#{session_attached}", st.attached), equal("#{status}", st.effective)))
			if _, err := r.Tmux("if-shell", "-F", "-t", session, cond, strings.Join(cmds, " ; ")); err != nil {
				return false, err
			}
		} else {
			cmd := "set-option -a -t " + q(session) + " " + StatusViewersOption + " " + entry
			if _, err := r.Tmux("if-shell", "-F", "-t", session, present(StatusPrevOption), cmd); err != nil {
				return false, err
			}
		}
		st, ok, err = r.read(session)
		if err != nil || !ok {
			return false, err
		}
		if st.prev != "" && strings.Contains(st.viewers+".", entry+".") {
			r.settle(session) // the others' state may be stale: a local client came meanwhile, say
			return true, nil
		}
	}
	return false, nil
}

// settle moves a viewed session between hidden and shown, to what its
// clients say now: shown while a local client is on it, hidden while none is.
// It moves nothing when the status is not what the state says (the owner
// changed it: theirs stays), when no live viewer is left (StatusBack puts the
// bar back then), or when the clients can't be told apart.
func (r StatusRunner) settle(session string) error {
	for try := 0; try < statusTries; try++ {
		if try > 0 {
			time.Sleep(time.Duration(try) * 5 * time.Millisecond) // others are changing it: let them
		}
		st, ok, err := r.read(session)
		if err != nil || !ok || st.desk || st.prev == "" || st.viewers == "" ||
			!viewersText.MatchString(st.viewers) || !statusValue.MatchString(st.prev) {
			return err
		}
		keep, live := r.liveViewers(st.viewers, nil)
		if keep == "" {
			return nil
		}
		own, err := r.own(session)
		if err != nil {
			return err
		}
		if own != st.expectedOwn() {
			return nil // the owner changed it: never fought
		}
		local, err := r.localClients(session, st, live)
		if err != nil {
			return err
		}
		if want := local > 0; want == st.shown {
			return nil
		}
		cmds := hideCmds(session)
		if local > 0 {
			cmds = showCmds(session, st.prev)
		}
		if _, err := r.Tmux("if-shell", "-F", "-t", session, st.unchanged(), strings.Join(cmds, " ; ")); err != nil {
			return err
		}
		// The next read says whether it took; when the check failed (a viewer,
		// a client or the owner moved meanwhile) it is worked out again.
	}
	return nil
}

// StatusBack takes viewer v (nil when healing) off the session's notes,
// drops viewers whose process is gone, and when no viewer is left puts the
// status back as the note says, then removes the notes. When the session's
// own status is no longer what the state left (the owner changed it), it is
// left alone and only the notes go. When healing (v is nil) and viewers are
// left, it moves the session between hidden and shown (settle): this is the
// running Arbor's poll.
func (r StatusRunner) StatusBack(session string, v *StatusViewer) error {
	if !sessionIDPattern.MatchString(session) {
		return errors.New("not a session id: " + session)
	}
	for try := 0; try < statusTries; try++ {
		if try > 0 {
			time.Sleep(time.Duration(try) * 5 * time.Millisecond) // others are changing the list: let them
		}
		st, ok, err := r.read(session)
		if err != nil || !ok || st.desk {
			return err // a session that is gone has nothing to put back
		}
		if st.prev == "" && st.viewers == "" {
			return nil
		}
		malformed := !viewersText.MatchString(st.viewers)
		if malformed {
			// Not what attach writes (only a hand could put it there): it can't
			// be compared safely inside tmux, so the list starts over with the
			// viewers in it that still run, without the check.
			keep, _ := r.liveViewers(st.viewers, v)
			cmd := "set-option -t " + q(session) + " " + StatusViewersOption + " " + keep
			if keep == "" {
				cmd = "set-option -u -t " + q(session) + " " + StatusViewersOption
			}
			if _, err := r.Tmux("if-shell", "-F", "-t", session, "1", cmd); err != nil {
				return err
			}
			continue
		}
		keep, _ := r.liveViewers(st.viewers, v)
		if keep != st.viewers {
			cmd := "set-option -t " + q(session) + " " + StatusViewersOption + " " + keep
			if keep == "" {
				cmd = "set-option -u -t " + q(session) + " " + StatusViewersOption
			}
			if _, err := r.Tmux("if-shell", "-F", "-t", session, st.viewersAsRead(), cmd); err != nil {
				return err
			}
			if after, ok, err := r.read(session); err != nil || !ok {
				return err
			} else if after.viewers != keep {
				continue // another viewer came or went meanwhile: again
			}
		}
		if keep != "" {
			if v == nil {
				return r.settle(session)
			}
			return nil // someone still looks
		}
		if st.prev == "" {
			return nil // nothing to put back
		}
		own, err := r.own(session)
		if err != nil {
			return err
		}
		var cmds []string
		// Shown, the status is already as before; hidden, it goes back to the
		// note's value. Either way only while it is what the state left.
		if !st.shown && own == st.expectedOwn() && statusValue.MatchString(st.prev) {
			if st.prev == statusUnset {
				cmds = append(cmds, "set-option -u -t "+q(session)+" status")
			} else {
				cmds = append(cmds, "set-option -t "+q(session)+" status "+st.prev)
			}
		}
		cmds = append(cmds, "set-option -u -t "+q(session)+" "+StatusPrevOption,
			"set-option -u -t "+q(session)+" "+StatusViewersOption,
			"set-option -u -t "+q(session)+" "+StatusShownOption)
		// Only while no viewer came in meanwhile (one that did keeps the notes
		// and puts the bar back when it goes), the state is as read, and the
		// status is too (an owner's change meanwhile is theirs: the next read
		// sees it).
		cond := both(absent(StatusViewersOption), both(st.shownAsRead(), equal("#{status}", st.effective)))
		if _, err := r.Tmux("if-shell", "-F", "-t", session, cond, strings.Join(cmds, " ; ")); err != nil {
			return err
		}
		if after, ok, err := r.read(session); err != nil || !ok || after.prev == "" {
			return err
		}
		// The check failed: a viewer came, or the state moved. Again.
	}
	return nil
}

// liveViewers is the viewers list without v and without viewers whose process
// is gone (or is another process now: its start time differs), and the
// process ids of the ones kept. When the start times can't be read, every
// other viewer is kept.
func (r StatusRunner) liveViewers(list string, v *StatusViewer) (string, map[int]bool) {
	var entries []StatusViewer
	var pids []int
	for _, e := range strings.Split(list, ".") {
		pid, start, ok := strings.Cut(e, "-")
		p, err1 := strconv.Atoi(pid)
		s, err2 := strconv.ParseInt(start, 10, 64)
		if !ok || err1 != nil || err2 != nil {
			continue
		}
		w := StatusViewer{PID: p, Start: s}
		if v != nil && w == *v {
			continue
		}
		entries = append(entries, w)
		pids = append(pids, p)
	}
	live := map[int]bool{}
	if len(entries) == 0 {
		return "", live
	}
	alive, err := r.Starts(pids)
	var b strings.Builder
	for _, w := range entries {
		if err != nil || alive[w.PID] == w.Start {
			b.WriteString("." + w.String())
			live[w.PID] = true
		}
	}
	return b.String(), live
}

// StatusHeal looks after every session given that carries the notes: it
// drops viewers whose process is gone, puts the bar back on a session with no
// live viewer left (the repair for a viewer that died without doing it), and
// moves the others between hidden and shown as their clients say.
func (r StatusRunner) StatusHeal(sessions []string) {
	for _, s := range sessions {
		r.StatusBack(s, nil)
	}
}

// StatusNoted reads which sessions carry the note, from list-sessions output
// in the format "#{session_id}\t#{@arbor-status-prev}" (more fields before
// them are ignored).
func StatusNoted(out string) []string {
	var noted []string
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "\t")
		if len(f) >= 2 && f[len(f)-1] != "" && sessionIDPattern.MatchString(f[len(f)-2]) {
			noted = append(noted, f[len(f)-2])
		}
	}
	return noted
}

// StatusNotedFormat is the list-sessions format StatusNoted reads.
const StatusNotedFormat = "#{session_id}\t#{" + StatusPrevOption + "}"

// ServerStartNotes says which tmux server is running (its start time and
// process id, "1794690686:80141", so a server that died and came back reads
// differently; running is false and err nil when no server runs) and which
// sessions carry the status note, from one list-sessions call, so the running
// Arbor learns about a bar to put back without a tmux call of its own.
func (d *Desk) ServerStartNotes(ctx context.Context) (start string, running bool, noted []string, err error) {
	out, err := d.tmux(ctx, d.Timeout, "list-sessions", "-F", "#{start_time}:#{pid}\t"+StatusNotedFormat)
	if err != nil {
		if noServer(err) {
			return "", false, nil, nil
		}
		return "", false, nil, err
	}
	first, _, _ := strings.Cut(strings.TrimSpace(out), "\n")
	start, _, _ = strings.Cut(first, "\t")
	noted = StatusNoted(out)
	for i := range noted {
		noted[i] = strings.Clone(noted[i])
	}
	return strings.Clone(start), true, noted, nil
}

// HealStatus is StatusHeal for this Desk: the running Arbor's poll, which
// also moves viewed sessions between hidden and shown. A read-only Desk (arbor report)
// does nothing: it never changes the server it looks at.
func (d *Desk) HealStatus(ctx context.Context, sessions []string) {
	if d.ReadOnly || len(sessions) == 0 {
		return
	}
	StatusRunner{
		Tmux:    func(args ...string) (string, error) { return d.tmux(ctx, d.Timeout, args...) },
		Starts:  func(pids []int) (map[int]int64, error) { return ViewerStarts(ctx, pids) },
		Parents: func(pids []int) (map[int]int, error) { return ParentsOf(ctx, pids) },
	}.StatusHeal(sessions)
}

// ViewerStarts reads a stamp of when each given process started, for the
// ones that are an `arbor attach` run (the last two words of their command
// line are "attach" and a pane id). Anything else is missing from the map:
// gone, or a process id reused by something else. An error means the process
// table could not be read at all, and then nothing is taken for gone.
//
// On Linux the stamp is the start time from /proc/<pid>/stat, in clock ticks
// since boot, which a change of the wall clock cannot move (ps works its
// start time out from the wall clock, so after a clock step a live viewer
// would look like another process). Elsewhere (macOS) it is ps's start time
// in whole seconds: one "ps -o pid=,lstart=,args= -p PID" per process, in
// the C locale, because ps prints nothing at all when one pid of a list is out
// of its range, and a live viewer must never be taken for gone. There are
// only ever a few. Either way a reused id would also have to be another
// `arbor attach` with the same stamp to pass.
func ViewerStarts(ctx context.Context, pids []int) (map[int]int64, error) {
	if runtime.GOOS == "linux" {
		return procViewerStarts(procRoot, pids)
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	res := map[int]int64{}
	for _, p := range pids {
		if p <= 0 {
			continue
		}
		cmd := exec.CommandContext(ctx, "ps", "-o", "pid=,lstart=,args=", "-p", strconv.Itoa(p))
		cmd.Env = append(cleanEnv(), "LC_ALL=C")
		out, err := cmd.Output()
		var exit *exec.ExitError
		if err != nil && !errors.As(err, &exit) {
			return nil, err // ps did not run
		}
		if s, ok := parseViewerStarts(string(out))[p]; ok {
			res[p] = s
		}
	}
	return res, nil
}

// procRoot is where Linux shows its processes.
var procRoot = "/proc"

// procViewerStarts is ViewerStarts from a /proc tree: each process's start
// time in clock ticks since boot (field 22 of its stat file) when its command
// line ends in "attach %N". When root itself can't be read (this process's
// own stat file is missing), it is an error: nothing is taken for gone.
func procViewerStarts(root string, pids []int) (map[int]int64, error) {
	if _, err := os.Stat(filepath.Join(root, "self", "stat")); err != nil {
		return nil, err
	}
	res := map[int]int64{}
	for _, p := range pids {
		if p <= 0 {
			continue
		}
		dir := filepath.Join(root, strconv.Itoa(p))
		stat, err1 := os.ReadFile(filepath.Join(dir, "stat"))
		cmdline, err2 := os.ReadFile(filepath.Join(dir, "cmdline"))
		if err1 != nil || err2 != nil {
			continue // gone
		}
		args := strings.Split(strings.TrimRight(string(cmdline), "\x00"), "\x00")
		if len(args) < 2 || args[len(args)-2] != "attach" || !paneIDPattern.MatchString(args[len(args)-1]) {
			continue
		}
		if start, ok := procStart(string(stat)); ok {
			res[p] = start
		}
	}
	return res, nil
}

// procStart reads the start time (field 22, clock ticks since boot) from a
// /proc/<pid>/stat line. The program's name (field 2) is in parentheses and may
// hold spaces and parentheses itself, so the fields are counted from the last
// ")".
func procStart(stat string) (int64, bool) {
	i := strings.LastIndexByte(stat, ')')
	if i < 0 {
		return 0, false
	}
	f := strings.Fields(stat[i+1:]) // field 3 (the state) onwards
	if len(f) < 20 {
		return 0, false
	}
	n, err := strconv.ParseInt(f[19], 10, 64)
	return n, err == nil && n > 0
}

// parseViewerStarts reads "pid  Fri Nov 20 09:10:07 2026  args..." lines,
// keeping the processes whose command line ends in "attach %N".
func parseViewerStarts(out string) map[int]int64 {
	res := map[int]int64{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 8 || f[len(f)-2] != "attach" || !paneIDPattern.MatchString(f[len(f)-1]) {
			continue
		}
		pid, err := strconv.Atoi(f[0])
		if err != nil {
			continue
		}
		t, err := time.ParseInLocation("Mon Jan 2 15:04:05 2006", strings.Join(f[1:6], " "), time.Local)
		if err != nil {
			continue
		}
		res[pid] = t.Unix()
	}
	return res
}

// ParentsOf reads the parent process of each given process (the ones that
// still run): on Linux from /proc/<pid>/stat, elsewhere from one
// "ps -axo pid=,ppid=". It tells a viewer's tmux client (its parent is the
// `arbor attach` that started it) from someone's at this computer.
func ParentsOf(ctx context.Context, pids []int) (map[int]int, error) {
	if runtime.GOOS == "linux" {
		return procParents(procRoot, pids)
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ps", "-axo", "pid=,ppid=")
	cmd.Env = cleanEnv()
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ps: %w", err)
	}
	all := parseParentTable(string(out))
	res := map[int]int{}
	for _, p := range pids {
		if pp, ok := all[p]; ok {
			res[p] = pp
		}
	}
	return res, nil
}

// procParents is ParentsOf from a /proc tree: field 4 of each stat file.
func procParents(root string, pids []int) (map[int]int, error) {
	if _, err := os.Stat(filepath.Join(root, "self", "stat")); err != nil {
		return nil, err
	}
	res := map[int]int{}
	for _, p := range pids {
		if p <= 0 {
			continue
		}
		stat, err := os.ReadFile(filepath.Join(root, strconv.Itoa(p), "stat"))
		if err != nil {
			continue // gone
		}
		s := string(stat)
		i := strings.LastIndexByte(s, ')')
		if i < 0 {
			continue
		}
		f := strings.Fields(s[i+1:]) // field 3 (the state) onwards
		if len(f) < 2 {
			continue
		}
		if pp, err := strconv.Atoi(f[1]); err == nil {
			res[p] = pp
		}
	}
	return res, nil
}
