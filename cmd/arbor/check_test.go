package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/outsidecheck"
	"github.com/michaelnkr808/arbor/internal/procgroup"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestParseCheckArgs(t *testing.T) {
	good := map[string]int{"": 0, "12": 12, "#12": 12, "999999999": 999999999}
	for arg, want := range good {
		var args []string
		if arg != "" {
			args = []string{arg}
		}
		n, help, err := parseCheckArgs(args)
		if err != nil || help || n != want {
			t.Errorf("%q: %d %v %v", arg, n, help, err)
		}
	}
	for _, arg := range []string{"-h", "--help", "help"} {
		if _, help, err := parseCheckArgs([]string{arg}); !help || err != nil {
			t.Errorf("%q is not help", arg)
		}
	}
	bad := [][]string{{"0"}, {"-3"}, {"012"}, {"1e3"}, {"12", "13"}, {"abc"}, {"1234567890"}, {"#"}, {"12;rm"}, {"$(id)"},
		{"https://github.com/o/r/pull/12"}, {"--repo"}, {"12\n"}}
	for _, args := range bad {
		if n, help, err := parseCheckArgs(args); err == nil || help {
			t.Errorf("%q was taken as %d", args, n)
		}
	}
	// What is printed back of a bad argument is one short line.
	_, _, err := parseCheckArgs([]string{"x\x1b[31m" + strings.Repeat("y", 100)})
	if err == nil || strings.ContainsAny(err.Error(), "\x1b\n") || len(err.Error()) > 120 {
		t.Errorf("printed back %q", err)
	}
}

// standInGH is a stand-in gh: it logs each call's arguments, answers pr view
// for pull request 12 at head abc123 (or says the branch has none when
// GH_NOPR is set), has no comments, prints a diff, and keeps a posted
// comment's body file as posted.md.
const standInGH = `#!/bin/sh
printf '%s\n' "$*" >> "$GHDIR/calls.log"
case "$*" in
"pr view --json"*)
	if [ -n "$GH_NOPR" ]; then echo 'no pull requests found for branch "work"' >&2; exit 1; fi
	echo '{"number":12,"state":"OPEN","url":"https://github.com/o/r/pull/12","headRefOid":"abc123"}';;
"pr view 12 --json comments") echo '{"comments":[]}';;
"pr view 12 --json"*) echo '{"number":12,"state":"OPEN","url":"https://github.com/o/r/pull/12","headRefOid":"abc123"}';;
"pr diff 12 --color never") printf 'diff --git a/x.go b/x.go\n+bad line\n';;
"pr comment 12 --body-file "*) cp "$5" "$GHDIR/posted.md";;
*) echo "unexpected: $*" >&2; exit 1;;
esac
`

// checkRig is a temp Arbor home whose settings pick the given checker, the
// stand-in gh, and a stand-in custom checker that keeps its arguments.
type checkRig struct {
	ops   checkOps
	ghDir string
	codex *missingCodex
}

type missingCodex struct{ missing bool }

func (c *missingCodex) Available() bool { return !c.missing }
func (c *missingCodex) Limits(context.Context) (codexcli.Limits, error) {
	return codexcli.Limits{}, nil
}
func (c *missingCodex) Exec(context.Context, codexcli.ExecOptions) (codexcli.Result, error) {
	return codexcli.Result{Text: "- codex finding"}, nil
}

func newCheckRig(t *testing.T, settings keys.Settings) *checkRig {
	t.Helper()
	procgroup.ReopenForTest()
	home, ghDir := t.TempDir(), t.TempDir()
	gh := filepath.Join(ghDir, "gh")
	if err := os.WriteFile(gh, []byte(standInGH), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GHDIR", ghDir)
	if err := keys.SaveSettings(filepath.Join(home, "settings.json"), settings); err != nil {
		t.Fatal(err)
	}
	c := &missingCodex{}
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.Local)
	return &checkRig{ghDir: ghDir, codex: c, ops: checkOps{Home: home, Dir: t.TempDir(), GH: gh,
		Codex: func() outsidecheck.Codex { return c }, Now: func() time.Time { return now }}}
}

func (r *checkRig) run(args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := runCheck(args, &out, &errOut, r.ops)
	return code, out.String(), errOut.String()
}

func customSettings(t *testing.T, extra ...string) (keys.Settings, string) {
	dir := t.TempDir()
	script := filepath.Join(dir, "my-checker")
	body := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\"; done > \"" + dir + "/args\"\ncat > \"" + dir + "/stdin\"\n" +
		"printf '1. x.go: the bad line\\n2. no test\\n'\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	s := keys.DefaultSettings()
	s.OutsideChecker = keys.CheckerCustom
	s.OutsideCommand = append([]string{script}, extra...)
	return s, dir
}

// arbor check 12 with a custom checker: the diff comes from gh, the checker
// gets its saved words exactly, one comment is posted through a body file,
// the summary is printed, and the day's count and the head's record are
// kept in the home. Asked again, it says the head was reviewed.
func TestCheckCommandPostsTheCustomCheckersReview(t *testing.T) {
	s, dir := customSettings(t, "--prompt", "$(touch "+t.TempDir()+"/pwned)")
	r := newCheckRig(t, s)
	code, out, errOut := r.run("12")
	if code != 0 || errOut != "" {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	if !strings.Contains(out, "my-checker's review is posted on o/r#12 (2 findings)") || !strings.Contains(out, "x.go: the bad line") {
		t.Errorf("summary %q", out)
	}
	posted, err := os.ReadFile(filepath.Join(r.ghDir, "posted.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(posted), "Arbor review (my-checker) <!-- arbor-review:abc123 -->\n\n```text\n1. x.go: the bad line") {
		t.Errorf("comment %q", posted)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	if string(args) != "--prompt\n"+s.OutsideCommand[2]+"\n" {
		t.Errorf("checker args %q", args)
	}
	if stdin, _ := os.ReadFile(filepath.Join(dir, "stdin")); !strings.HasPrefix(string(stdin), outsidecheck.ReviewPrompt) || !strings.Contains(string(stdin), "+bad line") {
		t.Errorf("checker stdin %q", stdin)
	}
	var f struct {
		Count    int            `json:"count"`
		Reviewed map[string]any `json:"reviewed"`
	}
	raw, _ := os.ReadFile(filepath.Join(r.ops.Home, workspace.OutsideCheckFile))
	if json.Unmarshal(raw, &f) != nil || f.Count != 1 || f.Reviewed["o/r#12@abc123"] == nil {
		t.Errorf("outside-check.json %s", raw)
	}
	code, out, _ = r.run("#12")
	if code != 0 || !strings.Contains(out, "No outside check of o/r#12: its head commit was reviewed already") {
		t.Errorf("second run: %d %q", code, out)
	}
	calls, _ := os.ReadFile(filepath.Join(r.ghDir, "calls.log"))
	if n := strings.Count(string(calls), "pr comment"); n != 1 {
		t.Errorf("%d comments posted:\n%s", n, calls)
	}
}

// A checker that is missing, off or over the cap never blocks: exit 0, the
// reason said plainly, nothing posted.
func TestCheckCommandNeverBlocks(t *testing.T) {
	cases := []struct {
		name  string
		setup func(t *testing.T, r *checkRig)
		s     func(t *testing.T) keys.Settings
		want  string
	}{
		{"codex missing", func(t *testing.T, r *checkRig) { r.codex.missing = true }, func(*testing.T) keys.Settings { return keys.DefaultSettings() }, "Codex not installed"},
		{"off", nil, func(*testing.T) keys.Settings {
			s := keys.DefaultSettings()
			s.OutsideChecker = keys.CheckerOff
			return s
		}, "outside checker off"},
		{"custom not found", nil, func(*testing.T) keys.Settings {
			s := keys.DefaultSettings()
			s.OutsideChecker, s.OutsideCommand = keys.CheckerCustom, []string{"/no/such/checker"}
			return s
		}, "checker not found"},
		{"cap", func(t *testing.T, r *checkRig) {
			ws := workspace.Open(r.ops.Home)
			for range 2 {
				_, _, _ = ws.TakeOutsideCheck(r.ops.Now(), 2)
			}
		}, func(*testing.T) keys.Settings {
			s := keys.DefaultSettings()
			s.CodexChecks = 2
			return s
		}, "Codex cap reached"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newCheckRig(t, c.s(t))
			if c.setup != nil {
				c.setup(t, r)
			}
			code, out, errOut := r.run()
			if code != 0 || errOut != "" || !strings.Contains(out, "No outside check of o/r#12: "+c.want) {
				t.Errorf("exit %d, out %q, err %q", code, out, errOut)
			}
			if _, err := os.Stat(filepath.Join(r.ghDir, "posted.md")); err == nil {
				t.Error("a comment was posted")
			}
		})
	}
}

func TestCheckCommandErrors(t *testing.T) {
	r := newCheckRig(t, keys.DefaultSettings())
	if code, _, errOut := r.run("twelve"); code != 2 || !strings.Contains(errOut, "usage: arbor check [N]") {
		t.Errorf("bad argument: %d %q", code, errOut)
	}
	if code, out, _ := r.run("--help"); code != 0 || !strings.HasPrefix(out, "usage: arbor check [N]") {
		t.Errorf("help: %d %q", code, out)
	}
	t.Setenv("GH_NOPR", "1")
	if code, _, errOut := r.run(); code != 1 || !strings.Contains(errOut, "this branch has no pull request") {
		t.Errorf("no PR: %d %q", code, errOut)
	}
	// Codex's review, the default checker, posted with its header.
	t.Setenv("GH_NOPR", "")
	code, out, errOut := r.run()
	if code != 0 || !strings.Contains(out, "Codex's review is posted on o/r#12 (1 finding)") {
		t.Errorf("codex: %d %q %q", code, out, errOut)
	}
}
