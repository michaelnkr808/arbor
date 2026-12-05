package agentsview

import (
	"reflect"
	"testing"
)

// The status line Claude Code runs under an agent can be Arbor's own program:
// it is no background command (it would refuse :close and :restart for
// nothing). Anything else, and a failed read, is as before.
func TestBackgroundCommandsLeaveOutArborsOwnProgram(t *testing.T) {
	s, _, _, _ := newState(t)
	was, wasOwn := backgroundCommandsOf, ownProgram
	t.Cleanup(func() { backgroundCommandsOf, ownProgram = was, wasOwn })
	ownProgram = "arbor-new"
	backgroundCommandsOf = func(int) ([]string, error) { return []string{"arbor-new", "npm", "arbor"}, nil }
	names, why := s.BackgroundCommands(42)
	if why != "" || !reflect.DeepEqual(names, []string{"npm", "arbor"}) {
		t.Errorf("names %v why %q, want npm and arbor (only the running program's own name is left out)", names, why)
	}
	backgroundCommandsOf = func(int) ([]string, error) { return []string{"arbor-new"}, nil }
	if names, why := s.BackgroundCommands(42); why != "" || len(names) != 0 {
		t.Errorf("only the status line runs: names %v why %q", names, why)
	}
}
