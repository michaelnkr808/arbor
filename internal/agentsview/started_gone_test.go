package agentsview

import (
	"errors"
	"os"
	"testing"
)

func TestTheGoneCheckAfterAStartAsksWhatTheIdentifierAsks(t *testing.T) {
	was := standInPS
	SetStandInPS(nil)
	t.Cleanup(func() { SetStandInPS(was) })
	m := &State{}
	m.SetOutsideOps(t.TempDir(), nil, nil)
	gone := m.StartedGone()
	if gone == nil || gone(os.Getpid()) {
		t.Fatal("with the real ps the check does not ask the real process table")
	}
	standIn := func(int) (string, error) { return "", errors.New("not running") }
	m.SetOutsideOps(t.TempDir(), standIn, nil)
	if m.StartedGone() != nil {
		t.Error("a stand-in ps of the State's own: the check still asks the real process table")
	}
	m.SetOutsideOps(t.TempDir(), nil, nil)
	SetStandInPS(standIn)
	if m.StartedGone() != nil {
		t.Error("a package stand-in ps: the check still asks the real process table")
	}
}
