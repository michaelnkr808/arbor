package tmuxdesk

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// This file is the sweep: closing the empty tmux sessions that pile up.
//
// The idea in plain words: after restarts and ended agents, tmux keeps bare
// shells and dead panes around under old agent names. Arbor closes one of
// those by itself only when it can prove it made every pane and that each
// has ended: the name is one Arbor recorded for an agent, every pane is dead
// and carries Arbor's start note for that agent, and it has been quiet a
// while. An idle shell never is. Everything else that only looks empty is listed
// for the owner to close by hand (:sweep). Nothing that anyone is attached
// to, that runs a program, or that carries one of Arbor's own marks is ever
// closed, and the kill itself is checked inside tmux, in the same command, so
// a session that changed since it was read is left alone.

// SweepQuiet is how long a session must have been quiet (no output in any of
// its windows and no key typed in it, by tmux's own activity times) before
// the automatic pass may close it. It keeps the sweep away from a leftover
// shell that restore is about to reuse.
const SweepQuiet = 10 * time.Minute

// sweepMinIdle is the least quiet time for a session to be listed at all, by
// hand or automatically (see PlanSweep).
const sweepMinIdle = 2 * time.Second

// SweepKind says why a session looks empty.
type SweepKind int

const (
	// SweepShell: every pane is an idle shell with nothing running in it.
	SweepShell SweepKind = iota + 1
	// SweepDead: every pane is dead (its program ended, the pane kept).
	SweepDead
)

// KnownAgent is what Arbor recorded about one agent under a tmux name.
type KnownAgent struct {
	Dir string // the folder it works in (its worktree, or where it ran)
	PID int    // the process Arbor recorded for it (0 for none)
}

// SweepKnown is every agent name Arbor has recorded, across all projects.
type SweepKnown struct {
	// Agents maps a tmux session name to the agents recorded under it.
	Agents map[string][]KnownAgent
	Held   map[string]string
	// Complete is true only when every project's records could be read. When
	// one could not, Arbor does not know which names it holds, so the
	// automatic pass closes nothing.
	Complete bool
}

// SweepItem is one session that looks empty.
type SweepItem struct {
	Name string
	ID   string // tmux's session id ("$3")
	Kind SweepKind
	Idle time.Duration // how long it has been quiet
	// Auto is true when the automatic pass may close it; Why says otherwise
	// why it is only offered.
	Auto bool
	Why  string
	// Print is the session's facts as tmux printed them (sweepPrint): the
	// kill goes ahead only when tmux still prints exactly this.
	Print  string
	proven int
}

// sweepFormat is one line per pane for the sweep: the session id, its
// activity, the window's activity, Arbor's marks, the session's fingerprint
// (sweepPrint, read in the same call, so it describes exactly what the facts
// describe), the session name, then the leftover checks' fields
// (LeftoverFormat, start command last).
const sweepFormat = "#{session_id}\t#{session_activity}\t#{window_activity}\t#{?#{@arbor-desk},m,}#{?#{@arbor-holder},m,}#{?#{@arbor-origin},m,}\t" + sweepPrint + "\t#{session_name}\t" + LeftoverFormat

// sweepPrint is what the kill compares, evaluated by tmux on the session: its
// id, clients, activity and windows, and for every pane its id, process,
// whether it is dead, what runs in front and Arbor's marks. Any change in
// between (a key, output, a respawn, someone attaching, a new pane) makes it
// differ.
const sweepPrint = "#{session_id}/#{session_attached}/#{session_activity}/#{session_windows}/#{?#{@arbor-desk},m,-}/" +
	"#{W:#{window_id}.#{window_activity}.#{window_panes}[#{P:#{pane_id}.#{pane_pid}.#{pane_dead}.#{pane_current_command}.#{?#{@arbor-holder},m,-}#{?#{@arbor-origin},m,-}_}]}"

// safePrint is what a printed fingerprint may contain to be put back into a
// tmux format as a literal: no "#", braces, commas or quotes.
var safePrint = regexp.MustCompile(`^[A-Za-z0-9%$@._/\[\]+_-]+$`)

// sweepPane is one pane of a sweep listing.
type sweepPane struct {
	leftoverLine
	raw string // its LeftoverFormat line
}

// sweepSession is one session of a sweep listing.
type sweepSession struct {
	ID, Name string
	Print    string // its fingerprint, read with the facts
	Marked   bool
	Last     time.Time // the newest of its activity times
	Panes    []sweepPane
}

// parseSweepList reads sweepFormat lines into sessions, in listing order.
func parseSweepList(out string) []*sweepSession {
	var order []*sweepSession
	byID := map[string]*sweepSession{}
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		f := strings.SplitN(line, "\t", 6)
		if len(f) != 6 {
			continue
		}
		s := byID[f[0]]
		if s == nil {
			s = &sweepSession{ID: f[0], Print: f[4]}
			byID[f[0]] = s
			order = append(order, s)
		}
		if s.Print != f[4] {
			s.Marked = true // the panes of one listing disagree: never touched
		}
		name, rest, _ := strings.Cut(f[5], "\t")
		if s.Name == "" {
			s.Name = name
		}
		if f[3] != "" {
			s.Marked = true
		}
		for _, t := range []string{f[1], f[2]} {
			if n, err := strconv.ParseInt(t, 10, 64); err == nil && time.Unix(n, 0).After(s.Last) {
				s.Last = time.Unix(n, 0)
			}
		}
		l, ok := parseLeftoverLine(rest)
		if !ok {
			s.Marked = true // a pane tmux did not describe: never touched
			continue
		}
		s.Panes = append(s.Panes, sweepPane{leftoverLine: l, raw: rest})
	}
	return order
}

// SweepFacts is everything the sweep decides on, read just before.
type SweepFacts struct {
	List    string         // list-panes -a output in sweepFormat
	Parents map[int]int    // the process table
	Args    map[int]string // command lines of the panes' processes
	Home    string         // the home folder (a leftover shell may sit there)
	Now     time.Time
	Quiet   time.Duration // SweepQuiet unless a test says otherwise
	// Restoring is the names of the agents being restored right now.
	Restoring map[string]bool
	Proven    map[string]int
}

// PlanSweep sorts the sessions that look empty into the ones the automatic
// pass may close and the ones only offered. A session that does not look
// empty (anyone attached, a program running, one of Arbor's marks) is in
// neither list. It runs no program.
func PlanSweep(f SweepFacts, known SweepKnown) []SweepItem {
	var items []SweepItem
	for _, s := range parseSweepList(f.List) {
		kind, ok := emptyKind(s, f)
		if !ok || f.Restoring[s.Name] {
			continue
		}
		print := s.Print
		if !safePrint.MatchString(print) {
			continue // tmux printed something Arbor can't check the kill against
		}
		it := SweepItem{Name: s.Name, ID: s.ID, Kind: kind, Idle: f.Now.Sub(s.Last), Print: print}
		if it.Idle < sweepMinIdle {
			// tmux keeps activity in whole seconds: a key or output in the
			// same second as the listing would not change the fingerprint.
			// A session active this recently is not listed, so any later
			// activity is in a later second and the kill's check sees it.
			continue
		}
		it.Auto, it.Why = autoClose(s, kind, it.Idle, f, known)
		if it.Auto {
			it.proven = f.Proven[s.ID]
		}
		items = append(items, it)
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return items
}

// emptyKind reports whether every pane of the session is an idle shell or
// dead, and which; false for anything else.
func emptyKind(s *sweepSession, f SweepFacts) (SweepKind, bool) {
	if s.Marked || !ValidName(s.Name) || !sessionIDRe.MatchString(s.ID) || len(s.Panes) == 0 {
		return 0, false
	}
	dead := 0
	for _, p := range s.Panes {
		if p.attached != "0" {
			return 0, false
		}
		if p.dead == "1" {
			dead++
			continue
		}
		if p.dead != "0" || p.start != "" || !paneIDRe.MatchString(p.pane) || p.pid <= 1 ||
			!leftoverShells[p.cmd] || !leftoverShells[shellName(f.Args[p.pid])] {
			return 0, false
		}
		for child, parent := range f.Parents {
			if parent == p.pid && child != p.pid {
				return 0, false // something runs in the shell
			}
		}
	}
	if dead == len(s.Panes) {
		return SweepDead, true
	}
	if dead > 0 {
		return 0, false // a mix of dead panes and shells: not offered
	}
	return SweepShell, true
}

// autoClose says whether the automatic pass may close an empty session, and
// otherwise why not.
func autoClose(s *sweepSession, kind SweepKind, idle time.Duration, f SweepFacts, known SweepKnown) (bool, string) {
	if !known.Complete {
		return false, "Arbor could not read every project's records"
	}
	agents := known.Agents[s.Name]
	if agent := known.Held[s.Name]; len(agents) == 0 && agent != "" {
		return false, "the agent " + agent + ", which is not running, is recorded with this tmux session's name; y closes only this tmux session"
	}
	if len(agents) == 0 {
		return false, "no agent Arbor knows has this name"
	}
	if idle < f.Quiet {
		return false, "quiet for under " + strconv.Itoa(int(f.Quiet/time.Minute)) + " minutes"
	}
	if kind != SweepDead {
		return false, "an idle shell is never closed by itself: Arbor can't prove it made it"
	}
	if f.Proven[s.ID] <= 1 {
		return false, "its panes carry no start note of Arbor's for this agent"
	}
	return true, ""
}

func (d *Desk) sweepProof(ctx context.Context, s *sweepSession, known SweepKnown) int {
	if kind, ok := emptyKind(s, SweepFacts{}); !ok || kind != SweepDead {
		return 0
	}
	for _, a := range known.Agents[s.Name] {
		if a.PID <= 1 {
			continue
		}
		out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", s.ID, sweepProofCond(a.PID))
		if err == nil && strings.TrimSpace(out) == "1" {
			return a.PID
		}
	}
	return 0
}

func sweepProofCond(pid int) string {
	return "#{==:#{W:#{P:#{?#{&&:#{pane_dead}," + pidStampCond(pid) + "},,x}}},}"
}

var sessionIDRe = regexp.MustCompile(`^\$[0-9]+$`)

// sweepBetweenReads, when set (tests only), runs after the pane and process
// reads of a sweep listing, so a test can change a session in between.
var sweepBetweenReads func()

// SweepList reads tmux and the process table and plans the sweep. No tmux
// server is no sessions.
func (d *Desk) SweepList(ctx context.Context, known SweepKnown, restoring map[string]bool, now time.Time) ([]SweepItem, error) {
	return d.sweepList(ctx, known, restoring, now, SweepQuiet)
}

func (d *Desk) sweepList(ctx context.Context, known SweepKnown, restoring map[string]bool, now time.Time, quiet time.Duration) ([]SweepItem, error) {
	out, err := d.tmux(ctx, d.Timeout, "list-panes", "-a", "-F", sweepFormat)
	if err != nil {
		if noServer(err) {
			return nil, nil
		}
		return nil, err
	}
	f := SweepFacts{List: out, Home: leftoverHome(), Now: now, Quiet: quiet, Restoring: restoring}
	var pids []int
	for _, s := range parseSweepList(out) {
		for _, p := range s.Panes {
			if p.dead == "0" && p.pid > 1 {
				pids = append(pids, p.pid)
			}
		}
	}
	if f.Parents, err = d.ParentTable(ctx); err != nil {
		return nil, err
	}
	if f.Args, err = d.ProcessArgs(ctx, pids); err != nil {
		return nil, err
	}
	f.Proven = map[string]int{}
	for _, s := range parseSweepList(out) {
		if pid := d.sweepProof(ctx, s, known); pid > 1 {
			f.Proven[s.ID] = pid
		}
	}
	if sweepBetweenReads != nil {
		sweepBetweenReads()
	}
	// The fingerprint came with the pane list, before the process reads: a
	// change after the facts were taken makes the kill's check fail.
	return PlanSweep(f, known), nil
}

// SweepClose closes one session of a sweep listing, but only when tmux still
// prints exactly the facts it was listed with: the check and the kill are one
// tmux command (if-shell -F tests the format, no shell runs), so a session
// that changed in between (a key, output, a restore's respawn, someone
// attaching) is left alone. closed is false then. It waits for any restore
// running in this Arbor (Desk.restoreMu), so the two never interleave.
func (d *Desk) SweepClose(ctx context.Context, it SweepItem) (closed bool, err error) {
	if !sessionIDRe.MatchString(it.ID) || !safePrint.MatchString(it.Print) || !ValidName(it.Name) {
		return false, fmt.Errorf("the sweep has no usable record of session %q", it.Name)
	}
	d.restoreMu.Lock()
	defer d.restoreMu.Unlock()
	return d.sweepClose(ctx, it)
}

// sweepClose is SweepClose with Desk.restoreMu already held.
func (d *Desk) sweepClose(ctx context.Context, it SweepItem) (bool, error) {
	// The name is checked too, so a renamed session is left alone.
	cond := "#{&&:#{==:#{session_name}," + it.Name + "},#{==:" + sweepPrint + "," + it.Print + "}}"
	if it.proven > 1 {
		cond = "#{&&:" + cond + "," + sweepProofCond(it.proven) + "}"
	}
	if _, err := d.tmux(ctx, d.Timeout, "if-shell", "-F", "-t", it.ID, cond, "kill-session -t '"+it.ID+"'"); err != nil {
		if noServer(err) {
			return false, nil
		}
		// A session that is gone already is not an error of the sweep.
		if gone, _ := d.sessionIDGone(ctx, it.ID); gone {
			return false, nil
		}
		return false, err
	}
	return d.sessionIDGone(ctx, it.ID)
}

// sessionIDGone reports whether no session has this id any more.
func (d *Desk) sessionIDGone(ctx context.Context, id string) (bool, error) {
	out, err := d.tmux(ctx, d.Timeout, "list-sessions", "-F", "#{session_id}")
	if err != nil {
		if noServer(err) {
			return true, nil
		}
		return false, err
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) == id {
			return false, nil
		}
	}
	return true, nil
}

// SweepAuto is the automatic pass: it lists, and closes every session the
// plan says may be closed. closed is the names it closed; items is what is
// left (what :sweep shows). It holds Desk.restoreMu for the whole pass, the
// reads, the decisions and the kills, so no restore in this Arbor runs in
// between.
func (d *Desk) SweepAuto(ctx context.Context, known SweepKnown, restoring map[string]bool, now time.Time) (closed []string, items []SweepItem, err error) {
	d.restoreMu.Lock()
	defer d.restoreMu.Unlock()
	items, err = d.SweepList(ctx, known, restoring, now)
	if err != nil {
		return nil, nil, err
	}
	var left []SweepItem
	for _, it := range items {
		if !it.Auto {
			left = append(left, it)
			continue
		}
		ok, err := d.sweepClose(ctx, it)
		if err != nil {
			return closed, left, err
		}
		if ok {
			closed = append(closed, it.Name)
		}
	}
	return closed, left, nil
}
