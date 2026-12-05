package tmuxdesk

import (
	"slices"
	"strings"
	"testing"
)

// The owner's extra flags (extraflags.go): split like a shell, never run by
// one, and the flags Arbor controls refused with the reason.

func TestExtraFlagsSplitLikeAShell(t *testing.T) {
	home := "/Users/me"
	for in, want := range map[string][]string{
		"":                           {},
		"  ":                         {},
		"--verbose":                  {"--verbose"},
		"--add-dir ~/data --verbose": {"--add-dir", "/Users/me/data", "--verbose"},
		"--add-dir '/a b/c' --x":     {"--add-dir", "/a b/c", "--x"},
		`--add-dir "/a b/c"`:         {"--add-dir", "/a b/c"},
		`--say "he said \"hi\""`:     {"--say", `he said "hi"`},
		`--add-dir /a\ b`:            {"--add-dir", "/a b"},
		"--add-dir '~/data'":         {"--add-dir", "~/data"},                  // quoted: no home
		"--x=$HOME `ls`; rm -rf /":   {"--x=$HOME", "`ls`;", "rm", "-rf", "/"}, // never a shell
		`''`:                         {""},
	} {
		got, err := SplitFlags(in, home)
		if err != nil || !slices.Equal(got, append([]string{}, want...)) && !(len(got) == 0 && len(want) == 0) {
			t.Errorf("SplitFlags(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"--x 'open", `--x "open`, "--x \\", "a\nb"} {
		if _, err := SplitFlags(bad, home); err == nil {
			t.Errorf("SplitFlags(%q) gave no error", bad)
		}
	}
}

func TestExtraFlagsRoundTripThroughJoin(t *testing.T) {
	words := []string{"--add-dir", "/a b/it's", "--verbose", "~/x", ""}
	got, err := SplitFlags(JoinFlags(words), "/h")
	if err != nil || !slices.Equal(got, words) {
		t.Errorf("round trip gave %q, %v", got, err)
	}
	if JoinFlags([]string{"--add-dir", "/p/q"}) != "--add-dir /p/q" {
		t.Errorf("plain words were quoted: %q", JoinFlags([]string{"--add-dir", "/p/q"}))
	}
}

func TestExtraFlagsRefuseWhatArborControls(t *testing.T) {
	for in, flag := range map[string]string{
		"--name x":                       "--name",
		"--name=x":                       "--name",
		"-n x":                           "-n",
		"--append-system-prompt hi":      "--append-system-prompt",
		"--append-system-prompt-file /p": "--append-system-prompt-file",
		"--settings {}":                  "--settings",
		"--setting-sources user":         "--setting-sources",
		"--resume abc":                   "--resume",
		"-r abc":                         "-r",
		"--continue":                     "--continue",
		"-c":                             "-c",
		"--session-id abc":               "--session-id",
		"--dangerously-skip-permissions": "--dangerously-skip-permissions",
		"--permission-mode plan":         "--permission-mode",
		"--model opus":                   "--model",
		"--effort high":                  "--effort",
		"--verbose -cp":                  "-cp",
		"--add-dir /ok --print":          "--print",
	} {
		_, err := ParseExtraFlags(in, "/h")
		if err == nil || !strings.Contains(err.Error(), flag) {
			t.Errorf("%q: err = %v, want it to name %s", in, err, flag)
		}
		if err != nil && !strings.Contains(err.Error(), ":") {
			t.Errorf("%q: the message gives no reason: %v", in, err)
		}
	}
	for _, ok := range []string{"--verbose", "--add-dir ~/data --verbose", "--debug api", "--allowedTools Bash", "--add-dir /x/-r"} {
		if _, err := ParseExtraFlags(ok, "/h"); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
}

// The words go after every flag Arbor sets and before --resume, each as one
// argument, and the same options are checked on the way in.
func TestExtraFlagsAreInTheArgvAfterArborsOwnAndBeforeResume(t *testing.T) {
	flags := []string{"--add-dir", "/Users/me/my data", "--verbose"}
	args := startArgs("c1", "/bin/claude", StartOptions{Dir: t.TempDir(), Model: "sonnet", Args: []string{"--effort", "high"}, ExtraFlags: flags, Resume: "sess-1"})
	tail := args[slices.Index(args, "/bin/claude"):]
	want := []string{"/bin/claude", "--model", "sonnet", "--effort", "high", "--add-dir", "/Users/me/my data", "--verbose", "--resume", "sess-1"}
	if !slices.Equal(tail, want) {
		t.Errorf("tail = %q, want %q", tail, want)
	}
	plain := startArgs("c1", "/bin/claude", StartOptions{Dir: t.TempDir(), ExtraFlags: flags})
	if got := plain[len(plain)-3:]; !slices.Equal(got, flags) {
		t.Errorf("a fresh start ends %q, want %q", got, flags)
	}
}

func TestExtraFlagsAreCheckedOnStart(t *testing.T) {
	dir := t.TempDir()
	for name, c := range map[string]struct {
		o  StartOptions
		ok bool
	}{
		"fine":       {StartOptions{Dir: dir, ExtraFlags: []string{"--verbose"}}, true},
		"controlled": {StartOptions{Dir: dir, ExtraFlags: []string{"--resume", "x"}}, false},
		"empty word": {StartOptions{Dir: dir, ExtraFlags: []string{""}}, false},
		"codex":      {StartOptions{Dir: dir, Program: ProgramCodex, ExtraFlags: []string{"--verbose"}}, false},
	} {
		o := c.o
		if _, err := checkStartOptions(&o); (err == nil) != c.ok {
			t.Errorf("%s: err = %v, want ok=%v", name, err, c.ok)
		}
	}
}

// A word ending in ";" must not end tmux's command: the words after it would
// run as another tmux command ("--debug 'hooks;' kill-server" ran kill-server).
func TestAnExtraFlagEndingInASemicolonStaysOneArgument(t *testing.T) {
	flags := []string{"--debug", "hooks;", "kill-server"}
	args := startArgs("c1", "/bin/claude", StartOptions{Dir: t.TempDir(), ExtraFlags: flags})
	tail := args[len(args)-3:]
	if !slices.Equal(tail, []string{"--debug", `hooks\;`, "kill-server"}) {
		t.Errorf("tail = %q: a trailing ';' reaches tmux as it is", tail)
	}
	// a respawn quotes every word for tmux's parser: the ";" is literal there
	if got := tmuxCommand(args[len(args)-3:]); got != "'--debug' 'hooks;' 'kill-server'" {
		t.Errorf("respawn command = %s", got)
	}
	if err := CheckExtraFlags([]string{`a\;`}); err == nil {
		t.Error("a word ending in backslash and semicolon was accepted")
	}
}

func TestMoreFlagsArborControlsAreRefusedAndTildeAfterEqualsIsExpanded(t *testing.T) {
	for _, in := range []string{"--bg", "--background", "--cloud", "--desktop", "--teleport x", "--from-pr 3", "--agent a", "--tmux", "--remote-control", "-h", "--help", "-v", "--version"} {
		if _, err := ParseExtraFlags(in, "/h"); err == nil {
			t.Errorf("%q accepted", in)
		}
	}
	got, err := SplitFlags("--add-dir=~/x --plugin-dir=~ --add-dir=a~b", "/Users/me")
	want := []string{"--add-dir=/Users/me/x", "--plugin-dir=/Users/me", "--add-dir=a~b"}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("SplitFlags = %q, %v; want %q", got, err, want)
	}
}

// The flags are kept on the session as an option a later Arbor reads when it
// recognises the agent by its marks; the pane list carries it as a last field.
func TestTheFlagsOptionRoundTripsAndIsReadFromThePaneList(t *testing.T) {
	words := []string{"--debug", "a b;", "--mcp-config", "/x"}
	v := EncodeFlagsOption("wm", words)
	if strings.ContainsAny(v, "\t \n;") {
		t.Errorf("option value %q holds characters that could upset the list", v)
	}
	if got := DecodeFlagsOption(v, "wm"); got != JoinFlags(words) {
		t.Errorf("decoded %q", got)
	}
	// a value written for another session, or set globally, is not this session's
	if DecodeFlagsOption(v, "other") != "" {
		t.Error("another session's flags were believed")
	}
	if EncodeFlagsOption("wm", nil) != "" || DecodeFlagsOption("", "wm") != "" || DecodeFlagsOption("!!", "wm") != "" {
		t.Error("empty or foreign values are not empty")
	}
	if DecodeFlagsOption(EncodeFlagsOption("wm", []string{"--resume", "x"}), "wm") != "" {
		t.Error("an option naming a refused flag was believed")
	}
	got := parsePaneOwners("44\twm\t%7\t/x\tp1\t" + v + "\n45\tweird\tname\t%8\t/y\tp2\t\n46\told\t%9\t/z\tp3\n")
	if got[44].Flags != JoinFlags(words) || got[44].Session != "wm" || got[44].Project != "p1" {
		t.Errorf("with flags: %+v", got[44])
	}
	if got[45].Session != "weird\tname" || got[45].Flags != "" || got[45].Project != "p2" {
		t.Errorf("session with a tab: %+v", got[45])
	}
	if got[46].Project != "p3" || got[46].Flags != "" {
		t.Errorf("old shape: %+v", got[46])
	}
}

// A word that is not a flag, nor the value of a flag that takes one, would be
// claude's first message: it is refused. Flags that take values are from
// claude 2.1.334's help (knownFlags).
func TestExtraFlagsAcceptOnlyFlagsAndTheirValues(t *testing.T) {
	for _, ok := range []string{
		"--verbose", "--debug", "--debug hooks,mcp", "--debug=hooks", "-d", "-d api", "--debug --verbose",
		"--add-dir /a /b --verbose", "--add-dir=/a", "--allowedTools Bash Edit", "--allowedTools 'Bash(git *)'",
		"--mcp-config /x.json", "--plugin-dir /p --plugin-dir /q", "--chrome --ide",
		"--newflag=value", "--newflag", "--output-format=json", "--betas a b",
	} {
		if _, err := ParseExtraFlags(ok, "/h"); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	for in, word := range map[string]string{
		"--debug 'hooks;' kill-server": "kill-server",
		"kill-server":                  "kill-server",
		"--verbose extra":              "extra",
		"--newflag value":              "value", // not in the table: no separate value word
		"--plugin-dir /p /q":           "/q",    // takes one value
		"--chrome yes":                 "yes",
		"--debug hooks api":            "api", // an optional value takes one word
		"--add-dir /a --verbose stray": "stray",
	} {
		_, err := ParseExtraFlags(in, "/h")
		if err == nil || !strings.Contains(err.Error(), word+" isn't a flag") || !strings.Contains(err.Error(), "first message") {
			t.Errorf("%q: err = %v, want it to say %q isn't a flag", in, err, word)
		}
	}
	for _, in := range []string{"--mcp-config", "--add-dir --verbose", "--plugin-dir", "--"} {
		if _, err := ParseExtraFlags(in, "/h"); err == nil {
			t.Errorf("%q accepted", in)
		}
	}
}
