package workspace

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Which conversation each agent Arbor started told Arbor it is in.
//
// The idea in plain words: when Arbor starts an agent whose program can run a
// command after each turn (Codex's notify), it makes a name and a secret for
// that one start and writes a small file here (turn-reports/<name>.json in
// Arbor's home) that holds only a hash of the secret. The program runs
// `arbor codex-turn` with the name and the secret; that command checks the
// secret against the file and writes the conversation's id and the time into
// the same file (the last few different ids, each with its time), and nothing
// else. A report for a name with no file, or with
// the wrong secret, is dropped. The secret itself is never written to disk:
// only the program it was given knows it (on its command line), so only that
// program's notes are kept; the agent's record keeps only the name. Each start's file is its own: the command
// never touches the session files the running Arbor saves, and every write
// replaces the file atomically (0600 in a 0700 folder), so a reader sees
// either the last report or the one before.

// TurnReportDir is the folder's name in the Arbor home.
const TurnReportDir = "turn-reports"

// maxTurnReportFile is the longest file of the folder that is read: a full
// list of MaxTurnReports is about 6 KB.
const maxTurnReportFile = 16 << 10

// turnReportFile is what one file holds: the hash of its start's secret, the
// last conversation reported with the time it came, and the last few
// different ones reported, newest first (Recent).
type turnReportFile struct {
	Key    string       `json:"key"`
	Thread string       `json:"thread,omitempty"`
	At     time.Time    `json:"at,omitzero"`
	Recent []TurnReport `json:"recent,omitempty"`
}

// TurnReport is one conversation a start's report named and when it last
// came. A program can report more than its agent's own conversation: Codex
// runs its notify after the turns of the threads it starts for itself too
// (a title, a sub-agent, a review), so the file keeps the last few and the
// reader picks the agent's own among them.
type TurnReport struct {
	Thread string    `json:"thread"`
	At     time.Time `json:"at"`
}

// MaxTurnReports is how many different conversations a start's file keeps:
// enough that one turn's burst of reports (the agent's own, the title
// thread's and a dozen sub-agents', in any order) never pushes the agent's
// own out before Arbor reads the file. Each is an id and a time.
const MaxTurnReports = 64

// ErrTurnReportRefused means a report was dropped: no file for its name, the
// wrong secret, or an id that can't be a conversation's.
var ErrTurnReportRefused = errors.New("not a report of an agent Arbor started")

// NewTurnReport makes the name and the secret of one start's report.
func NewTurnReport() (name, key string, err error) {
	b := make([]byte, 16+32)
	if _, err := rand.Read(b); err != nil {
		return "", "", err
	}
	return hex.EncodeToString(b[:16]), hex.EncodeToString(b[16:]), nil
}

func turnReportHash(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

// turnReportWord reports whether s is a name or a secret NewTurnReport
// makes: n lowercase hex digits.
func turnReportWord(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func validTurnReport(name, key string) bool {
	return turnReportWord(name, 32) && turnReportWord(key, 64)
}

func (w *Workspace) turnReportPath(name string) string {
	return filepath.Join(w.home, TurnReportDir, name+".json")
}

// readTurnReport reads one start's file; ok is false when it is missing or
// can't be read.
func readTurnReport(path string) (turnReportFile, bool) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxTurnReportFile {
		return turnReportFile{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return turnReportFile{}, false
	}
	var f turnReportFile
	if json.Unmarshal(data, &f) != nil || !turnReportWord(f.Key, 64) {
		return turnReportFile{}, false
	}
	return f, true
}

func (w *Workspace) writeTurnReport(name string, f turnReportFile) error {
	dir := filepath.Join(w.home, TurnReportDir)
	if err := w.checkDirInsideHome(w.home); err != nil {
		return err
	}
	if err := w.checkDirInsideHome(dir); err != nil {
		return err
	}
	data, err := json.Marshal(f)
	if err != nil {
		return err
	}
	return writeFileAtomic(w.turnReportPath(name), data)
}

// OpenTurnReport writes the file of a start's report, with no conversation
// yet, before the agent is started.
func (w *Workspace) OpenTurnReport(name, key string) error {
	if !validTurnReport(name, key) {
		return ErrTurnReportRefused
	}
	return w.writeTurnReport(name, turnReportFile{Key: turnReportHash(key)})
}

// SaveTurnReport keeps conversation thread, reported at now, in the file of
// the start named name, when that file is there and key is its secret.
// thread may hold only letters, digits and dashes. Anything else is
// ErrTurnReportRefused and writes nothing.
func (w *Workspace) SaveTurnReport(name, key, thread string, now time.Time) error {
	if !validTurnReport(name, key) || !safeContextID(thread) {
		return ErrTurnReportRefused
	}
	defer w.lockTurnReports()()
	f, ok := readTurnReport(w.turnReportPath(name))
	if !ok || subtle.ConstantTimeCompare([]byte(f.Key), []byte(turnReportHash(key))) != 1 {
		return ErrTurnReportRefused
	}
	f.Thread, f.At = thread, now.UTC()
	recent := []TurnReport{{Thread: thread, At: f.At}}
	for _, r := range f.Recent {
		if r.Thread != thread && safeContextID(r.Thread) && len(recent) < MaxTurnReports {
			recent = append(recent, r)
		}
	}
	f.Recent = recent
	return w.writeTurnReport(name, f)
}

// TurnReportOf is the conversation last reported in the file of the start
// named name, and when it came; ok is false when there is none yet or the
// file is missing. Only SaveTurnReport checks the secret: what it wrote is
// read by name.
func (w *Workspace) TurnReportOf(name string) (thread string, at time.Time, ok bool) {
	if !turnReportWord(name, 32) {
		return "", time.Time{}, false
	}
	f, found := readTurnReport(w.turnReportPath(name))
	if !found || f.Thread == "" || !safeContextID(f.Thread) {
		return "", time.Time{}, false
	}
	return f.Thread, f.At, true
}

// turnReportLockWait is how long a report waits for another one being kept
// at the same moment (Codex runs its notify for a sub-agent's turn and the
// agent's own without waiting for either) before it is kept anyway.
const turnReportLockWait = 20 * time.Second

// lockTurnReports takes the exclusive flock of the reports' folder, so two
// reports kept at once both stay in the file's list; it returns the
// function that lets it go. Past turnReportLockWait, or when the folder
// can't be opened, the report is kept without it.
func (w *Workspace) lockTurnReports() func() {
	f, err := os.Open(filepath.Join(w.home, TurnReportDir))
	if err != nil {
		return func() {}
	}
	deadline := time.Now().Add(turnReportLockWait)
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() {
				_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
				_ = f.Close()
			}
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) || time.Now().After(deadline) {
			_ = f.Close()
			return func() {}
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TurnReportsOf are the different conversations reported in the file of the
// start named name, newest first, at most MaxTurnReports; none when there is
// no report yet or the file is missing. A file an older Arbor wrote gives its
// one conversation.
func (w *Workspace) TurnReportsOf(name string) []TurnReport {
	if !turnReportWord(name, 32) {
		return nil
	}
	f, found := readTurnReport(w.turnReportPath(name))
	if !found {
		return nil
	}
	recent := f.Recent
	if len(recent) == 0 && f.Thread != "" {
		recent = []TurnReport{{Thread: f.Thread, At: f.At}}
	}
	var out []TurnReport
	for _, r := range recent {
		if safeContextID(r.Thread) && len(out) < MaxTurnReports {
			out = append(out, r)
		}
	}
	return out
}

// HasTurnReport reports whether the file of the start named name is there:
// a report nobody removed, which its program may still write to.
func (w *Workspace) HasTurnReport(name string) bool {
	if !turnReportWord(name, 32) {
		return false
	}
	_, ok := readTurnReport(w.turnReportPath(name))
	return ok
}

// PruneTurnReports removes the files of starts no record uses: every file of
// the folder whose name is not in keep and that was last written before
// cutoff (a start's file is written before its record learns the name). It
// returns how many it removed.
func (w *Workspace) PruneTurnReports(keep map[string]bool, cutoff time.Time) int {
	entries, err := os.ReadDir(filepath.Join(w.home, TurnReportDir))
	if err != nil {
		return 0
	}
	removed := 0
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !turnReportWord(name, 32) || keep[name] || !e.Type().IsRegular() {
			continue
		}
		if info, err := e.Info(); err != nil || !info.ModTime().Before(cutoff) {
			continue
		}
		if os.Remove(w.turnReportPath(name)) == nil {
			removed++
		}
	}
	return removed
}

// DropTurnReport removes the file of the start named name: a report that
// comes for it later is dropped.
func (w *Workspace) DropTurnReport(name string) {
	if turnReportWord(name, 32) {
		_ = os.Remove(w.turnReportPath(name))
	}
}
