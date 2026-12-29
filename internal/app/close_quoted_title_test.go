package app

import (
	"strconv"
	"strings"
	"testing"
)

func TestARemedyIsNotReadOutOfASessionsTitle(t *testing.T) {
	for _, title := range []string{"Fix: clear the cache", "Notes; send it (open the door). Try again soon", "Say \"stop\": clear it", "Half (open the", "Run :close; then look"} {
		named := strconv.Quote(title)
		for program, c := range map[string]struct{ why, todo string }{
			"OpenCode": {"Arbor can't tell which OpenCode session is this agent's: its screen shows a session called " + named + ", and OpenCode has more than one of that name (rename one in OpenCode's session list, then try again), so it will not guess one",
				"rename one in OpenCode's session list, then :close demo-model"},
			"Grok Build": {"Arbor can't tell which Grok Build session is this agent's: Grok Build has 2 sessions open in it, and more than one of them is called " + named + " (end Grok Build there with /exit, which prints the id to go on with), so it will not guess one",
				"end Grok Build there with /exit, which prints the id to go on with, then :close demo-model"},
		} {
			l := closeLeftOf("demo-model", c.why, false)
			if before, _, _ := strings.Cut(c.why, named); l.why != before+named+map[string]string{"OpenCode": ", and OpenCode has more than one of that name"}[program] {
				t.Errorf("%s, %s: the reason is %q", program, named, l.why)
			}
			for _, width := range []int{40, 80} {
				s := &closeSaid{project: "demo-lab", left: []closeLeft{l}}
				s.leftOut = closeLeftHome(s.project, s.left)
				home := strings.ReplaceAll(strings.Join(s.leftPage.home("Not closed", s.project, s.leftOut, s.left, width), " "), "- ", "-")
				if !strings.HasSuffix(home, "What to do: "+c.todo) {
					t.Errorf("%s, %s, %d columns: Home says %q", program, named, width, home)
				}
			}
		}
	}
}
