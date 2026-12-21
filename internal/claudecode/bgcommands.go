package claudecode

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// This file finds the background commands of a running Claude process.
//
// The idea in plain words: every shell command Claude runs is a direct child
// of the Claude process and leads a process group of its own. Claude's helpers
// (MCP servers and the like) are children too, but they share Claude's group.
// An idle agent runs no foreground command, so a child in its own group is a
// command left running in the background (a dev server, a long build). It
// would die with the agent, so :restart must leave that agent alone.
//
// Two kinds of such children are Claude Code's own and are not counted. Its
// git watcher (one per watched folder) runs for as long as Claude does, under
// a small sh wrapper that ends it when Claude's end of a pipe closes: it is
// recognised by that exact wrapper script followed by "sh", a program named
// git and the closing words "fsmonitor--daemon run" (ownGitWatcher). And
// Claude Code runs short look-ups of its own (gh pr view, say) for a second or
// so. A child alive for youngAge or longer counts at once; only when every
// child left is younger than that is the table read again a moment later, and
// only a child still there counts.

// psTable is the real "ps" call, kept swappable so tests need no processes.
// It prints one line per process: pid, parent pid, group id, time since it
// started, command.
var psTable = func() (string, error) {
	cmd := exec.Command("ps", "-A", "-o", "pid=,ppid=,pgid=,etime=,args=")
	cmd.Env = []string{"LC_ALL=C", "PATH=/bin:/usr/bin"}
	out, err := cmd.Output()
	return string(out), err
}

// SetProcessTable replaces the ps call BackgroundCommands reads (for another
// package's tests, which have no such processes) and returns the function that
// puts the real one back.
func SetProcessTable(f func() (string, error)) (restore func()) {
	old := psTable
	psTable = f
	return func() { psTable = old }
}

// secondLookAfter is how long BackgroundCommands waits before it looks again
// at the children it found (a var so tests need not wait).
var secondLookAfter = 1500 * time.Millisecond

// youngAge is the age below which a child may be one of Claude Code's own
// short look-ups.
const youngAge = 5 * time.Second

// BackgroundCommands lists the short names of the commands running in the
// background under the Claude process pid. An error means Arbor can't tell
// (ps failed, or pid is not in the table); the caller must treat that as
// "maybe some". Claude Code's own git watcher is not counted. Claude Code
// runs short look-ups of its own (gh pr view, say) that are gone a moment
// later, so a young child (alive less than youngAge) is not trusted at once.
// When the first reading has a child that is not young (an age that can't be
// read counts as not young), the answer is those children, at once, with no
// second reading. Only when every child it found is young is the table read
// once more after secondLookAfter, and then the children (by pid) present in
// both readings are counted. An empty first reading answers at once.
func BackgroundCommands(pid int) ([]string, error) {
	return BackgroundCommandsWithout(pid, nil)
}

// BackgroundCommandsWithout is BackgroundCommands for an agent program whose
// own long-lived helpers are children in groups of their own too (Codex
// starts each of the person's MCP servers so): a child whose own command
// line own says is one of them is not counted, as the git watcher is not.
// A nil own leaves out nothing more.
func BackgroundCommandsWithout(pid int, own func(command string) bool) ([]string, error) {
	return namesOf(lookTwiceBy(pid, own, nil, false))
}

// BackgroundCommandsServed is BackgroundCommands for an agent program that
// runs its tools through helpers of its own, each started in a group of its
// own (OpenCode's "opencode serve --stdio", and under it the daemon its shell
// commands run in): a child that helper says, given its parent's command line
// and its own, is such a helper is not counted, and its own children in
// groups other than its own are read in its place, the same way again. A nil
// helper leaves out nothing more.
func BackgroundCommandsServed(pid int, helper func(parent, command string) bool) ([]string, error) {
	return namesOf(lookTwiceBy(pid, nil, helper, false))
}

func BackgroundCommandsHosted(pid int, helper func(parent, command string) bool) ([]string, error) {
	return namesOf(lookTwiceBy(pid, nil, helper, true))
}

func namesOf(look bgLook, err error) ([]string, error) {
	if err != nil {
		return nil, err
	}
	var names []string
	for _, c := range look.counted() {
		names = append(names, c.name)
	}
	return names, nil
}

// bgLook is what BackgroundCommands saw: the children of the first reading
// and, when it read again (every child was young), the pids of the second's.
type bgLook struct {
	first        []bgChild
	readAgain    bool
	inSecondRead map[int]bool
}

// counted is the children of the first reading that are background commands:
// not Claude Code's own watcher, and either not young or, after a second
// reading, still there in it.
func (l bgLook) counted() []bgChild {
	var out []bgChild
	for _, c := range l.first {
		switch {
		case c.watcher:
		case l.readAgain && l.inSecondRead[c.pid]:
			out = append(out, c)
		case !l.readAgain && !c.young():
			out = append(out, c)
		}
	}
	return out
}

// candidates is the children of the first reading other than the watcher.
func (l bgLook) candidates() []bgChild {
	var out []bgChild
	for _, c := range l.first {
		if !c.watcher {
			out = append(out, c)
		}
	}
	return out
}

// ProcessCommand is the command line of process pid as ps prints it (its
// arguments joined by spaces).
func ProcessCommand(pid int) (string, error) {
	text, err := psTable()
	if err != nil {
		return "", fmt.Errorf("ps failed: %w", err)
	}
	for _, p := range parsePSTable(text) {
		if p.pid == pid {
			return p.command, nil
		}
	}
	return "", fmt.Errorf("process %d is not running", pid)
}

func lookTwice(pid int) (bgLook, error) { return lookTwiceBy(pid, nil, nil, false) }

func lookTwiceBy(pid int, own func(command string) bool, helper func(parent, command string) bool, hosted bool) (bgLook, error) {
	if pid <= 1 {
		return bgLook{}, errors.New("no process id")
	}
	first, err := readChildrenBy(pid, own, helper, hosted)
	if err != nil {
		return bgLook{}, err
	}
	look := bgLook{first: first}
	if len(look.candidates()) == 0 || len(look.counted()) > 0 {
		return look, nil
	}
	time.Sleep(secondLookAfter)
	second, err := readChildrenBy(pid, own, helper, hosted)
	if err != nil {
		return bgLook{}, err
	}
	look.readAgain, look.inSecondRead = true, map[int]bool{}
	for _, c := range second {
		if !c.watcher {
			look.inSecondRead[c.pid] = true
		}
	}
	return look, nil
}

func readChildrenBy(pid int, own func(command string) bool, helper func(parent, command string) bool, hosted bool) ([]bgChild, error) {
	text, err := psTable()
	if err != nil {
		return nil, fmt.Errorf("ps failed: %w", err) // a partial table could miss a command
	}
	kids, err := ownGroupChildrenIn(text, pid)
	if err != nil {
		return nil, err
	}
	for i := range kids {
		if own != nil && !kids[i].watcher && own(kids[i].command) {
			kids[i].watcher = true
		}
	}
	if helper == nil {
		return kids, nil
	}
	parent := commandOf(text, pid)
	return helpedChildren(text, parent, kids, helper, hosted, 0)
}

const maxHelperDepth = 4

func helpedChildren(text, parent string, kids []bgChild, helper func(parent, command string) bool, hosted bool, depth int) ([]bgChild, error) {
	var extra []bgChild
	for i := range kids {
		if kids[i].watcher || depth >= maxHelperDepth || !helper(parent, kids[i].command) {
			continue
		}
		kids[i].watcher = true
		under, err := ownGroupChildrenIn(text, kids[i].pid)
		if hosted && err == nil {
			under, err = groupChildrenUnder(text, kids[i].pid)
		}
		if err != nil {
			return nil, err
		}
		under, err = helpedChildren(text, kids[i].command, under, helper, hosted, depth+1)
		if err != nil {
			return nil, err
		}
		extra = append(extra, under...)
	}
	return append(kids, extra...), nil
}

func commandOf(text string, pid int) string {
	for _, p := range parsePSTable(text) {
		if p.pid == pid {
			return p.command
		}
	}
	return ""
}

type psProc struct {
	pid, ppid, pgid int
	age             time.Duration
	command         string
}

// parsePSTable reads the lines of "ps -A -o pid=,ppid=,pgid=,etime=,args=". A
// line that does not parse is skipped. The fourth word is the age when it is
// made of digits, colons and dashes only; an age that does not parse as
// [[dd-]hh:]mm:ss, or a line without one, has age -1 (not known).
func parsePSTable(text string) []psProc {
	var out []psProc
	for _, line := range strings.Split(text, "\n") {
		rest := strings.TrimSpace(line)
		var nums [3]int
		ok := true
		for i := range nums {
			end := strings.IndexAny(rest, " \t")
			if end < 0 {
				ok = false
				break
			}
			n, err := strconv.Atoi(rest[:end])
			if err != nil {
				ok = false
				break
			}
			nums[i] = n
			rest = strings.TrimSpace(rest[end:])
		}
		if !ok {
			continue
		}
		age := time.Duration(-1)
		if end := strings.IndexAny(rest, " \t"); end > 0 && strings.Trim(rest[:end], "0123456789:-") == "" {
			age = parseElapsed(rest[:end])
			rest = strings.TrimSpace(rest[end:])
		}
		out = append(out, psProc{nums[0], nums[1], nums[2], age, rest})
	}
	return out
}

// parseElapsed reads ps's etime, [[dd-]hh:]mm:ss, strictly: -1 when it is
// not exactly that shape.
func parseElapsed(s string) time.Duration {
	days := 0
	if d, rest, ok := strings.Cut(s, "-"); ok {
		n, err := strconv.Atoi(d)
		if err != nil || n < 0 || d == "" || strings.Trim(d, "0123456789") != "" {
			return -1
		}
		days, s = n, rest
	}
	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 3 || (days > 0 && len(parts) != 3) {
		return -1
	}
	nums := make([]int, len(parts))
	for i, p := range parts {
		if len(p) == 0 || len(p) > 2 || strings.Trim(p, "0123456789") != "" {
			return -1
		}
		nums[i], _ = strconv.Atoi(p)
		if i > 0 && nums[i] > 59 {
			return -1
		}
	}
	if len(nums) == 2 {
		nums = append([]int{0}, nums...)
	}
	if nums[0] > 23 && days > 0 {
		return -1
	}
	return time.Duration(days)*24*time.Hour + time.Duration(nums[0])*time.Hour + time.Duration(nums[1])*time.Minute + time.Duration(nums[2])*time.Second
}

// bgChild is a direct child of the Claude process in a group of its own:
// its pid, its short name, its age (-1 when not known), and whether it is
// the program's own helper (watcher): Claude Code's git watcher, or one that
// BackgroundCommandsWithout's own says is the program's.
type bgChild struct {
	pid     int
	name    string
	command string
	age     time.Duration
	watcher bool
}

// young reports whether the child has been alive less than youngAge; a child
// whose age is not known is not young.
func (c bgChild) young() bool { return c.age >= 0 && c.age < youngAge }

// backgroundCommandsIn is one reading of BackgroundCommands over a ps table
// given as text: the direct children of pid whose group differs from pid's
// own, Claude Code's own git watcher left out.
func backgroundCommandsIn(text string, pid int) ([]string, error) {
	kids, err := ownGroupChildrenIn(text, pid)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, c := range kids {
		if !c.watcher {
			names = append(names, c.name)
		}
	}
	return names, nil
}

// ownGroupChildrenIn lists the direct children of pid whose group differs from
// pid's own, each named after its own first child's command when it has one
// (the shell wrapper's child is the real command), else after its own.
func ownGroupChildrenIn(text string, pid int) ([]bgChild, error) {
	procs := parsePSTable(text)
	selfPgid, found := 0, false
	for _, p := range procs {
		if p.pid == pid {
			selfPgid, found = p.pgid, true
			break
		}
	}
	if !found {
		return nil, fmt.Errorf("process %d is not in the process table", pid)
	}
	sort.Slice(procs, func(i, j int) bool { return procs[i].pid < procs[j].pid })
	var kids []bgChild
	for _, c := range procs {
		if c.ppid != pid || c.pgid == selfPgid || c.pid == pid {
			continue
		}
		command := c.command
		for _, g := range procs {
			if g.ppid == c.pid {
				command = g.command
				break
			}
		}
		kids = append(kids, bgChild{pid: c.pid, name: commandName(command), command: c.command, age: c.age, watcher: ownGitWatcher(c.command)})
	}
	return kids, nil
}

// gitWatcherWrapper is the start of the command line of the sh wrapper Claude
// Code runs its git watcher under, as ps prints it: the script ends the
// watcher when Claude's end of the pipe on its standard input closes.
const gitWatcherWrapper = `/bin/sh -c exec 3<&0; "$@" & watcher=$!; (read -r _ <&3; kill 0) & stopper=$!; wait $watcher; kill $stopper sh `

// ownGitWatcher reports whether a command line is Claude Code's own git
// watcher: exactly gitWatcherWrapper, then a program whose base name is git,
// with "fsmonitor--daemon run" as its last two words.
func ownGitWatcher(command string) bool {
	rest, ok := strings.CutPrefix(command, gitWatcherWrapper)
	if !ok {
		return false
	}
	f := strings.Fields(rest)
	n := len(f)
	return n >= 3 && filepath.Base(f[0]) == "git" && f[n-2] == "fsmonitor--daemon" && f[n-1] == "run"
}

// commandName is the base name of the first word of a command line.
func commandName(command string) string {
	f := strings.Fields(command)
	if len(f) == 0 {
		return "a command"
	}
	return filepath.Base(f[0])
}

func groupChildrenUnder(text string, pid int) ([]bgChild, error) {
	procs := parsePSTable(text)
	pgid := -1
	for _, p := range procs {
		if p.pid == pid {
			pgid = p.pgid
		}
	}
	if pgid < 0 {
		return nil, fmt.Errorf("process %d is not in the process table", pid)
	}
	group, queue := []int{pid}, []int{pid}
	seen := map[int]bool{pid: true}
	for len(queue) > 0 {
		parent := queue[0]
		queue = queue[1:]
		for _, p := range procs {
			if p.ppid == parent && p.pgid == pgid && !seen[p.pid] {
				seen[p.pid] = true
				group = append(group, p.pid)
				queue = append(queue, p.pid)
			}
		}
	}
	var out []bgChild
	for _, g := range group {
		kids, err := ownGroupChildrenIn(text, g)
		if err != nil {
			return nil, err
		}
		out = append(out, kids...)
	}
	return out, nil
}
