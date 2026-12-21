package setupscan

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Carrying out the pending moves (moves.go), in a running Arbor window.
//
// The idea in plain words: every Arbor window looks at the pending moves
// after each poll. While a move's process runs, it follows the
// conversation (a /clear gives it a new id). Once the process has ended, it
// notes the transcript as that process left it (all it wrote, watched or
// not, is its own work), waits a moment, takes the claim on the
// conversation every window shares (the restore claim,
// workspace.LockRestore), and checks again right before it starts anything:
// no live process holds the conversation (Claude Code's session cards and
// the process list), the transcript is not still being written (unchanged
// since that first look), and no later conversation in that folder names it
// as its own (continued under a new id). Only then does it start "claude --resume" through the window's own
// restore start (Mover.Start), and the move is done. Anything unclear drops
// the move for good, with the reason; it never starts a second process on a
// conversation whose original is alive.

// Defaults of a Mover's waits.
const (
	// DefaultSettle is how long after a process was first seen ended a move
	// waits before it starts: a resume elsewhere right after the quit shows
	// up by then.
	DefaultSettle = 3 * time.Second
	// DefaultUnclearWait is how long after the end a Claude process without a
	// session file makes a move wait before it is dropped (Mover.recheck).
	DefaultUnclearWait = time.Minute
)

// Mover carries out the pending moves of one Arbor home for one window.
type Mover struct {
	Sys System
	WS  *workspace.Workspace
	// Self is this window's process id: the process table must list it
	// (else the table is not trusted), and a move it marked starting is its
	// own.
	Self int
	// Start starts the resume, under the claim, after every check passed:
	// the window's restore start (agentsview RestoreAgent), which checks
	// again that the old process is gone and that nothing runs the
	// conversation.
	Start func(ctx context.Context, l MoveLaunch) (MoveRunning, error)
	// Settle and UnclearWait default to the Default* values.
	Settle, UnclearWait time.Duration

	mu sync.Mutex
	// done are the moves this window started whose entry is still to be
	// removed (the setup lock was busy).
	done map[string]bool
	// said is the last problem with the file that was reported.
	said       string
	unnoted    []DroppedMove
	hasUnnoted atomic.Bool
}

func (mv *Mover) HasUnnoted() bool { return mv.hasUnnoted.Load() }

// MoveLaunch is what one move starts: the conversation in its folder, in
// the project that folder belongs to, under Name (its tmux name), with what
// is carried over.
type MoveLaunch struct {
	Move       Move
	Project    workspace.Project
	Name       string
	Model      string // "" for Claude's default
	Permission string // "" for Claude's default
	OwnerName  string // the --name the user gave it, given again; "" for none
}

// MoveRunning is where a moved session runs now.
type MoveRunning struct {
	Session, Pane string
	PID           int
	// Fresh says it started as a new conversation: the restore start found
	// no transcript to continue after all (it vanished after the last check).
	Fresh bool
}

// MoveOutcomeKind says what became of a move.
type MoveOutcomeKind int

const (
	MoveMoved   MoveOutcomeKind = iota // started in Arbor
	MoveDropped                        // dropped for good (Why)
	MoveExpired                        // waited longer than MoveExpiry
	MoveProblem                        // the file can't be used (Why); nothing was done
)

// MoveOutcome is what one pass did with one move.
type MoveOutcome struct {
	Kind    MoveOutcomeKind
	Move    Move
	Why     string
	Launch  MoveLaunch
	Running MoveRunning
}

func (mv *Mover) now() time.Time {
	if mv.Sys.Now != nil {
		return mv.Sys.Now()
	}
	return time.Now()
}

func (mv *Mover) settle() time.Duration { return orDefault(mv.Settle, DefaultSettle) }
func (mv *Mover) unclearWait() time.Duration {
	return orDefault(mv.UnclearWait, DefaultUnclearWait)
}

func orDefault(d, def time.Duration) time.Duration {
	if d <= 0 {
		return def
	}
	return d
}

// Pending reports whether there is a pending moves file at all (a cheap
// look the window makes before it starts a pass).
func Pending(arborHome string) bool {
	_, err := os.Stat(MovesPath(arborHome))
	return err == nil
}

// Pass looks at every pending move once and carries out the ones that are
// due. It may block for as long as a start takes: run it off the screen.
func (mv *Mover) Pass(ctx context.Context) []MoveOutcome {
	mv.mu.Lock()
	defer mv.mu.Unlock()
	if len(mv.unnoted) > 0 {
		mv.noteDropped(nil, mv.now())
	}
	moves, err := LoadMoves(mv.WS.Home())
	if err != nil {
		if why := err.Error(); why != mv.said {
			mv.said = why
			return []MoveOutcome{{Kind: MoveProblem, Why: "the pending moves can't be read: " + why}}
		}
		return nil
	}
	mv.said = ""
	if len(moves) == 0 {
		return nil
	}
	now := mv.now()
	look, ok := mv.look()
	var out []MoveOutcome
	for _, m := range moves {
		if why := m.bound(now); why != "" {
			if mv.remove(m) {
				out = append(out, MoveOutcome{Kind: MoveDropped, Move: m, Why: "its entry in " + MovesFile + " is not one arbor setup could have written: " + why})
			}
			continue
		}
		if why := mv.gone(m); why != "" {
			if mv.remove(m) {
				out = append(out, MoveOutcome{Kind: MoveDropped, Move: m, Why: why})
			}
			continue
		}
		if ok && m.Starting != nil && !look.ownMark(m, mv.Self) && !startingElsewhere(m, mv.Self, look) {
			// The window that marked it is gone, or its pid is another
			// process now: the mark is stale and goes.
			mv.clearMark(m)
			m.Starting = nil
		}
		switch {
		case mv.done[m.key()]:
			if mv.remove(m) {
				delete(mv.done, m.key())
			}
		case m.Expired(now) && !(ok && startingElsewhere(m, mv.Self, look)):
			if mv.remove(m) {
				out = append(out, MoveOutcome{Kind: MoveExpired, Move: m, Why: "it waited " + days(MoveExpiry) + " for the session to end"})
			}
		case !ok:
			// The process table can't be read now: nothing is known.
		case look.alive(m.PID, m.Start):
			mv.watch(m, look, now)
		default:
			if o, has := mv.ended(ctx, m, now); has {
				out = append(out, o)
			}
		}
	}
	mv.noteDropped(out, now)
	return out
}

// days is a duration in whole days, in words.
func days(d time.Duration) string { return plural(int(d/(24*time.Hour)), "day", "days") }

// procLook is one read of the process table and the live session cards.
type procLook struct {
	table  procTable
	starts map[int]string
	cards  []claudecode.Card
}

// look reads the process table (trusted only when it lists this window's
// own process) and Claude Code's session cards.
func (mv *Mover) look() (procLook, bool) { return lookProcs(mv.Sys, mv.Self) }

// lookProcs is one read of the process table (trusted only when it lists
// the process self, the asking Arbor window) and Claude Code's session cards.
func lookProcs(sys System, self int) (procLook, bool) {
	if sys.Procs == nil {
		return procLook{}, false
	}
	procs, err := sys.Procs()
	if err != nil {
		return procLook{}, false
	}
	l := procLook{table: procTable{}, starts: map[int]string{}}
	for _, p := range procs {
		l.table[p.PID] = p
		l.starts[p.PID] = strings.Join(strings.Fields(p.Start), " ")
	}
	if _, ok := l.table[self]; self <= 1 || !ok {
		return procLook{}, false
	}
	l.cards = claudecode.ReadCards(filepath.Join(sys.ClaudeDir, "sessions"))
	return l, true
}

// alive reports whether pid runs and started at start.
func (l procLook) alive(pid int, start string) bool {
	return claudecode.SameProcess(pid, start, claudecode.FromTable(l.starts))
}

// gone is why a move has nothing left to move ("" while it has): its folder
// is not an existing folder, or Claude Code keeps no conversation of that id
// for that folder.
func (mv *Mover) gone(m Move) string {
	if info, err := os.Stat(m.Cwd); err != nil || !info.IsDir() {
		return "its folder " + m.Cwd + " is gone"
	}
	if _, _, found, err := transcriptOf(mv.Sys.ClaudeDir, m.Cwd, m.SessionID); err == nil && !found {
		return "Claude Code has no saved conversation of it in its folder to continue, and a move never starts a new one"
	}
	return ""
}

// ownMark reports whether the move's starting mark is this window's own
// (its pid and its start time).
func (l procLook) ownMark(m Move, self int) bool {
	return m.Starting != nil && m.Starting.PID == self && m.Starting.Start != "" && l.starts[self] == strings.Join(strings.Fields(m.Starting.Start), " ")
}

// clearMark takes a stale starting mark off a move.
func (mv *Mover) clearMark(m Move) {
	_ = changeMoves(mv.WS, func(moves []Move) []Move {
		if i := indexOf(moves, m.key()); i >= 0 && moves[i].Starting != nil && *moves[i].Starting == *m.Starting {
			moves[i].Starting = nil
		}
		return moves
	})
}

// liveCard is the live card of the process pid started at start.
func (l procLook) liveCard(pid int, start string) (claudecode.Card, bool) {
	for _, c := range l.cards {
		if c.PID == pid && c.IsLive(claudecode.FromTable(l.starts)) && strings.Join(strings.Fields(c.ProcStart), " ") == strings.Join(strings.Fields(start), " ") {
			return c, true
		}
	}
	return claudecode.Card{}, false
}

// conversationDir is the folder Claude Code keeps the conversations of the
// working folder cwd in: its projects folder, named after the folder with
// its links resolved (as Arbor's restore start reads it).
func conversationDir(claudeDir, cwd string) string {
	real := cwd
	if r, err := filepath.EvalSymlinks(cwd); err == nil {
		real = r
	}
	return filepath.Join(claudeDir, "projects", crew.Slug(real))
}

// transcriptOf finds a conversation's transcript among the conversations of
// the folder cwd: its size and change time. found is false when there is
// none; err when it can't be told.
func transcriptOf(claudeDir, cwd, id string) (size int64, mod time.Time, found bool, err error) {
	if !safeID(id) {
		return 0, time.Time{}, false, errors.New("its conversation id is not one Arbor reads")
	}
	if cwd == "" {
		return 0, time.Time{}, false, errors.New("its folder is not known")
	}
	info, err := os.Stat(filepath.Join(conversationDir(claudeDir, cwd), id+".jsonl"))
	switch {
	case errors.Is(err, os.ErrNotExist):
		return 0, time.Time{}, false, nil
	case err != nil:
		return 0, time.Time{}, false, err
	case !info.Mode().IsRegular():
		return 0, time.Time{}, false, errors.New("its transcript is not a file")
	}
	return info.Size(), info.ModTime(), true, nil
}

// watch follows, for a move whose process runs, its conversation through a
// /clear (the process's card names the conversation it is in now, and
// Claude Code has saved some of it). It writes nothing otherwise: what the
// process writes while it runs is its own.
func (mv *Mover) watch(m Move, l procLook, now time.Time) {
	c, ok := l.liveCard(m.PID, m.Start)
	if !ok || c.SessionID == m.SessionID || !safeID(c.SessionID) {
		return
	}
	size, _, found, err := transcriptOf(mv.Sys.ClaudeDir, m.Cwd, c.SessionID)
	if err != nil || !found {
		return
	}
	_ = changeMoves(mv.WS, func(moves []Move) []Move {
		if i := indexOf(moves, m.key()); i >= 0 {
			moves[i].SessionID = c.SessionID
			moves[i].Watch = Watch{AliveAt: now, AliveSize: size}
		}
		return moves
	})
}

// ended handles a move whose process has ended: it notes the transcript as
// the process left it, and once the move has settled it claims the
// conversation, checks everything again and starts it. has is false when
// there is nothing to say yet.
func (mv *Mover) ended(ctx context.Context, m Move, now time.Time) (MoveOutcome, bool) {
	if m.Watch.EndedAt.IsZero() {
		// The first look at it ended: the transcript as it is now. Whatever
		// it grew by before (with or without a window watching) is the old
		// process's own work; the look under the claim, a settle later,
		// checks that nothing writes it any more.
		size, mod, _, err := transcriptOf(mv.Sys.ClaudeDir, m.Cwd, m.SessionID)
		if err != nil {
			return mv.drop(m, "Arbor can't read its saved conversation ("+err.Error()+")")
		}
		_ = changeMoves(mv.WS, func(moves []Move) []Move {
			if i := indexOf(moves, m.key()); i >= 0 && moves[i].Watch.EndedAt.IsZero() {
				moves[i].Watch.EndedAt, moves[i].Watch.EndedSize, moves[i].Watch.EndedMod = now, size, mod
			}
			return moves
		})
		return MoveOutcome{}, false
	}
	if now.Sub(m.Watch.EndedAt) < mv.settle() {
		return MoveOutcome{}, false
	}
	claim, err := mv.WS.LockRestore(m.SessionID)
	if err != nil {
		return MoveOutcome{}, false // another window has the conversation now, or the claim can't be made: next time
	}
	defer claim.Release()

	// Under the claim: the move as it is on disk now, marked as starting.
	var cur Move
	found := false
	err = changeMoves(mv.WS, func(moves []Move) []Move {
		i := indexOf(moves, m.key())
		if i < 0 {
			return moves // cancelled, or carried out by another window
		}
		l, ok := mv.look()
		if !ok || moves[i].SessionID != m.SessionID || startingElsewhere(moves[i], mv.Self, l) {
			return moves
		}
		moves[i].Starting = &Starting{PID: mv.Self, Start: l.starts[mv.Self], At: now}
		cur, found = moves[i], true
		return moves
	})
	if err != nil || !found {
		return MoveOutcome{}, false
	}
	why, later := mv.recheck(cur, now)
	if later {
		_ = changeMoves(mv.WS, func(moves []Move) []Move {
			if i := indexOf(moves, cur.key()); i >= 0 {
				moves[i].Starting = nil
			}
			return moves
		})
		return MoveOutcome{}, false
	}
	if why != "" {
		return mv.drop(cur, why)
	}
	p, ok, err := mv.WS.ProjectFor(cur.Cwd)
	switch {
	case err != nil:
		return mv.drop(cur, "Arbor can't read its project list ("+err.Error()+")")
	case !ok:
		return mv.drop(cur, "its folder is not in an Arbor project any more")
	}
	launch := launchFor(cur, p)
	running, err := mv.Start(ctx, launch)
	if !mv.remove(cur) {
		if mv.done == nil {
			mv.done = map[string]bool{}
		}
		mv.done[cur.key()] = true
	}
	if err != nil {
		return MoveOutcome{Kind: MoveDropped, Move: cur, Launch: launch, Why: "Arbor could not start it (" + err.Error() + ")"}, true
	}
	return MoveOutcome{Kind: MoveMoved, Move: cur, Launch: launch, Running: running}, true
}

// HandResume is the command that continues a move's conversation by hand.
func HandResume(m Move) string {
	return "cd " + shellWord(m.Cwd) + " && claude --resume " + m.SessionID
}

// shellWord is s quoted for a shell when it needs it.
func shellWord(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789/._-~") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// launchFor is what a move starts with: what was carried over, and never a
// skip of the permission checks (a session started with one starts in
// Claude's default mode: carrying that into a start Arbor makes is not
// setup's call). bound checked the values already.
func launchFor(m Move, p workspace.Project) MoveLaunch {
	l := MoveLaunch{Move: m, Project: p, OwnerName: m.Carry.Name}
	name := m.Carry.Name
	if name == "" {
		name = filepath.Base(m.Cwd)
	}
	l.Name = tmuxdesk.SanitizeName(name)
	if m.Carry.ModelKnown {
		l.Model = m.Carry.Model
	}
	if m.Carry.PermissionKnown && m.Carry.Permission != "bypassPermissions" {
		l.Permission = m.Carry.Permission
	}
	return l
}

// recheck is the last look before a start, under the claim: why the move
// must be dropped ("" when it may start), or later when nothing can be told
// now (the process table can't be read) and the move waits.
//
// A Claude process without a session file is unclear: it may be one that
// just started and has not written its file yet, or one whose folder lsof
// was too slow to read. Such a process makes the move wait, up to
// UnclearWait after the end; still unclear then, the move is dropped.
func (mv *Mover) recheck(m Move, now time.Time) (why string, later bool) {
	l, ok := mv.look()
	if !ok {
		return "", true
	}
	if l.alive(m.PID, m.Start) {
		return "", true // the table said it ended a moment ago: look again later
	}
	if holds, unclear := l.holder(mv.Sys, mv.Self, m.SessionID, m.Cwd); holds != "" {
		return holds, false
	} else if unclear != "" {
		if now.Sub(m.Watch.EndedAt) < mv.unclearWait() {
			return "", true
		}
		return unclear, false
	}
	if info, err := os.Stat(m.Cwd); err != nil || !info.IsDir() {
		return "its folder " + m.Cwd + " is gone", false
	}
	size, mod, found, err := transcriptOf(mv.Sys.ClaudeDir, m.Cwd, m.SessionID)
	switch {
	case err != nil:
		return "Arbor can't read its saved conversation (" + err.Error() + ")", false
	case !found:
		return "Claude Code has no saved conversation of it in its folder to continue, and a move never starts a new one", false
	case size != m.Watch.EndedSize || !mod.Equal(m.Watch.EndedMod):
		return "its conversation is still being written after its process ended: something else is continuing it", false
	}
	if id, err := continuedAs(mv.Sys.ClaudeDir, m); err != nil {
		return "Arbor can't read the conversations in its folder (" + err.Error() + ")", false
	} else if id != "" {
		return "another conversation (" + shortID(id) + ") was made from it after you ticked it (a resume or a fork with a new id), so Arbor can't tell which one you want to go on with and leaves both alone", false
	}
	return "", false
}

// holder says which Claude process has conversation id now (holds), or,
// when none provably does, which one Arbor can't tell about (unclear: a
// session of its own with no session file, in folder cwd or in a folder it
// can't read); both "" when no process has it. Every claude process,
// whatever its kind (a headless claude -p) or its parent (one started from
// inside another claude), is asked first whether it holds the conversation;
// the filters only narrow what counts as unclear. self (the asking window)
// is never counted.
func (l procLook) holder(sys System, self int, id, cwd string) (holds, unclear string) {
	for _, c := range l.cards {
		if c.SessionID == id && c.IsLive(claudecode.FromTable(l.starts)) {
			return "Claude process " + strconv.Itoa(c.PID) + " is running that conversation now: it was resumed somewhere else", ""
		}
	}
	carded := map[int]bool{} // a live card names the conversation it has, and it is not id
	for _, c := range l.cards {
		if c.IsLive(claudecode.FromTable(l.starts)) {
			carded[c.PID] = true
		}
	}
	for _, p := range sortedProcs(l.table) {
		if p.PID == self || !claudeCommand(p.Command) || carded[p.PID] {
			continue // its session card says it has another conversation (a fork, a /clear)
		}
		var argv []string
		if sys.Argv != nil {
			argv, _ = sys.Argv(p.PID)
		}
		if forks(p.Command, argv) {
			continue // --fork-session: a branch (b) or a side chat starts a new conversation from id, it never holds id
		}
		if strings.Contains(p.Command, id) || containsWord(argv, id) {
			return "Claude process " + strconv.Itoa(p.PID) + " was started on that conversation: it is running somewhere else", ""
		}
		if other := resumeID(argsOf(p.Command, argv)); fullConversationID(other) && other != id {
			continue // started on another conversation (--resume, --session-id with a whole id): an agent another start brings back, say; it can't be this one
		}
		if unclear != "" || !interactiveCommand(p.Command) || l.table.helper(p.PID) || !onTerminal(p.TTY) {
			continue // its card says which conversation it has, or it is not a session of its own
		}
		dir := ""
		if sys.Cwd != nil {
			if d, err := sys.Cwd(p.PID); err == nil {
				dir = d
			}
		}
		switch {
		case dir == "" && processGone(p.PID):
			// It ended between the table and this look (its folder can't be
			// read because it is gone): an ended process runs no conversation.
			// Only ESRCH says so; a process that exists (another user's: EPERM,
			// or a new one on a reused pid) stays unclear, and the next look
			// reads the table again.
		case dir == "":
			unclear = "Claude process " + strconv.Itoa(p.PID) + " has no session file and Arbor can't read its folder, so it can't tell whether that process has the conversation"
		case sameFolder(dir, cwd):
			unclear = "Claude process " + strconv.Itoa(p.PID) + " runs in that folder without a session file, so Arbor can't tell which conversation it has"
		}
	}
	return "", unclear
}

// ConversationHolder is the look a start makes right before it continues
// conversation id in folder cwd (an Arbor resume): why it must not start, ""
// when no Claude process has the conversation. It answers with a reason too
// when the process table can't be read, or when a process is unclear (see
// holder): a start never goes ahead on a guess. self is the asking window's
// process. Like the move's recheck, an unclear process is given time
// (looks HolderRetryGap apart for up to HolderWait: a claude that just
// started has not written its session file yet, and lsof can be slow on a
// busy machine) before it refuses: one look that finds nothing unclear is
// enough. A process that has the conversation refuses at once.
//
// held is true when a process provably has the conversation (why names it),
// false when why is only that Arbor can't tell.
func ConversationHolder(sys System, self int, id, cwd string) (why string, held bool) {
	deadline := time.Now().Add(HolderWait)
	for try := 0; ; try++ {
		if try > 0 {
			if !time.Now().Before(deadline) {
				return why, false
			}
			time.Sleep(HolderRetryGap)
		}
		l, ok := lookProcs(sys, self)
		if !ok {
			why = "Arbor can't read the running processes, so it can't tell whether that conversation is already running"
			continue
		}
		holds, unclear := l.holder(sys, self, id, cwd)
		if holds != "" {
			return holds, true
		}
		if unclear == "" {
			return "", false
		}
		why = unclear
	}
}

// processGone reports whether no process has pid now (claudecode.PIDGone,
// the test agentops.ProcessGone makes too). killProc is a var for the tests.
func processGone(pid int) bool { return claudecode.PIDGoneBy(pid, killProc) }

var killProc = syscall.Kill

// How long, and how far apart, ConversationHolder looks before an unclear
// process (or an unreadable table) refuses a start. Variables for the tests.
var (
	HolderWait     = 8 * time.Second
	HolderRetryGap = 500 * time.Millisecond
)

// continuedHead is how much of the start of each later conversation
// continuedAs reads: the copied lines come first.
const continuedHead = 64 << 10

// continuedAs is the id of another conversation of the same folder, written
// after setup was asked, whose first lines name this one as their session
// (Claude Code copies a conversation's lines, with their session id, into
// the new one when a resume or a fork gives it a new id). "" when none does.
func continuedAs(claudeDir string, m Move) (string, error) {
	if !safeID(m.SessionID) {
		return "", errors.New("its conversation id is not one Arbor reads")
	}
	dir := conversationDir(claudeDir, m.Cwd)
	others, err := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if err != nil {
		return "", err
	}
	sort.Strings(others)
	own := filepath.Join(dir, m.SessionID+".jsonl")
	needles := [][]byte{[]byte(`essionId":"` + m.SessionID + `"`), []byte(`essionId": "` + m.SessionID + `"`)}
	for _, path := range others {
		if path == own {
			continue
		}
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || !info.ModTime().After(m.Asked) {
			continue
		}
		found, err := headContains(path, needles, continuedHead)
		if err != nil {
			return "", err
		}
		if found {
			return strings.TrimSuffix(filepath.Base(path), ".jsonl"), nil
		}
	}
	return "", nil
}

// headContains reports whether the first limit bytes of a file hold one of
// the needles.
func headContains(path string, needles [][]byte, limit int64) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	defer f.Close()
	head, err := io.ReadAll(io.LimitReader(f, limit))
	if err != nil {
		return false, err
	}
	for _, n := range needles {
		if bytes.Contains(head, n) {
			return true, nil
		}
	}
	return false, nil
}

// shortID is the first part of a conversation id.
func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// containsWord reports whether argv has word as a whole argument, or as the
// value of a --flag=value.
func containsWord(argv []string, word string) bool {
	for _, a := range argv {
		if a == word {
			return true
		}
		if _, v, ok := strings.Cut(a, "="); ok && v == word {
			return true
		}
	}
	return false
}

// sameFolder reports whether two folders are the same place, following links.
func sameFolder(a, b string) bool {
	clean := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return filepath.Clean(p)
	}
	return clean(a) == clean(b)
}

// noteDropped keeps the dropped and expired moves of a pass in the file's
// dropped list, so "arbor setup" can show the whole command that continues
// each by hand. Tried a few times while the setup lock is busy, then kept
// for the next pass (unnoted).
func (mv *Mover) noteDropped(out []MoveOutcome, now time.Time) {
	var add []DroppedMove
	for _, o := range out {
		if o.Kind != MoveDropped && o.Kind != MoveExpired {
			continue
		}
		d := DroppedMove{SessionID: o.Move.SessionID, Cwd: o.Move.Cwd, Name: o.Move.Carry.Name, Why: o.Why, At: now}
		if d.listable(now) {
			add = append(add, d)
		}
	}
	add = append(slices.Clone(mv.unnoted), add...)
	mv.unnoted = nil
	mv.hasUnnoted.Store(false)
	if len(add) == 0 {
		return
	}
	for try := 0; try < 3; try++ {
		if err := noteDropped(mv.WS, add, now); !errors.Is(err, workspace.ErrSetupBusy) {
			return
		}
	}
	if len(add) > maxDropped {
		add = add[len(add)-maxDropped:]
	}
	mv.unnoted = add
	mv.hasUnnoted.Store(true)
}

// drop removes a move for good and says why.
func (mv *Mover) drop(m Move, why string) (MoveOutcome, bool) {
	if !mv.remove(m) {
		return MoveOutcome{}, false // the lock was busy: the next pass decides again
	}
	return MoveOutcome{Kind: MoveDropped, Move: m, Why: why}, true
}

// remove takes a move off the file, trying a few times while the setup lock
// is busy. It reports whether the move is off the file.
func (mv *Mover) remove(m Move) bool {
	for try := 0; try < 3; try++ {
		err := changeMoves(mv.WS, func(moves []Move) []Move {
			if i := indexOf(moves, m.key()); i >= 0 {
				moves = append(moves[:i], moves[i+1:]...)
			}
			return moves
		})
		if err == nil {
			return true
		}
		if !errors.Is(err, workspace.ErrSetupBusy) {
			return false
		}
	}
	return false
}

// sortedProcs is the process table in pid order.
func sortedProcs(t procTable) []Proc {
	out := make([]Proc, 0, len(t))
	for _, p := range t {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PID < out[j].PID })
	return out
}

// fullConversationID reports whether s is a whole conversation id in the
// form Claude Code writes (a UUID: 8-4-4-4-12 hex digits). Only such a
// value names one conversation for sure: a name (--resume sunny-reed), a
// prefix (-r 6f1e2d3c) or a search for the picker (--resume auth) may end
// on any conversation, this one too.
func fullConversationID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
				return false
			}
		}
	}
	return true
}

// argsOf is a process's arguments: argv when it could be read, else the
// words of its command line (boundaries lost, enough for the flags and ids
// Arbor looks for).
func argsOf(command string, argv []string) []string {
	if len(argv) > 0 {
		return argv
	}
	return strings.Fields(command)
}

// forks reports whether a claude command line continues a conversation as a
// new one (--fork-session, the way b starts a branch and a side chat asks
// about an agent's conversation): such a process has its own session id and
// never holds the one it was forked from.
func forks(command string, argv []string) bool {
	if len(argv) > 0 {
		return containsWord(argv, "--fork-session")
	}
	for _, f := range strings.Fields(command) {
		if f == "--fork-session" {
			return true
		}
	}
	return false
}
