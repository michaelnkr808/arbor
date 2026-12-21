package modellist

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func standIn(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(dir, "opencode"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	return dir
}

func openCode() programs.Kind { return programs.ByID(programs.IDOpenCode) }

func fresh() *lister { return newLister() }

func TestEveryModelsCommandHasStandalone(t *testing.T) {
	seen := 0
	for _, k := range programs.All() {
		args := k.ModelsArgs()
		if args == nil {
			continue
		}
		seen++
		if !slices.Contains(args, "--standalone") {
			t.Errorf("%s: models command %v lacks --standalone", k.Name, args)
		}
	}
	if seen == 0 {
		t.Fatal("no program has a models command")
	}
}

func TestRunRefusesArgsWithoutStandalone(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "ran")
	standIn(t, "touch "+marker+"; echo a/b")
	_, err := runModels(context.Background(), "/bin/true", []string{"models"}, nil)
	if !errors.Is(err, ErrUnsafeArgs) {
		t.Fatalf("err = %v, want ErrUnsafeArgs", err)
	}
	if _, serr := os.Stat(marker); serr == nil {
		t.Fatal("the program ran")
	}
}

func TestListsNamesInOrderDropsRefusedAndDuplicates(t *testing.T) {
	standIn(t, `printf 'ollama/llama3\nanthropic/claude-x\nopenrouter/qwen/qwen3-coder\nollama/llama3\nopenai/gpt\nbad name\n\n'`)
	res, err := fresh().get(context.Background(), openCode())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"ollama/llama3", "openrouter/qwen/qwen3-coder"}
	if !slices.Equal(res.Names, want) {
		t.Fatalf("names = %v, want %v", res.Names, want)
	}
	if res.Refused < 2 {
		t.Errorf("refused = %d, want at least the anthropic and openai names", res.Refused)
	}
	if res.At.IsZero() {
		t.Error("no time")
	}
}

func TestListWrapper(t *testing.T) {
	standIn(t, "echo ollama/a")
	names, at, err := List(context.Background(), openCode())
	if err != nil || len(names) != 1 || at.IsZero() {
		t.Fatalf("got %v %v %v", names, at, err)
	}
}

func TestCommandLineEnvironmentAndDir(t *testing.T) {
	out := t.TempDir()
	standIn(t, "echo \"$@\" > "+out+"/args; env > "+out+"/env; pwd > "+out+"/pwd; read x; echo \"stdin=$?\" > "+out+"/stdin; echo ollama/a")
	t.Setenv("ARBOR_SOMETHING", "1")
	t.Setenv("OPENAI_API_KEY", "k")
	t.Setenv("ANTHROPIC_API_KEY", "k")
	t.Setenv("OPENROUTER_API_KEY", "k")
	t.Setenv("HOME", "/home/someone")
	if _, err := fresh().get(context.Background(), openCode()); err != nil {
		t.Fatal(err)
	}
	args, _ := os.ReadFile(out + "/args")
	if strings.TrimSpace(string(args)) != "models --standalone" {
		t.Errorf("args = %q", args)
	}
	env, _ := os.ReadFile(out + "/env")
	for _, line := range strings.Split(string(env), "\n") {
		name, _, _ := strings.Cut(line, "=")
		if strings.HasPrefix(name, "ARBOR_") {
			t.Errorf("environment leaked %q", name)
		}
	}
	if !strings.Contains(string(env), "HOME=/home/someone") || !strings.Contains(string(env), "PATH=") {
		t.Errorf("HOME or PATH missing: %s", env)
	}
	pwd, _ := os.ReadFile(out + "/pwd")
	cwd, _ := os.Getwd()
	if strings.TrimSpace(string(pwd)) == cwd {
		t.Errorf("ran in the caller's directory")
	}
	if _, err := os.Stat(strings.TrimSpace(string(pwd))); err == nil {
		t.Errorf("neutral directory was left behind")
	}
	stdin, _ := os.ReadFile(out + "/stdin")
	if strings.TrimSpace(string(stdin)) == "stdin=0" {
		t.Errorf("stdin was not closed: %s", stdin)
	}
}

func TestUsesFullPath(t *testing.T) {
	standIn(t, "echo ollama/a")
	var asked string
	l := fresh()
	l.lookPath = func(p string) (string, error) {
		asked = p
		return "/nonexistent/dir/opencode", nil
	}
	_, err := l.get(context.Background(), openCode())
	var ee *ExitError
	if err == nil || errors.As(err, &ee) {
		t.Fatalf("err = %v: the bare name must not be run", err)
	}
	if asked != "opencode" {
		t.Errorf("looked for %q", asked)
	}
}

func TestNotInstalled(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if _, err := fresh().get(context.Background(), openCode()); !errors.Is(err, ErrNotInstalled) {
		t.Fatalf("err = %v", err)
	}
}

func TestKindsWithoutModelsCommandStartNothing(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "ran")
	for _, name := range []string{"claude", "codex"} {
		os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\ntouch "+marker+"\n"), 0o755)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	for _, k := range []programs.Kind{programs.ByID(programs.IDClaudeCode), programs.ByID(programs.IDCodex), programs.ByID("nope"), {}} {
		if _, _, err := List(context.Background(), k); !errors.Is(err, ErrNoCommand) {
			t.Errorf("%s: err = %v", k.Name, err)
		}
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a program was started")
	}
}

func TestExitErrorKeepsCleanFirstStderrLine(t *testing.T) {
	standIn(t, `printf '\n\033[31mno login\tfound\033[0m\a\nsecond line\n' >&2; exit 3`)
	_, err := fresh().get(context.Background(), openCode())
	var ee *ExitError
	if !errors.As(err, &ee) {
		t.Fatalf("err = %v", err)
	}
	if ee.Code != 3 || ee.Stderr != "no login found" {
		t.Errorf("got %+v", ee)
	}
}

func TestStderrLineIsCapped(t *testing.T) {
	standIn(t, `printf '%0400d\n' 0 >&2; exit 1`)
	_, err := fresh().get(context.Background(), openCode())
	var ee *ExitError
	if !errors.As(err, &ee) || len([]rune(ee.Stderr)) != MaxStderrLine {
		t.Fatalf("err = %v", err)
	}
}

func TestNoModels(t *testing.T) {
	standIn(t, "printf 'anthropic/x\n\n'")
	if _, err := fresh().get(context.Background(), openCode()); !errors.Is(err, ErrNoModels) {
		t.Fatalf("err = %v", err)
	}
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func waitDead(t *testing.T, pid int) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if !alive(pid) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	syscall.Kill(pid, syscall.SIGKILL)
	t.Fatalf("process %d is still running", pid)
}

func readPID(t *testing.T, path string) int {
	t.Helper()
	for i := 0; i < 100; i++ {
		if b, err := os.ReadFile(path); err == nil && strings.TrimSpace(string(b)) != "" {
			n, err := strconv.Atoi(strings.TrimSpace(string(b)))
			if err == nil {
				return n
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("no pid file")
	return 0
}

func TestTimeoutEndsWholeGroup(t *testing.T) {
	out := t.TempDir()
	standIn(t, "sleep 30 &\necho $! > "+out+"/child\necho $$ > "+out+"/self\nwait")
	fire := make(chan time.Time, 1)
	l := fresh()
	l.timer = func(time.Duration) (<-chan time.Time, func() bool) { return fire, func() bool { return true } }
	errc := make(chan error, 1)
	go func() { _, err := l.get(context.Background(), openCode()); errc <- err }()
	self := readPID(t, out+"/self")
	child := readPID(t, out+"/child")
	fire <- time.Now()
	if err := <-errc; !errors.Is(err, ErrTimedOut) {
		t.Fatalf("err = %v", err)
	}
	waitDead(t, self)
	waitDead(t, child)
}

func TestContextDeadlineShorterThanDefault(t *testing.T) {
	standIn(t, "sleep 30")
	l := fresh()
	var asked time.Duration
	real := l.timer
	l.timer = func(d time.Duration) (<-chan time.Time, func() bool) { asked = d; return real(d) }
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err := l.get(ctx, openCode()); !errors.Is(err, ErrTimedOut) {
		t.Fatalf("err = %v", err)
	}
	if asked <= 0 || asked > 200*time.Millisecond {
		t.Errorf("the call was given %v, want at most the caller's 200ms", asked)
	}
}

func TestDefaultTimeoutIsThreeSeconds(t *testing.T) {
	standIn(t, "echo ollama/a")
	l := fresh()
	var asked time.Duration
	real := l.timer
	l.timer = func(d time.Duration) (<-chan time.Time, func() bool) { asked = d; return real(d) }
	if _, err := l.get(context.Background(), openCode()); err != nil {
		t.Fatal(err)
	}
	if asked != 3*time.Second {
		t.Errorf("asked %v", asked)
	}
}

func TestCancelEndsWholeGroup(t *testing.T) {
	out := t.TempDir()
	standIn(t, "sleep 30 &\necho $! > "+out+"/child\necho $$ > "+out+"/self\nwait")
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() { _, err := fresh().get(ctx, openCode()); errc <- err }()
	self := readPID(t, out+"/self")
	child := readPID(t, out+"/child")
	cancel()
	if err := <-errc; !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	waitDead(t, self)
	waitDead(t, child)
}

func TestLingeringChildAfterSuccessIsEnded(t *testing.T) {
	out := t.TempDir()
	standIn(t, "sleep 30 &\necho $! > "+out+"/child\necho ollama/a")
	if _, err := fresh().get(context.Background(), openCode()); err != nil {
		t.Fatal(err)
	}
	waitDead(t, readPID(t, out+"/child"))
}

func TestCacheReusedThenExpires(t *testing.T) {
	out := t.TempDir()
	standIn(t, "echo x >> "+out+"/runs; echo ollama/a")
	now := time.Now()
	l := fresh()
	l.now = func() time.Time { return now }
	runs := func() int {
		b, _ := os.ReadFile(out + "/runs")
		return strings.Count(string(b), "x")
	}
	first, err := l.get(context.Background(), openCode())
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(59 * time.Second)
	second, err := l.get(context.Background(), openCode())
	if err != nil || runs() != 1 || !second.At.Equal(first.At) {
		t.Fatalf("cache not used: runs=%d err=%v", runs(), err)
	}
	second.Names[0] = "changed"
	third, _ := l.get(context.Background(), openCode())
	if third.Names[0] != "ollama/a" {
		t.Error("caller changed the cached list")
	}
	now = now.Add(2 * time.Second)
	if _, err := l.get(context.Background(), openCode()); err != nil || runs() != 2 {
		t.Fatalf("expired entry not refreshed: runs=%d err=%v", runs(), err)
	}
}

func TestFailureIsNotCached(t *testing.T) {
	out := t.TempDir()
	standIn(t, "echo x >> "+out+"/runs; [ -f "+out+"/ok ] || { echo boom >&2; exit 1; }; echo ollama/a")
	l := fresh()
	if _, err := l.get(context.Background(), openCode()); err == nil {
		t.Fatal("want an error")
	}
	os.WriteFile(out+"/ok", nil, 0o644)
	if _, err := l.get(context.Background(), openCode()); err != nil {
		t.Fatalf("second call: %v", err)
	}
	b, _ := os.ReadFile(out + "/runs")
	if strings.Count(string(b), "x") != 2 {
		t.Errorf("runs = %q", b)
	}
}

func TestConcurrentCallersShareOneProcess(t *testing.T) {
	out := t.TempDir()
	standIn(t, "echo x >> "+out+"/runs; sleep 0.5; echo ollama/a")
	l := fresh()
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := l.get(context.Background(), openCode())
			if err == nil && len(res.Names) != 1 {
				err = errors.New("wrong names")
			}
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	b, _ := os.ReadFile(out + "/runs")
	if n := strings.Count(string(b), "x"); n != 1 {
		t.Errorf("processes started = %d, want 1", n)
	}
}

func fakeLister(release <-chan struct{}) (*lister, *int32) {
	l := fresh()
	var started int32
	l.lookPath = func(string) (string, error) { return "/x/opencode", nil }
	l.runCmd = func(ctx context.Context, _ string, _, _ []string) (string, error) {
		atomic.AddInt32(&started, 1)
		select {
		case <-ctx.Done():
			return "", ctxError(ctx)
		case <-release:
			return "ollama/a\n", nil
		}
	}
	return l, &started
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("never happened: %s", what)
		}
		runtime.Gosched()
	}
}

func TestOneCancelledWaiterDoesNotStopTheOthers(t *testing.T) {
	release := make(chan struct{})
	l, started := fakeLister(release)
	ctxA, cancelA := context.WithCancel(context.Background())
	errA := make(chan error, 1)
	go func() { _, err := l.get(ctxA, openCode()); errA <- err }()
	waitFor(t, "A waiting", func() bool { return l.waiting("opencode") == 1 })
	resB := make(chan error, 1)
	go func() { _, err := l.get(context.Background(), openCode()); resB <- err }()
	waitFor(t, "B waiting", func() bool { return l.waiting("opencode") == 2 })
	cancelA()
	if err := <-errA; !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled caller: %v", err)
	}
	close(release)
	if err := <-resB; err != nil {
		t.Errorf("other caller: %v", err)
	}
	if n := atomic.LoadInt32(started); n != 1 {
		t.Errorf("processes started = %d", n)
	}
}

func TestLastWaiterLeavingNeverCancelsANewcomer(t *testing.T) {
	for round := 0; round < 3000; round++ {
		release := make(chan struct{})
		l, _ := fakeLister(release)
		ctxA, cancelA := context.WithCancel(context.Background())
		errA := make(chan error, 1)
		go func() { _, err := l.get(ctxA, openCode()); errA <- err }()
		waitFor(t, "A waiting", func() bool { return l.waiting("opencode") == 1 })
		resB := make(chan error, 1)
		go func() { _, err := l.get(context.Background(), openCode()); resB <- err }()
		cancelA()
		if err := <-errA; !errors.Is(err, context.Canceled) {
			t.Fatalf("round %d: cancelled caller: %v", round, err)
		}
		close(release)
		if err := <-resB; err != nil {
			t.Fatalf("round %d: a caller that cancelled nothing got %v", round, err)
		}
	}
}

func TestNewcomerWaitsForTheEndingCallBeforeStartingOne(t *testing.T) {
	var running, most int32
	l := fresh()
	l.lookPath = func(string) (string, error) { return "/x/opencode", nil }
	l.runCmd = func(ctx context.Context, _ string, _, _ []string) (string, error) {
		n := atomic.AddInt32(&running, 1)
		defer atomic.AddInt32(&running, -1)
		for {
			m := atomic.LoadInt32(&most)
			if n <= m || atomic.CompareAndSwapInt32(&most, m, n) {
				break
			}
		}
		if ctx.Err() == nil {
			select {
			case <-ctx.Done():
			case <-time.After(20 * time.Millisecond):
				return "ollama/a\n", nil
			}
		}
		return "", ctxError(ctx)
	}
	for round := 0; round < 200; round++ {
		l.mu.Lock()
		l.entries = map[string]*entry{}
		l.mu.Unlock()
		ctxA, cancelA := context.WithCancel(context.Background())
		errA := make(chan error, 1)
		go func() { _, err := l.get(ctxA, openCode()); errA <- err }()
		waitFor(t, "A waiting", func() bool { return l.waiting("opencode") == 1 })
		resB := make(chan error, 1)
		go func() { _, err := l.get(context.Background(), openCode()); resB <- err }()
		cancelA()
		<-errA
		<-resB
	}
	if atomic.LoadInt32(&most) > 1 {
		t.Errorf("%d processes ran at once", most)
	}
}

func envNames(env []string) map[string]string {
	m := map[string]string{}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		m[k] = v
	}
	return m
}

func TestEnvPassesLoginProxyAndCertificateVariables(t *testing.T) {
	want := map[string]string{
		"HOME": "/h", "XDG_DATA_HOME": "/d", "HTTP_PROXY": "p1", "HTTPS_PROXY": "p2", "NO_PROXY": "n", "ALL_PROXY": "a",
		"http_proxy": "p3", "https_proxy": "p4", "no_proxy": "n2", "all_proxy": "a2",
		"SSL_CERT_FILE": "/c", "SSL_CERT_DIR": "/cd", "NODE_EXTRA_CA_CERTS": "/e",
	}
	for k, v := range want {
		t.Setenv(k, v)
	}
	got := envNames(cleanEnv(openCode()))
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
}

func TestEnvPassesOpenCodeOwnVariablesOnlyForOpenCode(t *testing.T) {
	t.Setenv("OPENCODE_CONFIG", "/c.json")
	t.Setenv("OPENCODE_CONFIG_DIR", "/cd")
	if got := envNames(cleanEnv(openCode())); got["OPENCODE_CONFIG"] != "/c.json" || got["OPENCODE_CONFIG_DIR"] != "/cd" {
		t.Errorf("OpenCode variables missing: %v", got)
	}
	for _, id := range []string{programs.IDClaudeCode, programs.IDCodex} {
		if got := envNames(cleanEnv(programs.ByID(id))); got["OPENCODE_CONFIG"] != "" {
			t.Errorf("%s got an OPENCODE_ variable", id)
		}
	}
}

func TestEnvNeverPassesKeysOrTokensOrArbor(t *testing.T) {
	blocked := []string{
		"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "OPENAI_API_KEY", "GEMINI_API_KEY", "GOOGLE_API_KEY",
		"OPENROUTER_API_KEY", "CODEX_API_KEY", "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX",
		"CLAUDE_CODE_USE_FOUNDRY", "GROQ_API_KEY", "GITHUB_TOKEN", "ARBOR_ROOT", "ARBOR_SCENARIO_ROOT",
		"OPENCODE_API_KEY", "OPENCODE_TOKEN", "OPENCODE_AUTH_TOKEN", "OPENCODE_SERVER_PASSWORD",
		"OPENCODE_OPENAI_API_KEY", "opencode_api_key", "OPENCODE_CLIENT_SECRET", "OPENCODE_SOME_KEY",
		"TMUX", "TMUX_PANE", "SSH_AUTH_SOCK",
	}
	for _, k := range blocked {
		t.Setenv(k, "secret")
	}
	for _, kind := range programs.All() {
		got := envNames(cleanEnv(kind))
		for _, k := range blocked {
			if _, ok := got[k]; ok && !(kind.Launch().KeepsKeys && isSecretName(k)) {
				t.Errorf("%s: %s reached the program", kind.Name, k)
			}
		}
	}
}

func TestEnvAlwaysExplicitWithPath(t *testing.T) {
	for _, k := range passedEnv {
		t.Setenv(k, "x")
		os.Unsetenv(k)
	}
	env := cleanEnv(openCode())
	if env == nil || envNames(env)["PATH"] == "" {
		t.Fatalf("env = %v", env)
	}
}

func TestProgramNeverInheritsWhenEnvIsEmpty(t *testing.T) {
	out := t.TempDir()
	standIn(t, "set > "+out+"/vars; echo ollama/a")
	t.Setenv("ARBOR_PLANTED", "yes")
	t.Setenv("OPENAI_API_KEY", "yes")
	if _, err := runModels(context.Background(), filepath.Join(os.Getenv("PATH")[:strings.Index(os.Getenv("PATH"), ":")], "opencode"), []string{"models", "--standalone"}, nil); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(out + "/vars")
	if strings.Contains(string(b), "ARBOR_PLANTED") || strings.Contains(string(b), "OPENAI_API_KEY") {
		t.Errorf("the program inherited the environment")
	}
}

func TestRelativeProgramPathIsNeverRun(t *testing.T) {
	if _, err := runModels(context.Background(), "opencode", []string{"models", "--standalone"}, nil); !errors.Is(err, ErrNotInstalled) {
		t.Fatalf("err = %v", err)
	}
}
