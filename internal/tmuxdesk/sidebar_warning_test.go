package tmuxdesk

import (
	"errors"
	"testing"
)

// A real failure is never hidden by a layout warning that came before it.
func TestFirstProblemLetsARealFailureWin(t *testing.T) {
	warn := &LayoutError{Err: errors.New("layout")}
	real := errors.New("tmux said no")
	cases := []struct {
		name        string
		first, next error
		want        error
	}{
		{"nothing then nothing", nil, nil, nil},
		{"warning then nothing", warn, nil, warn},
		{"nothing then warning", nil, warn, warn},
		{"warning then real failure", warn, real, real},
		{"real failure then warning", real, warn, real},
		{"real failure then real failure keeps the first", real, errors.New("another"), real},
	}
	for _, c := range cases {
		if got := firstProblem(c.first, c.next); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

// Showing something in place of a pane whose layout could not be restored
// still shows it; the warning comes back next to the outcome.
func TestSwitchCarriesTheOldPanesLayoutWarning(t *testing.T) {
	t.Run("agent in place of agent", func(t *testing.T) {
		sc := newScene(t)
		showThenLoseStandIn(t, sc)
		sc.srv.refuse("select-layout")
		out, err := sc.toggle(sc.claudeTarget(), ProgramClaude)
		var le *LayoutError
		if !errors.As(err, &le) || out != Switched {
			t.Fatalf("outcome %v, err %v; want Switched with a LayoutError", out, err)
		}
		if sc.sb.ShownPane() != sc.claude {
			t.Errorf("shown pane = %q, want the new agent %q", sc.sb.ShownPane(), sc.claude)
		}
	})
}
