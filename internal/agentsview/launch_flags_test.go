package agentsview

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// Regression: :close on an agent started by hand in tmux as
//
//	CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0 claude --chrome --name my-agent \
//	  --settings '{"env":{"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE":"0"}}'
//
// said "it was started with --chrome, which Arbor can't pass on": ParseLaunch
// knew only a short list of flags, and it dropped --settings, so even a passed
// --chrome would have come back with Code Mode on. Now a flag the c picker's
// extra flags accept is carried over as one, and the env block of --settings
// as environment settings.

// handStartedArgv is the process's argument list as ps shows it.
var handStartedArgv = []string{"/Users/me/.local/bin/claude", "--chrome", "--name", "my-agent",
	"--settings", `{"env":{"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE":"0"}}`}

func TestAHandStartedAgentKeepsChromeAndCodeModeOff(t *testing.T) {
	l, why := ParseLaunch(handStartedArgv)
	if why != "" {
		t.Fatalf("refused: %q", why)
	}
	want := []string{"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0", "--chrome"}
	if !slices.Equal(l.Flags, want) || !slices.Equal(l.Args, []string{"--name", "my-agent"}) {
		t.Fatalf("launch = %+v, want flags %q", l, want)
	}
	// :restart (and :close, which starts it the same way) gives them again as
	// its extra flags, the way the c picker would.
	r, calls := resumeRig(t)
	r.s.agents.launchArgv = func(int) ([]string, error) { return slices.Clone(handStartedArgv), nil }
	got, why := r.s.LaunchOf(4242, "")
	if why != "" {
		t.Fatalf("LaunchOf refused: %q", why)
	}
	if _, err := r.s.ResumeKeeping(context.Background(), "sess-1", r.alpha.Path, "my-agent", got); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[0]; !slices.Equal(o.ExtraFlags, want) || o.Resume != "sess-1" {
		t.Errorf("start again: extra flags %q resume %q, want %q", o.ExtraFlags, o.Resume, want)
	}
}

func TestParseLaunchCarriesFlagsByTheExtraFlagsTable(t *testing.T) {
	for name, c := range map[string]struct {
		argv []string
		want []string
	}{
		"a flag with no value":   {[]string{"claude", "--chrome", "--verbose"}, []string{"--chrome"}},
		"--flag=value":           {[]string{"claude", "--frobnicate=1"}, []string{"--frobnicate=1"}},
		"a known flag's value":   {[]string{"claude", "--mcp-config", "a.json", "b.json", "--chrome"}, []string{"--mcp-config", "a.json", "b.json", "--chrome"}},
		"an optional value":      {[]string{"claude", "--debug", "api", "--resume", "x"}, []string{"--debug", "api"}},
		"no optional value":      {[]string{"claude", "--debug", "--chrome"}, []string{"--debug", "--chrome"}},
		"a status line dropped":  {[]string{"claude", "--settings", `{"statusLine":{"type":"command","command":"x"}}`, "--chrome"}, []string{"--chrome"}},
		"settings env, sorted":   {[]string{"claude", "--settings={\"env\":{\"B_X\":\"two words\",\"A_Y\":\"1\"}}"}, []string{"A_Y=1", "B_X=two words"}},
		"a prompt after a flag":  {[]string{"claude", "--model", "haiku", "hello"}, nil},
		"nothing of the owner's": {[]string{"claude", "--model", "haiku"}, nil},
	} {
		l, why := ParseLaunch(c.argv)
		if why != "" || !slices.Equal(l.Flags, c.want) {
			t.Errorf("%s: flags %q (%q), want %q", name, l.Flags, why, c.want)
		}
	}
}

func TestParseLaunchRefusesWhatTheExtraFlagsTableRefuses(t *testing.T) {
	for name, c := range map[string]struct {
		argv []string
		why  string
	}{
		"print mode":                       {[]string{"claude", "--print"}, "an agent here is interactive"},
		"a worktree":                       {[]string{"claude", "-w"}, "Arbor makes the agent's worktree itself"},
		"a system prompt":                  {[]string{"claude", "--system-prompt=x"}, "Arbor gives each agent its prompt"},
		"a teammate's agent flag":          {[]string{"claude", "--agent", "x"}, "Arbor decides the agent's identity"},
		"a teammate's id, as --flag=value": {[]string{"claude", "--agent-id=a1", "--team-name=t"}, "agent team"},
		"a teammate's team name":           {[]string{"claude", "--team-name=t"}, "agent team"},
		"an unknown flag and a word":       {[]string{"claude", "--frobnicate", "x"}, "can't tell which"},
		"a known flag missing its value":   {[]string{"claude", "--plugin-dir", "--chrome"}, "its value can't be read"},
		"settings with hooks":              {[]string{"claude", "--settings", `{"hooks":{}}`}, "its own --settings, which Arbor can't carry over"},
		"settings with env and more":       {[]string{"claude", "--settings", `{"env":{"A":"1"},"model":"x"}`}, "its own --settings"},
		"a settings file":                  {[]string{"claude", "--settings", "/home/o/s.json"}, "its own --settings"},
		"settings twice":                   {[]string{"claude", "--settings", "{}", "--settings", "{}"}, "its own --settings"},
		"a secret in settings env":         {[]string{"claude", "--settings", `{"env":{"GITHUB_TOKEN":"abc"}}`}, "GITHUB_TOKEN"},
		"Arbor's own name in env":          {[]string{"claude", "--settings", `{"env":{"ARBOR_HOME":"/x"}}`}, "ARBOR_"},
		"a start-critical name":            {[]string{"claude", "--settings", `{"env":{"PATH":"/x"}}`}, "PATH"},
		"a non-string env value":           {[]string{"claude", "--settings", `{"env":{"A":1}}`}, "its own --settings"},
		"a word ending in \\;":             {[]string{"claude", "--frobnicate=a\\;"}, "can't carry over"},
	} {
		l, why := ParseLaunch(c.argv)
		if why == "" || !strings.Contains(why, c.why) {
			t.Errorf("%s: %+v, reason %q, want one with %q", name, l, why, c.why)
		}
	}
}

// For recognition and the record repair, ParseLaunchWithout still takes only
// what Arbor itself passes: a flag carried over by ParseLaunch that the saved
// flags do not name, or a settings env entry they do not set, is not Arbor's.
func TestParseLaunchWithoutRefusesWordsArborDidNotPass(t *testing.T) {
	argv := []string{"claude", "--model", "opus", "--settings", `{"env":{"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE":"0"}}`, "--chrome"}
	if _, why := ParseLaunchWithout(argv, ""); why == "" {
		t.Error("a hand-added flag and setting passed as Arbor's")
	}
	if _, why := ParseLaunchWithout(argv, "--chrome"); !strings.Contains(why, "CLAUDE_CODE_EXPERIMENTAL_CODE_MODE") {
		t.Errorf("a setting the saved text does not name: %q", why)
	}
	if l, why := ParseLaunchWithout(argv, "CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0 --chrome"); why != "" || l.Model != "opus" {
		t.Errorf("Arbor's own start: %+v %q", l, why)
	}
}

func TestLaunchOptionsCarryTheOwnersWords(t *testing.T) {
	l := RestartLaunch{Flags: []string{"A=1", "--chrome"}}
	o := launchOptions("sid", "/work", "x", l)
	if !reflect.DeepEqual(o.ExtraFlags, l.Flags) {
		t.Errorf("extra flags = %q", o.ExtraFlags)
	}
	o.ExtraFlags[0] = "changed"
	if l.Flags[0] != "A=1" {
		t.Error("the options share the launch's words")
	}
}

// :close of an agent Arbor did not start gives a new conversation its words
// as extra flags: settings first, then --add-dir and the like, then its
// carried flags; --name and --effort are Arbor's own; its own prompt file
// can't be carried.
func TestFreshWordsOfAHandStartedAgent(t *testing.T) {
	l, why := ParseLaunch([]string{"claude", "--chrome", "--name", "my-agent", "--effort", "high", "--add-dir", "/data",
		"--verbose", "--settings", `{"env":{"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE":"0"}}`})
	if why != "" {
		t.Fatal(why)
	}
	words, why := l.FreshWords("")
	want := []string{"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0", "--add-dir", "/data", "--verbose", "--chrome"}
	if why != "" || !slices.Equal(words, want) || l.Effort() != "high" {
		t.Errorf("words %q (%q), effort %q; want %q", words, why, l.Effort(), want)
	}
	l.PromptFile = "/somewhere/role.md"
	if _, why := l.FreshWords(""); !strings.Contains(why, "its own prompt file") {
		t.Errorf("own prompt file: %q", why)
	}
}
