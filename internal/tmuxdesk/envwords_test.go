package tmuxdesk

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// A user's environment settings: NAME=value words at the start
// of the Command line set a variable for that one agent, the way a shell reads
// "NAME=value claude ...". The owner typed
// "CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0 --chrome" to start one agent with Code
// Mode off and Chrome on; before, the first word was refused as "not a flag".

const codeModeOff = "CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0 --chrome"

func TestEnvWordsAtTheStartAreAccepted(t *testing.T) {
	words, err := ParseExtraFlags(codeModeOff, "/h")
	if err != nil {
		t.Fatalf("the owner's text was refused: %v", err)
	}
	env, flags := SplitEnvWords(words)
	if !slices.Equal(env, []string{"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0"}) || !slices.Equal(flags, []string{"--chrome"}) {
		t.Errorf("split = %q / %q", env, flags)
	}
	for in, want := range map[string][]string{
		"A=1 _B=2 --verbose":     {"A=1", "_B=2"},
		"'X=a b' --verbose":      {"X=a b"},
		"X=a=b":                  {"X=a=b"},
		"X=":                     {"X="},
		"X=~/data":               {"X=/h/data"}, // like a shell's assignment
		"X='~/data'":             {"X=~/data"},
		"--add-dir A=1":          nil, // a flag's value, not a setting
		"CLAUDE_CODE_FOO=1":      {"CLAUDE_CODE_FOO=1"},
		"--verbose":              nil,
		"lower_case=1 --verbose": {"lower_case=1"},
	} {
		words, err := ParseExtraFlags(in, "/h")
		if err != nil {
			t.Errorf("%q refused: %v", in, err)
			continue
		}
		if env, _ := SplitEnvWords(words); !slices.Equal(env, want) && !(len(env) == 0 && len(want) == 0) {
			t.Errorf("%q: env = %q, want %q", in, env, want)
		}
	}
	if got := JoinFlags([]string{"X=a b", "--verbose"}); got != "'X=a b' --verbose" {
		t.Errorf("JoinFlags = %q", got)
	}
	if e, f := SplitEnvText("'X=a b' Y=1 --verbose --add-dir /p"); e != "'X=a b' Y=1" || f != "--verbose --add-dir /p" {
		t.Errorf("SplitEnvText = %q / %q", e, f)
	}
	if v, ok := EnvValue(codeModeOff, CodeModeVar); !ok || v != "0" {
		t.Errorf("EnvValue = %q %v", v, ok)
	}
	if _, ok := EnvValue("--chrome", CodeModeVar); ok {
		t.Error("EnvValue found a setting in flags only")
	}
	if v, ok := EnvValue(CodeModeVar+"=1 "+CodeModeVar+"=0", CodeModeVar); !ok || v != "0" {
		t.Errorf("the last one wins, like env: %q", v)
	}
}

func TestEnvWordsAreRefusedWithOnePlainReason(t *testing.T) {
	for in, want := range map[string]string{
		"MY_API_KEY=x --verbose":         "secret",
		"GITHUB_TOKEN=x":                 "secret",
		"db_password=x":                  "secret",
		"Client_Secret=x":                "secret",
		"monkey=1":                       "secret", // the rule is the word, in any case
		"ANTHROPIC_API_KEY=x":            "secret",
		"CLAUDE_CODE_USE_BEDROCK=1":      "subscription",
		"PATH=/tmp":                      "start depends on it",
		"HOME=/tmp":                      "start depends on it",
		"SHELL=/bin/sh":                  "start depends on it",
		"TMUX=x":                         "start depends on it",
		"TMUX_PANE=%1":                   "start depends on it",
		"LD_PRELOAD=/x.so":               "start depends on it",
		"DYLD_INSERT_LIBRARIES=/x":       "start depends on it",
		"1X=2":                           "isn't a variable name",
		"foo-bar=1":                      "isn't a variable name",
		"--chrome " + CodeModeVar + "=0": "at the start",
		"A=1 --chrome B=2":               "at the start",
		"A=1 kill-server":                "isn't a flag",
		"A=1 --name x":                   "--name",
		"B='x\\;' --verbose":             "backslash and a semicolon",
	} {
		_, err := ParseExtraFlags(in, "/h")
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err = %v, want it to say %q", in, err, want)
		}
	}
}

// The settings reach claude with no shell: as NAME=value words for
// /usr/bin/env, before the program, and in the env block of the --settings
// JSON, merged with Arbor's status line, which stays as it was.
func TestEnvWordsReachClaudeByEnvAndBySettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	StatusLineExe, StatusLineConfigDir = "/opt/arbor", "/tmp/ah"
	t.Cleanup(func() { StatusLineExe, StatusLineConfigDir = "", "" })
	dir := t.TempDir()
	words, err := ParseExtraFlags("CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0 'X=a b;' --chrome", "")
	if err != nil {
		t.Fatal(err)
	}
	o := StartOptions{Dir: dir, ExtraFlags: words, ExtraEnv: map[string]string{"ARBOR_LEAD": "arbors"}, Resume: "conv"}
	args := startArgs("c1", "/bin/claude", o)
	prog := slices.Index(args, "/bin/claude")
	envAt := slices.Index(args, envProgram)
	if prog < 0 || envAt < 0 {
		t.Fatalf("args = %q", args)
	}
	before, after := args[envAt+1:prog], args[prog+1:]
	i, j := slices.Index(before, "CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0"), slices.Index(before, "ARBOR_LEAD=arbors")
	if i < 0 || !slices.Contains(before, `X=a b\;`) || j < i {
		t.Errorf("the env words are not given to env before the program (Arbor's own ARBOR_ last): %q", before)
	}
	for _, w := range after {
		if strings.Contains(w, "=0") && !strings.HasPrefix(w, "{") || strings.HasPrefix(w, "X=") {
			t.Errorf("an env word reached claude's own arguments: %q", after)
		}
	}
	if !slices.Contains(after, "--chrome") || after[len(after)-2] != "--resume" {
		t.Errorf("claude's arguments = %q", after)
	}
	s := slices.Index(after, "--settings")
	if s < 0 {
		t.Fatalf("no --settings: %q", after)
	}
	var got struct {
		StatusLine map[string]any    `json:"statusLine"`
		Env        map[string]string `json:"env"`
	}
	if err := json.Unmarshal([]byte(after[s+1]), &got); err != nil {
		t.Fatalf("settings %q: %v", after[s+1], err)
	}
	if got.Env[CodeModeVar] != "0" || got.Env["X"] != "a b;" || len(got.Env) != 2 {
		t.Errorf("settings env = %v", got.Env)
	}
	if cmd, _ := got.StatusLine["command"].(string); !strings.Contains(cmd, "/opt/arbor' statusline --config-dir") {
		t.Errorf("Arbor's status line was changed: %v", got.StatusLine)
	}

	// The owner has a status line of their own: the settings hold only the env block.
	StatusLineExe = ""
	args = startArgs("c1", "/bin/claude", StartOptions{Dir: dir, ExtraFlags: words})
	s = slices.Index(args, "--settings")
	if s < 0 || args[s+1] != `{"env":{"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE":"0","X":"a b;"}}` {
		t.Errorf("settings without Arbor's status line: %q", args)
	}
	// No settings words: no env block, and no --settings at all without the hook.
	if args := startArgs("c1", "/bin/claude", StartOptions{Dir: dir, ExtraFlags: []string{"--chrome"}}); slices.Contains(args, "--settings") {
		t.Errorf("--settings with no env words and no hook: %q", args)
	}
}

// A restart that reuses a pane (respawn-pane) gives the same words, quoted for
// tmux's own parser, and the session option keeps the whole text.
func TestEnvWordsSurviveTheRespawnCommandAndTheOption(t *testing.T) {
	words := []string{CodeModeVar + "=0", "X=it's;", "--chrome"}
	args := startArgs("c1", "/bin/claude", StartOptions{Dir: t.TempDir(), ExtraFlags: words, Resume: "conv"})
	cmd := tmuxCommand(args[slices.Index(args, "--")+1:])
	if !strings.Contains(cmd, "'"+CodeModeVar+"=0'") || !strings.Contains(cmd, `'X=it'\''s;'`) {
		t.Errorf("respawn command = %s", cmd)
	}
	v := EncodeFlagsOption("c1", words)
	if got := DecodeFlagsOption(v, "c1"); got != JoinFlags(words) {
		t.Errorf("the option gave back %q", got)
	}
	if DecodeFlagsOption(EncodeFlagsOption("c1", []string{"GITHUB_TOKEN=x"}), "c1") != "" {
		t.Error("an option naming a refused setting was read")
	}
}

func TestACodexStartTakesNoEnvWords(t *testing.T) {
	o := StartOptions{Program: ProgramCodex, Dir: t.TempDir(), ExtraFlags: []string{"A=1"}}
	if _, err := checkStartOptions(&o); err == nil {
		t.Error("a Codex start took environment settings")
	}
}

// Review: the names Arbor sets or strips itself are refused too, and
// the secret check also catches PAT, AUTH, CREDENTIAL, PASSWD and PRIVATE as a
// part of a name.
func TestEnvWordsRefuseArborsOwnAndAgentPlumbing(t *testing.T) {
	for in, want := range map[string]string{
		"ARBOR_LEAD=x":                   "Arbor's own",
		"ARBOR_ANYTHING=1 --chrome":      "Arbor's own",
		"CLAUDECODE=1":                   "ties a program",
		"CLAUDE_CODE_SESSION_ID=abc":     "ties a program",
		"CLAUDE_CODE_ENTRYPOINT=cli":     "ties a program",
		"CLAUDE_CODE_SSE_PORT=1":         "ties a program",
		"CLAUDE_CODE_EXECPATH=/x":        "ties a program",
		"CLAUDE_CODE_MESSAGING_SOCKET=x": "ties a program",
		"AI_AGENT=1":                     "ties a program",
		"CLAUDE_PROJECT_DIR=/x":          "ties a program",
		"CLAUDE_ENV_FILE=/x":             "ties a program",
		"CODEX_COMPANION_X=1":            "ties a program",
		"GITHUB_PAT=x":                   "secret",
		"gh_pats=x":                      "secret",
		"MY_AUTH=x":                      "secret",
		"AWS_CREDENTIALS=x":              "secret",
		"Credential=x":                   "secret",
		"DB_PASSWD=x":                    "secret",
		"private_thing=x":                "secret",
	} {
		_, err := ParseExtraFlags(in, "/h")
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err = %v, want it to say %q", in, err, want)
		}
	}
	for _, ok := range []string{"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0", "CLAUDE_CODE_SOMETHING_NEW=1", "PATTERN=1",
		"GIT_AUTHOR_NAME=x", "PRIVATEER=1", "SPATIAL=1"} {
		if _, err := ParseExtraFlags(ok, "/h"); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
}

// Review: when Arbor's own settings JSON can't be read, the start is
// refused with a plain message instead of starting without the env block.
func TestAStartIsRefusedWhenArborsSettingsCantTakeTheEnvBlock(t *testing.T) {
	old := statusLineSettings
	statusLineSettings = func(string) string { return "{not json" }
	t.Cleanup(func() { statusLineSettings = old })
	o := StartOptions{Dir: t.TempDir(), ExtraFlags: []string{CodeModeVar + "=0", "--chrome"}}
	_, err := checkStartOptions(&o)
	if err == nil || !strings.Contains(err.Error(), "environment settings") || !strings.Contains(err.Error(), "JSON") {
		t.Errorf("err = %v", err)
	}
	// Without settings words nothing is merged, so nothing is refused.
	o = StartOptions{Dir: t.TempDir(), ExtraFlags: []string{"--chrome"}}
	if _, err := checkStartOptions(&o); err != nil {
		t.Errorf("a start with flags only: %v", err)
	}
	// "null" is no object either.
	statusLineSettings = func(string) string { return "null" }
	o = StartOptions{Dir: t.TempDir(), ExtraFlags: []string{CodeModeVar + "=0"}}
	if _, err := checkStartOptions(&o); err == nil {
		t.Error("null settings were taken")
	}
	// Past the check (a race), the env block is kept and the status line dropped.
	statusLineSettings = func(string) string { return "{not json" }
	args := startArgs("c1", "/bin/claude", StartOptions{Dir: t.TempDir(), ExtraFlags: []string{CodeModeVar + "=0"}})
	if i := slices.Index(args, "--settings"); i < 0 || args[i+1] != `{"env":{"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE":"0"}}` {
		t.Errorf("args = %q", args)
	}
}
