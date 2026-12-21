package agentops

import (
	"strings"
	"testing"
)

func TestRestartSaysWhyAMuseCodeAgentIsNotIdle(t *testing.T) {
	r := newFoldRig(t, true)
	museChild(r)
	r.child.ResumeID = museSession
	for _, c := range []struct{ state, notIdle, want string }{
		{"", "not idle: a message is being written in its box", "not idle: a message is being written in its box"},
		{"", "", "not idle as far as Arbor can tell: it has not read its screen as idle yet"},
	} {
		row := museRestartRow(r)
		row.State, row.NotIdle = c.state, c.notIdle
		run := r.st.planRestart([]RestartRow{row})
		if len(run.Items) != 0 || len(run.Skipped) != 1 || run.Skipped[0].Why != c.want || strings.Contains(run.Skipped[0].Why, "()") {
			t.Errorf("%q %q: items %v skipped %+v", c.state, c.notIdle, run.Items, run.Skipped)
		}
	}
}
