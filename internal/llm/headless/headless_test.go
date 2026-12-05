package headless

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

// Canned stream-json lines, shaped like the real ones from claude -p.
const (
	initOK    = `{"type":"system","subtype":"init","apiKeySource":"none","session_id":"s-init"}`
	initKey   = `{"type":"system","subtype":"init","apiKeySource":"ANTHROPIC_API_KEY","session_id":"s-init"}`
	hookLine  = `{"type":"system","subtype":"hook_started","hook_name":"x"}`
	msgStart  = `{"type":"stream_event","event":{"type":"message_start","message":{"role":"assistant"}}}`
	textStart = `{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}}`
	blockStop = `{"type":"stream_event","event":{"type":"content_block_stop","index":0}}`
	resultOK  = `{"type":"result","subtype":"success","is_error":false,"stop_reason":"end_turn","session_id":"s-new","result":"Hello there","usage":{"input_tokens":2,"cache_creation_input_tokens":600,"cache_read_input_tokens":40,"output_tokens":10}}`
	rateLimit = `{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","resetsAt":1794268800,"rateLimitType":"seven_day","unifiedWindows":{"seven_day":{"utilization":0.25,"resetsAt":1794268800,"status":"allowed"}}}}`
)

func textDelta(s string) string {
	return `{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"` + s + `"}}}`
}

// fake is one fake-claude setup: a Provider pointed at testdata/claude plus
// the folder where the script records how it was called.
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
	script, err := filepath.Abs("testdata/claude")
	if err != nil {
		t.Fatal(err)
	}
	p, err := New(script, "haiku", "")
	if err != nil {
		t.Fatal(err)
	}
	p.grace = 100 * time.Millisecond
	return &fake{t: t, dir: dir, p: p}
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

func kinds(evs []llm.Event) []llm.EventKind {
	var ks []llm.EventKind
	for _, e := range evs {
		ks = append(ks, e.Kind)
	}
	return ks
}

func hasArg(args []string, want ...string) bool {
	for i := range args {
		if i+len(want) <= len(args) && strings.Join(args[i:i+len(want)], "\x00") == strings.Join(want, "\x00") {
			return true
		}
	}
	return false
}

func TestEventMapping(t *testing.T) {
	f := newFake(t, hookLine, initOK, msgStart, textStart, textDelta("Hello"), textDelta(" there"), blockStop, rateLimit, resultOK)
	evs := f.run(llm.Request{Conversation: userConv("hi")})
	want := []llm.EventKind{llm.EventText, llm.EventText, llm.EventUsage, llm.EventDone}
	got := kinds(evs)
	if len(got) != len(want) {
		t.Fatalf("kinds = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("kinds = %v, want %v", got, want)
		}
	}
	if evs[0].Text != "Hello" || evs[1].Text != " there" {
		t.Errorf("text events = %q %q", evs[0].Text, evs[1].Text)
	}
	w := evs[2].Window
	if w.Label != "week" || w.Used != 0.25 || w.ResetsAt.Unix() != 1794268800 {
		t.Errorf("window = %+v", w)
	}
	done := evs[3]
	if done.Session != "s-new" || done.StopReason != llm.StopFinished {
		t.Errorf("done = session %q stop %q", done.Session, done.StopReason)
	}
	if len(done.Message.Blocks) != 1 || done.Message.Blocks[0].Text != "Hello there" {
		t.Errorf("message = %+v", done.Message)
	}
	if done.Usage.InputTokens != 642 || done.Usage.OutputTokens != 10 {
		t.Errorf("usage = %+v", done.Usage)
	}
}

func TestThinkingShowsIndicator(t *testing.T) {
	think := `{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}}`
	thinkDelta := `{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":""}}}`
	f := newFake(t, initOK, msgStart, think, thinkDelta, blockStop, resultOK)
	evs := f.run(llm.Request{Conversation: userConv("hi")})
	if len(evs) != 2 || evs[0].Kind != llm.EventThinking || evs[0].Text != "" {
		t.Fatalf("events = %+v", evs)
	}
}

func toolLines() []string {
	return []string{
		initOK, msgStart,
		`{"type":"stream_event","event":{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"tu1","name":"mcp__arbor__read_file"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"path\":"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"\"a.go\"}"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_stop","index":1}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"tu1","content":"x"}]}}`,
		resultOK,
	}
}

func TestToolUseIsInformationalWithoutTools(t *testing.T) {
	f := newFake(t, toolLines()...)
	evs := f.run(llm.Request{Conversation: userConv("hi")})
	if len(evs) != 3 || evs[0].Kind != llm.EventToolUse || evs[1].Kind != llm.EventToolResult {
		t.Fatalf("events = %+v", evs)
	}
	if evs[0].ToolUse.Name != "read_file" || string(evs[0].ToolUse.Input) != `{"path":"a.go"}` {
		t.Errorf("tool use = %+v", evs[0].ToolUse)
	}
	done := evs[2]
	if done.StopReason != llm.StopFinished {
		t.Errorf("stop = %q, want finished", done.StopReason)
	}
	for _, b := range done.Message.Blocks {
		if b.Kind == llm.BlockToolUse {
			t.Errorf("tool_use leaked into Done.Message")
		}
	}
}

func TestToolUseNeverMakesStopToolUse(t *testing.T) {
	// Even when the raw stop reason is tool_use, Claude Code already ran the
	// call: the turn is finished.
	lines := toolLines()
	lines[len(lines)-1] = strings.Replace(resultOK, `"end_turn"`, `"tool_use"`, 1)
	f := newFake(t, lines...)
	evs := f.run(llm.Request{Conversation: userConv("hi")})
	done := last(t, evs)
	if done.StopReason != llm.StopFinished || done.RawStopReason != "tool_use" {
		t.Fatalf("stop = %q raw %q", done.StopReason, done.RawStopReason)
	}
	for _, b := range done.Message.Blocks {
		if b.Kind == llm.BlockToolUse {
			t.Errorf("tool_use in Done.Message")
		}
	}
}

func TestTextOfSeveralMessagesIsSeparated(t *testing.T) {
	f := newFake(t, initOK, msgStart, textStart, textDelta("one"), blockStop, msgStart, textStart, textDelta("two"), blockStop, resultOK)
	evs := f.run(llm.Request{Conversation: userConv("hi")})
	done := last(t, evs)
	if got := done.Message.Blocks[0].Text; got != "one\ntwo" {
		t.Errorf("message text = %q", got)
	}
	var streamed string
	for _, e := range evs {
		streamed += e.Text
	}
	if streamed != "one\ntwo" {
		t.Errorf("streamed text = %q", streamed)
	}
}

func TestHugeHistoryGoesThroughStdin(t *testing.T) {
	// 1.5 MiB would not fit on a macOS command line.
	big := strings.Repeat("h", 1_500_000)
	f := newFake(t, initOK, msgStart, textStart, textDelta("ok"), blockStop, resultOK)
	evs := f.run(llm.Request{Conversation: userConv(big, "answer", "next")})
	if last(t, evs).Kind != llm.EventDone {
		t.Fatalf("last = %+v", last(t, evs))
	}
	if got := f.stdin(); len(got) < 1_500_000 || !strings.Contains(got, "New message from the user:\nnext") {
		t.Errorf("stdin has %d bytes", len(got))
	}
}

func TestExitStatusIsInTheEndedMessage(t *testing.T) {
	t.Setenv("FAKE_EXIT", "3")
	t.Setenv("FAKE_STDERR", "Not logged in")
	f := newFake(t, initOK)
	e := last(t, f.run(llm.Request{Conversation: userConv("hi")}))
	if e.Kind != llm.EventError || !strings.Contains(e.Err.Error(), "exit status 3") || !strings.Contains(e.Err.Error(), "Not logged in") {
		t.Fatalf("last = %+v", e)
	}
}

func TestResultErrors(t *testing.T) {
	cases := map[string]string{
		"is_error": `{"type":"result","subtype":"success","is_error":true,"result":"Usage limit reached","session_id":"s"}`,
		"subtype":  `{"type":"result","subtype":"error_during_execution","is_error":false,"errors":["No conversation found with session ID: zzz"],"session_id":"s"}`,
	}
	wantText := map[string]string{"is_error": "Usage limit reached", "subtype": "No conversation found"}
	for name, res := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFake(t, initOK, res)
			evs := f.run(llm.Request{Conversation: userConv("hi")})
			e := last(t, evs)
			if e.Kind != llm.EventError || !strings.Contains(e.Err.Error(), wantText[name]) {
				t.Fatalf("last event = %+v", e)
			}
		})
	}
}

func TestMaxTokensStopReason(t *testing.T) {
	res := strings.Replace(resultOK, `"end_turn"`, `"max_tokens"`, 1)
	f := newFake(t, initOK, res)
	if e := last(t, f.run(llm.Request{Conversation: userConv("hi")})); e.StopReason != llm.StopMaxTokens {
		t.Errorf("stop = %q", e.StopReason)
	}
}

func TestUnknownEventsAndNoiseAreSkipped(t *testing.T) {
	f := newFake(t, initOK, `{"type":"brand_new_thing","x":1}`, `not json at all`, `{"type":"system","subtype":"thinking_tokens"}`, msgStart, textStart, textDelta("ok"), resultOK)
	evs := f.run(llm.Request{Conversation: userConv("hi")})
	if len(evs) != 2 || evs[0].Text != "ok" || evs[1].Kind != llm.EventDone {
		t.Fatalf("events = %+v", evs)
	}
}

func TestCutOffStreamIsAnError(t *testing.T) {
	f := newFake(t, initOK, msgStart, textStart, textDelta("par"))
	t.Setenv("FAKE_STDERR", "\x1b[31mboom happened\x1b[0m")
	evs := f.run(llm.Request{Conversation: userConv("hi")})
	e := last(t, evs)
	if e.Kind != llm.EventError || !strings.Contains(e.Err.Error(), "ended unexpectedly") {
		t.Fatalf("last = %+v", e)
	}
	if !strings.Contains(e.Err.Error(), "boom happened") || strings.Contains(e.Err.Error(), "\x1b") {
		t.Errorf("stderr not included cleanly: %q", e.Err)
	}
	for _, ev := range evs {
		if ev.Kind == llm.EventDone {
			t.Error("a cut-off stream must never produce Done")
		}
	}
}

func TestBillingGuardRefusesAPIKey(t *testing.T) {
	// A model line after a bad init must never be delivered.
	f := newFake(t, initKey, msgStart, textStart, textDelta("leak"), resultOK)
	evs := f.run(llm.Request{Conversation: userConv("hi")})
	if len(evs) != 1 || evs[0].Kind != llm.EventError {
		t.Fatalf("events = %+v", evs)
	}
	if !strings.Contains(evs[0].Err.Error(), "using an API key, not your subscription") {
		t.Errorf("err = %v", evs[0].Err)
	}
}

func TestBillingGuardKillsTheProcess(t *testing.T) {
	t.Setenv("FAKE_MODE", "hang")
	f := newFake(t, initKey)
	evs := f.run(llm.Request{Conversation: userConv("hi")})
	if last(t, evs).Kind != llm.EventError {
		t.Fatalf("events = %+v", evs)
	}
	// The fake would wait for a minute; it must be gone now.
	waitGone(t, readPID(t, f.dir, "self.pid"), time.Second)
}

func TestMissingInitIsRefused(t *testing.T) {
	f := newFake(t, msgStart, textStart, textDelta("x"), resultOK)
	e := last(t, f.run(llm.Request{Conversation: userConv("hi")}))
	if e.Kind != llm.EventError || !strings.Contains(e.Err.Error(), "refused") {
		t.Fatalf("last = %+v", e)
	}
}

func TestNoInitWithinTimeoutIsAnError(t *testing.T) {
	t.Setenv("FAKE_MODE", "hang")
	f := newFake(t) // prints nothing, then hangs
	f.p.initTimeout = 200 * time.Millisecond
	start := time.Now()
	e := last(t, f.run(llm.Request{Conversation: userConv("hi")}))
	if e.Kind != llm.EventError || !strings.Contains(e.Err.Error(), "did not start in time") {
		t.Fatalf("last = %+v", e)
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("took %v", time.Since(start))
	}
}

func TestArgsPerMode(t *testing.T) {
	conv := userConv("first", "answer", "second")
	cases := []struct {
		name       string
		req        llm.Request
		wantArgs   [][]string
		wantAbsent []string
		prompt     string
	}{
		{
			name:       "new flattens the conversation",
			req:        llm.Request{Conversation: conv},
			wantAbsent: []string{"--resume", "--fork-session", "--no-session-persistence"},
			prompt:     "Earlier conversation:\n<earlier_conversation>\nUser: first\n\nAssistant: answer\n\n</earlier_conversation>\n\nNew message from the user:\nsecond",
		},
		{
			name:       "fork of a branch's first message sends just that message",
			req:        llm.Request{Conversation: userConv("hello"), ForkFrom: "parent-1"},
			wantArgs:   [][]string{{"--resume", "parent-1", "--fork-session"}},
			wantAbsent: []string{"--no-session-persistence"},
			prompt:     "hello",
		},
		{
			// A fork is a new session, so the branch's own earlier turns (left
			// by a first reply that was cancelled) must travel as text.
			name:       "fork flattens the branch's own earlier turns",
			req:        llm.Request{Conversation: conv, ForkFrom: "parent-1"},
			wantArgs:   [][]string{{"--resume", "parent-1", "--fork-session"}},
			wantAbsent: []string{"--no-session-persistence"},
			prompt:     "Earlier conversation:\n<earlier_conversation>\nUser: first\n\nAssistant: answer\n\n</earlier_conversation>\n\nNew message from the user:\nsecond",
		},
		{
			name:       "one-shot flattens and keeps nothing",
			req:        llm.Request{Conversation: conv, OneShot: true},
			wantArgs:   [][]string{{"--no-session-persistence"}},
			wantAbsent: []string{"--resume", "--fork-session"},
			prompt:     "Earlier conversation:\n<earlier_conversation>\nUser: first\n\nAssistant: answer\n\n</earlier_conversation>\n\nNew message from the user:\nsecond",
		},
		{
			name:       "single message is sent as is",
			req:        llm.Request{Conversation: userConv("--looks like a flag")},
			wantAbsent: []string{"--resume"},
			prompt:     "--looks like a flag",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake(t, initOK, resultOK)
			f.p.effort = "high"
			tc.req.System = "Sys prompt"
			f.run(tc.req)
			args := f.args()

			fixed := [][]string{
				{"-p"}, {"--output-format", "stream-json"}, {"--verbose"}, {"--include-partial-messages"},
				{"--system-prompt", "Sys prompt"}, {"--permission-prompts", "none"}, {"--strict-mcp-config"},
				{"--disable-slash-commands"}, {"--setting-sources", ""}, {"--tools", ""},
				{"--model", "haiku"}, {"--effort", "high"},
			}
			for _, w := range append(fixed, tc.wantArgs...) {
				if !hasArg(args, w...) {
					t.Errorf("missing %q in %q", w, args)
				}
			}
			for _, a := range tc.wantAbsent {
				if hasArg(args, a) {
					t.Errorf("unexpected %q in %q", a, args)
				}
			}
			// The prompt arrives on stdin, never in the arguments.
			if got := f.stdin(); got != tc.prompt {
				t.Errorf("stdin = %q, want %q", got, tc.prompt)
			}
			if hasArg(args, "--") || hasArg(args, tc.prompt) {
				t.Errorf("prompt or -- leaked into args: %q", args)
			}
		})
	}
}

func TestOneShotReturnsNoSession(t *testing.T) {
	f := newFake(t, initOK, resultOK)
	done := last(t, f.run(llm.Request{Conversation: userConv("hi"), OneShot: true}))
	if done.Kind != llm.EventDone || done.Session != "" {
		t.Errorf("done = %+v", done)
	}
}

func TestNoEffortFlagWhenUnset(t *testing.T) {
	f := newFake(t, initOK, resultOK)
	f.run(llm.Request{Conversation: userConv("hi")})
	if hasArg(f.args(), "--effort") {
		t.Error("--effort passed although effort is empty")
	}
}

func TestPromptNeedsAUserMessage(t *testing.T) {
	f := newFake(t, initOK, resultOK)
	evs := f.run(llm.Request{Conversation: userConv("a", "b")}) // ends with assistant
	if e := last(t, evs); e.Kind != llm.EventError {
		t.Fatalf("last = %+v", e)
	}
}

// removedNames is hardcoded here on purpose: if someone drops a name from the
// code, this list still checks for it.
var removedNames = []string{
	"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "OPENAI_API_KEY", "GEMINI_API_KEY",
	"GOOGLE_API_KEY", "CODEX_API_KEY", "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY",
}

func TestEnvironmentIsStripped(t *testing.T) {
	f := newFake(t, initOK, resultOK)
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
}

// A user who runs Claude Code in Code Mode globally sets it in ~/.claude/settings.json.
// A fold's summary forks the agent's session with --setting-sources "", so
// without help the copy runs with Code Mode off and Claude Code refuses to
// resume. A fork now gets the Code Mode setting,
// and nothing else from the settings file; other calls get nothing.
func TestAForkGetsTheOwnersCodeModeSettingOnly(t *testing.T) {
	read := func(f *fake) string {
		data, err := os.ReadFile(filepath.Join(f.dir, "env"))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	fork := llm.Request{Conversation: userConv("hi"), ForkFrom: "sess-1", ChildEnv: true}
	plain := llm.Request{Conversation: userConv("hi"), OneShot: true, ChildEnv: true}

	// From the user settings file.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	os.Unsetenv("CLAUDE_CONFIG_DIR")
	t.Setenv(codeModeVar, "")
	os.Unsetenv(codeModeVar)
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	settings := `{"env":{"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE":"1","OTHER_SETTING":"x"},"model":"opus"}`
	if err := os.WriteFile(filepath.Join(home, ".claude", "settings.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	f := newFake(t, initOK, resultOK)
	f.run(fork)
	if env := read(f); !strings.Contains(env, codeModeVar+"=1") || strings.Contains(env, "OTHER_SETTING") {
		t.Errorf("fork env from settings:\n%s", env)
	}
	args := strings.Join(f.args(), "\n")
	if !strings.Contains(args, "--setting-sources\n\n") {
		t.Errorf("the fork no longer keeps --setting-sources empty: %q", args)
	}
	// claude -p takes Code Mode only from --settings' env block (seen in a manual run):
	// exactly that one key, after the resume flags.
	if !strings.Contains(args, "--resume\nsess-1\n--fork-session\n--settings\n{\"env\":{\"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE\":\"1\"}}") {
		t.Errorf("fork args lack the Code Mode settings: %q", args)
	}
	f = newFake(t, initOK, resultOK)
	f.run(plain)
	if env := read(f); strings.Contains(env, codeModeVar) {
		t.Errorf("a call that copies no session got Code Mode:\n%s", env)
	}
	if args := strings.Join(f.args(), "\n"); strings.Contains(args, "--settings") {
		t.Errorf("a call that copies no session got --settings: %q", args)
	}

	// From Arbor's own environment, which wins over the file (a child session
	// strips CLAUDE_CODE_* variables, so it is put back for the fork).
	t.Setenv(codeModeVar, "0")
	f = newFake(t, initOK, resultOK)
	f.run(fork)
	if env := read(f); !strings.Contains(env, codeModeVar+"=0") || strings.Count(env, codeModeVar) != 1 {
		t.Errorf("fork env from the environment:\n%s", env)
	}

	// Set but empty in the environment counts as not set: the file decides.
	t.Setenv(codeModeVar, "")
	f = newFake(t, initOK, resultOK)
	f.run(fork)
	if env := read(f); !strings.Contains(env, codeModeVar+"=1") {
		t.Errorf("an empty variable hid the settings file:\n%s", env)
	}

	// Set nowhere: nothing is added.
	os.Unsetenv(codeModeVar)
	if err := os.WriteFile(filepath.Join(home, ".claude", "settings.json"), []byte(`{"model":"opus"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	f = newFake(t, initOK, resultOK)
	f.run(fork)
	if env := read(f); strings.Contains(env, codeModeVar) {
		t.Errorf("Code Mode added though it is set nowhere:\n%s", env)
	}
	if args := strings.Join(f.args(), "\n"); strings.Contains(args, "--settings") {
		t.Errorf("--settings added though Code Mode is set nowhere: %q", args)
	}
}

// The settings file is read leniently: missing, malformed or odd values turn
// nothing on, and a number or a boolean is passed on as text.
func TestCodeModeSettingFromTheSettingsFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv(codeModeVar, "")
	file := filepath.Join(home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if got := codeModeSetting(llm.Request{}); got != "" { // missing file
		t.Errorf("missing file: %q", got)
	}
	for body, want := range map[string]string{
		`{not json`:   "",
		`{"env":"x"}`: "",
		`{"env":{"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE":["1"]}}`: "",
		`{"env":{"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE":null}}`:  "",
		`{"env":{"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE":1}}`:     "1",
		`{"env":{"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE":true}}`:  "true",
		`{"env":{"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE":"1"}}`:   "1",
	} {
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := codeModeSetting(llm.Request{}); got != want {
			t.Errorf("%s: got %q, want %q", body, got, want)
		}
	}
	// CLAUDE_CONFIG_DIR names the folder instead of ~/.claude.
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "settings.json"), []byte(`{"env":{"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE":"1"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", other)
	if got := codeModeSetting(llm.Request{}); got != "1" {
		t.Errorf("CLAUDE_CONFIG_DIR: got %q", got)
	}
}

func TestLongLineAndOutputCaps(t *testing.T) {
	t.Run("a very long line is skipped, not fatal", func(t *testing.T) {
		// The long line is a real text_delta: if it were not skipped, its
		// text would arrive as an EventText.
		huge := strings.Repeat("x", 200_000)
		f := newFake(t, initOK, msgStart, textStart, textDelta(huge), textDelta("ok"), resultOK)
		f.p.maxLine = 10_000
		evs := f.run(llm.Request{Conversation: userConv("hi")})
		for _, e := range evs {
			if e.Kind == llm.EventText && strings.Contains(e.Text, "xxxx") {
				t.Fatal("the over-long line was not skipped")
			}
		}
		if len(evs) != 2 || evs[0].Text != "ok" || evs[1].Kind != llm.EventDone {
			t.Fatalf("events = %+v", evs)
		}
	})
	t.Run("a long line below the cap is read whole", func(t *testing.T) {
		big := strings.Repeat("y", 100_000) // bigger than bufio's 4 KB buffer
		f := newFake(t, initOK, msgStart, textStart, textDelta(big), resultOK)
		evs := f.run(llm.Request{Conversation: userConv("hi")})
		if len(evs) != 2 || len(evs[0].Text) != 100_000 {
			t.Fatalf("got %d events", len(evs))
		}
	})
	t.Run("too much output is an error", func(t *testing.T) {
		f := newFake(t, initOK, msgStart, textStart, textDelta(strings.Repeat("z", 5000)), resultOK)
		f.p.maxOutput = 2000
		e := last(t, f.run(llm.Request{Conversation: userConv("hi")}))
		if e.Kind != llm.EventError || !strings.Contains(e.Err.Error(), "larger than Arbor accepts") {
			t.Fatalf("last = %+v", e)
		}
	})
}

func TestCancelKillsProcessAndChild(t *testing.T) {
	t.Setenv("FAKE_MODE", "hang")
	f := newFake(t, initOK, msgStart, textStart, textDelta("start"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := f.p.Stream(ctx, llm.Request{System: "s", Conversation: userConv("hi")})

	if ev := <-ch; ev.Kind != llm.EventText {
		t.Fatalf("first event = %+v", ev)
	}
	pid := waitForChildPID(t, f.dir) // the child exists now
	start := time.Now()
	cancel()
	for range ch { // drain until the channel closes
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("channel took %v to close", d)
	}
	waitGone(t, pid, time.Second)
}

// waitForChildPID waits for the fake to record its child's pid.
func waitForChildPID(t *testing.T, dir string) int { return readPID(t, dir, "child.pid") }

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
	t.Fatal("fake never recorded a child pid")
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

func TestNewErrorsWhenClaudeIsMissing(t *testing.T) {
	if _, err := New("/no/such/claude-binary", "haiku", ""); err != ErrNotInstalled {
		t.Errorf("err = %v", err)
	}
}

func TestNameAndModel(t *testing.T) {
	p, err := New("testdata/claude", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if p.Name() != "claudecode" || p.Model() != DefaultModel {
		t.Errorf("name %q model %q", p.Name(), p.Model())
	}
}

// A failed result before init (Claude Code refusing to resume a Code Mode
// session) is reported in Claude Code's own words, and is still an error.
func TestFailedResultBeforeInitShowsTheRealReason(t *testing.T) {
	early := `{"type":"result","subtype":"error_during_execution","is_error":true,"session_id":"s-x","errors":["Failed to resume session: This session was started in Code Mode (experimental) and can't be resumed here"]}`
	f := newFake(t, early, initOK, msgStart, textStart, textDelta("leak"), resultOK)
	evs := f.run(llm.Request{Conversation: userConv("hi")})
	if len(evs) != 1 || evs[0].Kind != llm.EventError {
		t.Fatalf("events = %+v", evs)
	}
	msg := evs[0].Err.Error()
	if !strings.Contains(msg, "started in Code Mode") || strings.Contains(msg, "did not report how it is signed in") {
		t.Errorf("err = %v", msg)
	}
}

// A successful result before init is still refused: no init, no billing
// check, no output.
func TestSuccessfulResultBeforeInitIsRefused(t *testing.T) {
	f := newFake(t, resultOK)
	evs := f.run(llm.Request{Conversation: userConv("hi")})
	if len(evs) != 1 || evs[0].Kind != llm.EventError || !errors.Is(evs[0].Err, errNoInit) {
		t.Fatalf("events = %+v", evs)
	}
}

// An agent started with its own Code Mode setting: the fork of its session
// uses the agent's value (req.CodeMode) over Arbor's environment and the
// owner's settings file, in the environment and in --settings alike.
func TestAForkUsesTheAgentsOwnCodeMode(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv(codeModeVar, "1")
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude", "settings.json"), []byte(`{"env":{"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE":"1"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	f := newFake(t, initOK, resultOK)
	f.run(llm.Request{Conversation: userConv("hi"), ForkFrom: "sess-1", ChildEnv: true, CodeMode: "0"})
	data, err := os.ReadFile(filepath.Join(f.dir, "env"))
	if err != nil {
		t.Fatal(err)
	}
	if env := string(data); !strings.Contains(env, codeModeVar+"=0") || strings.Count(env, codeModeVar) != 1 {
		t.Errorf("fork env:\n%s", env)
	}
	if args := strings.Join(f.args(), "\n"); !strings.Contains(args, "--settings\n{\"env\":{\"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE\":\"0\"}}") {
		t.Errorf("fork args: %q", args)
	}
}
