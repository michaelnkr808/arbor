package setupscan

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestASessionWhoseClaudeFilesAreUnderCLAUDECONFIGDIRCanBeMoved(t *testing.T) {
	mw := newMoveWorld(t)
	elsewhere := filepath.Join(filepath.Dir(mw.home), "claude-config")
	if err := os.Rename(mw.claude, elsewhere); err != nil {
		t.Fatal(err)
	}
	sys := mw.sysNow()
	sys.ClaudeDir = elsewhere
	s, ok := sessionOf(Scan(sys), 100)
	if !ok || s.Action != MoveWhenQuit || s.Why != "" || !Tickable(s) {
		t.Fatalf("session = %+v, want a move when it is quit", s)
	}
	res, err := ApplyChoice(workspace.Open(mw.arbor), sys, Choice{Move: []Session{s}})
	if err != nil || len(res.Moving) != 1 || len(res.SessionFailed) != 0 {
		t.Fatalf("ApplyChoice: %+v %v", res, err)
	}
	if len(mw.moves()) != 1 {
		t.Errorf("moves written: %+v", mw.moves())
	}
}
