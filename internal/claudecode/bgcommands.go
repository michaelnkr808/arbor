package claudecode

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// This file finds the background commands of a running Claude process.
//
// The idea in plain words: every shell command Claude runs is a direct child
// of the Claude process and leads a process group of its own. Claude's helpers
// (MCP servers and the like) are children too, but they share Claude's group.
// An idle agent runs no foreground command, so a child in its own group is a
// command left running in the background (a dev server, a long build). It
// would die with the agent, so :restart must leave that agent alone.

// psTable is the real "ps" call, kept swappable so tests need no processes.
// It prints one line per process: pid, parent pid, group id, command.
var psTable = func() (string, error) {
	cmd := exec.Command("ps", "-A", "-o", "pid=,ppid=,pgid=,args=")
	cmd.Env = []string{"LC_ALL=C", "PATH=/bin:/usr/bin"}
	out, err := cmd.Output()
	return string(out), err
}

// BackgroundCommands lists the short names of the commands running in the
// background under the Claude process pid. An error means Arbor can't tell
// (ps failed, or pid is not in the table); the caller must treat that as
// "maybe some".
func BackgroundCommands(pid int) ([]string, error) {
	if pid <= 1 {
		return nil, errors.New("no process id")
	}
	text, err := psTable()
	if err != nil {
		return nil, fmt.Errorf("ps failed: %w", err) // a partial table could miss a command
	}
	return backgroundCommandsIn(text, pid)
}

type psProc struct {
	pid, ppid, pgid int
	command         string
}

// parsePSTable reads the lines of "ps -A -o pid=,ppid=,pgid=,args=". A line
// that does not parse is skipped.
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
		out = append(out, psProc{nums[0], nums[1], nums[2], rest})
	}
	return out
}

// backgroundCommandsIn is BackgroundCommands over a ps table given as text: the
// direct children of pid whose group differs from pid's own, each named after
// its own first child's command when it has one (the shell wrapper's child is
// the real command), else after its own.
func backgroundCommandsIn(text string, pid int) ([]string, error) {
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
	var names []string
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
		names = append(names, commandName(command))
	}
	return names, nil
}

// commandName is the base name of the first word of a command line.
func commandName(command string) string {
	f := strings.Fields(command)
	if len(f) == 0 {
		return "a command"
	}
	return filepath.Base(f[0])
}
