package codexp

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/llm"
)

// Canned `codex exec --json` lines, shaped like the real ones.
const (
	threadLine  = `{"type":"thread.started","thread_id":"th-new"}`
	turnStart   = `{"type":"turn.started"}`
	messageOK   = `{"type":"item.completed","item":{"id":"item_0","type":"agent_message","text":"Hello there"}}`
	commandItem = `{"type":"item.completed","item":{"id":"item_1","type":"command_execution","command":"ls","aggregated_output":"x","exit_code":0}}`
	noticeItem  = `{"type":"item.completed","item":{"id":"item_2","type":"error","message":"Model metadata not found"}}`
	turnDone    = `{"type":"turn.completed","usage":{"input_tokens":120,"cached_input_tokens":100,"output_tokens":7}}`
)

func messageText2(s string) string {
	return `{"type":"item.completed","item":{"id":"item_9","type":"agent_message","text":"` + s + `"}}`
}

// removedNames are the nine variables that must never reach codex.
var removedNames = []string{
	"OPENAI_API_KEY", "CODEX_API_KEY", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN",
	"GEMINI_API_KEY", "GOOGLE_API_KEY",
	"CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY",
}

// fake is one fake-codex setup: a Provider pointed at testdata/codex plus the
// folder where the script records how it was called.
type fake struct {
	t   *testing.T
	dir string
	p   *Provider
}

// newFake writes the given lines as the fake's output and returns the setup.
func newFake(t *testing.T, lines ...string) *fake {
	t.Helper()
	dir := t.TempDir()
	stream := filepath.Join(dir, "stream.jsonl")
	if err := os.WriteFile(stream, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_DIR", dir)
	t.Setenv("FAKE_STREAM", stream)
	script, err := filepath.Abs("testdata/codex")
	if err != nil {
		t.Fatal(err)
	}
	p, err := New(script, "gpt-6-luna", "low")
	if err != nil {
		t.Fatal(err)
	}
	p.grace = 100 * time.Millisecond
	// The login cache is shared by every Provider; each test starts clean.
	resetLoginCache()
	t.Cleanup(resetLoginCache)
	return &fake{t: t, dir: dir, p: p}
}

// resetLoginCache forgets which codex programs passed the login check.
func resetLoginCache() {
	loginMu.Lock()
	defer loginMu.Unlock()
	loginOK = map[string]bool{}
}

// collect reads every event until the channel closes (failing after 10 s).
func collect(t *testing.T, ch <-chan llm.Event) []llm.Event {
	t.Helper()
	var evs []llm.Event
	timeout := time.After(10 * time.Second)
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				return evs
			}
			evs = append(evs, ev)
		case <-timeout:
			t.Fatal("stream did not close")
		}
	}
}

// run streams a request and collects the events.
func (f *fake) run(req llm.Request) []llm.Event {
	f.t.Helper()
	if req.System == "" {
		req.System = "Be terse."
	}
	return collect(f.t, f.p.Stream(context.Background(), req))
}

// args returns the arguments the fake was started with.
func (f *fake) args() []string {
	f.t.Helper()
	data, err := os.ReadFile(filepath.Join(f.dir, "args"))
	if err != nil {
		f.t.Fatal(err)
	}
	parts := strings.Split(string(data), "\x00")
	return parts[:len(parts)-1] // the data ends with a NUL
}

// stdin returns the prompt the fake received on standard input.
func (f *fake) stdin() string {
	f.t.Helper()
	data, err := os.ReadFile(filepath.Join(f.dir, "stdin"))
	if err != nil {
		f.t.Fatal(err)
	}
	return string(data)
}

// loginCalls is how many times `codex login status` ran.
func (f *fake) loginCalls() int {
	data, _ := os.ReadFile(filepath.Join(f.dir, "login.count"))
	return strings.Count(string(data), "x")
}

func userConv(texts ...string) llm.Conversation {
	var c llm.Conversation
	for i, s := range texts {
		if i%2 == 0 {
			c = c.AddUserText(s)
		} else {
			c = c.AddAssistantText(s)
		}
	}
	return c
}

// last returns the final event.
func last(t *testing.T, evs []llm.Event) llm.Event {
	t.Helper()
	if len(evs) == 0 {
		t.Fatal("no events")
	}
	return evs[len(evs)-1]
}

func hasArg(args []string, want ...string) bool {
	for i := range args {
		if i+len(want) <= len(args) && strings.Join(args[i:i+len(want)], "\x00") == strings.Join(want, "\x00") {
			return true
		}
	}
	return false
}

func TestReplyBecomesTextThenDone(t *testing.T) {
	f := newFake(t, threadLine, turnStart, commandItem, noticeItem, messageOK, turnDone)
	evs := f.run(llm.Request{Conversation: userConv("hi")})
	if len(evs) != 2 {
		t.Fatalf("events = %+v", evs)
	}
	if evs[0].Kind != llm.EventText || evs[0].Text != "Hello there" {
		t.Errorf("first = %+v", evs[0])
	}
	d := evs[1]
	if d.Kind != llm.EventDone || d.Session != "th-new" || d.StopReason != llm.StopFinished {
		t.Errorf("done = %+v", d)
	}
	if d.Usage.InputTokens != 120 || d.Usage.OutputTokens != 7 {
		t.Errorf("usage = %+v", d.Usage)
	}
	if len(d.Message.Blocks) != 1 || d.Message.Blocks[0].Text != "Hello there" || d.Message.Role != llm.RoleAssistant {
		t.Errorf("message = %+v", d.Message)
	}
}

func TestLastAgentMessageIsTheReply(t *testing.T) {
	f := newFake(t, threadLine, messageText2("Let me look."), commandItem, messageOK, turnDone)
	evs := f.run(llm.Request{Conversation: userConv("hi")})
	if evs[0].Text != "Hello there" {
		t.Errorf("text = %q", evs[0].Text)
	}
}

func TestTextIsPassedThroughUnstripped(t *testing.T) {
	raw := `a \u001b[31mred\u001b[0m b`
	f := newFake(t, threadLine, messageText2(raw), turnDone)
	evs := f.run(llm.Request{Conversation: userConv("hi")})
	if !strings.Contains(evs[0].Text, "\x1b[31m") {
		t.Errorf("text was altered: %q", evs[0].Text)
	}
}

func TestOneShotReturnsNoSession(t *testing.T) {
	f := newFake(t, threadLine, messageOK, turnDone)
	d := last(t, f.run(llm.Request{Conversation: userConv("hi"), OneShot: true}))
	if d.Kind != llm.EventDone || d.Session != "" {
		t.Errorf("done = %+v", d)
	}
}

func TestUnknownEventsAndNoiseAreSkipped(t *testing.T) {
	f := newFake(t, "not json at all", `{"type":"future.event","x":1}`, threadLine, `{"type":"item.started","item":{"type":"agent_message","text":"early"}}`, messageOK, turnDone)
	evs := f.run(llm.Request{Conversation: userConv("hi")})
	if len(evs) != 2 || evs[0].Text != "Hello there" {
		t.Fatalf("events = %+v", evs)
	}
}

func TestTurnFailedIsAnError(t *testing.T) {
	f := newFake(t, threadLine, turnStart,
		`{"type":"error","message":"The 'x' model is not supported"}`,
		`{"type":"turn.failed","error":{"message":"The 'x' model is not supported"}}`)
	t.Setenv("FAKE_EXIT", "1")
	evs := f.run(llm.Request{Conversation: userConv("hi")})
	e := last(t, evs)
	if len(evs) != 1 || e.Kind != llm.EventError || !strings.Contains(e.Err.Error(), "model is not supported") {
		t.Fatalf("events = %+v", evs)
	}
}

func TestCompletedWithoutReplyIsAnError(t *testing.T) {
	f := newFake(t, threadLine, commandItem, turnDone)
	e := last(t, f.run(llm.Request{Conversation: userConv("hi")}))
	if e.Kind != llm.EventError || !strings.Contains(e.Err.Error(), "without a reply") {
		t.Fatalf("last = %+v", e)
	}
}

func TestCutOffStreamIsAnErrorWithExitAndStderr(t *testing.T) {
	// The reply text arrived but the turn never completed: not a success.
	f := newFake(t, threadLine, messageOK)
	t.Setenv("FAKE_EXIT", "3")
	t.Setenv("FAKE_STDERR", "stream disconnected")
	evs := f.run(llm.Request{Conversation: userConv("hi")})
	e := last(t, evs)
	if len(evs) != 1 || e.Kind != llm.EventError {
		t.Fatalf("events = %+v", evs)
	}
	for _, want := range []string{"ended unexpectedly", "exit status 3", "stream disconnected"} {
		if !strings.Contains(e.Err.Error(), want) {
			t.Errorf("error %q lacks %q", e.Err, want)
		}
	}
}

func TestNoThreadWithinTimeoutIsAnError(t *testing.T) {
	t.Setenv("FAKE_MODE", "hang")
	f := newFake(t, turnStart) // never says thread.started
	f.p.startTimeout = 200 * time.Millisecond
	e := last(t, f.run(llm.Request{Conversation: userConv("hi")}))
	if e.Kind != llm.EventError || !strings.Contains(e.Err.Error(), "did not start") {
		t.Fatalf("last = %+v", e)
	}
}

func TestArgsPerMode(t *testing.T) {
	tests := []struct {
		name     string
		req      llm.Request
		want     []string // must appear as one run of arguments
		also     []string // must appear somewhere
		wantNot  []string // must not appear anywhere
		wantTail []string // the last arguments
	}{
		{
			name:     "new",
			req:      llm.Request{Conversation: userConv("hi")},
			want:     []string{"exec", "--json", "--skip-git-repo-check", "--ignore-user-config", "-m", "gpt-6-luna", "-c", "model_reasoning_effort=low"},
			wantNot:  []string{"resume", "fork", "--ephemeral", "--last"},
			wantTail: []string{"-"},
		},
		{
			name:     "resume",
			req:      llm.Request{Conversation: userConv("hi"), Session: "th-old"},
			want:     []string{"exec", "resume", "--json"},
			wantNot:  []string{"fork", "--ephemeral", "--last"},
			wantTail: []string{"th-old", "-"},
		},
		{
			name:     "fork",
			req:      llm.Request{Conversation: userConv("hi"), ForkFrom: "th-parent"},
			want:     []string{"exec", "fork", "--json"},
			wantNot:  []string{"resume", "--ephemeral", "--last"},
			wantTail: []string{"th-parent", "-"},
		},
		{
			name:     "fork into another folder puts -C before fork",
			req:      llm.Request{Conversation: userConv("hi"), ForkFrom: "th-parent", Dir: "/work/agent"},
			want:     []string{"exec", "-C", "/work/agent", "fork", "--json"},
			wantNot:  []string{"resume", "--ephemeral", "--last"},
			wantTail: []string{"th-parent", "-"},
		},
		{
			name:     "a folder is ignored without a fork",
			req:      llm.Request{Conversation: userConv("hi"), Dir: "/work/agent"},
			want:     []string{"exec", "--json"},
			wantNot:  []string{"-C", "fork", "resume"},
			wantTail: []string{"-"},
		},
		{
			name:     "one shot",
			req:      llm.Request{Conversation: userConv("hi"), OneShot: true},
			want:     []string{"exec", "--json", "--skip-git-repo-check"},
			also:     []string{"--ephemeral"},
			wantNot:  []string{"resume", "fork", "--last"},
			wantTail: []string{"-"},
		},
		{
			name:     "one shot wins over a session",
			req:      llm.Request{Conversation: userConv("hi"), OneShot: true, Session: "th-old", ForkFrom: "th-p"},
			want:     []string{"exec", "--json"},
			also:     []string{"--ephemeral"},
			wantNot:  []string{"resume", "fork", "th-old", "th-p"},
			wantTail: []string{"-"},
		},
		{
			name:     "resume wins over fork",
			req:      llm.Request{Conversation: userConv("hi"), Session: "th-old", ForkFrom: "th-p"},
			want:     []string{"exec", "resume"},
			wantNot:  []string{"fork", "th-p"},
			wantTail: []string{"th-old", "-"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake(t, threadLine, messageOK, turnDone)
			f.run(tc.req)
			args := f.args()
			if !hasArg(args, tc.want...) {
				t.Errorf("args %q lack run %q", args, tc.want)
			}
			if !hasArg(args, "-c", `sandbox_mode="read-only"`) {
				t.Errorf("args %q lack the read-only sandbox", args)
			}
			for _, a := range tc.also {
				if !hasArg(args, a) {
					t.Errorf("args %q lack %q", args, a)
				}
			}
			for _, bad := range tc.wantNot {
				if hasArg(args, bad) {
					t.Errorf("args %q contain %q", args, bad)
				}
			}
			tail := args[len(args)-len(tc.wantTail):]
			if strings.Join(tail, " ") != strings.Join(tc.wantTail, " ") {
				t.Errorf("args end %q, want %q", tail, tc.wantTail)
			}
			if args[0] != "exec" {
				t.Errorf("first arg = %q", args[0])
			}
		})
	}
}

func TestNoEffortFlagWhenUnset(t *testing.T) {
	f := newFake(t, threadLine, messageOK, turnDone)
	f.p.effort = ""
	f.run(llm.Request{Conversation: userConv("hi")})
	for _, a := range f.args() {
		if strings.Contains(a, "reasoning_effort") {
			t.Errorf("unexpected %q", a)
		}
	}
}

func TestPromptShapePerMode(t *testing.T) {
	conv := userConv("first", "answer", "second")
	t.Run("new flattens the instructions and history", func(t *testing.T) {
		f := newFake(t, threadLine, messageOK, turnDone)
		f.run(llm.Request{System: "Be brief.", Conversation: conv})
		in := f.stdin()
		for _, want := range []string{"Be brief.", "User: first", "Assistant: answer", "second"} {
			if !strings.Contains(in, want) {
				t.Errorf("prompt lacks %q:\n%s", want, in)
			}
		}
	})
	t.Run("resume sends only the newest message", func(t *testing.T) {
		f := newFake(t, threadLine, messageOK, turnDone)
		f.run(llm.Request{System: "Be brief.", Conversation: conv, Session: "th-old"})
		if got := f.stdin(); got != "second" {
			t.Errorf("prompt = %q", got)
		}
	})
	t.Run("fork flattens again", func(t *testing.T) {
		f := newFake(t, threadLine, messageOK, turnDone)
		f.run(llm.Request{System: "Be brief.", Conversation: conv, ForkFrom: "th-p"})
		if in := f.stdin(); !strings.Contains(in, "Be brief.") || !strings.Contains(in, "User: first") {
			t.Errorf("prompt = %q", in)
		}
	})
	t.Run("a single message is sent plain after the instructions", func(t *testing.T) {
		f := newFake(t, threadLine, messageOK, turnDone)
		f.run(llm.Request{System: "S", Conversation: userConv("only")})
		if in := f.stdin(); strings.Contains(in, "Earlier conversation") || !strings.HasSuffix(in, "only") {
			t.Errorf("prompt = %q", in)
		}
	})
}

func TestHugeHistoryGoesThroughStdin(t *testing.T) {
	f := newFake(t, threadLine, messageOK, turnDone)
	big := strings.Repeat("w", 2<<20)
	f.run(llm.Request{Conversation: userConv(big, "ok", "again")})
	if len(f.stdin()) < 2<<20 {
		t.Error("the history was cut")
	}
	for _, a := range f.args() {
		if len(a) > 1000 {
			t.Errorf("a %d byte argument", len(a))
		}
	}
}

func TestPromptNeedsAUserMessage(t *testing.T) {
	f := newFake(t, threadLine, messageOK, turnDone)
	for name, conv := range map[string]llm.Conversation{
		"empty":             nil,
		"ends with the bot": userConv("hi", "hello"),
	} {
		e := last(t, f.run(llm.Request{Conversation: conv}))
		if e.Kind != llm.EventError || !strings.Contains(e.Err.Error(), "no new user message") {
			t.Errorf("%s: last = %+v", name, e)
		}
	}
}

func TestEnvironmentIsStripped(t *testing.T) {
	f := newFake(t, threadLine, messageOK, turnDone)
	for _, name := range removedNames {
		t.Setenv(name, "not-a-real-value")
	}
	t.Setenv("ARBOR_KEEP_ME", "yes")
	f.run(llm.Request{Conversation: userConv("hi")})
	data, err := os.ReadFile(filepath.Join(f.dir, "env"))
	if err != nil {
		t.Fatal(err)
	}
	env := string(data)
	for _, name := range removedNames {
		if strings.Contains(env, name+"=") {
			t.Errorf("%s reached the child", name)
		}
	}
	if !strings.Contains(env, "ARBOR_KEEP_ME=yes") {
		t.Error("ordinary variables must pass through")
	}
	if len(removedNames) != 9 {
		t.Errorf("the list should name nine variables, has %d", len(removedNames))
	}
}

func TestLoginRefusals(t *testing.T) {
	tests := []struct {
		name, text, exit, want string
	}{
		{"not logged in", "Not logged in", "1", "run `codex login`"},
		{"empty output, failure", "", "1", "run `codex login`"},
		{"says logged in but exits non-zero", "Logged in using ChatGPT", "2", "run `codex login`"},
		{"api key login", "Logged in using an API key", "0", "bills the API"},
		{"exit 0 but not a ChatGPT login", "Logged in using something new", "0", "something new"},
		{"exit 0 and silent", "", "0", "run `codex login`"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake(t, threadLine, messageOK, turnDone)
			t.Setenv("FAKE_LOGIN_TEXT", tc.text)
			t.Setenv("FAKE_LOGIN_EXIT", tc.exit)
			evs := f.run(llm.Request{Conversation: userConv("hi")})
			e := last(t, evs)
			if len(evs) != 1 || e.Kind != llm.EventError || !strings.Contains(e.Err.Error(), tc.want) {
				t.Fatalf("events = %+v", evs)
			}
			if _, err := os.Stat(filepath.Join(f.dir, "args")); err == nil {
				t.Error("codex exec must not run when the login check fails")
			}
		})
	}
}

func TestLoginIsCheckedOncePerRunAcrossProviders(t *testing.T) {
	f := newFake(t, threadLine, messageOK, turnDone)
	f.run(llm.Request{Conversation: userConv("one")})
	// The app builds a new Provider for each turn; the check must survive that.
	second, err := New(f.p.binary, "gpt-6-luna", "low")
	if err != nil {
		t.Fatal(err)
	}
	collect(t, second.Stream(context.Background(), llm.Request{System: "s", Conversation: userConv("two")}))
	if n := f.loginCalls(); n != 1 {
		t.Errorf("login status ran %d times, want 1", n)
	}
}

func TestLoginCheckGetsACleanEnvironment(t *testing.T) {
	f := newFake(t, threadLine, messageOK, turnDone)
	for _, name := range removedNames {
		t.Setenv(name, "not-a-real-value")
	}
	f.run(llm.Request{Conversation: userConv("hi")})
	data, err := os.ReadFile(filepath.Join(f.dir, "login.env"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range removedNames {
		if strings.Contains(string(data), name+"=") {
			t.Errorf("%s reached codex login status", name)
		}
	}
}

func TestEmptyFinalMessageIsNoReply(t *testing.T) {
	f := newFake(t, threadLine, messageOK, messageText2(""), turnDone)
	e := last(t, f.run(llm.Request{Conversation: userConv("hi")}))
	if e.Kind != llm.EventError || !strings.Contains(e.Err.Error(), "without a reply") {
		t.Fatalf("last = %+v", e)
	}
}

func TestSkippedOverCapLineAfterTextIsAnError(t *testing.T) {
	huge := `{"type":"item.completed","item":{"type":"command_execution","aggregated_output":"` + strings.Repeat("x", 50_000) + `"}}`
	f := newFake(t, threadLine, messageOK, huge, turnDone)
	f.p.maxLine = 10_000
	e := last(t, f.run(llm.Request{Conversation: userConv("hi")}))
	if e.Kind != llm.EventError || !strings.Contains(e.Err.Error(), "larger than Arbor accepts") {
		t.Fatalf("last = %+v", e)
	}
}

func TestFailedLoginIsCheckedAgain(t *testing.T) {
	f := newFake(t, threadLine, messageOK, turnDone)
	t.Setenv("FAKE_LOGIN_EXIT", "1")
	f.run(llm.Request{Conversation: userConv("one")})
	f.run(llm.Request{Conversation: userConv("two")})
	if n := f.loginCalls(); n != 2 {
		t.Errorf("login status ran %d times, want 2", n)
	}
}

func TestLoginStatusFunction(t *testing.T) {
	script, _ := filepath.Abs("testdata/codex")
	t.Setenv("FAKE_DIR", t.TempDir())
	if err := LoginStatus(context.Background(), script); err != nil {
		t.Errorf("logged in: %v", err)
	}
	t.Setenv("FAKE_LOGIN_EXIT", "1")
	if err := LoginStatus(context.Background(), script); !errors.Is(err, ErrNotLoggedIn) {
		t.Errorf("not logged in: %v", err)
	}
	if err := LoginStatus(context.Background(), "/no/such/codex-binary"); err != ErrNotInstalled {
		t.Errorf("missing: %v", err)
	}
}

func TestLongLineAndOutputCaps(t *testing.T) {
	t.Run("a very long line is skipped, not fatal", func(t *testing.T) {
		huge := strings.Repeat("x", 200_000)
		f := newFake(t, threadLine, messageText2(huge), messageOK, turnDone)
		f.p.maxLine = 10_000
		evs := f.run(llm.Request{Conversation: userConv("hi")})
		if len(evs) != 2 || evs[0].Text != "Hello there" {
			t.Fatalf("events = %+v", evs)
		}
	})
	t.Run("a long line below the cap is read whole", func(t *testing.T) {
		big := strings.Repeat("y", 100_000) // bigger than bufio's buffer
		f := newFake(t, threadLine, messageText2(big), turnDone)
		evs := f.run(llm.Request{Conversation: userConv("hi")})
		if len(evs) != 2 || len(evs[0].Text) != 100_000 {
			t.Fatalf("got %d events", len(evs))
		}
	})
	t.Run("too much output is an error", func(t *testing.T) {
		f := newFake(t, threadLine, messageText2(strings.Repeat("z", 5000)), turnDone)
		f.p.maxOutput = 2000
		e := last(t, f.run(llm.Request{Conversation: userConv("hi")}))
		if e.Kind != llm.EventError || !strings.Contains(e.Err.Error(), "larger than Arbor accepts") {
			t.Fatalf("last = %+v", e)
		}
	})
}

func TestCancelKillsProcessAndChild(t *testing.T) {
	t.Setenv("FAKE_MODE", "hang")
	f := newFake(t, threadLine, turnStart)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := f.p.Stream(ctx, llm.Request{System: "s", Conversation: userConv("hi")})

	pid := readPID(t, f.dir, "child.pid") // the child exists now
	self := readPID(t, f.dir, "self.pid")
	start := time.Now()
	cancel()
	for range ch { // drain until the channel closes
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("channel took %v to close", d)
	}
	waitGone(t, pid, time.Second)
	waitGone(t, self, time.Second)
}

// readPID waits for the fake to write a pid file and returns the pid.
func readPID(t *testing.T, dir, name string) int {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if pid, perr := strconv.Atoi(strings.TrimSpace(string(data))); err == nil && perr == nil {
			return pid
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("fake never wrote %s", name)
	return 0
}

// waitGone fails unless the process no longer exists within d. Signal 0 only
// checks that the process exists.
func waitGone(t *testing.T, pid int, d time.Duration) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if syscall.Kill(pid, 0) != nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Errorf("process %d is still running", pid)
	_ = syscall.Kill(pid, syscall.SIGKILL) // do not leave it behind
}

func TestNewErrorsWhenCodexIsMissing(t *testing.T) {
	if _, err := New("/no/such/codex-binary", "", ""); err != ErrNotInstalled {
		t.Errorf("err = %v", err)
	}
}

func TestNameAndModel(t *testing.T) {
	p, err := New("testdata/codex", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if p.Name() != "codex" || p.Model() != DefaultModel {
		t.Errorf("name %q model %q", p.Name(), p.Model())
	}
}
