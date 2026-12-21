package outsidecheck

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/procgroup"
	"github.com/michaelnkr808/arbor/internal/review"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// standIn writes an executable shell script and gives its path.
func standIn(t *testing.T, name, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// The custom checker gets its words as they were saved, one argument each,
// with no shell: ; $( ) and backticks stay characters, nothing they name
// runs. It reads the prompt on stdin and gets no AI key variables.
func TestRunCommandIsArgvOnly(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "secret-key")
	t.Setenv("OUTSIDE_TEST_KEEP", "kept")
	out := t.TempDir()
	script := standIn(t, "checker", `
for a in "$@"; do printf '%s\n' "$a"; done > "$OUT/args"
cat > "$OUT/stdin"
printf 'key=%s keep=%s\n' "$GEMINI_API_KEY" "$OUTSIDE_TEST_KEEP" > "$OUT/env"
pwd > "$OUT/pwd"
echo "- a.go: a bug"
`)
	t.Setenv("OUT", out)
	hostile := []string{"; touch " + out + "/semi", "$(touch " + out + "/sub)", "`touch " + out + "/tick`", "a b", "--x=|y", "", "'q'"}
	dir := t.TempDir()
	got, err := RunCommand(context.Background(), dir, append([]string{script}, hostile...), nil, "PROMPT $(touch "+out+"/stdin-sub)")
	if err != nil || got != "- a.go: a bug" {
		t.Fatalf("got %q, %v", got, err)
	}
	args, _ := os.ReadFile(filepath.Join(out, "args"))
	if want := strings.Join(hostile, "\n") + "\n"; string(args) != want {
		t.Errorf("args\n%q\nwant\n%q", args, want)
	}
	for _, f := range []string{"semi", "sub", "tick", "stdin-sub"} {
		if _, err := os.Stat(filepath.Join(out, f)); err == nil {
			t.Errorf("%s was run: a shell read the words", f)
		}
	}
	if stdin, _ := os.ReadFile(filepath.Join(out, "stdin")); !strings.HasPrefix(string(stdin), "PROMPT $(touch") {
		t.Errorf("stdin %q", stdin)
	}
	if env, _ := os.ReadFile(filepath.Join(out, "env")); string(env) != "key= keep=kept\n" {
		t.Errorf("env %q: the AI key must be removed, the rest kept", env)
	}
	if pwd, _ := os.ReadFile(filepath.Join(out, "pwd")); !strings.Contains(string(pwd), filepath.Base(dir)) {
		t.Errorf("ran in %q, want %q", pwd, dir)
	}
}

func TestQuittingEndsACustomCheckerAndItsChild(t *testing.T) {
	t.Cleanup(procgroup.ReopenForTest)
	out := t.TempDir()
	t.Setenv("OUT", out)
	script := standIn(t, "checker", "(trap '' TERM; exec sleep 300) &\necho $! > \"$OUT/child.tmp\"\nmv \"$OUT/child.tmp\" \"$OUT/child\"\nwait\n")
	ended := make(chan error, 1)
	go func() {
		_, err := RunCommand(context.Background(), t.TempDir(), []string{script}, nil, "p")
		ended <- err
	}()
	var child int
	for deadline := time.Now().Add(10 * time.Second); child == 0 && time.Now().Before(deadline); {
		if data, err := os.ReadFile(filepath.Join(out, "child")); err == nil {
			child, _ = strconv.Atoi(strings.TrimSpace(string(data)))
		} else {
			time.Sleep(5 * time.Millisecond)
		}
	}
	if child == 0 {
		t.Fatal("the stand-in never started its child")
	}
	t.Cleanup(func() { _ = syscall.Kill(child, syscall.SIGKILL) })
	procgroup.StopAll()
	select {
	case err := <-ended:
		if err == nil {
			t.Error("the checker reported success after the quit")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the checker was still running 10 seconds after the quit")
	}
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if errors.Is(syscall.Kill(child, 0), syscall.ESRCH) {
			return
		}
	}
	t.Errorf("the child of the checker is still running (pid %d)", child)
}

func TestRunCommandFailures(t *testing.T) {
	ctx := context.Background()
	fails := standIn(t, "fails", "echo working\necho 'quota exceeded' >&2\nexit 3\n")
	if _, err := RunCommand(ctx, t.TempDir(), []string{fails}, nil, "p"); err == nil || !strings.Contains(err.Error(), "quota exceeded") || !strings.HasPrefix(err.Error(), "fails failed") {
		t.Errorf("a failing checker: %v", err)
	}
	silent := standIn(t, "silent", "cat >/dev/null\n")
	if _, err := RunCommand(ctx, t.TempDir(), []string{silent}, nil, "p"); err == nil || !strings.Contains(err.Error(), "printed nothing") {
		t.Errorf("a silent checker: %v", err)
	}
	for _, argv := range [][]string{nil, {""}, {"./checker"}, {"-x"}, {"no-such-checker-" + t.Name()}} {
		if _, err := RunCommand(ctx, t.TempDir(), argv, nil, "p"); err == nil {
			t.Errorf("%q ran", argv)
		}
	}
	slow := standIn(t, "slow", "sleep 30\necho late\n")
	ctx, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := RunCommand(ctx, t.TempDir(), []string{slow}, nil, "p"); err == nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a slow checker: %v", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Error("a stopped checker was waited for")
	}
}

func TestCommandNameMentionsNobody(t *testing.T) {
	for argv, want := range map[string]string{
		"gemini":              "gemini",
		"/opt/bin/my-check_2": "my-check_2",
		"/x/@someone":         "someone",
		"/x/<b>":              "b",
		"/x/@":                "custom checker",
	} {
		if got := CommandName([]string{argv}); got != want {
			t.Errorf("CommandName(%q) = %q, want %q", argv, got, want)
		}
	}
	if got := CommandName([]string{strings.Repeat("a", 100)}); len(got) != 40 {
		t.Errorf("a long name is %d long", len(got))
	}
}

// customRig is a rig whose checker is the custom command "gemini".
func customRig(t *testing.T) *rig {
	r := newRig(t)
	r.cfg.Checker, r.cfg.Command = keys.CheckerCustom, []string{"gemini", "-p", "x"}
	r.env.LookPath = func(name string) (string, error) {
		if name == "gemini" {
			return "/bin/gemini", nil
		}
		return "", errors.New("not found")
	}
	r.env.Custom = func(_ context.Context, dir string, argv, _ []string, stdin string) (string, error) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.ran = append(r.ran, "custom:"+strings.Join(argv, " "))
		if err := r.onceErr["custom"]; err != nil {
			return "", err
		}
		if !strings.HasPrefix(stdin, ReviewPrompt) && !strings.HasPrefix(stdin, Prompt) {
			return "", errors.New("no prompt")
		}
		return "custom findings", nil
	}
	r.env.Git = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if slices.Contains(args, "diff") {
			return []byte("diff --git a/x b/x\n+change\n"), nil
		}
		return nil, nil
	}
	return r
}

// The automatic review uses the checker chosen in Settings: the custom
// command when it is set, found and under the cap; otherwise the Claude
// reviewer, its header saying why. Off is Claude too.
func TestAutoReviewUsesTheChosenChecker(t *testing.T) {
	cases := []struct {
		name   string
		setup  func(r *rig)
		header string
		ran    string
	}{
		{"custom", func(r *rig) {}, "Arbor review (gemini)", "custom:gemini -p x"},
		{"custom not found", func(r *rig) { r.cfg.Command = []string{"nope"} }, "Arbor review (Claude, nope not found)", "Reviewer"},
		{"custom refused", func(r *rig) { r.cfg.Command = []string{"../x"} }, "Arbor review (Claude, custom checker command refused: give the program's name or its full path (starting with /))", "Reviewer"},
		{"no command", func(r *rig) { r.cfg.Command = nil }, "Arbor review (Claude, no custom checker command set)", "Reviewer"},
		{"custom fails", func(r *rig) { r.onceErr["custom"] = errors.New("boom") }, "Arbor review (Claude, gemini did not run)", "custom:gemini -p x,Reviewer"},
		{"cap", func(r *rig) { r.cfg.Limit = 1; _, _, _ = r.ws.TakeOutsideCheck(r.now, 1) }, "Arbor review (Claude, outside check cap reached)", "Reviewer"},
		{"off", func(r *rig) { r.cfg.Checker = keys.CheckerOff }, "Arbor review (Claude, outside checker off)", "Reviewer"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := customRig(t)
			c.setup(r)
			got, err := r.review("pr:a@1")
			if err != nil {
				t.Fatal(err)
			}
			if want := c.header + " <!-- arbor-review:aaa -->"; firstLine(got) != want {
				t.Errorf("header %q, want %q", firstLine(got), want)
			}
			if strings.Join(r.ran, ",") != c.ran {
				t.Errorf("ran %v, want %s", r.ran, c.ran)
			}
			if len(r.codex.execs) != 0 {
				t.Error("Codex ran with another checker chosen")
			}
		})
	}
}

// The decisions-log read uses the chosen checker too: the custom command,
// its name in the log line; off reads nothing.
func TestDecisionsReadUsesTheChosenChecker(t *testing.T) {
	r := customRig(t)
	dir := t.TempDir()
	writeLog(t, dir, "2026-11-26-decisions.md", "DECISION: dropped the cache table")
	ev := r.env.ReadDecisions(context.Background(), lead(dir))
	if len(ev) != 1 || !strings.HasPrefix(ev[0], "gemini read ") || strings.Join(r.ran, ",") != "custom:gemini -p x" || len(r.codex.execs) != 0 {
		t.Fatalf("events %v ran %v", ev, r.ran)
	}
	r = customRig(t)
	r.cfg.Checker = keys.CheckerOff
	if ev := r.env.ReadDecisions(context.Background(), lead(dir)); len(ev) != 0 || len(r.ran) != 0 || r.ws.OutsideUsed(r.now) != 0 {
		t.Errorf("off: events %v ran %v", ev, r.ran)
	}
}

// The custom checker reads an untrusted diff with no sandbox, so it gets no
// credentials: every secret-looking variable is removed, except the names the
// owner lets it read. Ordinary variables stay.
func TestRunCommandDropsSecrets(t *testing.T) {
	secrets := map[string]string{
		"CLAUDE_CODE_OAUTH_TOKEN": "a", "CLAUDE_CODE_MESSAGING_TOKEN": "b", "GH_TOKEN": "c", "GITHUB_TOKEN": "d",
		"AWS_SECRET_ACCESS_KEY": "e", "AWS_PROFILE": "f", "SSH_AUTH_SOCK": "/tmp/agent", "GPG_AGENT_INFO": "g",
		"GOOGLE_APPLICATION_CREDENTIALS": "/x.json", "GITHUB_PAT": "h", "MY_PASSWD": "i", "DB_PASSWORD": "j",
		"NPM_AUTH": "k", "SOME_PRIVATE": "l", "OPENAI_API_KEY": "m", "GEMINI_API_KEY": "allowed",
	}
	keep := map[string]string{"PATTERN": "p", "GIT_AUTHOR_NAME": "n", "LANG": "C", "OUTSIDE_TEST_PLAIN": "1"}
	for k, v := range secrets {
		t.Setenv(k, v)
	}
	for k, v := range keep {
		t.Setenv(k, v)
	}
	script := standIn(t, "envdump", "env\n")
	out, err := RunCommand(context.Background(), t.TempDir(), []string{script}, []string{"GEMINI_API_KEY"}, "p")
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{}
	for _, l := range strings.Split(out, "\n") {
		k, v, _ := strings.Cut(l, "=")
		env[k] = v
	}
	for k := range secrets {
		if _, ok := env[k]; ok && k != "GEMINI_API_KEY" {
			t.Errorf("%s reached the checker", k)
		}
	}
	if env["GEMINI_API_KEY"] != "allowed" {
		t.Error("an allowed name was removed")
	}
	for k, v := range keep {
		if env[k] != v {
			t.Errorf("%s = %q, want %q", k, env[k], v)
		}
	}
}

// A hand-edited command that the Settings box would refuse says the real
// reason, not "not found".
func TestHandEditedCommandSaysTheRealReason(t *testing.T) {
	for _, argv := range [][]string{{"../fakebin/mycheck"}, {"-rf"}} {
		r := customRig(t)
		r.cfg.Command = argv
		c := r.env.Choose(context.Background())
		if c.Outside() || !strings.HasPrefix(c.Why, "custom checker command refused: ") || strings.Contains(c.Why, "not found") {
			t.Errorf("%q: %q", argv, c.Why)
		}
		if _, err := RunCommand(context.Background(), t.TempDir(), argv, nil, "p"); err == nil || strings.Contains(err.Error(), "not found") {
			t.Errorf("RunCommand %q: %v", argv, err)
		}
	}
}

// A comment stays under GitHub's limit: the findings are cut with a plain
// line saying how much was left out, in arbor check and the automatic review.
func TestLongFindingsAreCut(t *testing.T) {
	long := strings.Repeat("é", MaxFindings+123)
	body := CheckComment(Choice{Codex: true}, "aaa", long)
	if n := len([]rune(body)); n > 65000 || !strings.Contains(body, "(cut: 123 more characters)") {
		t.Errorf("arbor check comment: %d runes", n)
	}
	r := newRig(t)
	r.env.Once = func(context.Context, review.Target, workspace.Role) (string, error) { return long, nil }
	got, err := r.review("pr:a@1")
	if err != nil || len([]rune(got)) > 65000 || !strings.Contains(got, "(cut: 123 more characters)") {
		t.Errorf("auto review comment: %d runes, %v", len([]rune(got)), err)
	}
	if review.CapFindings("short") != "short" {
		t.Error("short findings changed")
	}
}
