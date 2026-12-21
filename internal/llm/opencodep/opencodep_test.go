package opencodep

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/llm"
)

const standIn = `#!/bin/sh
if [ "$1" = "session" ]; then
  case "$2" in
  delete) echo "$*" >> "$FAKE_DIR/deletes"; pwd >> "$FAKE_DIR/delete-cwd" ;;
  list) echo "$*" >> "$FAKE_DIR/lists"; if [ -n "$FAKE_LIST" ]; then cat "$FAKE_LIST"; else echo '[]'; fi ;;
  export) echo "$3" >> "$FAKE_DIR/exports"; cat "$FAKE_EXPORTS/$3.json" ;;
  esac
  exit 0
fi
printf '%s\n' "$@" > "$FAKE_DIR/args"
pwd > "$FAKE_DIR/cwd"
env > "$FAKE_DIR/env"
cat > "$FAKE_DIR/stdin"
config="$OPENCODE_CONFIG_CONTENT"
if [ -n "$OPENCODE_CONFIG" ] && [ -f "$OPENCODE_CONFIG" ]; then config=$(cat "$OPENCODE_CONFIG"); fi
printf '%s' "$config" > "$FAKE_DIR/config"
system=$(printf '%s' "$config" | sed -n 's/.*{file:\([^}]*\)}.*/\1/p')
if [ -n "$system" ]; then cp "$system" "$FAKE_DIR/system"; fi
cat "$FAKE_STREAM"
if [ -n "$FAKE_STDERR" ]; then echo "$FAKE_STDERR" >&2; fi
exit "${FAKE_EXIT:-0}"
`

const (
	stepStart  = `{"type":"step_start","sessionID":"ses_child1","part":{"type":"step-start"}}`
	textHello  = `{"type":"text","sessionID":"ses_child1","part":{"type":"text","text":"Hello there"}}`
	textMore   = `{"type":"text","sessionID":"ses_child1","part":{"type":"text","text":"and more"}}`
	stepFinish = `{"type":"step_finish","sessionID":"ses_child1","part":{"type":"step-finish","reason":"stop","tokens":{"input":100,"output":20,"reasoning":5,"cache":{"read":7,"write":3}}}}`
	retryLine  = `{"type":"retry","sessionID":"ses_child1","attempt":1,"error":{"type":"provider.transport","message":"ECONNREFUSED"}}`
	noRoute    = `{"type":"error","sessionID":"ses_child1","error":{"type":"provider.no-route","message":"Model unavailable: nope/nothing"}}`
)

type fake struct {
	t   *testing.T
	dir string
	p   *Provider
}

func newFake(t *testing.T, model string, lines ...string) *fake {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(t.TempDir(), "opencode")
	if err := os.WriteFile(bin, []byte(standIn), 0o755); err != nil {
		t.Fatal(err)
	}
	stream := filepath.Join(dir, "stream.jsonl")
	if err := os.WriteFile(stream, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_DIR", dir)
	t.Setenv("FAKE_STREAM", stream)
	t.Setenv("OPENCODE_CONFIG", "")
	t.Setenv("OPENCODE_CONFIG_CONTENT", "")
	p, err := New(bin, model)
	if err != nil {
		t.Fatal(err)
	}
	p.grace = 100 * time.Millisecond
	p.tmpRoot = t.TempDir()
	return &fake{t: t, dir: dir, p: p}
}

func (f *fake) noJobLeft() {
	f.t.Helper()
	left, _ := os.ReadDir(f.p.tmpRoot)
	if len(left) != 0 {
		f.t.Errorf("the job left %d folders behind", len(left))
	}
}

func sessionArg(args []string) string {
	if i := slices.Index(args, "--session"); i >= 0 && i+1 < len(args) {
		return args[i+1]
	}
	return ""
}

func (f *fake) read(name string) string {
	f.t.Helper()
	data, err := os.ReadFile(filepath.Join(f.dir, name))
	if err != nil {
		return ""
	}
	return string(data)
}

func (f *fake) lines(name string) []string {
	return strings.Split(strings.TrimRight(f.read(name), "\n"), "\n")
}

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

func one(text string) llm.Request {
	return llm.Request{
		System:       "Review carefully {env:HOME} {file:/etc/hosts}",
		Conversation: llm.FromHistory([]llm.Turn{{Role: string(llm.RoleUser), Text: text}}),
		OneShot:      true,
	}
}

func last(evs []llm.Event) llm.Event {
	if len(evs) == 0 {
		return llm.Event{}
	}
	return evs[len(evs)-1]
}

func TestAOneShotRunsOpenCodeWithEveryPermissionDeniedAndDeletesItsSession(t *testing.T) {
	f := newFake(t, "openrouter/qwen/qwen3-coder", stepStart, retryLine, textHello, textMore, stepFinish)
	evs := collect(t, f.p.Stream(context.Background(), one("the diff\n\nReview this change.")))
	done := last(evs)
	if done.Kind != llm.EventDone || done.StopReason != llm.StopFinished || done.Session != "" {
		t.Fatalf("last event: %+v", done)
	}
	if got := done.Message.Blocks[0].Text; got != "Hello there\nand more" {
		t.Errorf("reply %q", got)
	}
	if done.Usage.InputTokens != 110 || done.Usage.OutputTokens != 25 {
		t.Errorf("usage %+v", done.Usage)
	}
	args := f.lines("args")
	if len(args) < 7 || !slices.Equal(args[:6], []string{"run", "--standalone", "--format", "json", "--agent", args[5]}) || !strings.HasPrefix(args[5], "arbor-") {
		t.Fatalf("args %q", args)
	}
	own := sessionArg(args)
	if !strings.HasPrefix(own, "ses_arbor") || !sessionForm.MatchString(own) {
		t.Fatalf("a one-shot names a new session of its own, got %q", own)
	}
	if !slices.Equal(args[6:], []string{"--model", "openrouter/qwen/qwen3-coder", "--session", own, "--archived"}) {
		t.Errorf("args after the agent %q", args[6:])
	}
	if slices.Contains(args, "--fork") || slices.Contains(args, "--auto") {
		t.Errorf("a one-shot must not fork or auto-approve: %q", args)
	}
	if f.read("stdin") != "the diff\n\nReview this change." {
		t.Errorf("stdin %q", f.read("stdin"))
	}
	config := f.read("config")
	for _, want := range []string{`"` + args[5] + `"`, `"permission":{"*":"deny"}`, `"prompt":"{file:`, `"mode":"primary"`} {
		if !strings.Contains(config, want) {
			t.Errorf("config %s lacks %s", config, want)
		}
	}
	if strings.Contains(config, "Review carefully") {
		t.Errorf("the prompt must reach OpenCode through a file, never inside its settings: %s", config)
	}
	if f.read("system") != "Review carefully {env:HOME} {file:/etc/hosts}" {
		t.Errorf("system prompt file %q", f.read("system"))
	}
	cwd := strings.TrimSpace(f.read("cwd"))
	if filepath.Base(cwd) != "work" {
		t.Errorf("a one-shot runs in an empty folder of its own, ran in %q", cwd)
	}
	if _, err := os.Stat(filepath.Dir(cwd)); !os.IsNotExist(err) {
		t.Errorf("the job's folder is left behind: %v", err)
	}
	if got := f.lines("deletes"); !slices.Equal(got, []string{"session delete " + own + " --standalone"}) {
		t.Errorf("deletes %q", got)
	}
	f.noJobLeft()
}

func TestAForkCopiesTheAgentsSessionInItsFolderAndDeletesOnlyTheCopy(t *testing.T) {
	work := t.TempDir()
	fork := `{"type":"text","sessionID":"ses_forked2","part":{"type":"text","text":"Summary"}}`
	finish := `{"type":"step_finish","sessionID":"ses_forked2","part":{"reason":"stop","tokens":{}}}`
	f := newFake(t, "", fork, finish)
	req := llm.Request{System: "sum", Conversation: llm.FromHistory([]llm.Turn{{Role: "user", Text: "Summarize"}}), ForkFrom: "ses_parent1", Dir: work, ChildEnv: true}
	done := last(collect(t, f.p.Stream(context.Background(), req)))
	if done.Kind != llm.EventDone || done.Message.Blocks[0].Text != "Summary" {
		t.Fatalf("last event %+v", done)
	}
	args := f.lines("args")
	if !slices.Equal(args[6:], []string{"--session", "ses_parent1", "--fork", "--archived"}) {
		t.Errorf("args %q", args)
	}
	if got, _ := filepath.EvalSymlinks(strings.TrimSpace(f.read("cwd"))); got != mustReal(t, work) {
		t.Errorf("a fork runs in the agent's folder, ran in %q", got)
	}
	if got := f.lines("deletes"); !slices.Equal(got, []string{"session delete ses_forked2 --standalone"}) {
		t.Errorf("deletes %q", got)
	}
	f.noJobLeft()
}

func mustReal(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestTheParentSessionIsNeverDeleted(t *testing.T) {
	line := `{"type":"error","sessionID":"ses_parent1","error":{"message":"Session busy"}}`
	f := newFake(t, "", line)
	req := llm.Request{Conversation: llm.FromHistory([]llm.Turn{{Role: "user", Text: "Summarize"}}), ForkFrom: "ses_parent1", Dir: t.TempDir()}
	ev := last(collect(t, f.p.Stream(context.Background(), req)))
	if ev.Kind != llm.EventError || ev.Err.Error() != "OpenCode: Session busy" {
		t.Fatalf("last event %+v", ev)
	}
	if f.read("deletes") != "" {
		t.Errorf("deleted %q", f.read("deletes"))
	}
	f.noJobLeft()
}

func TestABadForkIDIsRefusedBeforeOpenCodeRuns(t *testing.T) {
	f := newFake(t, "", stepFinish)
	req := llm.Request{Conversation: llm.FromHistory([]llm.Turn{{Role: "user", Text: "x"}}), ForkFrom: "--auto"}
	ev := last(collect(t, f.p.Stream(context.Background(), req)))
	if ev.Kind != llm.EventError || f.read("args") != "" {
		t.Fatalf("event %+v, args %q", ev, f.read("args"))
	}
}

func TestOpenCodesErrorIsTheReplyErrorAndItsSessionIsDeleted(t *testing.T) {
	f := newFake(t, "", retryLine, noRoute)
	t.Setenv("FAKE_EXIT", "1")
	ev := last(collect(t, f.p.Stream(context.Background(), one("x"))))
	if ev.Kind != llm.EventError || ev.Err.Error() != "OpenCode: Model unavailable: nope/nothing" {
		t.Fatalf("last event %+v", ev)
	}
	if got := f.lines("deletes"); !slices.Equal(got, []string{"session delete " + sessionArg(f.lines("args")) + " --standalone"}) {
		t.Errorf("deletes %q", got)
	}
}

func TestAnExitWithNoAnswerSaysWhatOpenCodeWrote(t *testing.T) {
	f := newFake(t, "", "not json")
	t.Setenv("FAKE_EXIT", "3")
	t.Setenv("FAKE_STDERR", "Standalone server exited before reporting readiness")
	ev := last(collect(t, f.p.Stream(context.Background(), one("x"))))
	if ev.Kind != llm.EventError || !strings.Contains(ev.Err.Error(), "exit status 3") || !strings.Contains(ev.Err.Error(), "Standalone server exited") {
		t.Fatalf("last event %+v", ev)
	}
	if got := f.lines("deletes"); !slices.Equal(got, []string{"session delete " + sessionArg(f.lines("args")) + " --standalone"}) {
		t.Errorf("a one-shot deletes the session it named, whatever OpenCode printed: %q", got)
	}
	f.noJobLeft()
}

func TestAStreamWithNoFinishedStepIsAnError(t *testing.T) {
	f := newFake(t, "", stepStart, textHello)
	ev := last(collect(t, f.p.Stream(context.Background(), one("x"))))
	if ev.Kind != llm.EventError || !strings.Contains(ev.Err.Error(), "ended unexpectedly") {
		t.Fatalf("last event %+v", ev)
	}
}

func TestItKeepsYourKeysAndDropsArborsAndOtherSessionsVariables(t *testing.T) {
	f := newFake(t, "", stepFinish)
	t.Setenv("OPENAI_API_KEY", "sk-kept")
	t.Setenv("XAI_API_KEY", "xai-kept")
	t.Setenv("ARBOR_HOME", "/nope")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "abc")
	t.Setenv("CLAUDECODE", "1")
	collect(t, f.p.Stream(context.Background(), one("x")))
	env := f.read("env")
	for _, want := range []string{"OPENAI_API_KEY=sk-kept", "XAI_API_KEY=xai-kept"} {
		if !strings.Contains(env, want+"\n") {
			t.Errorf("env lacks %s", want)
		}
	}
	for _, gone := range []string{"ARBOR_HOME=", "CLAUDE_CODE_SESSION_ID=", "CLAUDECODE="} {
		if strings.Contains(env, "\n"+gone) || strings.HasPrefix(env, gone) {
			t.Errorf("env keeps %s", gone)
		}
	}
}

func TestYourOwnInlineSettingsStayAndArborsGoInAFile(t *testing.T) {
	f := newFake(t, "", stepFinish)
	t.Setenv("OPENCODE_CONFIG_CONTENT", `{"theme":"mine"}`)
	collect(t, f.p.Stream(context.Background(), one("x")))
	env := f.read("env")
	if !strings.Contains(env, `OPENCODE_CONFIG_CONTENT={"theme":"mine"}`) || !strings.Contains(env, "OPENCODE_CONFIG=") {
		t.Errorf("env %s", env)
	}
	if !strings.Contains(f.read("config"), `"permission":{"*":"deny"}`) {
		t.Errorf("config %q", f.read("config"))
	}
}

func TestBothOfYourSettingsVariablesRefuseTheJob(t *testing.T) {
	f := newFake(t, "", stepFinish)
	t.Setenv("OPENCODE_CONFIG", "/x/opencode.json")
	t.Setenv("OPENCODE_CONFIG_CONTENT", `{"theme":"mine"}`)
	ev := last(collect(t, f.p.Stream(context.Background(), one("x"))))
	if ev.Kind != llm.EventError || !errors.Is(ev.Err, ErrBothSettings) || f.read("args") != "" {
		t.Fatalf("event %+v, args %q", ev, f.read("args"))
	}
}

func TestNewRefusesAModelOpenCodeWouldNotRunAndAMissingProgram(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "opencode")
	if err := os.WriteFile(bin, []byte(standIn), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := New(bin, "anthropic/claude-sonnet"); err == nil {
		t.Error("an Anthropic model was taken")
	}
	if _, err := New(bin, "--auto"); err == nil {
		t.Error("a flag was taken as a model")
	}
	if _, err := New(filepath.Join(t.TempDir(), "opencode"), ""); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("missing program: %v", err)
	}
	p, err := New(bin, "")
	if err != nil || p.Name() != "opencode" || p.Model() != "" {
		t.Errorf("plain: %v %+v", err, p)
	}
}

func TestCancellingStopsOpenCode(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(t.TempDir(), "opencode")
	script := "#!/bin/sh\nif [ \"$1\" = session ]; then echo \"$*\" >> \"$FAKE_DIR/deletes\"; exit 0; fi\necho '" + stepStart + "'\ntouch \"$FAKE_DIR/started\"\nexec sleep 30\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_DIR", dir)
	p, err := New(bin, "")
	if err != nil {
		t.Fatal(err)
	}
	p.grace = 50 * time.Millisecond
	p.tmpRoot = t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	ch := p.Stream(ctx, one("x"))
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(dir, "started")); err == nil {
			break
		}
	}
	cancel()
	start := time.Now()
	collect(t, ch)
	if time.Since(start) > 5*time.Second {
		t.Errorf("the stream closed only after %v", time.Since(start))
	}
	data, _ := os.ReadFile(filepath.Join(dir, "deletes"))
	if !strings.HasPrefix(strings.TrimSpace(string(data)), "session delete ses_arbor") {
		t.Errorf("deletes after a cancel %q", data)
	}
}
