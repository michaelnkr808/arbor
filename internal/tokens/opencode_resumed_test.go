package tokens

import (
	"strings"
	"testing"
	"time"
)

func ses(letter string) string { return "ses_" + strings.Repeat(letter, 26) }

func TestAResumedOpenCodeSessionIsReadWhateverItsAge(t *testing.T) {
	since := time.UnixMilli(fixtureStart)
	for _, c := range []struct {
		why   string
		agent OpenCodeAgent
		model string
		asked bool
	}{
		{"resumed, nothing said since", OpenCodeAgent{Dir: "/work/kept", Since: since, Session: ses("A")}, "a", true},
		{"a session of another agent, with none known", OpenCodeAgent{Dir: "/work/plain", Since: since, Taken: []string{ses("L"), ses("M")}}, "", false},
		{"resumed, not known which", OpenCodeAgent{Dir: "/work/kept", Since: since}, "", false},
		{"the pane doesn't say, someone wrote in another since", OpenCodeAgent{Dir: "/work/new", Since: since, Session: ses("C")}, "c", true},
		{"the pane shows its own", OpenCodeAgent{Dir: "/work/new", Since: since, Session: ses("C"), Title: "OC | Fix the login page"}, "c", true},
		{"moved with /new", OpenCodeAgent{Dir: "/work/new", Since: since, Session: ses("C"), Title: "OC | Add the missing tests"}, "d", false},
		{"moved, beside another agent", OpenCodeAgent{Dir: "/work/new", Since: since, Session: ses("C"), Shared: true, Title: "OC | Add the missing tests"}, "d", false},
		{"moved to a new one with no answer yet", OpenCodeAgent{Dir: "/work/new", Since: since, Session: ses("C"), Title: "OC | Only asked"}, "", false},
		{"a bare /new", OpenCodeAgent{Dir: "/work/new", Since: since, Session: ses("C"), Title: "OpenCode"}, "c", false},
		{"in its own subagent's view", OpenCodeAgent{Dir: "/work/new", Since: since, Session: ses("C"), Title: "OC | Look around (@explore subagent)"}, "c", true},
		{"another program's title", OpenCodeAgent{Dir: "/work/new", Since: since, Session: ses("C"), Title: "zsh"}, "c", true},
		{"the one it shows is another agent's", OpenCodeAgent{Dir: "/work/new", Since: since, Session: ses("C"), Taken: []string{ses("D")}, Title: "OC | Add the missing tests"}, "c", true},
		{"moved to an older one with /sessions, its long title cut", OpenCodeAgent{Dir: "/work/older", Since: since, Session: ses("E"), Title: "OC | Rework the settings page so that ever…"}, "f", false},
		{"the pane doesn't say, an older one was written in since", OpenCodeAgent{Dir: "/work/older", Since: since, Session: ses("E")}, "e", true},
		{"two sessions have the title it shows", OpenCodeAgent{Dir: "/work/twins", Since: since, Session: ses("G"), Title: "OC | Said twice"}, "g", true},
		{"no session known, the pane shows one", OpenCodeAgent{Dir: "/work/new", Since: since, Shared: true, Title: "OC | Fix the login page"}, "c", true},
		{"no session known, another newer in the folder", OpenCodeAgent{Dir: "/work/plain", Since: since, Title: "OpenCode"}, "l", true},
		{"beside another, its own not begun", OpenCodeAgent{Dir: "/work/new", Since: since, Session: ses("Z"), Shared: true}, "", false},
		{"its own not begun, another newer in the folder", OpenCodeAgent{Dir: "/work/new", Since: since, Session: ses("Z")}, "", false},
		{"after :close, its new one not begun", OpenCodeAgent{Dir: "/work/kept", Since: since, Session: ses("Z")}, "", false},
		{"archived", OpenCodeAgent{Dir: "/work/gone", Since: since, Session: ses("J")}, "", false},
		{"its folder is written another way", OpenCodeAgent{Dir: "/elsewhere", Since: since, Session: ses("A")}, "a", true},
	} {
		fig, ok := ReadOpenCode("testdata/opencode_resumed.db", []OpenCodeAgent{c.agent})[0]
		want := ""
		if c.model != "" {
			want = "opencode/model-" + c.model
		}
		if ok != (want != "") || fig.Model != want || fig.Asked != c.asked {
			t.Errorf("%s: model %q asked %v found %v, want %q asked %v", c.why, fig.Model, fig.Asked, ok, want, c.asked)
		}
	}
}

func TestTwoResumedOpenCodeAgentsKeepTheirOwnFigures(t *testing.T) {
	since := time.UnixMilli(fixtureStart)
	figs := ReadOpenCode("testdata/opencode_resumed.db", []OpenCodeAgent{
		{Dir: "/work/kept", Since: since, Session: ses("A"), Shared: true, Taken: []string{ses("B")}},
		{Dir: "/work/kept", Since: since, Session: ses("B"), Shared: true, Taken: []string{ses("A")}},
	})
	if len(figs) != 2 || figs[0].Tokens != 1000 || !figs[0].Asked || figs[1].Tokens != 2000 || figs[1].Asked {
		t.Errorf("figures %+v", figs)
	}
}
