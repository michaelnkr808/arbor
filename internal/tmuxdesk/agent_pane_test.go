package tmuxdesk

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestAgentPanePicksThePaneOfTheAgent(t *testing.T) {
	shell := "ag\t%2\t20\t1\t\tzsh\t"
	for _, k := range programs.All() {
		for name, c := range map[string]struct {
			lines    []string
			recorded KnownPane
			want     string
		}{
			"started by Arbor":         {[]string{"ag\t%1\t10\t0\t\tnode\t\"env -u KEY " + k.Program + "\"", shell}, KnownPane{}, "%1"},
			"started by hand":          {[]string{"ag\t%1\t10\t0\t\t" + k.Process() + "\t", shell}, KnownPane{}, "%1"},
			"known only by its record": {[]string{"ag\t%1\t10\t0\t\tzsh\t", shell}, KnownPane{ID: "%1", PID: 10}, "%1"},
			"a record of an older run": {[]string{"ag\t%1\t11\t0\t\tzsh\t", shell}, KnownPane{ID: "%1", PID: 10}, ""},
			"two, one of them on record": {[]string{"ag\t%1\t10\t0\t\t" + k.Process() + "\t", "ag\t%2\t20\t1\t\t" + k.Process() + "\t"},
				KnownPane{ID: "%1", PID: 10}, "%1"},
			"beside a Claude Code named by its version": {[]string{"ag\t%1\t10\t0\t\t" + k.Process() + "\t", "ag\t%2\t20\t1\t\t2.1.337\t"}, KnownPane{}, "%1"},
			"another agent's session":                   {[]string{"other\t%1\t10\t1\t\t" + k.Process() + "\t", shell}, KnownPane{}, ""},
			"its process ended":                         {[]string{"ag\t%1\t\t0\t\t\t" + k.Program, shell}, KnownPane{}, ""},
		} {
			got, ok := AgentPane(strings.Join(c.lines, "\n"), "ag", k.Program, c.recorded)
			if got.ID != c.want || ok != (c.want != "") {
				t.Errorf("%s, %s: %+v %v, want %q", k.Name, name, got, ok, c.want)
			}
		}
	}
	got, ok := AgentPane("ag\t%1\t10\t0\t\t2.1.337\t\n"+shell, "ag", ProgramClaude, KnownPane{})
	if !ok || got.ID != "%1" {
		t.Errorf("a Claude Code named by its version: %+v %v", got, ok)
	}
}
