package setupscan

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestASessionUnderARelativeCLAUDECONFIGDIRIsNotOfferedAsAMove(t *testing.T) {
	mw := newMoveWorld(t)
	elsewhere := filepath.Join(filepath.Dir(mw.home), "claude-config")
	if err := os.Rename(mw.claude, elsewhere); err != nil {
		t.Fatal(err)
	}
	sys := mw.sysNow()
	t.Chdir(filepath.Dir(elsewhere))
	sys.ClaudeDir = "claude-config"
	s, ok := sessionOf(Scan(sys), 100)
	if !ok || s.Action != CannotMove || Tickable(s) || !strings.Contains(s.Why, "not an absolute path") || !strings.Contains(s.Why, "claude --resume "+conv) {
		t.Fatalf("session = %+v", s)
	}
	s.Action, s.Why = MoveWhenQuit, ""
	res, err := ApplyChoice(workspace.Open(mw.arbor), sys, Choice{Move: []Session{s}})
	if err != nil || len(res.Moving) != 0 || len(res.SessionFailed) != 1 || len(mw.moves()) != 0 {
		t.Errorf("ApplyChoice: %+v %v, moves %+v", res, err, mw.moves())
	}
}
