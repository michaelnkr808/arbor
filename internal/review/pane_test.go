package review

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// TestPaneKeyLine checks the key line under the review pane for each state;
// the text was captured before the keys became structured pairs.
func TestPaneKeyLine(t *testing.T) {
	h := newHost()
	cases := []struct {
		name string
		set  func(rv *State)
		want string
	}{
		{"done", func(rv *State) { rv.Phase = Shown; rv.Findings = "ok" }, "j/k scroll   p post to PR   e editor   Esc close"},
		{"running", func(rv *State) { rv.Phase = Running }, "x cancels"},
		{"problem", func(rv *State) { rv.Phase = Shown; rv.Problem = "boom" }, "Esc close"},
	}
	for _, c := range cases {
		rv := &State{}
		c.set(rv)
		lines := strings.Split(rv.Pane(h, 60, 10), "\n")
		got := strings.TrimSpace(ansi.Strip(lines[len(lines)-1]))
		t.Logf("%s => %q", c.name, got)
		if got != c.want {
			t.Errorf("%s: key line %q, want %q", c.name, got, c.want)
		}
	}
}
