package modellist

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"github.com/michaelnkr808/arbor/internal/procgroup"
	"github.com/michaelnkr808/arbor/internal/programs"
)

const (
	DefaultTimeout = 3 * time.Second
	CacheFor       = 60 * time.Second
	MaxStderrLine  = 200
	killGrace      = time.Second
	maxStderrRead  = 64 << 10
	standaloneFlag = "--standalone"
	maxCatalog     = 2 << 20
)

var (
	ErrNoCommand    = errors.New("Arbor does not ask this program for its models")
	ErrNotInstalled = errors.New("the program is not installed (not on your PATH)")
	ErrTimedOut     = errors.New("the program did not answer in time")
	ErrNoModels     = errors.New("the program listed no models")
	ErrUnsafeArgs   = errors.New("the models command would start a background service, so it was not run")
	ErrTooLarge     = errors.New("the model list was larger than 2 MiB")
)

type ExitError struct {
	Code   int
	Stderr string
	all    string
}

func (e *ExitError) Error() string {
	if e.Stderr == "" {
		return fmt.Sprintf("the program failed (exit %d)", e.Code)
	}
	return fmt.Sprintf("the program failed (exit %d): %s", e.Code, e.Stderr)
}

type Result struct {
	Names   []string
	Refused int
	At      time.Time
	// Models are the listed models with what the program's catalog says of
	// each, in Names' order; nil for a program whose list is names only.
	Models   []Model
	Unlisted []Model
	// Builtin says the answer is the list built into the program (its row's
	// Fallback), read because the program's own refreshed list failed: it
	// may be out of date.
	Builtin bool
}

// Model is one listed model as the program's catalog describes it.
type Model struct {
	// Name is what the program's model flag takes; Display the name the
	// program shows people, "" when it gives none.
	Name, Display string
	// Efforts are the levels the model takes, in the catalog's order, and
	// DefaultEffort the one it uses with none given ("" when unnamed).
	Efforts       []string
	DefaultEffort string
	// Saved is true for the model the person's own settings name.
	Saved bool
	// Variants are, for a model whose program lists one name per level, the
	// name its model flag takes for each of Efforts; nil for any other.
	Variants map[string]string
}

// Shown is the name to show a person: Display, else Name.
func (m Model) Shown() string {
	if m.Display != "" {
		return m.Display
	}
	return m.Name
}

// Efforts are the levels of m that k's start takes, in the catalog's order.
func Efforts(k programs.Kind, m Model) []string {
	if k.Launch().ListedEfforts {
		return slices.Clone(m.Efforts)
	}
	var out []string
	for _, e := range m.Efforts {
		if slices.Contains(k.Launch().Efforts, e) {
			out = append(out, e)
		}
	}
	return out
}

// AnyEfforts are the levels that k's start takes and at least one of models
// takes, in the order of k's row.
func AnyEfforts(k programs.Kind, models []Model) []string {
	var out []string
	if k.Launch().ListedEfforts {
		for _, m := range models {
			for _, e := range m.Efforts {
				if !slices.Contains(out, e) {
					out = append(out, e)
				}
			}
		}
		return out
	}
	for _, e := range k.Launch().Efforts {
		if slices.ContainsFunc(models, func(m Model) bool { return slices.Contains(m.Efforts, e) }) {
			out = append(out, e)
		}
	}
	return out
}

func List(ctx context.Context, kind programs.Kind) (names []string, at time.Time, err error) {
	res, err := Get(ctx, kind)
	if err != nil {
		return nil, time.Time{}, err
	}
	return res.Names, res.At, nil
}

func Get(ctx context.Context, kind programs.Kind) (Result, error) {
	return shared.get(ctx, kind)
}

// Listed is Get for any program whose row describes how its models are
// listed (Kind.ModelCatalog), in the way its row says.
func Listed(ctx context.Context, kind programs.Kind) (Result, error) {
	cat, ok := kind.ModelCatalog()
	if !kind.Known() || !ok {
		return Result{}, ErrNoCommand
	}
	return shared.lookup(ctx, kind, cat)
}

// Fresh is Listed without the shared answer: it always asks the program and
// keeps nothing for the next caller.
func Fresh(ctx context.Context, kind programs.Kind) (Result, error) {
	cat, ok := kind.ModelCatalog()
	if !kind.Known() || !ok {
		return Result{}, ErrNoCommand
	}
	return newLister().lookup(ctx, kind, cat)
}

// FreshAt is Fresh with the program at path in place of the one on the PATH
// (a bare name is looked up on the PATH).
func FreshAt(ctx context.Context, kind programs.Kind, path string) (Result, error) {
	cat, ok := kind.ModelCatalog()
	if !kind.Known() || !ok {
		return Result{}, ErrNoCommand
	}
	l := newLister()
	l.lookPath = func(string) (string, error) { return exec.LookPath(path) }
	return l.lookup(ctx, kind, cat)
}

var shared = newLister()

type lister struct {
	lookPath   func(string) (string, error)
	runCmd     func(ctx context.Context, path string, args, env []string) (string, error)
	runCatalog func(ctx context.Context, path string, args, env []string) (string, error)
	serverKeys func(ctx context.Context) (tmuxServer, []string, bool)
	timer      func(d time.Duration) (<-chan time.Time, func() bool)
	timeout    time.Duration
	ttl        time.Duration
	now        func() time.Time

	mu      sync.Mutex
	entries map[string]*entry
	last    map[string]Result
}

func placeOf(kind programs.Kind, env []string) string {
	return fmt.Sprintf("%s %x", kind.ID, sha256.Sum256([]byte(strings.Join(env, "\x00"))))
}

func (l *lister) forgetExpired() {
	for at, e := range l.entries {
		if e.flight == nil && e.dying == nil && !l.now().Before(e.expires) {
			delete(l.entries, at)
		}
	}
}

type entry struct {
	res     Result
	expires time.Time
	flight  *flight
	dying   *flight
}

type flight struct {
	done    chan struct{}
	cancel  context.CancelCauseFunc
	waiters int
	res     Result
	err     error
}

func newLister() *lister {
	return &lister{
		lookPath:   exec.LookPath,
		runCmd:     runModels,
		runCatalog: runCatalog,
		serverKeys: serverKeyNames,
		timer: func(d time.Duration) (<-chan time.Time, func() bool) {
			t := time.NewTimer(d)
			return t.C, t.Stop
		},
		timeout: DefaultTimeout,
		ttl:     CacheFor,
		now:     time.Now,
		entries: map[string]*entry{},
		last:    map[string]Result{},
	}
}

func (l *lister) get(ctx context.Context, kind programs.Kind) (Result, error) {
	args := kind.ModelsArgs()
	if !kind.Known() || args == nil {
		return Result{}, ErrNoCommand
	}
	return l.lookup(ctx, kind, programs.ModelCatalog{Args: args, Format: programs.CatalogLines})
}

func (l *lister) lookup(ctx context.Context, kind programs.Kind, cat programs.ModelCatalog) (Result, error) {
	if ctx.Err() != nil {
		return Result{}, ctxError(ctx)
	}
	var f *flight
	var e *entry
	env := cleanEnv(kind)
	at := placeOf(kind, env)
	for f == nil {
		l.mu.Lock()
		e = l.entries[at]
		if e == nil {
			l.forgetExpired()
			e = &entry{}
			l.entries[at] = e
		}
		if !e.expires.IsZero() && l.now().Before(e.expires) {
			res := copyResult(e.res)
			l.mu.Unlock()
			return res, nil
		}
		if d := e.dying; d != nil {
			l.mu.Unlock()
			select {
			case <-d.done:
			case <-ctx.Done():
				return Result{}, ctxError(ctx)
			}
			continue
		}
		f = e.flight
		if f == nil {
			timeout := max(l.timeout, cat.Timeout)
			if dl, ok := ctx.Deadline(); ok {
				timeout = min(timeout, time.Until(dl))
			}
			fctx, cancel := context.WithCancelCause(context.WithoutCancel(ctx))
			f = &flight{done: make(chan struct{}), cancel: cancel}
			e.flight = f
			path, err := l.lookPath(kind.Program)
			if err != nil {
				path = ""
			}
			go l.run(fctx, timeout, kind, cat, program{path, env}, e, f)
		}
		f.waiters++
		l.mu.Unlock()
	}

	select {
	case <-f.done:
		return copyResult(f.res), f.err
	case <-ctx.Done():
		l.mu.Lock()
		f.waiters--
		detached := f.waiters == 0 && e.flight == f
		if detached {
			f.cancel(nil)
			e.flight = nil
			e.dying = f
		}
		l.mu.Unlock()
		if detached {
			<-f.done
		}
		return Result{}, ctxError(ctx)
	}
}

func Known(kind programs.Kind) (Result, bool) { return shared.known(kind) }

func LastRead(kind programs.Kind) (Result, bool) {
	shared.mu.Lock()
	defer shared.mu.Unlock()
	res, ok := shared.last[kind.ID]
	return copyResult(res), ok
}

func (l *lister) known(kind programs.Kind) (Result, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.entries[placeOf(kind, cleanEnv(kind))]
	if e == nil || e.expires.IsZero() || !l.now().Before(e.expires) {
		return Result{}, false
	}
	return copyResult(e.res), true
}

func (l *lister) waiting(id string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for at, e := range l.entries {
		if strings.HasPrefix(at, id+" ") && e.flight != nil {
			n += e.flight.waiters
		}
	}
	return n
}

func copyResult(r Result) Result {
	r.Names = slices.Clone(r.Names)
	r.Models, r.Unlisted = copyModels(r.Models), copyModels(r.Unlisted)
	return r
}

func copyModels(from []Model) []Model {
	if from == nil {
		return nil
	}
	models := make([]Model, len(from))
	for i, m := range from {
		m.Efforts = slices.Clone(m.Efforts)
		m.Variants = maps.Clone(m.Variants)
		models[i] = m
	}
	return models
}

func ctxError(ctx context.Context) error {
	if errors.Is(context.Cause(ctx), ErrTimedOut) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return ErrTimedOut
	}
	return ctx.Err()
}

type program struct {
	path string
	env  []string
}

func (l *lister) run(ctx context.Context, timeout time.Duration, kind programs.Kind, cat programs.ModelCatalog, from program, e *entry, f *flight) {
	res, err := l.fetch(ctx, timeout, kind, cat, from)
	f.cancel(nil)
	l.mu.Lock()
	f.res, f.err = res, err
	if err == nil && !res.Builtin {
		l.last[kind.ID] = res
	}
	if e.flight == f {
		if err == nil {
			e.res = res
			e.expires = res.At.Add(l.ttl)
		}
		e.flight = nil
	}
	if e.dying == f {
		e.dying = nil
	}
	l.mu.Unlock()
	close(f.done)
}

func (l *lister) fetch(ctx context.Context, timeout time.Duration, kind programs.Kind, cat programs.ModelCatalog, from program) (Result, error) {
	form, ok := formats[cat.Format]
	if !ok {
		return Result{}, ErrNoCommand
	}
	if from.path == "" {
		return Result{}, ErrNotInstalled
	}
	res, err := l.read(ctx, timeout, kind, form, from, cat.Args)
	if err == nil || cat.Fallback == nil || errors.Is(err, ErrNoModels) || ctx.Err() != nil {
		return res, err
	}
	builtin, ferr := l.read(ctx, timeout, kind, form, from, cat.Fallback)
	if ferr != nil {
		return Result{}, err
	}
	builtin.Builtin = true
	return builtin, nil
}

func (l *lister) read(ctx context.Context, timeout time.Duration, kind programs.Kind, form format, from program, args []string) (Result, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	fire, stop := l.timer(timeout)
	defer stop()
	go func() {
		select {
		case <-fire:
			cancel(ErrTimedOut)
		case <-ctx.Done():
		}
	}()
	run := l.runCatalog
	if form.guarded {
		run = l.runCmd
	}
	path, env := from.path, from.env
	if kind.Launch().KeepsKeys {
		if srv, names, ok := l.serverKeys(ctx); ok {
			env = withoutKeys(env)
			if len(names) > 0 {
				path, args = withServerKeys(srv, names, path, args)
			}
		}
	}
	out, err := run(ctx, path, args, env)
	cat, listed := kind.ModelCatalog()
	if listed {
		said := out
		var ee *ExitError
		if errors.As(err, &ee) {
			said = ee.all
		}
		if signed := signedOut(kind, cat, said); signed != nil {
			return Result{}, signed
		}
	}
	if err != nil {
		var ee *ExitError
		if listed && errors.As(err, &ee) && ee.all != "" && len(cat.Progress) > 0 {
			ee.Stderr = firstLine(withoutProgress(ee.all, cat.Progress))
		}
		return Result{}, err
	}
	names, models, refused, err := form.read(kind, out)
	if err != nil {
		return Result{}, err
	}
	if len(names) == 0 {
		return Result{Refused: refused}, ErrNoModels
	}
	res := Result{Names: names, Models: models, Refused: refused, At: l.now()}
	if form.unlisted != nil {
		res.Unlisted = form.unlisted(out)
	}
	return res, nil
}

var passedEnv = []string{
	"PATH", "HOME", "USER", "LOGNAME", "LANG", "LC_ALL", "LC_CTYPE", "TMPDIR",
	"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME",
	"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "ALL_PROXY",
	"http_proxy", "https_proxy", "no_proxy", "all_proxy",
	"SSL_CERT_FILE", "SSL_CERT_DIR", "NODE_EXTRA_CA_CERTS",
}

const defaultPath = "/usr/bin:/bin"

var secretSuffixes = []string{"_API_KEY", "_TOKEN", "_KEY", "_SECRET", "_PASSWORD"}

func isSecretName(name string) bool {
	upper := strings.ToUpper(name)
	for _, s := range secretSuffixes {
		if strings.HasSuffix(upper, s) {
			return true
		}
	}
	return false
}

func cleanEnv(kind programs.Kind) []string {
	env := []string{}
	havePath := false
	for _, k := range passedEnv {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
			havePath = havePath || k == "PATH"
		}
	}
	if !havePath {
		env = append(env, "PATH="+defaultPath)
	}
	if name := kind.Launch().ConfigDirEnv; name != "" {
		if v, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+v)
		}
	}
	if cat, ok := kind.ModelCatalog(); ok {
		for _, name := range cat.Env {
			if v, ok := os.LookupEnv(name); ok && !isSecretName(name) {
				env = append(env, name+"="+v)
			}
		}
	}
	if kind.ID == programs.IDOpenCode {
		for _, kv := range os.Environ() {
			name, _, _ := strings.Cut(kv, "=")
			if strings.HasPrefix(name, "OPENCODE_") && !isSecretName(name) {
				env = append(env, kv)
			}
		}
	}
	if kind.Launch().KeepsKeys {
		for _, kv := range os.Environ() {
			if name, _, _ := strings.Cut(kv, "="); keyName(name) {
				env = append(env, kv)
			}
		}
	}
	return env
}

func runModels(ctx context.Context, path string, args, env []string) (string, error) {
	if !slices.Contains(args, standaloneFlag) {
		return "", ErrUnsafeArgs
	}
	return runCommand(ctx, path, args, env, programs.MaxModelsOutput)
}

func runCatalog(ctx context.Context, path string, args, env []string) (string, error) {
	out, err := runCommand(ctx, path, args, env, maxCatalog)
	if err != nil {
		return "", err
	}
	if len(out) > maxCatalog {
		return "", ErrTooLarge
	}
	return out, nil
}

func runCommand(ctx context.Context, path string, args, env []string, limit int) (string, error) {
	if !filepath.IsAbs(path) {
		return "", ErrNotInstalled
	}
	dir, err := os.MkdirTemp("", "arbor-models-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)

	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = dir
	cmd.Env = append([]string{}, env...)
	cmd.Stdin = nil
	var stdout capped
	stdout.max = limit + 1
	var stderr capped
	stderr.max = maxStderrRead
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return killGroup(cmd) }
	cmd.WaitDelay = killGrace

	untrack, err := procgroup.Start(cmd)
	if err != nil {
		return "", err
	}
	werr := cmd.Wait()
	untrack()
	_ = killGroup(cmd)
	if errors.Is(werr, exec.ErrWaitDelay) && cmd.ProcessState != nil && cmd.ProcessState.Success() {
		werr = nil
	}

	if ctx.Err() != nil {
		return "", ctxError(ctx)
	}
	if werr != nil {
		var ee *exec.ExitError
		if errors.As(werr, &ee) {
			return "", &ExitError{Code: ee.ExitCode(), Stderr: firstLine(stderr.buf.String()), all: stderr.buf.String()}
		}
		return "", werr
	}
	return stdout.buf.String(), nil
}

func killGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
}

type capped struct {
	buf bytes.Buffer
	max int
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - c.buf.Len(); room > 0 {
		c.buf.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

var ansiCode = regexp.MustCompile(`\x1b(\[[0-9;?]*[ -/]*[@-~]|\][^\x07\x1b\n]*(\x07|\x1b\\)?)`)

func withoutProgress(s string, progress []string) string {
	var keep []string
	for _, line := range strings.Split(s, "\n") {
		text := strings.TrimSpace(line)
		if !slices.ContainsFunc(progress, func(p string) bool { return strings.HasPrefix(text, p) }) {
			keep = append(keep, line)
		}
	}
	return strings.Join(keep, "\n")
}

func firstLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		clean := strings.Join(strings.Fields(strings.Map(func(r rune) rune {
			if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
				return ' '
			}
			return r
		}, ansiCode.ReplaceAllString(line, ""))), " ")
		if clean == "" {
			continue
		}
		if r := []rune(clean); len(r) > MaxStderrLine {
			clean = string(r[:MaxStderrLine])
		}
		return clean
	}
	return ""
}
