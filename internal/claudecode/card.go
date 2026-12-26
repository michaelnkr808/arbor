package claudecode

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// This file reads the "who am I" card Claude Code keeps for every running
// session.
//
// The idea in plain words: each running Claude process writes a small file,
// ~/.claude/sessions/<its pid>.json, saying which conversation it is in, which
// folder, which tmux pane and when the process started. Arbor reads that card
// to recognise a session it did not start. A card alone proves nothing (it
// stays behind after kill -9), so a card only counts while a process with that
// pid is alive and started at the time the card says. Arbor only reads these
// files: it never writes under ~/.claude, never opens the ".key" files beside
// them and never uses the messaging socket named in the card.

// maxCardBytes is the biggest card that is read.
const maxCardBytes = 256 << 10

// Card is what Arbor keeps of one session card.
type Card struct {
	PID        int
	SessionID  string
	Cwd        string
	ProcStart  string // the process start time as the card wrote it (UTC, ps lstart form)
	Tmux       string // "session:@window.%pane" at start; only its pane id is used
	Status     string // "idle", "busy", ... as the card wrote it
	Kind       string // "interactive" for a session in a terminal
	Name       string
	JobID      string
	ParkedJob  string
	NameSource string // who named the session: "user" (/rename or --name), or Claude's own "derived" / "auto" / "collision"; "" when the card does not say
	Started    time.Time
}

// Idle reports whether the session is waiting at its prompt.
func (c Card) Idle() bool { return c.Status == "idle" }

// Interactive reports whether the card is of a session in a terminal.
func (c Card) Interactive() bool { return c.Kind == "interactive" }

// NamedByUser reports whether the card says the owner gave the session its
// name. Only an explicit "user" counts: an automatic title or a name Claude
// changed because of a clash does not, and neither does a card that is silent.
func (c Card) NamedByUser() bool { return c.NameSource == "user" }

// PaneID is the tmux pane id the card names ("%35"), or "".
func (c Card) PaneID() string {
	i := strings.LastIndex(c.Tmux, ".")
	if i < 0 {
		return ""
	}
	if id := c.Tmux[i+1:]; paneIDRe.MatchString(id) {
		return id
	}
	return ""
}

var paneIDRe = regexp.MustCompile(`^%[0-9]+$`)

// ParseCard reads one card. It is lenient about fields it does not know and
// strict about the three it needs: a pid, a session id and a start time.
func ParseCard(data []byte) (Card, error) {
	var f map[string]any
	if err := json.Unmarshal(data, &f); err != nil || f == nil {
		return Card{}, errors.New("not a session card")
	}
	c := Card{
		PID:        int(numberField(f, "pid")),
		SessionID:  cleanLine(textField(f, "sessionId")),
		Cwd:        cleanLine(textField(f, "cwd")),
		ProcStart:  normalizeStart(textField(f, "procStart")),
		Tmux:       cleanLine(textField(f, "tmux")),
		Status:     cleanLine(textField(f, "status")),
		Kind:       cleanLine(textField(f, "kind")),
		NameSource: cleanLine(textField(f, "nameSource")),
		Name:       cleanLine(textField(f, "name")),
		JobID:      cleanLine(textField(f, "jobId")),
		ParkedJob:  cleanLine(textField(f, "parkedJobId")),
	}
	if ms := numberField(f, "startedAt"); ms > 0 {
		c.Started = time.UnixMilli(int64(ms))
	}
	switch {
	case c.PID <= 1:
		return Card{}, errors.New("card has no usable pid")
	case c.SessionID == "":
		return Card{}, errors.New("card has no session id")
	case c.ProcStart == "":
		return Card{}, errors.New("card has no process start time")
	}
	return c, nil
}

// normalizeStart puts a ps start time in one shape: single spaces, so "Sat Nov
// 7" and "Sat Nov  7" compare equal.
func normalizeStart(s string) string { return strings.Join(strings.Fields(s), " ") }

var cardNameRe = regexp.MustCompile(`^([0-9]+)\.json$`)

// ReadCards reads every card in dir (normally ~/.claude/sessions). Only files
// named <pid>.json are opened (the ".key" files beside them never are), a
// card whose pid is not its file name is skipped, and a card that cannot be
// read is skipped: the result is what could be understood, in pid order.
func ReadCards(dir string) []Card {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var cards []Card
	for _, e := range entries {
		m := cardNameRe.FindStringSubmatch(e.Name())
		if m == nil || !e.Type().IsRegular() {
			continue
		}
		if c, err := readCardFile(filepath.Join(dir, e.Name())); err == nil && strconv.Itoa(c.PID) == m[1] {
			cards = append(cards, c)
		}
	}
	return cards
}

// ReadCard reads the card of one pid in dir.
func ReadCard(dir string, pid int) (Card, error) {
	if pid <= 1 {
		return Card{}, errors.New("no process id")
	}
	c, err := readCardFile(filepath.Join(dir, strconv.Itoa(pid)+".json"))
	if err == nil && c.PID != pid {
		return Card{}, errors.New("the card is for another process")
	}
	return c, err
}

// readCardFile opens the file first and looks at the open file, so a file
// swapped for a link or a pipe after a check can never be read or hang the poll:
// no symbolic link is followed, the open does not block, only a regular file is
// read, and never more than maxCardBytes of it.
func readCardFile(path string) (Card, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return Card{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return Card{}, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxCardBytes {
		return Card{}, errors.New("not a session card")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxCardBytes+1))
	if err != nil || len(data) > maxCardBytes {
		return Card{}, errors.New("not a session card")
	}
	return ParseCard(data)
}

// ProcStartFunc says when the process pid started, in the shape a card uses.
type ProcStartFunc func(pid int) (string, error)

// PSStart is the real ProcStartFunc: "ps -o lstart=" in UTC, which is how the
// card writes procStart (plain lstart prints local time).
func PSStart(pid int) (string, error) {
	if pid <= 1 {
		return "", errors.New("no process id")
	}
	cmd := exec.Command("ps", "-o", "lstart=", "-p", strconv.Itoa(pid))
	cmd.Env = []string{"TZ=UTC", "LC_ALL=C", "PATH=/bin:/usr/bin"}
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("process %d is not running", pid)
	}
	return normalizeStart(string(out)), nil
}

// maxPSPid is the biggest pid macOS hands out. Its ps refuses the whole call
// when one pid in the list is above that, so on macOS bigger ones never reach
// it. Other systems hand out bigger pids and their ps takes them (psPidCap).
const maxPSPid = 99999

// psPidCap is the biggest pid ps is asked about on this system: maxPSPid on
// macOS, no cap (0) anywhere else.
func psPidCap() int {
	if runtime.GOOS == "darwin" {
		return maxPSPid
	}
	return 0
}

// PSStarts reads the start time of every pid in one `ps` call (UTC, as a card
// writes it). A pid that is not running is simply missing from the result. One
// call per poll, however many sessions there are. Pids that cannot be real
// (1 or below, or above maxPSPid on macOS) are dropped first, and if the
// batched call still prints nothing, each pid is asked on its own so one bad
// pid cannot make every session look dead.
func PSStarts(pids []int) map[int]string {
	starts, _ := psStartsAsked(pids, runPS, psPidCap())
	return starts
}

// PSStartsAsked is PSStarts, and also which pids ps was really asked about. A
// pid that was not asked (it could not be real here) is unknown, never "not
// running": only an asked pid missing from the result has no process.
func PSStartsAsked(pids []int) (starts map[int]string, asked map[int]bool) {
	return psStartsAsked(pids, runPS, psPidCap())
}

// runPS runs ps for the given pids and returns what it printed, even when it
// exits non-zero (ps exits 1 when some pid is gone but still prints the others).
func runPS(list []string) string {
	cmd := exec.Command("ps", psListArgs("pid=,lstart=", list)...)
	cmd.Env = []string{"TZ=UTC", "LC_ALL=C", "PATH=/bin:/usr/bin"}
	text, _ := cmd.Output()
	return string(text)
}

// psStartsAsked asks run about every pid that can be real (above 1, and at
// most limit when limit is not 0) and returns the start times it printed and
// the pids it asked about (seen).
func psStartsAsked(pids []int, run func(list []string) string, limit int) (map[int]string, map[int]bool) {
	out := map[int]string{}
	seen := map[int]bool{}
	var list []string
	for _, p := range pids {
		if p > 1 && (limit == 0 || p <= limit) && !seen[p] {
			seen[p] = true
			list = append(list, strconv.Itoa(p))
		}
	}
	if len(list) == 0 {
		return out, seen
	}
	parsePS(run(list), out)
	if len(out) == 0 && len(list) > 1 {
		for _, p := range list {
			parsePS(run([]string{p}), out)
		}
	}
	return out, seen
}

// psListArgs are ps's arguments for the columns of the listed pids. On macOS
// they include -x: the same answer, but a list of more than one pid without it
// costs ps about twenty times the CPU.
func psListArgs(columns string, list []string) []string {
	args := []string{"-o", columns, "-p", strings.Join(list, ",")}
	if runtime.GOOS == "darwin" {
		return append([]string{"-x"}, args...)
	}
	return args
}

func parsePS(text string, out map[int]string) {
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		if pid, err := strconv.Atoi(f[0]); err == nil {
			out[pid] = normalizeStart(strings.Join(f[1:], " "))
		}
	}
}

// FromTable is a ProcStartFunc that answers from a table read once.
func FromTable(table map[int]string) ProcStartFunc {
	return func(pid int) (string, error) {
		if s, ok := table[pid]; ok {
			return s, nil
		}
		return "", fmt.Errorf("process %d is not running", pid)
	}
}

// IsLive reports whether the card is of a process that is running now: a
// process with its pid exists and started at the time the card says. A reused
// pid has another start time, and a card left by kill -9 has no process.
func (c Card) IsLive(ps ProcStartFunc) bool { return SameProcess(c.PID, c.ProcStart, ps) }

// SameProcess reports whether pid is running and started at start.
func SameProcess(pid int, start string, ps ProcStartFunc) bool {
	if pid <= 1 || start == "" || ps == nil {
		return false
	}
	got, err := ps(pid)
	return err == nil && got != "" && got == normalizeStart(start)
}

// ErrNotSameProcess means the pid no longer belongs to the process Arbor
// recorded, so nothing was signalled.
var ErrNotSameProcess = errors.New("that process is not the one Arbor recorded (it has ended, or its process id was reused)")

// Terminate sends SIGTERM to pid after checking, right now, that it still
// started at start. SIGTERM is the polite stop: Claude Code ends cleanly, prints
// how to resume, removes its card and leaves the user's shell alone. Never
// SIGKILL, and never anything but the one process. signal is syscall.Kill
// except in tests.
func Terminate(pid int, start string, ps ProcStartFunc, signal func(pid int, sig syscall.Signal) error) error {
	if !SameProcess(pid, start, ps) {
		return ErrNotSameProcess
	}
	if signal == nil {
		signal = func(pid int, sig syscall.Signal) error { return syscall.Kill(pid, sig) }
	}
	return signal(pid, syscall.SIGTERM)
}
