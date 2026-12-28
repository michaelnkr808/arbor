package tmuxdesk

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

// This file is the tmux part of bringing an agent back after a restart.
//
// The idea in plain words: tmux-resurrect brings each tmux session back after
// a restart, but as a bare shell in the right folder, with the agent gone. So
// when Arbor restores an agent, the session's name is often already taken by
// that empty shell. Arbor reuses it, by restarting that one pane with the
// agent in it (respawn-pane -k), only when it can prove the session is exactly
// that leftover: one window, one pane, nothing but an idle shell in it, in the
// agent's folder or the home folder (resurrect often brings the shell back in
// the home folder), no Arbor mark, and not the agent's old process. Anything
// else is left alone and the agent starts under name-2. The same proof lets
// Arbor reuse its own "arbor" session after a restart (cmd/arbor/selfstart.go).
//
// Every way an agent is started again goes through RestoreRecorded: a restore
// after a restart, :restart, and w on a paused agent. An agent that had to live
// as name-2 goes back to its plain name only when no session holds that name
// at all (StartOptions.Again keeps the name it had as the second try, and only
// that recorded name may reuse a leftover shell).

// LeftoverFormat is the list-panes -F format the leftover checks read, one
// line per pane: how many clients are attached to the session, windows in the
// session, panes in the window, dead, pane id, pane pid, the program in front,
// the folder, and the start command (last, so a tab in it can't shift the
// other fields).
const LeftoverFormat = "#{session_attached}\t#{session_windows}\t#{window_panes}\t#{pane_dead}\t#{pane_id}\t#{pane_pid}\t#{pane_current_command}\t#{pane_current_path}\t#{pane_start_command}"

// leftoverFieldCount is how many fields a LeftoverFormat line has.
const leftoverFieldCount = 9

// leftoverLine is one LeftoverFormat line, read into its fields.
type leftoverLine struct {
	attached, windows, panes, dead, pane string
	pid                                  int
	cmd, path, start                     string
}

// parseLeftoverLine reads one LeftoverFormat line; ok is false when it does
// not have every field or its pid is not a number. A dead pane may print no
// pid (tmux 3.8 does): its pid is then 0.
func parseLeftoverLine(line string) (leftoverLine, bool) {
	p := strings.SplitN(line, "\t", leftoverFieldCount)
	if len(p) != leftoverFieldCount {
		return leftoverLine{}, false
	}
	pid, err := strconv.Atoi(p[5])
	if p[3] == "1" && p[5] == "" {
		pid, err = 0, nil
	}
	if err != nil {
		return leftoverLine{}, false
	}
	return leftoverLine{attached: p[0], windows: p[1], panes: p[2], dead: p[3], pane: p[4], pid: pid,
		cmd: p[6], path: p[7], start: p[8]}, true
}

// LeftoverPanePID is the pane pid of the first line of LeftoverFormat output,
// 0 when there is none: the process whose facts the checks need.
func LeftoverPanePID(panes string) int {
	line, _, _ := strings.Cut(panes, "\n")
	l, _ := parseLeftoverLine(line)
	return l.pid
}

// leftoverShells are the programs a leftover pane may run: the login shells
// resurrect's new-session starts.
var leftoverShells = map[string]bool{"zsh": true, "bash": true, "sh": true, "fish": true}

// LeftoverPane is the one pane of a session that is provably the bare shell a
// restart left behind.
type LeftoverPane struct {
	Pane string // its pane id, such as "%3"
	PID  int    // its shell's process id
	// Print is the session's fingerprint (sweepPrint) as tmux printed it
	// before the checks read anything: the respawn goes ahead only when tmux
	// still prints exactly this (Leftover fills it in).
	Print string
}

// LeftoverFacts is what the checks look at, all read just before.
type LeftoverFacts struct {
	Panes  string // the session's list-panes -s output in LeftoverFormat
	Marked bool   // the session carries Arbor's @arbor-desk mark
	Dir    string // the folder the shell must be in
	// Home is the user's home folder: a shell there counts as well as one in
	// Dir ("" for none). tmux-resurrect often brings a session's shell back in
	// the home folder rather than where the agent worked.
	Home    string
	Parents map[int]int    // the process table: pid to parent pid
	Args    map[int]string // the command line of the pane's pid
	// Recorded is the agent process Arbor recorded for this name (0 for none):
	// a pane that still runs it is never the leftover.
	Recorded     int
	AgentSession bool
}

// CheckLeftover runs the leftover checks on what was read.
// It returns the pane when every check holds, else why not (a short reason;
// nothing is touched either way).
func CheckLeftover(f LeftoverFacts) (LeftoverPane, string) {
	if f.Marked {
		return LeftoverPane{}, "it carries Arbor's mark"
	}
	if f.AgentSession {
		return LeftoverPane{}, "Arbor started an agent in it on this tmux server"
	}
	lines := strings.Split(strings.TrimRight(f.Panes, "\n"), "\n")
	if len(lines) != 1 || lines[0] == "" {
		return LeftoverPane{}, "it has more than one pane"
	}
	l, ok := parseLeftoverLine(lines[0])
	if !ok {
		return LeftoverPane{}, "tmux did not describe its pane"
	}
	pane, pid, cmd := l.pane, l.pid, l.cmd
	switch {
	case l.attached != "0":
		return LeftoverPane{}, "someone is attached to it" // a session in use is never taken
	case l.windows != "1" || l.panes != "1":
		return LeftoverPane{}, "it has more than one window or pane"
	case l.dead != "0":
		return LeftoverPane{}, "its pane is dead"
	case l.start != "":
		return LeftoverPane{}, "its pane was started with a command"
	case !paneIDRe.MatchString(pane) || pid <= 1:
		return LeftoverPane{}, "tmux did not give its pane and process"
	case !leftoverShells[cmd]:
		return LeftoverPane{}, "it runs " + cmd + ", not a shell"
	case !leftoverShells[shellName(f.Args[pid])]:
		// The pane's own process must be a shell too (macOS's /bin/sh shows as
		// "-sh" to ps and "bash" to tmux, so the two names may differ).
		return LeftoverPane{}, "its process is not a shell"
	case pid == f.Recorded:
		return LeftoverPane{}, "it still runs the agent's recorded process"
	case !samePlace(l.path, f.Dir) && !samePlace(l.path, f.Home):
		return LeftoverPane{}, "its shell is in another folder"
	}
	for child, parent := range f.Parents {
		if parent == pid && child != pid {
			return LeftoverPane{}, "something runs in its shell"
		}
	}
	return LeftoverPane{Pane: pane, PID: pid}, ""
}

// shellName is the program of a command line as tmux names it: "-zsh" (a
// login shell) and "/bin/zsh" are both "zsh".
func shellName(args string) string {
	fields := strings.Fields(args)
	if len(fields) == 0 {
		return ""
	}
	return filepath.Base(strings.TrimPrefix(fields[0], "-"))
}

// samePlace reports whether two folders are the same place, after symbolic
// links (macOS's /tmp is /private/tmp).
func samePlace(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return realPath(a) == realPath(b)
}

// realPath is the folder with its symbolic links resolved, or cleaned when it
// can't be resolved.
func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// leftoverNoSession is Leftover's why when no session has the name.
const leftoverNoSession = "there is no such session"

// Leftover reads a session and runs the checks: the pane when the session is
// provably the empty shell a restart left in dir, else why not. A missing
// session is "" with why set; err is a tmux or ps failure.
func (d *Desk) Leftover(ctx context.Context, name, dir string, recorded int) (LeftoverPane, string, error) {
	if !ValidName(name) {
		return LeftoverPane{}, "its name is not usable", nil
	}
	taken, err := d.hasSession(ctx, name)
	if err != nil {
		return LeftoverPane{}, "", err
	}
	if !taken {
		return LeftoverPane{}, leftoverNoSession, nil
	}
	mark, err := d.tmux(ctx, d.Timeout, "show-options", "-t", "="+name+":", "-qv", "@arbor-desk")
	if err != nil {
		return LeftoverPane{}, "", err
	}
	// The fingerprint is read first, so anything that changes after it (a
	// key, output, someone attaching, a program in front) makes the respawn's
	// own check in tmux fail (respawnLeftover).
	fp, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", "="+name+":", sweepPrint)
	if err != nil {
		return LeftoverPane{}, "", err
	}
	fp = strings.TrimSpace(fp)
	if !safePrint.MatchString(fp) {
		return LeftoverPane{}, "tmux did not describe it", nil
	}
	panes, err := d.tmux(ctx, d.Timeout, "list-panes", "-s", "-t", "="+name, "-F", LeftoverFormat)
	if err != nil {
		return LeftoverPane{}, "", err
	}
	facts := LeftoverFacts{Panes: panes, Marked: strings.TrimSpace(mark) != "", Dir: dir, Home: leftoverHome(), Recorded: recorded}
	own, err := d.tmux(ctx, d.Timeout, "show-options", "-q", "-t", "="+name+":")
	if err != nil {
		return LeftoverPane{}, "", err
	}
	facts.AgentSession = agentSession(own)
	// The process facts of the one pane: its command line and the whole
	// parent table (a child of the shell means something runs in it).
	if pid := LeftoverPanePID(panes); pid > 1 {
		if facts.Parents, err = d.ParentTable(ctx); err != nil {
			return LeftoverPane{}, "", err
		}
		if facts.Args, err = d.ProcessArgs(ctx, []int{pid}); err != nil {
			return LeftoverPane{}, "", err
		}
	}
	lp, why := CheckLeftover(facts)
	if why == "" {
		lp.Print = fp
	}
	return lp, why, nil
}

var agentSessionOptions = []string{ProjectOption, FlagsOption, leftOption}

func agentSession(options string) bool {
	for _, line := range strings.Split(options, "\n") {
		name, _, _ := strings.Cut(strings.TrimSpace(line), " ")
		if slices.Contains(agentSessionOptions, name) {
			return true
		}
	}
	return false
}

// errLeftoverChanged means the leftover shell changed after it was checked,
// so tmux's own check refused the respawn and nothing was touched.
var errLeftoverChanged = errors.New("the leftover shell changed after it was checked")

// respawnOption is the pane option the guarded respawn sets to its one-time
// token and the new process's pid ("token:pid"), read back to prove the
// pane's process is the one Arbor's respawn started.
const respawnOption = "@arbor-respawn"

// respawnToken is a fresh random token for one respawn.
func respawnToken() (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// restoreBeforeRespawn and restoreAfterRespawn, when set (tests only), run
// after the leftover checks and before the guarded respawn, and between the
// respawn and its read-back.
var restoreBeforeRespawn, restoreAfterRespawn func()

// RestoreRecorded starts an agent again (a restore after a restart, :restart,
// or w on a paused agent), like StartRecorded, but first looks at a session
// that already has the name it wants: when it is provably the empty shell a
// restart left (Leftover), that one pane is restarted with the agent
// (respawn-pane -k, in the agent's folder) and reused is true. With no
// o.Again, o.Name is the name Arbor recorded for the agent: used when free,
// reused when it is that leftover. With o.Again (the recorded name, when the
// agent is going back to its plain name o.Name), the plain name is used only
// when no session has it at all: Arbor can't show the agent ever held it, so
// a shell there may be the owner's own. o.Again is then tried like a recorded
// name. Otherwise nothing existing is touched and the agent starts in a new
// session under the first free one of o.Name, o.Name-2, o.Name-3, ...
// oldPID is the agent process Arbor recorded (0 for none). The pane and
// process are read back from tmux, so the agent is known as Arbor's own again.
func (d *Desk) RestoreRecorded(ctx context.Context, o StartOptions, oldPID int) (Started, bool, error) {
	name, err := checkStartOptions(&o)
	if err != nil {
		return Started{}, false, NothingStarted(err)
	}
	if k := programs.ByProgram(o.Program); k.Limited() && !k.Allows(programs.BringBack) {
		return Started{}, false, NothingStarted(errors.New(k.Rule(programs.BringBack).Reason))
	}
	if k := startKind(o.Program); k.Learns(programs.ConversationNamed) && namedSession(o) == "" {
		return Started{}, false, NothingStarted(errors.New("Arbor brings back " + k.Name + " only into a session it named, and none was given"))
	}
	program, _, err := d.programFor(ctx, &o)
	if err != nil {
		return Started{}, false, NothingStarted(err)
	}
	ctx = d.giveReport(ctx, o, program)
	st, reused, err := d.restoreRecorded(ctx, o, name, program, oldPID)
	d.dropReport(ctx, err)
	return st, reused, err
}

// restoreRecorded is RestoreRecorded once the options are checked and the
// report is made.
func (d *Desk) restoreRecorded(ctx context.Context, o StartOptions, name, program string, oldPID int) (Started, bool, error) {
	d.restoreMu.Lock() // never beside a sweep's check and kill (sweep.go)
	defer d.restoreMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, d.StartTimeout)
	defer cancel()
	wanted := []string{name}
	if o.Again != "" && o.Again != name {
		wanted = append(wanted, o.Again)
	}
	note, left, leftWhy, keptOpen := "", "", "", false
	finish := func(st Started) Started {
		st.Note, st.Left, st.LeftWhy = leftNote(st.Name, note, left, leftWhy)
		st.KeptOpen = keptOpen && st.Left != ""
		st.SessionID = namedSession(o)
		return st
	}
	for _, want := range wanted {
		// Only the name Arbor recorded for this agent may reuse a pane: a
		// shell under a plain name it never provably held may be the owner's
		// own.
		recorded := want != name || o.Again == ""
		if recorded {
			// The pane a stop of a wrapped agent left its shell in (stop.go):
			// the agent starts again in it when that shell is idle.
			wp, why, found, err := d.wrapperLeft(ctx, want)
			if err != nil {
				return Started{}, false, NothingStarted(err)
			}
			if found && why == "" {
				st, err := d.respawnWrapper(ctx, o, want, program, wp)
				if !errors.Is(err, errLeftoverChanged) {
					return st, err == nil, err
				}
				why = "was used just before the restart" // tmux's own check refused: as busy
			}
			if found {
				// The mark is used once: it goes, and the shell is left alone.
				// Its session is not taken by the leftover check below either
				// (that shell may look like a leftover again, idle at its prompt):
				// the agent starts under another name.
				d.tmux(ctx, d.Timeout, "set-option", "-p", "-u", "-t", wp.Pane, wrapperOption)
				note, left, leftWhy = "the shell left in "+want+"'s pane "+why+", so Arbor left it alone and started the agent under another name", want, why
				continue
			}
		}
		if o.Again == "" && left == "" {
			kept, err := d.keptOpenAfterStop(ctx, want)
			if err != nil {
				return Started{}, false, NothingStarted(err)
			}
			if kept {
				note, left, keptOpen = "another pane keeps the tmux session "+want+" open, so Arbor left it alone and started the agent under another name", want, true
				continue
			}
		}
		// The checks run right before the respawn, so only milliseconds lie
		// between proving the shell is empty and replacing it.
		lp, why, err := d.Leftover(ctx, want, o.Dir, oldPID)
		switch {
		case err != nil:
			return Started{}, false, NothingStarted(err)
		case why == leftoverNoSession:
			st, err := d.startRecordedAs(ctx, o, want, program)
			st = finish(st)
			return st, false, err
		case why == "" && recorded && !o.NoLeftover:
			st, err := d.respawnLeftover(ctx, o, want, program, lp)
			if errors.Is(err, errLeftoverChanged) {
				// Someone took the shell in between: leave it, start anew.
				st, err = d.startRecordedAs(ctx, o, name, program)
				st = finish(st)
				return st, false, err
			}
			st = finish(st)
			return st, err == nil, err
		}
	}
	st, err := d.startRecordedAs(ctx, o, name, program)
	st = finish(st)
	return st, false, err
}

const leftOption = "@arbor-left"

func (d *Desk) keptOpenAfterStop(ctx context.Context, name string) (bool, error) {
	taken, err := d.hasSession(ctx, name)
	if err != nil || !taken {
		return false, err
	}
	mark, err := d.tmux(ctx, d.Timeout, "show-options", "-t", "="+name+":", "-qv", leftOption)
	if err != nil {
		return false, err
	}
	gone := strings.TrimSpace(mark)
	if !paneIDRe.MatchString(gone) {
		return false, nil
	}
	_, _ = d.tmux(ctx, d.Timeout, "set-option", "-u", "-t", "="+name+":", leftOption)
	all, err := d.tmux(ctx, d.Timeout, "list-panes", "-a", "-F", "#{pane_id}")
	if err != nil {
		return false, err
	}
	if slices.Contains(strings.Fields(all), gone) {
		return false, nil
	}
	own, err := d.tmux(ctx, d.Timeout, "list-panes", "-s", "-t", "="+name, "-F", "#{pane_id}\t#{"+pidOption+"}")
	if err != nil {
		return false, err
	}
	panes := 0
	for _, line := range strings.Split(strings.TrimSpace(own), "\n") {
		id, stamp, _ := strings.Cut(line, "\t")
		if !paneIDRe.MatchString(id) || stamp != "" {
			return false, nil
		}
		panes++
	}
	return panes > 0, nil
}

// leftNote is the note, the left session and the reason for a start that
// ended up in session landed: none when it landed in the session it would
// have left (nothing was left behind then).
func leftNote(landed, note, left, why string) (string, string, string) {
	if left == "" || left == landed {
		return "", "", ""
	}
	return note, left, why
}

// wrapperOption is the pane option a stop of an agent below a wrapper shell
// sets (markWrapper, stop.go): "<shell pid>|<unix time>|<wrapperPrint>", the
// pane the agent may start again in right after.
const wrapperOption = "@arbor-wrapper"

// wrapperPrint is what the pane looks like, read by tmux: the program in
// front, the lines scrolled off, and the cursor. A command run in the shell
// (or one being typed) changes it.
const wrapperPrint = "#{pane_current_command}.#{history_size}.#{cursor_x}.#{cursor_y}"

// wrapperMarkTTL is how long after the stop the mark counts: the restart of
// :close and :restart follows within seconds.
var wrapperMarkTTL = 2 * time.Minute

// wrapperNow is the clock of the mark (tests set it).
var wrapperNow = time.Now

// wrapperMarkPattern is what a mark must look like to be used in a tmux
// format (the print part is a program name and numbers).
var wrapperMarkPattern = regexp.MustCompile(`^([0-9]+)\|([0-9]+)\|([A-Za-z0-9_+-]+(\.[A-Za-z0-9_+-]+)*\.[0-9]+\.[0-9]+\.[0-9]+)$`)

// wrapperPane is a pane a stop of a wrapped agent left its shell in.
type wrapperPane struct {
	Pane  string
	PID   int    // the shell, the pane's own process
	Mark  string // the mark as read
	Print string // wrapperPrint as read with it
}

// wrapperLeft looks in session name for the pane a stop of a wrapped agent
// marked (wrapperOption). found says there is one whose mark names its own
// process. why is "" when the agent may start again in it: the mark is from
// the last wrapperMarkTTL, the pane looks exactly as it did when it was
// marked (wrapperPrint: nothing was run or typed since), tmux names a shell
// as its program, its command line is a shell's, it is the foreground job on
// the pane's terminal (foregroundIn), and nothing runs below it. Otherwise why
// says, for the log, what is wrong with the shell. err is a failed tmux or ps
// read.
func (d *Desk) wrapperLeft(ctx context.Context, name string) (wp wrapperPane, why string, found bool, err error) {
	taken, err := d.hasSession(ctx, name)
	if err != nil || !taken {
		return wrapperPane{}, "", false, err
	}
	out, err := d.tmux(ctx, d.Timeout, "list-panes", "-s", "-t", "="+name, "-F",
		"#{pane_id}\t"+livePIDFormat+"\t#{pane_current_command}\t"+wrapperPrint+"\t#{"+wrapperOption+"}\t#{pane_dead}")
	if err != nil {
		return wrapperPane{}, "", false, err
	}
	current, stamp := "", int64(0)
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 6 || f[4] == "" || !paneIDRe.MatchString(f[0]) {
			continue
		}
		m := wrapperMarkPattern.FindStringSubmatch(f[4])
		if m != nil && f[5] == "1" {
			return wrapperPane{Pane: f[0], Mark: f[4]}, "has ended", true, nil
		}
		if m == nil || m[1] != f[1] {
			continue
		}
		pid, err1 := strconv.Atoi(f[1])
		at, err2 := strconv.ParseInt(m[2], 10, 64)
		if err1 != nil || err2 != nil || pid <= 1 {
			continue
		}
		wp, current, stamp, found = wrapperPane{Pane: f[0], PID: pid, Mark: f[4], Print: m[3]}, f[2], at, true
		if f[3] != m[3] {
			return wp, "was used since the stop", true, nil
		}
		break
	}
	if !found {
		return wrapperPane{}, "", false, nil
	}
	if age := wrapperNow().Sub(time.Unix(stamp, 0)); age < -time.Minute || age > wrapperMarkTTL {
		return wp, "has waited too long since the stop", true, nil
	}
	if !shells[filepath.Base(strings.TrimPrefix(strings.TrimSpace(current), "-"))] {
		return wp, "is busy", true, nil
	}
	parents, err := d.ParentTable(ctx)
	if err != nil {
		return wrapperPane{}, "", false, err
	}
	if _, alive := parents[wp.PID]; !alive || hasChild(parents, wp.PID) {
		return wp, "is busy", true, nil
	}
	args, err := d.ProcessArgs(ctx, []int{wp.PID})
	if err != nil {
		return wrapperPane{}, "", false, err
	}
	if !shells[shellName(args[wp.PID])] || !d.foregroundIn(ctx, wp.PID, wp.Pane) {
		return wp, "is busy", true, nil
	}
	return wp, "", true, nil
}

// respawnWrapper starts the agent again in the pane wrapperLeft found idle
// (respawn-pane -k: the idle shell ends, the agent takes its place), in one
// tmux step that checks again: the pane is still in session name, still runs
// that shell, still carries that very mark, and still looks as it did
// (wrapperPrint), so a command started since the check stops it. The mark
// goes in the same step. Otherwise nothing is touched and it is
// errLeftoverChanged.
func (d *Desk) respawnWrapper(ctx context.Context, o StartOptions, name, program string, wp wrapperPane) (Started, error) {
	if !ValidName(name) || !paneIDRe.MatchString(wp.Pane) || wp.PID <= 1 || !wrapperMarkPattern.MatchString(wp.Mark) {
		return Started{}, NothingStarted(fmt.Errorf("no usable record of the shell left in %s", name))
	}
	// Every value was validated above, so nothing can be injected into it.
	cond := fmt.Sprintf("#{&&:#{==:#{session_name},%s},#{&&:#{==:#{pane_pid},%d},#{&&:#{==:#{%s},%s},#{==:%s,%s}}}}",
		name, wp.PID, wrapperOption, wp.Mark, wrapperPrint, wp.Print)
	return d.respawnIn(ctx, o, name, program, wp.Pane, cond, []string{"set-option", "-p", "-u", "-t", wp.Pane, wrapperOption})
}

// respawnLeftover restarts the one pane of a provable leftover shell session
// with the agent, and reads the pane and its new process back from tmux. The
// check and the respawn are one tmux command (if-shell -F tests the format,
// no shell runs): the respawn happens only when the session still has its
// name, the pane still runs the checked shell, and tmux still prints the
// fingerprint read before the checks. Otherwise nothing is touched and it
// returns errLeftoverChanged.
func (d *Desk) respawnLeftover(ctx context.Context, o StartOptions, name, program string, lp LeftoverPane) (Started, error) {
	if !ValidName(name) || !paneIDRe.MatchString(lp.Pane) || lp.PID <= 1 || !safePrint.MatchString(lp.Print) {
		return Started{}, NothingStarted(fmt.Errorf("no usable record of the leftover shell in %s", name))
	}
	// name, pane, pid and print were validated, so nothing can be injected
	// into the format.
	cond := fmt.Sprintf("#{&&:#{==:#{session_name},%s},#{&&:#{==:#{pane_pid},%d},#{==:%s,%s}}}", name, lp.PID, sweepPrint, lp.Print)
	return d.respawnIn(ctx, o, name, program, lp.Pane, cond, nil)
}

// respawnIn restarts pane with the agent when the tmux format cond holds for
// it, checked in the same tmux step as the respawn (if-shell -F, no shell
// runs), runs the tmux command after (if any) in that step too, and reads the
// pane and its new process back. A respawn that did not happen, or that tmux
// can't prove was this one, is errLeftoverChanged.
func (d *Desk) respawnIn(ctx context.Context, o StartOptions, name, program, pane, cond string, after []string) (Started, error) {
	if o.childEnv() {
		o.unset = d.serverEnvStrip(ctx)
	}
	o, err := d.besideOwnersOpenCode(ctx, o, program)
	if err != nil {
		return Started{}, NothingStarted(err)
	}
	o = d.withOwnEvents(ctx, d.withMail(o, name), name, program)
	args, err := markedArgs(ctx, startArgsWith(name, program, o, givenOf(ctx)), name)
	if err != nil {
		return Started{}, err
	}
	command := args[indexOf(args, "--")+1:] // env, the key variables it removes, the program and its flags
	respawn := append(append(append([]string{"respawn-pane", "-k", "-c", o.Dir}, openCodeEnvArgs(startKind(o.Program).Launch(), o)...), "-t", pane, "--"), command...)
	if restoreBeforeRespawn != nil {
		restoreBeforeRespawn()
	}
	// The command's words are quoted for tmux's parser. Right after the
	// respawn, in the same guarded branch, the pane is tagged with a
	// one-time token and the pid tmux gives the new process
	// (set-option -F expands #{pane_pid} then). The read-back must show that
	// tag with the pane's current pid: so the process taken for the agent is
	// the one Arbor's own respawn started, never one from a respawn by
	// someone else, before or after it (pid reuse within those milliseconds
	// aside).
	token, err := respawnToken()
	if err != nil {
		return Started{}, NothingStarted(err)
	}
	then := tmuxCommand(respawn) + " ; " + tmuxCommand([]string{"set-option", "-p", "-F", "-t", pane, respawnOption, token + ":#{pane_pid}"})
	// The pane's record of the MCP list goes in the same guarded step: the
	// pane is used again, so the last agent's record must not show for the
	// new one even for a poll (mcp.go).
	then += " ; " + tmuxCommand(mcpOptionArgs(pane, o, args))
	then += " ; " + tmuxCommand(mcpToolsArgs(pane, o, args))
	then += " ; " + tmuxCommand([]string{"set-option", "-p", "-F", "-t", pane, pidOption, pidStampFormat})
	if len(after) > 0 {
		then += " ; " + tmuxCommand(after)
	}
	if _, err := d.tmux(ctx, d.StartTimeout, "if-shell", "-F", "-t", pane, cond, then); err != nil {
		return Started{}, err
	}
	if restoreAfterRespawn != nil {
		restoreAfterRespawn()
	}
	out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", pane, "#{session_name}\t#{pane_id}\t#{pane_pid}\t#{"+respawnOption+"}")
	if err != nil {
		return Started{}, err
	}
	_, _ = d.tmux(ctx, d.Timeout, "set-option", "-p", "-u", "-t", pane, respawnOption)
	f := strings.Split(strings.TrimRight(out, "\r\n"), "\t")
	if len(f) != 4 || f[0] != name || f[1] != pane {
		return Started{}, fmt.Errorf("tmux did not confirm the restored pane %s in session %s", pane, name)
	}
	pid, err := strconv.Atoi(f[2])
	if err != nil || pid <= 1 {
		return Started{}, fmt.Errorf("tmux did not give the restored pane's process")
	}
	if f[3] != token+":"+f[2] {
		return Started{}, errLeftoverChanged
	}
	if o.ProjectID != "" {
		if _, err := d.tmux(ctx, d.Timeout, "set-option", "-t", "="+name+":", ProjectOption, o.ProjectID); err != nil {
			return Started{}, err
		}
	}
	d.setFlagsOption(ctx, name, o)
	d.setAskedOption(ctx, name, o)
	d.rememberReport(pane, pid, givenOf(ctx).report)
	d.watchHelpers(o, pane)
	return Started{Name: name, Pane: pane, PID: pid}, nil
}

// PlainName is a session name without the "-2", "-3", ... that Start adds
// when the name is taken: "web-art" for "web-art-2". A name with no
// such suffix is returned as it is.
func PlainName(name string) string {
	i := strings.LastIndexByte(name, '-')
	if i <= 0 || i == len(name)-1 {
		return name
	}
	n, err := strconv.Atoi(name[i+1:])
	if err != nil || n < 2 || n > maxClashSuffix || strconv.Itoa(n) != name[i+1:] {
		return name
	}
	return name[:i]
}

// ClashPlainName is the name a session may go back to on a later start: the
// name it was asked to start under (asked, the record's own, made a session
// name), when the session has that name with one or more of the "-2", "-3",
// ... suffixes a clash adds (a second clash of x-2 gave x-2-2). It is "" when
// the session runs under the asked name itself, when nothing was recorded as
// asked (a record saved before Arbor kept it), and when the session is not
// the asked name plus clash suffixes: "arb-97" asked as "arb-97" stays, "arb-2"
// and "arb-2-2" asked as "arb" may go back to "arb".
func ClashPlainName(session, asked string) string {
	a := SanitizeName(asked)
	if a == "" || a == session {
		return ""
	}
	for s := session; PlainName(s) != s; {
		s = PlainName(s)
		if s == a {
			return a
		}
	}
	return ""
}

// leftoverHome is the user's home folder for the leftover checks ("" when it
// can't be read). Tests give their own.
var leftoverHome = func() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return home
}

// indexOf is the place of word in list, or -1.
func indexOf(list []string, word string) int {
	for i, w := range list {
		if w == word {
			return i
		}
	}
	return -1
}

// tmuxCommand writes args as one command for tmux's own parser (the command
// an if-shell runs): each word in single quotes, a quote inside as '\”. A
// word that tmuxSafe ended in "\;" (read as ";" when tmux gets it as an
// argument) is put back to ";", which is literal inside quotes.
func tmuxCommand(args []string) string {
	words := make([]string, len(args))
	for i, a := range args {
		if strings.HasSuffix(a, `\;`) {
			a = strings.TrimSuffix(a, `\;`) + ";"
		}
		words[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
	}
	return strings.Join(words, " ")
}
