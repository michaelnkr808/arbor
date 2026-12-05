package codexcli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// These tests run the fake codex script in testdata. They never start the
// real Codex and never reach a model.

// fake is a Client wired to the fake script plus the folder the script writes
// what it saw into.
type fake struct {
	*Client
	dir string
}

// newFake makes a Client that runs the fake script.
func newFake(t *testing.T) *fake {
	t.Helper()
	bin, err := filepath.Abs("testdata/fake-codex.sh")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Setenv("FAKE_CODEX_DIR", dir)
	c := New()
	c.Bin = bin
	c.Timeout = 10 * time.Second
	c.QuickTimeout = 10 * time.Second
	return &fake{Client: c, dir: dir}
}

// saw reads one of the files the fake wrote, as lines.
func (f *fake) saw(t *testing.T, name string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(f.dir, name))
	if err != nil {
		t.Fatal(err)
	}
	text := strings.TrimRight(string(data), "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

// events points the fake at a file holding these lines as its output.
func events(t *testing.T, lines ...string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "events.jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_CODEX_EVENTS", path)
}

func TestExecExactArgs(t *testing.T) {
	cases := []struct {
		name string
		opts ExecOptions
		want []string
	}{
		{"new", ExecOptions{Prompt: "hi"}, []string{"exec", "--json", "-"}},
		{"model effort", ExecOptions{Prompt: "hi", Model: "gpt-6-luna", Effort: "low"},
			[]string{"exec", "--json", "-m", "gpt-6-luna", "-c", "model_reasoning_effort=low", "-"}},
		{"ephemeral", ExecOptions{Prompt: "hi", Ephemeral: true}, []string{"exec", "--json", "--ephemeral", "-"}},
		{"resume", ExecOptions{Prompt: "hi", Resume: "abc-123"}, []string{"exec", "resume", "--json", "abc-123", "-"}},
		{"resume with model", ExecOptions{Prompt: "hi", Resume: "abc-123", Model: "m"},
			[]string{"exec", "resume", "--json", "-m", "m", "abc-123", "-"}},
		{"fork", ExecOptions{Prompt: "hi", Fork: "abc-123"}, []string{"exec", "fork", "--json", "abc-123", "-"}},
	}
	for _, c := range cases {
		f := newFake(t)
		if _, err := f.Exec(context.Background(), c.opts); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := f.saw(t, "args"); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
		for _, a := range f.saw(t, "args") {
			if a == "--last" || strings.Contains(a, "dangerously") {
				t.Errorf("%s: forbidden flag %q", c.name, a)
			}
		}
	}
}

func TestExecPromptGoesOnStdinNotArgs(t *testing.T) {
	f := newFake(t)
	prompt := "line one\nline two with 'quotes' and $dollars"
	if _, err := f.Exec(context.Background(), ExecOptions{Prompt: prompt}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(f.saw(t, "stdin"), "\n"); got != prompt {
		t.Errorf("stdin = %q, want %q", got, prompt)
	}
	for _, a := range f.saw(t, "args") {
		if strings.Contains(a, "line one") {
			t.Errorf("the prompt reached the command line: %q", a)
		}
	}
}

func TestExecRunsInDir(t *testing.T) {
	f := newFake(t)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Exec(context.Background(), ExecOptions{Prompt: "hi", Dir: dir}); err != nil {
		t.Fatal(err)
	}
	if got := f.saw(t, "cwd"); len(got) != 1 || got[0] != dir {
		t.Errorf("cwd = %q, want %q", got, dir)
	}
}

func TestExecRefusesBadOptions(t *testing.T) {
	f := newFake(t)
	cases := map[string]ExecOptions{
		"no prompt":      {},
		"both":           {Prompt: "x", Resume: "a", Fork: "b"},
		"flag as id":     {Prompt: "x", Resume: "--last"},
		"flag as model":  {Prompt: "x", Model: "-m"},
		"flag as effort": {Prompt: "x", Effort: "--x"},
		"space in id":    {Prompt: "x", Fork: "a b"},
	}
	for name, o := range cases {
		if _, err := f.Exec(context.Background(), o); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if _, err := os.Stat(filepath.Join(f.dir, "args")); err == nil {
		t.Error("a refused call still started codex")
	}
}

func TestExecParsesFinalTextAndThread(t *testing.T) {
	f := newFake(t)
	events(t,
		`{"type":"thread.started","thread_id":"aaaa-bbbb"}`,
		`{"type":"turn.started"}`,
		`{"type":"item.completed","item":{"id":"item_0","type":"agent_message","text":"first thought"}}`,
		`{"type":"item.started","item":{"id":"item_1","type":"command_execution","command":"ls"}}`,
		`not json at all`,
		`{"type":"item.completed","item":{"id":"item_1","type":"command_execution","command":"ls","aggregated_output":"x","exit_code":0}}`,
		`{"type":"future.event","extra":{"nested":[1,2]}}`,
		`{"type":"item.completed","item":{"id":"item_2","type":"agent_message","text":"the final answer"}}`,
		`{"type":"turn.completed","usage":{"input_tokens":5}}`,
	)
	res, err := f.Exec(context.Background(), ExecOptions{Prompt: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "the final answer" || res.ThreadID != "aaaa-bbbb" {
		t.Errorf("result = %+v", res)
	}
	if res.Events != 8 { // every valid JSON line with a type; "not json" is not counted
		t.Errorf("events = %d, want 8", res.Events)
	}
}

func TestExecDefaultEvents(t *testing.T) {
	f := newFake(t)
	res, err := f.Exec(context.Background(), ExecOptions{Prompt: "hi"})
	if err != nil || res.Text != "ok" || res.ThreadID != "11111111-2222-3333-4444-555555555555" {
		t.Errorf("res = %+v, err = %v", res, err)
	}
}

func TestExecTurnFailedIsAnError(t *testing.T) {
	f := newFake(t)
	events(t,
		`{"type":"thread.started","thread_id":"t1"}`,
		`{"type":"error","message":"Reconnecting... 1/5"}`,
		`{"type":"turn.failed","error":{"message":"The 'bogus' model is not supported"}}`,
	)
	t.Setenv("FAKE_CODEX_EXIT", "1")
	t.Setenv("FAKE_CODEX_STDERR", "some noise")
	res, err := f.Exec(context.Background(), ExecOptions{Prompt: "hi"})
	if err == nil || !strings.Contains(err.Error(), "'bogus' model is not supported") {
		t.Fatalf("err = %v", err)
	}
	if res.ThreadID != "t1" {
		t.Errorf("thread id lost: %+v", res)
	}
}

func TestExecTurnFailedWithExitZeroIsStillAnError(t *testing.T) {
	f := newFake(t)
	events(t, `{"type":"turn.failed","error":{"message":"nope"}}`)
	if _, err := f.Exec(context.Background(), ExecOptions{Prompt: "hi"}); err == nil || err.Error() != "nope" {
		t.Errorf("err = %v", err)
	}
}

func TestExecNoReplyIsAnError(t *testing.T) {
	f := newFake(t)
	events(t, `{"type":"thread.started","thread_id":"t1"}`, `{"type":"turn.completed"}`)
	_, err := f.Exec(context.Background(), ExecOptions{Prompt: "hi"})
	if err == nil || !strings.Contains(err.Error(), "without a reply") {
		t.Errorf("err = %v", err)
	}
}

func TestExecErrorCarriesStderrTail(t *testing.T) {
	f := newFake(t)
	events(t) // no events at all
	t.Setenv("FAKE_CODEX_EXIT", "2")
	t.Setenv("FAKE_CODEX_STDERR", "Reading additional input from stdin...\n\x1b[31mauth required\x1b[0m")
	_, err := f.Exec(context.Background(), ExecOptions{Prompt: "hi"})
	if err == nil || err.Error() != "auth required" {
		t.Errorf("err = %v, want just the cleaned stderr line", err)
	}
}

func TestExecKeepsTextAcrossSplitLines(t *testing.T) {
	// The log must cope with a line arriving in pieces.
	log := &eventLog{}
	line := `{"type":"item.completed","item":{"type":"agent_message","text":"whole"}}` + "\n"
	for i := 0; i < len(line); i += 7 {
		end := min(i+7, len(line))
		if _, err := log.Write([]byte(line[i:end])); err != nil {
			t.Fatal(err)
		}
	}
	log.flush()
	if log.text != "whole" {
		t.Errorf("text = %q", log.text)
	}
}

func TestEventLogSkipsHugeLinesAndCapsReply(t *testing.T) {
	log := &eventLog{}
	huge := `{"type":"item.completed","item":{"type":"command_execution","aggregated_output":"` + strings.Repeat("x", maxLine+10) + `"}}` + "\n"
	log.Write([]byte(huge))
	log.Write([]byte(`{"type":"item.completed","item":{"type":"agent_message","text":"` + strings.Repeat("y", maxReply+100) + `"}}` + "\n"))
	if log.events != 1 {
		t.Errorf("events = %d, want 1 (the huge line skipped)", log.events)
	}
	if len(log.text) != maxReply {
		t.Errorf("reply length = %d, want %d", len(log.text), maxReply)
	}
}

func TestEventLogFlushReadsLastLineWithoutNewline(t *testing.T) {
	log := &eventLog{}
	log.Write([]byte(`{"type":"thread.started","thread_id":"zz"}`))
	log.flush()
	if log.threadID != "zz" {
		t.Errorf("thread id = %q", log.threadID)
	}
}

func TestReviewExactArgs(t *testing.T) {
	cases := []struct {
		name string
		opts ReviewOptions
		want []string
	}{
		{"base", ReviewOptions{Base: "main"}, []string{"exec", "review", "--json", "-c", `sandbox_mode="read-only"`, "-c", `approval_policy="never"`, "--base", "main"}},
		{"base with slash", ReviewOptions{Base: "origin/main"}, []string{"exec", "review", "--json", "-c", `sandbox_mode="read-only"`, "-c", `approval_policy="never"`, "--base", "origin/main"}},
		{"commit", ReviewOptions{Commit: "abc1234"}, []string{"exec", "review", "--json", "-c", `sandbox_mode="read-only"`, "-c", `approval_policy="never"`, "--commit", "abc1234"}},
		{"uncommitted", ReviewOptions{Uncommitted: true}, []string{"exec", "review", "--json", "-c", `sandbox_mode="read-only"`, "-c", `approval_policy="never"`, "--uncommitted"}},
		{"model effort ephemeral", ReviewOptions{Base: "main", Model: "m", Effort: "low", Ephemeral: true},
			[]string{"exec", "review", "--json", "-c", `sandbox_mode="read-only"`, "-c", `approval_policy="never"`, "--ephemeral", "-m", "m", "-c", "model_reasoning_effort=low", "--base", "main"}},
		{"prompt on stdin", ReviewOptions{Base: "main", Prompt: "focus on tests"},
			[]string{"exec", "review", "--json", "-c", `sandbox_mode="read-only"`, "-c", `approval_policy="never"`, "--base", "main", "-"}},
	}
	for _, c := range cases {
		f := newFake(t)
		events(t,
			`{"type":"thread.started","thread_id":"r1"}`,
			`{"type":"item.completed","item":{"type":"agent_message","text":"- [P1] a finding"}}`,
		)
		text, err := f.Review(context.Background(), c.opts)
		if err != nil || text != "- [P1] a finding" {
			t.Fatalf("%s: %q, %v", c.name, text, err)
		}
		if got := f.saw(t, "args"); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

func TestReviewFullReturnsThreadForCleanup(t *testing.T) {
	f := newFake(t)
	events(t,
		`{"type":"thread.started","thread_id":"r1"}`,
		`{"type":"item.completed","item":{"type":"agent_message","text":"fine"}}`,
	)
	res, err := f.ReviewFull(context.Background(), ReviewOptions{Uncommitted: true})
	if err != nil || res.ThreadID != "r1" || res.Text != "fine" {
		t.Errorf("res = %+v, err = %v", res, err)
	}
}

func TestReviewRefusesBadTargets(t *testing.T) {
	f := newFake(t)
	cases := map[string]ReviewOptions{
		"none":           {},
		"two":            {Base: "main", Uncommitted: true},
		"flag as base":   {Base: "--x"},
		"space in base":  {Base: "a b"},
		"flag as commit": {Commit: "--x"},
		"non-hex commit": {Commit: "main"},
	}
	for name, o := range cases {
		if _, err := f.Review(context.Background(), o); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestDeleteExactArgs(t *testing.T) {
	f := newFake(t)
	if err := f.Delete(context.Background(), "abc-123"); err != nil {
		t.Fatal(err)
	}
	want := []string{"delete", "--force", "abc-123"}
	if got := f.saw(t, "args"); !reflect.DeepEqual(got, want) {
		t.Errorf("args = %q", got)
	}
	if err := f.Delete(context.Background(), "--all"); err == nil {
		t.Error("a flag was accepted as a session id")
	}
}

func TestLoginStatus(t *testing.T) {
	f := newFake(t)
	in, text, err := f.LoginStatus(context.Background())
	if err != nil || !in || text != "Logged in using ChatGPT" {
		t.Errorf("logged in: %v %q %v", in, text, err)
	}
	if got := f.saw(t, "args"); !reflect.DeepEqual(got, []string{"login", "status"}) {
		t.Errorf("args = %q", got)
	}

	t.Setenv("FAKE_CODEX_LOGIN_TEXT", "Not logged in")
	t.Setenv("FAKE_CODEX_EXIT", "1")
	in, text, err = f.LoginStatus(context.Background())
	if err != nil || in || text != "Not logged in" {
		t.Errorf("exit 1: %v %q %v", in, text, err)
	}

	t.Setenv("FAKE_CODEX_EXIT", "0") // even a polite exit code, the words win
	in, _, err = f.LoginStatus(context.Background())
	if err != nil || in {
		t.Errorf("not logged in with exit 0 was read as logged in")
	}
}

func TestAvailableAndMissing(t *testing.T) {
	c := &Client{Bin: filepath.Join(t.TempDir(), "missing"), Timeout: time.Second, QuickTimeout: time.Second}
	if c.Available() {
		t.Error("a missing program is available")
	}
	_, err := c.Exec(context.Background(), ExecOptions{Prompt: "hi"})
	if !errors.Is(err, ErrNotInstalled) {
		t.Errorf("Exec err = %v", err)
	}
	if _, _, err := c.LoginStatus(context.Background()); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("LoginStatus err = %v", err)
	}
	if !newFake(t).Available() {
		t.Error("the fake is not available")
	}
}

func TestTimeout(t *testing.T) {
	f := newFake(t)
	f.Timeout = 200 * time.Millisecond
	t.Setenv("FAKE_CODEX_SLEEP", "30")
	start := time.Now()
	_, err := f.Exec(context.Background(), ExecOptions{Prompt: "hi"})
	var e *Error
	if !errors.As(err, &e) || !e.TimedOut {
		t.Fatalf("err = %v, want a timeout", err)
	}
	if !strings.Contains(err.Error(), "took too long") {
		t.Errorf("message = %q", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Errorf("the timeout took %v", time.Since(start))
	}
}

func TestCancel(t *testing.T) {
	f := newFake(t)
	t.Setenv("FAKE_CODEX_SLEEP", "30")
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(200 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	_, err := f.Exec(ctx, ExecOptions{Prompt: "hi"})
	var e *Error
	if !errors.As(err, &e) || !e.Canceled || e.TimedOut {
		t.Fatalf("err = %v, want a cancel", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Errorf("the cancel took %v", time.Since(start))
	}
}

// keyNames is written out in full on purpose, not taken from the package's
// own keyVariables, so that shrinking that list by mistake fails the tests.
var keyNames = []string{
	"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "OPENAI_API_KEY", "GEMINI_API_KEY",
	"GOOGLE_API_KEY", "CODEX_API_KEY", "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX",
	"CLAUDE_CODE_USE_FOUNDRY",
}

func TestEnvironmentIsStrippedOnEveryCall(t *testing.T) {
	for _, name := range keyNames {
		t.Setenv(name, "not-a-real-value")
	}
	t.Setenv("ARBOR_KEEP_ME", "yes")
	f := newFake(t)
	ctx := context.Background()
	calls := map[string]func() error{
		"Exec":        func() error { _, err := f.Exec(ctx, ExecOptions{Prompt: "hi"}); return err },
		"Review":      func() error { _, err := f.Review(ctx, ReviewOptions{Base: "main"}); return err },
		"LoginStatus": func() error { _, _, err := f.LoginStatus(ctx); return err },
		"Delete":      func() error { return f.Delete(ctx, "abc") },
	}
	for what, run := range calls {
		if err := run(); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		seen := strings.Join(f.saw(t, "env"), "\n")
		for _, name := range keyNames {
			if strings.Contains(seen, name) {
				t.Errorf("%s: %s reached the child", what, name)
			}
		}
		if !strings.Contains(seen, "ARBOR_KEEP_ME") {
			t.Errorf("%s: an ordinary variable was removed", what)
		}
	}
}

func TestStripEscapes(t *testing.T) {
	in := "\x1b[31mred\x1b[0m \x1b]0;title\x07ok\x00\r"
	if got := stripEscapes(in); got != "red ok" {
		t.Errorf("got %q", got)
	}
}

// A turn that must change nothing runs in Codex's read-only sandbox, in a
// folder that need not be a repository.
func TestExecReadOnlyArgs(t *testing.T) {
	got, err := execArgs(ExecOptions{Prompt: "hi", Ephemeral: true, Sandbox: "read-only", SkipGitCheck: true, DisableShell: true})
	want := []string{"exec", "--json", "--ephemeral", "--sandbox", "read-only", "--skip-git-repo-check", "--disable", "shell_tool", "-"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("args %v, %v", got, err)
	}
	if _, err := execArgs(ExecOptions{Prompt: "hi", Sandbox: "read-only; rm"}); err == nil {
		t.Error("an odd sandbox name was allowed")
	}
}

func TestLimitsNear(t *testing.T) {
	cases := []struct {
		l    Limits
		want bool
	}{
		{Limits{}, false},
		{Limits{Primary: &Window{UsedPercent: 89}}, false},
		{Limits{Primary: &Window{UsedPercent: 90}}, true},
		{Limits{Primary: &Window{UsedPercent: 5}, Secondary: &Window{UsedPercent: 100}}, true},
	}
	for _, c := range cases {
		if got := c.l.Near(90); got != c.want {
			t.Errorf("%+v near: %v", c.l, got)
		}
	}
}
