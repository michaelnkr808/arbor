package opencodep

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/procgroup"
	"github.com/michaelnkr808/arbor/internal/programs"
)

const ProviderName = programs.IDOpenCode

var ErrNotInstalled = errors.New("the opencode program was not found; install OpenCode first")

var ErrBothSettings = errors.New("your environment sets both OPENCODE_CONFIG and OPENCODE_CONFIG_CONTENT, and Arbor won't replace either of yours to run this job on OpenCode: unset one of them")

const (
	configEnv        = "OPENCODE_CONFIG"
	configContentEnv = "OPENCODE_CONFIG_CONTENT"
	defaultGrace     = 500 * time.Millisecond
	defaultMaxLine   = 16 << 20
	defaultMaxOutput = 64 << 20
	defaultDelete    = 30 * time.Second
	defaultErrorWait = 2 * time.Second
	stderrKeep       = 8 << 10
)

var sessionForm = regexp.MustCompile(`^ses_[0-9A-Za-z]{1,100}$`)

type Provider struct {
	binary string
	model  string

	grace         time.Duration
	maxLine       int
	maxOutput     int
	deleteTimeout time.Duration
	errorWait     time.Duration
	tmpRoot       string
}

var _ llm.Provider = (*Provider)(nil)

func New(binary, model string) (*Provider, error) {
	if binary == "" {
		binary = "opencode"
	}
	if _, err := exec.LookPath(binary); err != nil {
		return nil, ErrNotInstalled
	}
	if model != "" {
		if why := programs.ByID(programs.IDOpenCode).CheckModel(model); why != "" {
			return nil, errors.New(why)
		}
	}
	return &Provider{
		binary:        binary,
		model:         model,
		grace:         defaultGrace,
		maxLine:       defaultMaxLine,
		maxOutput:     defaultMaxOutput,
		deleteTimeout: defaultDelete,
		errorWait:     defaultErrorWait,
	}, nil
}

func (p *Provider) Name() string { return ProviderName }

func (p *Provider) Model() string { return p.model }

func (p *Provider) Stream(ctx context.Context, req llm.Request) <-chan llm.Event {
	events := make(chan llm.Event, 16)
	go func() {
		defer close(events)
		p.run(ctx, req, events)
	}()
	return events
}

func (p *Provider) args(j *job) []string {
	args := []string{"run", "--standalone", "--format", "json", "--agent", j.agent}
	if p.model != "" {
		args = append(args, "--model", p.model)
	}
	if j.rec.Fork != "" {
		args = append(args, "--session", j.rec.Fork, "--fork")
	} else {
		args = append(args, "--session", j.rec.Session)
	}
	return append(args, "--archived")
}

func forkOf(req llm.Request) (string, error) {
	if req.OneShot || req.ForkFrom == "" {
		return "", nil
	}
	if !sessionForm.MatchString(req.ForkFrom) {
		return "", errors.New("that is not an OpenCode session id Arbor can copy")
	}
	return req.ForkFrom, nil
}

type job struct {
	tmp   string
	dir   string
	agent string
	env   []string
	rec   record
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func jobConfig(agent, system string) string {
	config := map[string]any{
		"policies": []map[string]string{
			{"action": "plugin.use", "resource": "*", "effect": "deny"},
			{"action": "mcp.use", "resource": "*", "effect": "deny"},
		},
	}
	if system != "" {
		config["agent"] = map[string]any{
			agent: map[string]any{
				"mode":        "primary",
				"description": "Arbor's own job",
				"prompt":      "{file:" + system + "}",
				"permission":  map[string]string{"*": "deny"},
			},
		}
	}
	data, _ := json.Marshal(config)
	return string(data)
}

func (p *Provider) prepare(req llm.Request, fork, prompt string) (*job, error) {
	tmp, err := os.MkdirTemp(p.tmpRoot, jobPrefix+"*")
	if err != nil {
		return nil, fmt.Errorf("could not make a folder for OpenCode: %w", err)
	}
	j := &job{tmp: tmp, dir: filepath.Join(tmp, "work")}
	fail := func(err error) (*job, error) {
		_ = os.RemoveAll(tmp)
		return nil, err
	}
	if err := os.Mkdir(j.dir, 0o700); err != nil {
		return fail(fmt.Errorf("could not make a folder for OpenCode: %w", err))
	}
	if fork != "" && req.Dir != "" {
		j.dir = req.Dir
	}
	system := filepath.Join(tmp, "system.md")
	if strings.ContainsAny(system, "{}\"\n") {
		return fail(errors.New("the temporary folder's name can't be handed to OpenCode"))
	}
	if err := os.WriteFile(system, []byte(req.System), 0o600); err != nil {
		return fail(fmt.Errorf("could not write the prompt for OpenCode: %w", err))
	}
	name, err := randomHex(8)
	if err != nil {
		return fail(err)
	}
	j.agent = "arbor-" + name
	env, err := environ(os.Environ(), jobConfig(j.agent, system), filepath.Join(tmp, "opencode.json"))
	if err != nil {
		return fail(err)
	}
	j.env = env
	j.rec = record{PID: os.Getpid(), Dir: j.dir, Agent: j.agent, Fork: fork, Started: time.Now().UnixMilli(), Prompt: promptHash(prompt)}
	if fork == "" {
		id, err := randomHex(10)
		if err != nil {
			return fail(err)
		}
		j.rec.Session = "ses_arbor" + id
	}
	if err := writeRecord(tmp, j.rec); err != nil {
		return fail(fmt.Errorf("could not write down OpenCode's job: %w", err))
	}
	return j, nil
}

func environ(from []string, config, file string) ([]string, error) {
	env := []string{}
	var own, inline bool
	for _, kv := range from {
		name, value, _ := strings.Cut(kv, "=")
		switch {
		case strings.HasPrefix(name, "ARBOR_") || keys.ChildStripped(name) || name == "TMUX" || name == "TMUX_PANE":
			continue
		case name == configEnv:
			own = value != ""
		case name == configContentEnv:
			inline = value != ""
		}
		env = append(env, kv)
	}
	switch {
	case !inline:
		return append(withoutVar(env, configContentEnv), configContentEnv+"="+config), nil
	case !own:
		if err := os.WriteFile(file, []byte(config), 0o600); err != nil {
			return nil, fmt.Errorf("could not write the OpenCode settings for this job: %w", err)
		}
		return append(withoutVar(env, configEnv), configEnv+"="+file), nil
	}
	return nil, ErrBothSettings
}

func withoutVar(env []string, name string) []string {
	out := env[:0:0]
	for _, kv := range env {
		if n, _, _ := strings.Cut(kv, "="); n != name {
			out = append(out, kv)
		}
	}
	return out
}

func (p *Provider) run(ctx context.Context, req llm.Request, out chan<- llm.Event) {
	prompt, err := buildPrompt(req)
	if err != nil {
		emitError(ctx, out, err)
		return
	}
	fork, err := forkOf(req)
	if err != nil {
		emitError(ctx, out, err)
		return
	}
	j, err := p.prepare(req, fork, prompt)
	if err != nil {
		emitError(ctx, out, err)
		return
	}
	started := false
	defer func() {
		if !started || p.cleanJob(j) {
			_ = os.RemoveAll(j.tmp)
		}
	}()

	cmd := exec.Command(p.binary, p.args(j)...)
	cmd.Dir, cmd.Env = j.dir, j.env
	procgroup.Own(cmd)
	stderr := &tailBuffer{max: stderrKeep}
	cmd.Stderr = stderr
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stdin = strings.NewReader(prompt)
	cmd.WaitDelay = time.Second
	endGroup, err := procgroup.Start(cmd)
	if err != nil {
		pw.Close()
		emitError(ctx, out, fmt.Errorf("could not start OpenCode: %w", err))
		return
	}
	started = true
	j.rec.JobPID = cmd.Process.Pid
	if start, command, err := procInfo(cmd.Process.Pid); err == nil {
		j.rec.JobStart, j.rec.JobCommand = start, command
	}
	_ = writeRecord(j.tmp, j.rec)
	exited := make(chan struct{})
	var waitErr error
	go func() {
		waitErr = cmd.Wait()
		pw.Close()
		endGroup()
		close(exited)
	}()
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			stopGroup(cmd, exited, p.grace)
		case <-done:
		}
	}()

	t := &turn{ctx: ctx, out: out, progress: req.Progress}
	if fork != "" {
		t.onSession = func(id string) {
			if id != fork {
				j.rec.Copy = id
				_ = writeRecord(j.tmp, j.rec)
			}
		}
	}
	fatal := p.readEvents(pr, t)
	pr.Close()
	var je *jobError
	if errors.As(fatal, &je) {
		select {
		case <-exited:
		case <-time.After(p.errorWait):
		}
	}
	if fatal != nil {
		procgroup.Kill(cmd)
	}
	<-exited
	close(done)
	procgroup.Kill(cmd)
	p.report(ctx, out, t, fatal, stderr, waitErr)
}

func (p *Provider) cleanJob(j *job) bool {
	c := cleaner{binary: p.binary, timeout: p.deleteTimeout}
	return c.clean(context.Background(), j.rec, j.env)
}

func (p *Provider) report(ctx context.Context, out chan<- llm.Event, t *turn, fatal error, stderr *tailBuffer, waitErr error) {
	var je *jobError
	switch {
	case errors.Is(fatal, errReaderGone):
	case errors.As(fatal, &je):
		emitError(ctx, out, je.explain(t.detail(stderr)))
	case fatal != nil:
		emitError(ctx, out, fatal)
	case ctx.Err() != nil:
		emitError(ctx, out, ctx.Err())
	case waitErr != nil:
		emitError(ctx, out, &ReportedError{Text: withDetail(fmt.Sprintf("OpenCode ended unexpectedly (%v)", waitErr), t.detail(stderr)).Error()})
	case t.steps == 0:
		emitError(ctx, out, &ReportedError{Text: withDetail("the reply ended unexpectedly", t.detail(stderr)).Error()})
	default:
		t.finish()
	}
}

func (p *Provider) readEvents(r io.Reader, t *turn) error {
	br := bufio.NewReader(r)
	total := 0
	for {
		line, tooLong, n, err := readLine(br, p.maxLine)
		total += n
		if total > p.maxOutput {
			return errors.New("the reply was larger than Arbor accepts")
		}
		if len(line) > 0 && !tooLong {
			if herr := t.handle(line); herr != nil {
				return herr
			}
		}
		if err != nil {
			return nil
		}
	}
}

func stopGroup(cmd *exec.Cmd, exited <-chan struct{}, grace time.Duration) {
	if cmd.Process != nil && syscall.Kill(-cmd.Process.Pid, 0) == nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGINT)
	}
	select {
	case <-exited:
	case <-time.After(grace):
	}
	procgroup.Kill(cmd)
}

func emitError(ctx context.Context, out chan<- llm.Event, err error) {
	llm.Emit(ctx, out, llm.Event{Kind: llm.EventError, Err: err})
}

func withDetail(msg, detail string) error {
	if detail != "" {
		return fmt.Errorf("%s: %s", msg, detail)
	}
	return errors.New(msg)
}
