package machines

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

const ActWord = "--act"

const ActVersion = 1

const (
	ActReply   = "reply"
	ActPrompt  = "prompt"
	ActAnswer  = "answer"
	ActClose   = "close"
	ActChoices = "choices"
	ActStart   = "start"
)

const (
	MaxActText     = 64 << 10
	MaxActBlock    = 64 << 10
	MaxActLine     = 1 << 20
	MaxActOptions  = 9
	MaxActAbove    = 40
	MaxActPrograms = 16
	MaxActModels   = 200
	MaxActLevels   = 16
)

const ActTimeout = 45 * time.Second

type ActRequest struct {
	Version int    `json:"arbor_act"`
	Act     string `json:"act"`
	ID      string `json:"id"`
	Pane    string `json:"pane"`
	Text    string `json:"text,omitempty"`
	Choice  int    `json:"choice,omitempty"`
	Block   string `json:"block,omitempty"`
	Program string `json:"program,omitempty"`
	Model   string `json:"model,omitempty"`
	Effort  string `json:"effort,omitempty"`
	Subject bool   `json:"subject,omitempty"`
}

type ActOption struct {
	Number int    `json:"number"`
	Label  string `json:"label"`
}

type ActResult struct {
	Version int              `json:"arbor_act_answer"`
	Done    bool             `json:"done"`
	Said    string           `json:"said"`
	Block   string           `json:"block,omitempty"`
	Above   []string         `json:"above,omitempty"`
	Options []ActOption      `json:"options,omitempty"`
	Start   *ActStartChoices `json:"start,omitempty"`
	// Arrived says, for a reply that was refused, whether the text may be with
	// the agent all the same (ActArrivedNo, ActArrivedMaybe). An older Arbor
	// sends none and leaves it out of what it reads.
	Arrived string `json:"arrived,omitempty"`
	Subject int    `json:"subject,omitempty"`
}

const (
	ActArrivedNo    = "no"
	ActArrivedMaybe = "maybe"
)

type ActLine struct {
	Name   string `json:"name"`
	Detail string `json:"detail,omitempty"`
	Value  string `json:"value"`
	Dim    bool   `json:"dim,omitempty"`
	Other  bool   `json:"other,omitempty"`
}

type ActProgram struct {
	Word        string               `json:"word"`
	Name        string               `json:"name"`
	Refusal     string               `json:"refusal,omitempty"`
	NoAsk       bool                 `json:"no_ask,omitempty"`
	Perms       string               `json:"perms,omitempty"`
	PermsDetail string               `json:"perms_detail,omitempty"`
	Warning     string               `json:"warning,omitempty"`
	Model       string               `json:"model,omitempty"`
	Effort      string               `json:"effort,omitempty"`
	Models      []ActLine            `json:"models,omitempty"`
	Efforts     map[string][]ActLine `json:"efforts,omitempty"`
	Other       []ActLine            `json:"other,omitempty"`
}

type ActStartChoices struct {
	Project  string       `json:"project"`
	Where    string       `json:"where,omitempty"`
	Skip     bool         `json:"skip,omitempty"`
	Opening  string       `json:"opening"`
	Programs []ActProgram `json:"programs"`
}

func (r ActRequest) check() error {
	if r.Version != ActVersion {
		return &ActVersionError{Got: r.Version}
	}
	if err := actText("id", r.ID, MaxString); err != nil {
		return err
	}
	if r.ID == "" {
		return errors.New("the request names no agent")
	}
	starting := r.Act == ActChoices || r.Act == ActStart
	if !ValidPane(r.Pane) && !(starting && r.Pane == "") {
		return fmt.Errorf("the pane %q is not a tmux pane id", Clean(r.Pane, 40))
	}
	if !starting && r.Program+r.Model+r.Effort != "" {
		return errors.New("only a start names a program, a model or an effort")
	}
	switch r.Act {
	case ActReply:
		if strings.TrimSpace(r.Text) == "" {
			return errors.New("the reply is empty")
		}
		if err := checkMessage(r.Text); err != nil {
			return err
		}
		if r.Choice != 0 || r.Block != "" {
			return errors.New("a reply carries no choice")
		}
	case ActPrompt, ActClose:
		if r.Text != "" || r.Choice != 0 || r.Block != "" {
			return errors.New("a look at the question or a close carries nothing else")
		}
	case ActChoices, ActStart:
		if r.Text != "" || r.Choice != 0 || r.Block != "" {
			return errors.New("a start carries no text, choice or question")
		}
		if r.Act == ActChoices && r.Program+r.Model+r.Effort != "" {
			return errors.New("a look at what can start names no program, model or effort")
		}
		for name, s := range map[string]string{"program": r.Program, "model": r.Model, "effort": r.Effort} {
			if err := actText(name, s, MaxString); err != nil {
				return err
			}
		}
	case ActAnswer:
		if r.Choice < 1 || r.Choice > 9 {
			return fmt.Errorf("the choice %d is not a digit from 1 to 9", r.Choice)
		}
		if r.Block == "" || len(r.Block) > MaxActBlock || !utf8.ValidString(r.Block) {
			return errors.New("the answer does not say which question it answers")
		}
		if r.Text != "" {
			return errors.New("an answer carries no text")
		}
	default:
		return fmt.Errorf("%q is not an action", Clean(r.Act, 40))
	}
	return nil
}

func checkMessage(s string) error {
	if len(s) > MaxActText {
		return fmt.Errorf("the reply is longer than %d bytes", MaxActText)
	}
	if !utf8.ValidString(s) {
		return errors.New("the reply is not valid UTF-8")
	}
	for _, r := range s {
		if r == '\n' || r == '\t' {
			continue
		}
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
			return errors.New("the reply holds a control character")
		}
	}
	return nil
}

func (a ActResult) MayBeCut() bool {
	const nearly = MaxString - utf8.UTFMax + 1
	long := func(l string) bool { return len(l) >= nearly }
	altered := func(l string) bool { return Clean(l, MaxString) != l }
	return a.Subject == 0 && (len(a.Above) >= MaxActAbove || slices.ContainsFunc(a.Above, long) ||
		slices.ContainsFunc(strings.Split(a.Block, "\n"), altered) ||
		slices.ContainsFunc(a.Options, func(o ActOption) bool { return long(o.Label) }))
}

func (a ActResult) check() error {
	if a.Version != ActVersion {
		return &ActVersionError{Got: a.Version}
	}
	if a.Said == "" {
		return errors.New("the answer says nothing")
	}
	if err := actText("said", a.Said, MaxString); err != nil {
		return err
	}
	if len(a.Block) > MaxActBlock || !utf8.ValidString(a.Block) {
		return errors.New("the question is too long or not UTF-8")
	}
	if len(a.Above) > MaxActAbove {
		return errors.New("the question has too many lines")
	}
	for _, l := range a.Above {
		if err := actText("above", l, MaxString); err != nil {
			return err
		}
	}
	if a.Subject < 0 || a.Subject > len(a.Above) {
		return errors.New("the question does not hold all it is about")
	}
	if len(a.Options) > MaxActOptions {
		return errors.New("the question has too many options")
	}
	for _, o := range a.Options {
		if o.Number < 1 || o.Number > 9 {
			return fmt.Errorf("option number %d is not a digit from 1 to 9", o.Number)
		}
		if err := actText("option", o.Label, MaxString); err != nil {
			return err
		}
	}
	if a.Start != nil {
		return a.Start.check()
	}
	return nil
}

func (s *ActStartChoices) check() error {
	if len(s.Programs) > MaxActPrograms {
		return errors.New("the answer lists too many programs")
	}
	for name, v := range map[string]string{"project": s.Project, "where": s.Where, "opening": s.Opening} {
		if err := actText(name, v, MaxString); err != nil {
			return err
		}
	}
	for _, p := range s.Programs {
		for name, v := range map[string]string{"word": p.Word, "name": p.Name, "refusal": p.Refusal, "model": p.Model, "effort": p.Effort, "perms": p.Perms, "perms detail": p.PermsDetail, "warning": p.Warning} {
			if err := actText(name, v, MaxString); err != nil {
				return err
			}
		}
		if len(p.Models) > MaxActModels || len(p.Efforts) > MaxActModels || len(p.Other) > MaxActLevels {
			return errors.New("the answer lists too many models or levels")
		}
		lists := [][]ActLine{p.Models, p.Other}
		for model, levels := range p.Efforts {
			if err := actText("model", model, MaxString); err != nil {
				return err
			}
			if len(levels) > MaxActLevels {
				return errors.New("the answer lists too many levels")
			}
			lists = append(lists, levels)
		}
		for _, lines := range lists {
			for _, l := range lines {
				for name, v := range map[string]string{"line": l.Name, "detail": l.Detail, "value": l.Value} {
					if err := actText(name, v, MaxString); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}

func (s *ActStartChoices) clean() {
	if len(s.Programs) > MaxActPrograms {
		s.Programs = s.Programs[:MaxActPrograms]
	}
	cleanLines := func(lines []ActLine, max int) []ActLine {
		if len(lines) > max {
			lines = lines[:max]
		}
		for i := range lines {
			lines[i].Name, lines[i].Detail = Clean(lines[i].Name, MaxString), Clean(lines[i].Detail, MaxString)
		}
		return lines
	}
	s.Project, s.Where = Clean(s.Project, MaxString), Clean(s.Where, MaxString)
	for i := range s.Programs {
		p := &s.Programs[i]
		p.Name, p.Refusal = Clean(p.Name, MaxString), Clean(p.Refusal, MaxString)
		p.Perms, p.PermsDetail, p.Warning = Clean(p.Perms, MaxString), Clean(p.PermsDetail, MaxString), Clean(p.Warning, MaxString)
		p.Models = cleanLines(p.Models, MaxActModels)
		p.Other = cleanLines(p.Other, MaxActLevels)
		kept := map[string][]ActLine{}
		for _, l := range p.Models {
			if levels, ok := p.Efforts[l.Value]; ok {
				kept[l.Value] = cleanLines(levels, MaxActLevels)
			}
		}
		p.Efforts = kept
	}
}

type ActVersionError struct{ Got int }

func (e *ActVersionError) Error() string {
	return "the action is format " + strconv.Itoa(e.Got) + " and this Arbor reads format " + strconv.Itoa(ActVersion)
}

func EncodeRequest(w io.Writer, r ActRequest) error {
	if err := r.check(); err != nil {
		return err
	}
	return writeLine(w, r)
}

func DecodeRequest(line []byte) (ActRequest, error) {
	var r ActRequest
	if err := decodeLine(line, &r); err != nil {
		return ActRequest{}, err
	}
	if err := r.check(); err != nil {
		return ActRequest{}, err
	}
	return r, nil
}

func EncodeResult(w io.Writer, a ActResult) error {
	a.Version = ActVersion
	a.Said = Clean(a.Said, MaxString)
	for i, l := range a.Above {
		a.Above[i] = Clean(l, MaxString)
	}
	for i, o := range a.Options {
		a.Options[i].Label = Clean(o.Label, MaxString)
	}
	if len(a.Above) > MaxActAbove {
		a.Above = a.Above[:MaxActAbove]
	}
	if a.Start != nil {
		a.Start.clean()
	}
	if err := a.check(); err != nil {
		return err
	}
	return writeLine(w, a)
}

func DecodeResult(line []byte) (ActResult, error) {
	var a ActResult
	if err := decodeLine(line, &a); err != nil {
		return ActResult{}, err
	}
	if err := a.check(); err != nil {
		return ActResult{}, err
	}
	return a, nil
}

func writeLine(w io.Writer, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if len(b) > MaxActLine {
		return errors.New("the line is longer than the limit")
	}
	_, err = w.Write(append(b, '\n'))
	return err
}

func decodeLine(line []byte, v any) error {
	line = bytes.TrimSpace(line)
	if len(line) > MaxActLine {
		return errors.New("the line is longer than the limit")
	}
	if len(line) == 0 || line[0] != '{' {
		return errors.New("not an action line")
	}
	dec := json.NewDecoder(bytes.NewReader(line))
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New("more than one value on the line")
	}
	return nil
}

func ActArgs(m Machine) []string {
	return SSHArgs(m, RemoteCommand(m, ActWord))
}

type ActError struct {
	Phase          Phase
	Dest           string
	Reason         string
	NeverConnected bool
}

func (e *ActError) Error() string {
	switch e.Phase {
	case NotInstalled:
		return "Arbor is not installed on " + e.Dest + " (or not where it was saved)"
	case VersionMismatch:
		return "the Arbor on " + e.Dest + " can't do this yet: update Arbor there"
	case NeedsLogin:
		return "ssh wants a password or a host-key answer: run ssh " + e.Dest + " once in a terminal"
	case Connecting, Connected, Stale, Unreachable:
	}
	if e.Reason == "" {
		return "can't reach " + e.Dest
	}
	return "can't reach " + e.Dest + ": " + e.Reason
}

const oldArborWords = "flag provided but not defined: -act"

func OlderFarSide(req ActRequest, a ActResult) bool {
	why, ok := strings.CutPrefix(a.Said, "could not read the request: ")
	if a.Done || !ok {
		return false
	}
	return why == strconv.Quote(req.Act)+" is not an action" || req.Pane == "" && why == `the pane "" is not a tmux pane id`
}

func Act(ctx context.Context, m Machine, req ActRequest, cfg Config) (ActResult, error) {
	cfg = cfg.filled()
	var in bytes.Buffer
	if err := EncodeRequest(&in, req); err != nil {
		return ActResult{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, ActTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, cfg.SSH, ActArgs(m)...)
	cmd.Env = cfg.Env
	cmd.Stdin = &in
	out := &cappedBuffer{max: MaxActLine + 64<<10}
	cmd.Stdout = out
	tail := &errTail{}
	old := &wordWatch{w: tail, words: oldArborWords}
	cmd.Stderr = old
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return killGroup(cmd) }
	cmd.WaitDelay = 2 * time.Second
	werr := cmd.Run()
	if cmd.Process != nil {
		emptyGroup(cmd.Process.Pid, stopSettle)
	}
	if a, ok := lastResult(out.Bytes()); ok {
		return a, nil
	}
	never := cmd.Process == nil
	fail := func(p Phase, why string) (ActResult, error) {
		return ActResult{}, &ActError{Phase: p, Dest: m.Dest, Reason: why, NeverConnected: never}
	}
	if ctx.Err() != nil {
		return fail(Unreachable, "no answer within "+Ago(ActTimeout))
	}
	code := 0
	var ee *exec.ExitError
	if errors.As(werr, &ee) {
		code = ee.ExitCode()
	} else if werr != nil {
		return fail(Unreachable, "can't run "+cfg.SSH+": "+Clean(werr.Error(), 200))
	}
	text := tail.text()
	switch {
	case code == 127 || strings.Contains(text, NotInstalledText):
		return fail(NotInstalled, "")
	case code == 2 && old.saw():
		return fail(VersionMismatch, "")
	case code == 255 && wantsLogin(text):
		return fail(NeedsLogin, "")
	}
	why := tail.last()
	never = code == 255 && len(out.Bytes()) == 0 && !out.over && sshNeverConnected(why)
	switch {
	case why != "":
	case code > 0:
		why = "ssh ended with status " + strconv.Itoa(code)
	case out.over:
		why = "the answer was longer than the limit"
	default:
		why = "the other side gave no answer"
	}
	return fail(Unreachable, why)
}

func sshNeverConnected(last string) bool {
	return strings.HasPrefix(last, "ssh: connect to host ") || strings.HasPrefix(last, "ssh: Could not resolve hostname ")
}

type wordWatch struct {
	mu    sync.Mutex
	w     io.Writer
	words string
	carry string
	seen  bool
}

func (t *wordWatch) Write(p []byte) (int, error) {
	n, err := t.w.Write(p)
	t.mu.Lock()
	defer t.mu.Unlock()
	s := t.carry + string(p)
	if strings.Contains(s, t.words) {
		t.seen = true
	}
	if keep := len(t.words) - 1; len(s) > keep {
		s = s[len(s)-keep:]
	}
	t.carry = s
	return n, err
}

func (t *wordWatch) saw() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.seen
}

func lastResult(out []byte) (ActResult, bool) {
	var found ActResult
	ok := false
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 0, 64<<10), MaxActLine+2)
	for sc.Scan() {
		if a, err := DecodeResult(sc.Bytes()); err == nil {
			found, ok = a, true
		}
	}
	return found, ok
}

type cappedBuffer struct {
	buf  bytes.Buffer
	max  int
	over bool
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	if room := c.max - c.buf.Len(); room < len(p) {
		c.over = true
		if room > 0 {
			c.buf.Write(p[:room])
		}
		return len(p), nil
	}
	return c.buf.Write(p)
}

func (c *cappedBuffer) Bytes() []byte {
	if c.over {
		return nil
	}
	return c.buf.Bytes()
}

func actText(name, s string, max int) error {
	if err := checkText(name, s, max); err != nil {
		return errors.New(strings.TrimPrefix(err.Error(), "bad Arbor report line: "))
	}
	return nil
}
