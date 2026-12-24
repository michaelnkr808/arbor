package arbormcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

const MaxLine = 1 << 20

const maxInFlight = 8

const stopGrace = 2 * time.Second

var ProtocolVersions = []string{"2025-11-25", "2025-06-18", "2024-11-05"}

const (
	codeParse          = -32700
	codeInvalidRequest = -32600
	codeNoMethod       = -32601
	codeInvalidParams  = -32602
	codeBusy           = -32000
)

type Agent struct {
	Name, Session, Position, Program, State string
	NeedsYou                                bool
	ProjectName, ProjectFolder              string
}

type Backend struct {
	Identify            func() (string, error)
	Prove               func(ctx context.Context) (string, error)
	Agents              func(ctx context.Context) ([]Agent, error)
	Unseen              func(program string) string
	Send                func(to, text string) (string, error)
	RequestSpecialist   func(identity, why, identityText string) (string, error)
	RequestSpecialistOn func(identity, why, identityText, program, model string) (string, error)
	ProposeIdentity     func(name, text string) (string, error)
	RequestWorker       func(w WorkerAsk) (string, error)
}

type WorkerAsk struct {
	Name, Task, Program, Model, Effort, Identity string
}

type Limit struct {
	N   int
	Per time.Duration
}

type Config struct {
	Workspace  *workspace.Workspace
	Backend    Backend
	Pane       string
	Version    string
	Now        func() time.Time
	WaitEvery  time.Duration
	MaxWait    time.Duration
	SendLimits []Limit
}

var DefaultSendLimits = []Limit{{N: 5, Per: time.Minute}, {N: 40, Per: time.Hour}}

type server struct {
	c     Config
	out   io.Writer
	outMu sync.Mutex

	mu      sync.Mutex
	stateMu sync.Mutex
	calls   map[string]*call
	slots   chan struct{}
	queue   chan func()
	wg      sync.WaitGroup

	longCtx context.Context
}

type call struct {
	cancel    context.CancelFunc
	cancelled bool
}

type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  *string         `json:"method"`
	Params  json.RawMessage `json:"params"`
	Result  json.RawMessage `json:"result"`
	Error   json.RawMessage `json:"error"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func Serve(ctx context.Context, in io.Reader, out io.Writer, c Config) error {
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.WaitEvery <= 0 {
		c.WaitEvery = 5 * time.Second
	}
	if c.MaxWait <= 0 {
		c.MaxWait = 5 * time.Minute
	}
	if c.SendLimits == nil {
		c.SendLimits = DefaultSendLimits
	}
	s := &server{c: c, out: out, calls: map[string]*call{}, slots: make(chan struct{}, maxInFlight), queue: make(chan func(), maxInFlight)}
	outer := ctx
	ctx, cancel := context.WithCancel(ctx)
	longCtx, cancelLong := context.WithCancel(ctx)
	s.longCtx = longCtx
	serial := make(chan struct{})
	go func() {
		defer close(serial)
		for f := range s.queue {
			f()
		}
	}()
	defer func() {
		cancelLong()
		close(s.queue)
		done := make(chan struct{})
		go func() {
			<-serial
			s.wg.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-outer.Done():
			select {
			case <-done:
			case <-time.After(stopGrace):
			}
		}
		cancel()
	}()
	lines := make(chan readResult)
	go func() {
		r := bufio.NewReaderSize(in, 64<<10)
		for {
			line, tooLong, err := readLine(r, MaxLine)
			select {
			case lines <- readResult{line, tooLong, err}:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
	for {
		var got readResult
		select {
		case <-ctx.Done():
			return nil
		case got = <-lines:
		}
		if got.tooLong {
			s.reply(nil, nil, &rpcError{Code: codeInvalidRequest, Message: "the message is too large"})
		} else if len(bytes.TrimSpace(got.line)) > 0 {
			s.handle(ctx, got.line)
		}
		if got.err != nil {
			if errors.Is(got.err, io.EOF) {
				return nil
			}
			return got.err
		}
	}
}

type readResult struct {
	line    []byte
	tooLong bool
	err     error
}

func readLine(r *bufio.Reader, max int) ([]byte, bool, error) {
	var line []byte
	tooLong := false
	for {
		chunk, err := r.ReadSlice('\n')
		if !tooLong {
			if len(line)+len(chunk) > max+1 {
				tooLong, line = true, nil
			} else {
				line = append(line, chunk...)
			}
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		return bytes.TrimRight(line, "\r\n"), tooLong, err
	}
}

func validID(id json.RawMessage) bool {
	var v any
	if json.Unmarshal(id, &v) != nil {
		return false
	}
	switch v.(type) {
	case string, float64:
		return true
	}
	return false
}

func (s *server) handle(ctx context.Context, line []byte) {
	trimmed := bytes.TrimSpace(line)
	if trimmed[0] == '[' {
		s.reply(nil, nil, &rpcError{Code: codeInvalidRequest, Message: "batches are not supported"})
		return
	}
	var m message
	if trimmed[0] != '{' || json.Unmarshal(trimmed, &m) != nil {
		s.reply(nil, nil, &rpcError{Code: codeParse, Message: "parse error"})
		return
	}
	hasID := len(m.ID) > 0
	if hasID && !validID(m.ID) {
		s.reply(nil, nil, &rpcError{Code: codeInvalidRequest, Message: "the id must be a string or a number"})
		return
	}
	if m.Method == nil {
		if hasID && (m.Result != nil || m.Error != nil) {
			return
		}
		if hasID {
			s.reply(m.ID, nil, &rpcError{Code: codeInvalidRequest, Message: "no method"})
		}
		return
	}
	if m.JSONRPC != "2.0" {
		if hasID {
			s.reply(m.ID, nil, &rpcError{Code: codeInvalidRequest, Message: "jsonrpc must be 2.0"})
		}
		return
	}
	if !hasID {
		if *m.Method == "notifications/cancelled" {
			s.cancel(m.Params)
		}
		return
	}
	switch *m.Method {
	case "initialize":
		s.reply(m.ID, s.initialize(m.Params), nil)
	case "ping":
		s.reply(m.ID, struct{}{}, nil)
	case "tools/list":
		s.reply(m.ID, map[string]any{"tools": toolList()}, nil)
	case "tools/call":
		s.startCall(ctx, m.ID, m.Params)
	default:
		s.reply(m.ID, nil, &rpcError{Code: codeNoMethod, Message: "method not found: " + clip(*m.Method, 80)})
	}
}

func (s *server) initialize(params json.RawMessage) any {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	_ = json.Unmarshal(params, &p)
	version := ProtocolVersions[0]
	for _, v := range ProtocolVersions {
		if v == p.ProtocolVersion {
			version = v
		}
	}
	return map[string]any{
		"protocolVersion": version,
		"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
		"serverInfo":      map[string]any{"name": "arbor", "version": s.c.Version},
		"instructions":    instructions,
	}
}

func (s *server) cancel(params json.RawMessage) {
	var p struct {
		RequestID json.RawMessage `json:"requestId"`
	}
	if json.Unmarshal(params, &p) != nil || len(p.RequestID) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, ok := s.calls[string(p.RequestID)]; ok {
		c.cancelled = true
		c.cancel()
	}
}

func (s *server) startCall(ctx context.Context, id json.RawMessage, params json.RawMessage) {
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if json.Unmarshal(params, &p) != nil {
		s.reply(id, nil, &rpcError{Code: codeInvalidParams, Message: "tools/call needs a name and arguments"})
		return
	}
	t, ok := toolByName(p.Name)
	if !ok {
		s.reply(id, nil, &rpcError{Code: codeInvalidParams, Message: "unknown tool: " + clip(p.Name, 80)})
		return
	}
	select {
	case s.slots <- struct{}{}:
	default:
		s.reply(id, nil, &rpcError{Code: codeBusy, Message: "too many calls at once; try again when one ends"})
		return
	}
	key := string(id)
	parent := ctx
	if t.long {
		parent = s.longCtx
	}
	cctx, cancel := context.WithCancel(parent)
	c := &call{cancel: cancel}
	s.mu.Lock()
	if _, dup := s.calls[key]; dup {
		s.mu.Unlock()
		cancel()
		<-s.slots
		s.reply(id, nil, &rpcError{Code: codeInvalidRequest, Message: "that id is already in use by a call that has not ended"})
		return
	}
	s.calls[key] = c
	s.mu.Unlock()
	run := func() {
		defer func() { <-s.slots }()
		res := s.run(cctx, t, p.Arguments)
		s.mu.Lock()
		delete(s.calls, key)
		dropped := c.cancelled
		s.mu.Unlock()
		cancel()
		if !dropped {
			s.reply(id, res, nil)
		}
	}
	if !t.long {
		s.queue <- run
		return
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		run()
	}()
}

func (s *server) reply(id json.RawMessage, result any, e *rpcError) {
	resp := map[string]any{"jsonrpc": "2.0"}
	if len(id) == 0 {
		resp["id"] = nil
	} else {
		resp["id"] = id
	}
	if e != nil {
		resp["error"] = e
	} else {
		resp["result"] = result
	}
	data, err := json.Marshal(resp)
	if err != nil {
		data, _ = json.Marshal(map[string]any{"jsonrpc": "2.0", "id": nil, "error": rpcError{Code: -32603, Message: "internal error"}})
	}
	s.outMu.Lock()
	defer s.outMu.Unlock()
	_, _ = s.out.Write(append(data, '\n'))
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		r = r[:n]
	}
	out := make([]rune, 0, len(r))
	for _, c := range r {
		if c >= 0x20 && c != 0x7f {
			out = append(out, c)
		}
	}
	return string(out)
}
