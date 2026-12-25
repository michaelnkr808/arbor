package agentsview

import (
	"slices"
	"strings"
	"testing"
)

func TestAPromptThatStartsWithADashIsReadAsAPromptAndNeverQuoted(t *testing.T) {
	r, _ := resumeRig(t)
	const front = "---\nname: Acme merger notes\n---\nYou are --terse and -x"
	for name, c := range map[string]struct {
		argv, lost []string
		model      string
	}{
		"a prompt with frontmatter":         {[]string{"--append-system-prompt", front, "--model", "opus"}, []string{"--append-system-prompt"}, "opus"},
		"one line of dashes":                {[]string{"--system-prompt", "--- Acme merger", "--model", "opus"}, []string{"--system-prompt"}, "opus"},
		"a prompt shaped like a flag":       {[]string{"--append-system-prompt", "--acme-merger", "--model", "opus"}, []string{"--append-system-prompt"}, "opus"},
		"given with =":                      {[]string{"--append-system-prompt=" + front, "--model", "opus"}, []string{"--append-system-prompt"}, "opus"},
		"a name that starts with a dash":    {[]string{"--name", "--- Acme merger", "--model", "opus"}, []string{"--name"}, "opus"},
		"a list of agents":                  {[]string{"--agents", "--acme-merger", "--model", "opus"}, []string{"--agents"}, "opus"},
		"a model that is no model":          {[]string{"--model", "--- Acme merger"}, []string{"--model"}, ""},
		"a mode that is no mode":            {[]string{"--permission-mode", "Acme merger", "--model", "opus"}, []string{"--permission-mode"}, "opus"},
		"a short flag with its value on it": {[]string{"-n--Acme merger", "--model", "opus"}, []string{"--name"}, "opus"},
		"a flag Arbor does not know":        {[]string{"--new-thing", front, "--model", "opus"}, nil, ""},
		"no flag at all":                    {[]string{"--- Acme merger", "--model", "opus"}, nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			r.s.agents.launchArgv = func(int) ([]string, error) { return append([]string{"claude"}, c.argv...), nil }
			l, why := r.s.LaunchOf(4242, "")
			if why == "" || l.Model != c.model || !slices.Equal(l.Lost, c.lost) || len(l.Flags) != 0 {
				t.Errorf("%+v, reason %q", l, why)
			}
			if said := why + strings.Join(l.Lost, " "); strings.Contains(strings.ToLower(said), "acme") || strings.Contains(said, "---") {
				t.Errorf("it quotes the command line: %q", said)
			}
		})
	}
}
