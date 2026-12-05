package main

import (
	"reflect"
	"strings"
	"testing"
)

// After a restart tmux-resurrect brings Arbor's own sessions back as bare
// shells without Arbor's mark. Plain arbor takes such
// a session back when it is provably that empty shell, instead of moving aside
// to arbor-desk, or refusing when both names came back.

// leftoverLine is the leftover check's list-panes line for a bare zsh in dir.
func leftoverLine(dir string) string { return "0\t1\t1\t0\t%7\t700\tzsh\t" + dir + "\t\n" }

// shellProcs is the process table of a bare shell (pid 700) with nothing in it,
// plus children when busy.
func shellProcs(busy bool) func(int) (map[int]int, map[int]string, error) {
	return func(int) (map[int]int, map[int]string, error) {
		parents := map[int]int{700: 1}
		if busy {
			parents[701] = 700
		}
		return parents, map[int]string{700: "-zsh"}, nil
	}
}

func TestALeftoverArborShellIsTakenBack(t *testing.T) {
	dir := t.TempDir()
	sessions := map[string]fakeSession{"arbor": {panes: "0\tzsh\t\n", leftover: leftoverLine(dir)}}
	s := startIn(dir, nil, sessions)
	s.Procs = shellProcs(false)
	run, _, refuse := s.plan()
	if run == nil || refuse != "" {
		t.Fatalf("run %+v refuse %q", run, refuse)
	}
	respawn := []string{"respawn-pane", "-k", "-t", "%7", "-c", dir, "--"}
	respawn = append(respawn, s.arborCommand()...)
	if !reflect.DeepEqual(run.Steps[0], respawn) || run.Steps[1][3] != "@arbor-desk" || run.Steps[3][2] != "=arbor" {
		t.Errorf("steps = %q", run.Steps)
	}
	if !strings.Contains(run.Note, "empty shell") {
		t.Errorf("note = %q", run.Note)
	}
}

// A case: both arbor and arbor-desk came back unmarked. Today that
// refuses; a provably empty arbor-desk is taken instead.
func TestBothNamesBackAfterARestartNoLongerRefuse(t *testing.T) {
	dir := t.TempDir()
	sessions := map[string]fakeSession{
		"arbor":      {panes: "0\tvim\tvim x\n", leftover: "0\t1\t1\t0\t%2\t200\tvim\t" + dir + "\tvim x\n"},
		"arbor-desk": {panes: "0\tzsh\t\n", leftover: leftoverLine(dir)},
	}
	s := startIn(dir, nil, sessions)
	s.Procs = shellProcs(false)
	run, _, refuse := s.plan()
	if run == nil || refuse != "" || run.Steps[0][0] != "respawn-pane" || run.Steps[3][2] != "=arbor-desk" {
		t.Fatalf("run %+v refuse %q", run, refuse)
	}
}

// Anything that is not provably the empty shell is left alone, as before.
func TestASessionThatIsNotProvablyEmptyIsLeftAlone(t *testing.T) {
	dir := t.TempDir()
	for name, c := range map[string]struct {
		line string
		busy bool
		cwd  string
	}{
		"something runs in it": {leftoverLine(dir), true, dir},
		"someone attached":     {"1" + leftoverLine(dir)[1:], false, dir},
		"another folder":       {leftoverLine(t.TempDir()), false, dir},
		"two panes":            {leftoverLine(dir) + leftoverLine(dir), false, dir},
		"no folder known":      {leftoverLine(dir), false, ""},
	} {
		sessions := map[string]fakeSession{"arbor": {panes: "0\tzsh\t\n", leftover: c.line}}
		s := startIn(c.cwd, nil, sessions)
		s.Procs = shellProcs(c.busy)
		run, _, refuse := s.plan()
		if run == nil || refuse != "" || run.Steps[0][0] == "respawn-pane" || run.Steps[0][3] != "arbor-desk" {
			t.Errorf("%s: run %+v refuse %q", name, run, refuse)
		}
	}
}
