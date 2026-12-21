package setupscan

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Pending moves. The idea in plain words: a session running outside Arbor's
// tmux can't be taken over where it runs, so setup writes down a promise:
// "once this process has ended, continue its conversation in Arbor". The
// promise is one entry in pending-moves.json in Arbor's home; any running
// Arbor window keeps it (movesrun.go). Setup writes and cancels entries under
// the setup lock (workspace.LockSetup), and the windows change them under the
// same lock, so a cancel and a carry-out never interleave. An entry expires
// after MoveExpiry, and "arbor setup --undo" cancels every one.

// MovesFile is the pending moves' file in Arbor's home.
const MovesFile = "pending-moves.json"

// MoveExpiry is how long a pending move waits for its session to end.
const MoveExpiry = 7 * 24 * time.Hour

// Move is one pending move: which process to wait for, which conversation to
// continue, in which folder, with what, and what Arbor saw of its transcript.
type Move struct {
	SessionID string `json:"session_id"` // the conversation (follows a /clear while the process runs)
	PID       int    `json:"pid"`        // the process that must end first
	Start     string `json:"start"`      // its start time (ps lstart, UTC): a reused pid is another process
	Cwd       string `json:"cwd"`        // the folder it runs in, where the conversation continues
	Carry     Carry  `json:"carry"`      // what is carried over (carry.go)
	// Asked is when setup wrote it (it expires MoveExpiry later).
	Asked time.Time `json:"asked"`
	Watch Watch     `json:"watch"`
	// Starting is set by the window that is starting it right now (under its
	// claim), so a cancel says so instead of claiming to stop it.
	Starting *Starting `json:"starting,omitempty"`
}

// Watch is what the windows saw of the conversation's transcript: its size
// the last time the process was seen running, and its size and time when
// the process was first seen ended. Whatever the transcript gains after that
// was written by someone else: the conversation was continued elsewhere.
type Watch struct {
	AliveAt   time.Time `json:"alive_at"`
	AliveSize int64     `json:"alive_size"`
	EndedAt   time.Time `json:"ended_at,omitzero"`
	EndedSize int64     `json:"ended_size,omitempty"`
	EndedMod  time.Time `json:"ended_mod,omitzero"`
}

// Starting is the window starting a move: its process id and when it began.
type Starting struct {
	PID int `json:"pid"`
	// Start is that process's start time (as ps prints it): a mark whose
	// process is gone, or whose pid is another process now, is stale.
	Start string    `json:"start"`
	At    time.Time `json:"at"`
}

type movesFile struct {
	Moves []Move `json:"moves"`
	// Dropped are the moves dropped or expired lately, so "arbor setup"
	// can show the whole command that continues each by hand (the daily
	// log hides conversation ids as it hides keys).
	Dropped []DroppedMove `json:"dropped,omitempty"`
}

// DroppedMove is a move that was dropped or expired: what "arbor setup"
// lists for DroppedKept, with the command that continues it by hand.
type DroppedMove struct {
	SessionID string    `json:"session_id"`
	Cwd       string    `json:"cwd"`
	Name      string    `json:"name,omitempty"`
	Why       string    `json:"why"`
	At        time.Time `json:"at"`
}

// DroppedKept is how long a dropped move is listed; maxDropped caps the list.
const (
	DroppedKept = 7 * 24 * time.Hour
	maxDropped  = 20
)

// Move is the move as the hand command and the labels need it.
func (d DroppedMove) Move() Move {
	return Move{SessionID: d.SessionID, Cwd: d.Cwd, Carry: Carry{Name: d.Name}}
}

// listable reports whether a dropped entry can be shown: what setup could
// have written (a safe id, a plain absolute folder, a name as setup reads
// one), from the last DroppedKept and not from the future.
func (d DroppedMove) listable(now time.Time) bool {
	return safeID(d.SessionID) && plainPath(d.Cwd) && (d.Name == "" || carryName.MatchString(d.Name)) &&
		!d.At.IsZero() && !d.At.After(now.Add(time.Minute)) && now.Sub(d.At) < DroppedKept
}

// plainPath reports whether p is a clean absolute path with nothing in it
// a terminal would act on.
func plainPath(p string) bool {
	if !filepath.IsAbs(p) || filepath.Clean(p) != p || len(p) > 4096 {
		return false
	}
	for _, r := range p {
		if unsafeRune(r) {
			return false
		}
	}
	return true
}

// unsafeRune reports whether a terminal could act on r or show it
// misleadingly: a control character, a format character (such as U+202E,
// which turns the text after it around) or a line or paragraph separator.
func unsafeRune(r rune) bool {
	return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) || r == utf8.RuneError
}

// printable is text from the file made safe for a terminal: one line, no
// control characters, at most 400 runes.
func printable(s string) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		if unsafeRune(r) {
			r = ' '
		}
		if n++; n > 400 {
			b.WriteString("…")
			break
		}
		b.WriteRune(r)
	}
	return b.String()
}

// key is one move's identity: the process and the conversation it was
// written for. A /clear changes SessionID, so the process alone decides.
func (m Move) key() string {
	return fmt.Sprintf("%d|%s", m.PID, strings.Join(strings.Fields(m.Start), " "))
}

// Expired reports whether the move has waited longer than MoveExpiry.
func (m Move) Expired(now time.Time) bool { return now.Sub(m.Asked) > MoveExpiry }

// MovesPath is where the pending moves live in an Arbor home.
func MovesPath(arborHome string) string { return filepath.Join(arborHome, MovesFile) }

// LoadMoves reads the pending moves (none when there is no file). A damaged
// file is an error, and nothing is written over it.
func LoadMoves(arborHome string) ([]Move, error) {
	f, err := loadMovesFile(arborHome)
	return f.Moves, err
}

// LoadDropped reads the moves dropped lately that can be listed, newest
// first.
func LoadDropped(arborHome string, now time.Time) ([]DroppedMove, error) {
	f, err := loadMovesFile(arborHome)
	if err != nil {
		return nil, err
	}
	var out []DroppedMove
	for i := len(f.Dropped) - 1; i >= 0 && len(out) < maxDropped; i-- {
		if f.Dropped[i].listable(now) {
			out = append(out, f.Dropped[i])
		}
	}
	return out, nil
}

func loadMovesFile(arborHome string) (movesFile, error) {
	data, err := os.ReadFile(MovesPath(arborHome))
	if errors.Is(err, fs.ErrNotExist) {
		return movesFile{}, nil
	}
	if err != nil {
		return movesFile{}, err
	}
	var f movesFile
	if err := json.Unmarshal(data, &f); err != nil {
		return movesFile{}, fmt.Errorf("%s is damaged (fix or delete it): %w", MovesPath(arborHome), err)
	}
	return f, nil
}

// saveMoves writes the pending moves, keeping the dropped ones listed.
func saveMoves(arborHome string, moves []Move) error {
	return saveMovesKeeping(arborHome, moves, nil)
}

// saveMovesKeeping writes the pending moves, keeping the dropped ones for
// which keep says so (all, when keep is nil).
func saveMovesKeeping(arborHome string, moves []Move, keep func(DroppedMove) bool) error {
	f, err := loadMovesFile(arborHome)
	if err != nil {
		return err
	}
	f.Moves = moves
	if keep != nil {
		f.Dropped = slices.DeleteFunc(f.Dropped, func(d DroppedMove) bool { return !keep(d) })
	}
	return saveMovesFile(arborHome, f)
}

// noteDropped adds dropped moves to the list (a newer one for the same
// conversation replaces the older), forgets the ones older than
// DroppedKept, and keeps the newest maxDropped; under the setup lock.
func noteDropped(ws *workspace.Workspace, add []DroppedMove, now time.Time) error {
	lock, err := ws.LockSetup()
	if err != nil {
		return err
	}
	defer lock.Release()
	f, err := loadMovesFile(ws.Home())
	if err != nil {
		return err
	}
	for _, d := range add {
		f.Dropped = slices.DeleteFunc(f.Dropped, func(o DroppedMove) bool { return o.SessionID == d.SessionID })
		f.Dropped = append(f.Dropped, d)
	}
	f.Dropped = slices.DeleteFunc(f.Dropped, func(d DroppedMove) bool { return !d.listable(now) })
	if len(f.Dropped) > maxDropped {
		f.Dropped = f.Dropped[len(f.Dropped)-maxDropped:]
	}
	return saveMovesFile(ws.Home(), f)
}

// saveMovesFile writes the file atomically, readable by the user only;
// nothing left in it removes the file.
func saveMovesFile(arborHome string, f movesFile) error {
	path := MovesPath(arborHome)
	if len(f.Moves) == 0 && len(f.Dropped) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(arborHome, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(arborHome, "pending-moves-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// changeMoves changes the pending moves under the setup lock: change gets
// them as they are on disk and returns what to save.
func changeMoves(ws *workspace.Workspace, change func([]Move) []Move) error {
	lock, err := ws.LockSetup()
	if err != nil {
		return err
	}
	defer lock.Release()
	moves, err := LoadMoves(ws.Home())
	if err != nil {
		return err
	}
	return saveMoves(ws.Home(), change(moves))
}

// indexOf is the index of the move with key k, -1 when there is none.
func indexOf(moves []Move, k string) int {
	for i, m := range moves {
		if m.key() == k {
			return i
		}
	}
	return -1
}

// startingElsewhere reports whether another window, still running (its pid
// and its start time), is starting the move now.
func startingElsewhere(m Move, self int, l procLook) bool {
	return m.Starting != nil && !l.ownMark(m, self) && l.alive(m.Starting.PID, m.Starting.Start)
}

// startingAlive is, for setup and --undo, whether the window that marked a
// move as starting still runs; when the process table can't be read it
// counts as running (so a move a window may be starting is never said to be
// cancelled).
func startingAlive(sys System) func(m Move) bool {
	l, ok := tableLook(sys)
	return func(m Move) bool {
		if m.Starting == nil {
			return false
		}
		return !ok || l.alive(m.Starting.PID, m.Starting.Start)
	}
}

// tableLook is one read of the process table, without the cards.
func tableLook(sys System) (procLook, bool) {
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
	return l, true
}

// bound is why an entry is not one arbor setup could have written ("" when
// it could): the file is the user's own, so it is trusted no more than the
// command line setup read. It checks the conversation id, the process, the
// folder's form, the time of asking and every value carried over, with the
// same rules setup reads them by; no free text passes.
func (m Move) bound(now time.Time) string {
	switch {
	case !safeID(m.SessionID):
		return "its conversation id is not one Claude Code makes"
	case m.PID <= 1 || strings.TrimSpace(m.Start) == "" || len(m.Start) > 64:
		return "it names no process"
	case !filepath.IsAbs(m.Cwd) || filepath.Clean(m.Cwd) != m.Cwd || strings.ContainsAny(m.Cwd, "\x00\n\r"):
		return "its folder is not a plain full path"
	case m.Asked.IsZero() || m.Asked.After(now.Add(time.Minute)):
		return "its time of asking is missing or in the future"
	}
	c := m.Carry
	switch {
	case c.Model != "" && (!c.Read || !c.ModelKnown || !carryModel.MatchString(c.Model)):
		return "its model is not one setup reads from a command line"
	case c.Permission != "" && (!c.Read || !c.PermissionKnown || !carryPermission[c.Permission] || c.Permission == "default"):
		return "its permission mode is not one setup reads from a command line"
	case c.Name != "" && (!c.Read || !carryName.MatchString(c.Name)):
		return "its name is not one setup reads from a command line"
	case len(c.Left) > 10:
		return "it lists more flags than setup notes"
	}
	for _, f := range c.Left {
		if !strings.HasPrefix(f, "-") || !carryName.MatchString(strings.TrimLeft(f, "-")) {
			return "it lists a flag setup would not note"
		}
	}
	return ""
}
