package arbormcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type env struct {
	t        *testing.T
	ws       *workspace.Workspace
	web      workspace.Project
	other    workspace.Project
	me       string
	idErr    error
	prover   string
	proveErr error
	clock    time.Time
	stopped  chan struct{}
	block    bool
	hang     chan struct{}
	mu       sync.Mutex
	list     []Agent
	sent     []string
	sendErr  error
	asked    []string
	cfg      Config
}

func record(name, runtime string) string {
	return `{"type":"agent_link","title":"x","status":"idle","agent_runtime":"` + runtime + `","tmux_session":"` + name + `"}`
}

func saveAgents(t *testing.T, ws *workspace.Workspace, projectID string, agents ...string) {
	t.Helper()
	nodes := []string{`"root":{"id":"root","type":"root","title":"root","status":"idle"}`}
	for i, a := range agents {
		id := "n" + string(rune('a'+i))
		nodes = append(nodes, `"`+id+`":`+strings.Replace(a, "{", `{"id":"`+id+`","parent_id":"root",`, 1))
	}
	text := `{"root_id":"root","active_node_id":"root","nodes":{` + strings.Join(nodes, ",") + `}}`
	if err := os.MkdirAll(filepath.Dir(ws.SessionPath(projectID)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ws.SessionPath(projectID), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func project(t *testing.T, ws *workspace.Workspace, name string) workspace.Project {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p, err := ws.AddProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func newEnv(t *testing.T) *env {
	t.Helper()
	ws := workspace.Open(t.TempDir())
	e := &env{t: t, ws: ws, me: "boss", stopped: make(chan struct{})}
	e.web = project(t, ws, "web")
	e.other = project(t, ws, "api")
	saveAgents(t, ws, e.web.ID, record("boss", tree.RuntimeClaude), record("cx", tree.RuntimeCodex), record("helper", tree.RuntimeClaude))
	saveAgents(t, ws, e.other.ID, record("far", tree.RuntimeClaude))
	if err := ws.SetProjectLead(e.web.ID, "boss"); err != nil {
		t.Fatal(err)
	}
	if err := ws.SetProjectLead(e.other.ID, "far"); err != nil {
		t.Fatal(err)
	}
	e.reload()
	e.list = []Agent{
		{Name: "boss", Session: "boss", Position: "lead", Program: "claude", State: "working", ProjectName: e.web.Name, ProjectFolder: e.web.Path},
		{Name: "cx", Session: "cx", Program: "codex", State: "working", ProjectName: e.web.Name, ProjectFolder: e.web.Path},
		{Name: "helper", Session: "helper", Program: "claude", State: "idle", ProjectName: e.web.Name, ProjectFolder: e.web.Path},
		{Name: "far", Session: "far", Position: "lead", Program: "claude", State: "idle", ProjectName: e.other.Name, ProjectFolder: e.other.Path},
	}
	e.cfg = Config{
		Workspace: ws,
		Version:   "test",
		WaitEvery: 5 * time.Millisecond,
		Backend: Backend{
			Identify: func() (string, error) {
				e.mu.Lock()
				defer e.mu.Unlock()
				return e.me, e.idErr
			},
			Prove: func(context.Context) (string, error) {
				e.mu.Lock()
				defer e.mu.Unlock()
				if e.prover != "" {
					return e.prover, e.proveErr
				}
				return e.me, e.proveErr
			},
			Agents: func(ctx context.Context) ([]Agent, error) {
				e.mu.Lock()
				block := e.block
				e.mu.Unlock()
				if block {
					<-ctx.Done()
					close(e.stopped)
					return nil, ctx.Err()
				}
				e.mu.Lock()
				defer e.mu.Unlock()
				return append([]Agent(nil), e.list...), nil
			},
			Send: func(to, text string) (string, error) {
				if e.hang != nil {
					<-e.hang
				}
				e.mu.Lock()
				defer e.mu.Unlock()
				if e.sendErr != nil {
					return "", e.sendErr
				}
				e.sent = append(e.sent, to+": "+text)
				return "Sent to " + to + "'s mailbox.", nil
			},
			RequestSpecialist: func(identity, why, text string) (string, error) {
				e.mu.Lock()
				defer e.mu.Unlock()
				e.asked = append(e.asked, "specialist "+identity+" "+why+" "+text)
				return "Asked the owner.", nil
			},
			ProposeIdentity: func(name, text string) (string, error) {
				e.mu.Lock()
				defer e.mu.Unlock()
				e.asked = append(e.asked, "identity "+name+" "+text)
				return "Proposed.", nil
			},
		},
	}
	return e
}

func (e *env) reload() {
	e.t.Helper()
	for _, p := range []*workspace.Project{&e.web, &e.other} {
		got, ok, err := e.ws.ProjectByID(p.ID)
		if err != nil || !ok {
			e.t.Fatal(err)
		}
		*p = got
	}
}

func (e *env) set(f func()) {
	e.mu.Lock()
	defer e.mu.Unlock()
	f()
}

type client struct {
	t     *testing.T
	in    *io.PipeWriter
	lines chan string
	done  chan error
	next  int
	held  map[string]map[string]any
}

func (e *env) start() *client {
	e.t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	c := &client{t: e.t, in: inW, lines: make(chan string, 64), done: make(chan error, 1), held: map[string]map[string]any{}}
	go func() {
		err := Serve(context.Background(), inR, outW, e.cfg)
		outW.Close()
		c.done <- err
	}()
	go func() {
		sc := bufio.NewScanner(outR)
		sc.Buffer(make([]byte, 1<<20), 4<<20)
		for sc.Scan() {
			c.lines <- sc.Text()
		}
		close(c.lines)
	}()
	e.t.Cleanup(func() {
		c.in.Close()
		select {
		case <-c.done:
		case <-time.After(5 * time.Second):
			e.t.Error("the server did not stop when its input ended")
		}
	})
	return c
}

func (c *client) write(line string) {
	c.t.Helper()
	if _, err := io.WriteString(c.in, line+"\n"); err != nil {
		c.t.Fatal(err)
	}
}

func (c *client) read() map[string]any {
	c.t.Helper()
	select {
	case line, ok := <-c.lines:
		if !ok {
			c.t.Fatal("the server closed its output")
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			c.t.Fatalf("not JSON: %q", line)
		}
		return m
	case <-time.After(5 * time.Second):
		c.t.Fatal("no answer from the server")
	}
	return nil
}

func (c *client) answer(id string) map[string]any {
	c.t.Helper()
	if m, ok := c.held[id]; ok {
		delete(c.held, id)
		return m
	}
	for {
		m := c.read()
		got, _ := json.Marshal(m["id"])
		if string(got) == id {
			return m
		}
		c.held[string(got)] = m
	}
}

func (c *client) request(method string, params any) map[string]any {
	c.t.Helper()
	c.next++
	id := fmt.Sprint(c.next)
	p, _ := json.Marshal(params)
	c.write(`{"jsonrpc":"2.0","id":` + id + `,"method":"` + method + `","params":` + string(p) + `}`)
	return c.answer(id)
}

func (c *client) tool(name string, args any) (string, bool) {
	c.t.Helper()
	m := c.request("tools/call", map[string]any{"name": name, "arguments": args})
	res, ok := m["result"].(map[string]any)
	if !ok {
		c.t.Fatalf("%s: no result: %v", name, m)
	}
	content := res["content"].([]any)
	text := content[0].(map[string]any)["text"].(string)
	return text, res["isError"] == true
}

func errorCode(m map[string]any) int {
	e, ok := m["error"].(map[string]any)
	if !ok {
		return 0
	}
	return int(e["code"].(float64))
}

func (e *env) logText() string {
	e.t.Helper()
	files, _ := filepath.Glob(filepath.Join(e.ws.Home(), "log", "*.md"))
	var b strings.Builder
	for _, f := range files {
		data, _ := os.ReadFile(f)
		b.Write(data)
	}
	return b.String()
}

func TestInitializeNegotiatesTheVersion(t *testing.T) {
	e := newEnv(t)
	c := e.start()
	for _, c2 := range []struct{ asked, want string }{
		{"2025-06-18", "2025-06-18"},
		{"2024-11-05", "2024-11-05"},
		{"2025-03-26", ProtocolVersions[0]},
		{"2099-01-01", ProtocolVersions[0]},
		{"", ProtocolVersions[0]},
	} {
		m := c.request("initialize", map[string]any{"protocolVersion": c2.asked, "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "t", "version": "1"}})
		res := m["result"].(map[string]any)
		if res["protocolVersion"] != c2.want {
			t.Errorf("asked %q, got %v", c2.asked, res["protocolVersion"])
		}
		if info := res["serverInfo"].(map[string]any); info["name"] != "arbor" {
			t.Errorf("serverInfo %v", info)
		}
		if _, ok := res["capabilities"].(map[string]any)["tools"]; !ok {
			t.Errorf("no tools capability: %v", res)
		}
	}
	c.write(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	if m := c.request("ping", nil); m["error"] != nil || m["result"] == nil {
		t.Errorf("ping: %v", m)
	}
}

func TestWhoami(t *testing.T) {
	e := newEnv(t)
	c := e.start()
	text, isErr := c.tool("arbor_whoami", map[string]any{})
	if isErr || !strings.Contains(text, "You are boss, the lead of the project web") {
		t.Errorf("lead: %q", text)
	}
	e.set(func() { e.me = "helper" })
	text, isErr = c.tool("arbor_whoami", nil)
	if isErr || !strings.Contains(text, "You are helper, an agent of the project web") || !strings.Contains(text, "lead is boss") {
		t.Errorf("agent: %q", text)
	}
}

func TestAgentsListsOnlyTheOwnProject(t *testing.T) {
	e := newEnv(t)
	c := e.start()
	text, isErr := c.tool("arbor_agents", map[string]any{})
	if isErr {
		t.Fatal(text)
	}
	for _, want := range []string{"boss (lead), claude: working (you)", "cx, codex: working", "helper, claude: idle"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %q", want, text)
		}
	}
	if strings.Contains(text, "far") {
		t.Errorf("another project's agent is listed: %q", text)
	}
}

func TestWaitReturnsOnceTheAgentRests(t *testing.T) {
	e := newEnv(t)
	c := e.start()
	go func() {
		time.Sleep(30 * time.Millisecond)
		e.set(func() { e.list[1].State = "idle" })
	}()
	text, isErr := c.tool("arbor_wait", map[string]any{"name": "cx", "timeout_seconds": 5})
	if isErr || text != "cx is idle." {
		t.Errorf("wait: %q %v", text, isErr)
	}
	text, isErr = c.tool("arbor_wait", map[string]any{"name": "helper"})
	if isErr || text != "helper is idle." {
		t.Errorf("already idle: %q %v", text, isErr)
	}
	e.set(func() { e.list = e.list[:2] })
	e.set(func() { e.list[1].State = "working" })
	text, _ = c.tool("arbor_wait", map[string]any{"name": "helper"})
	if text != "helper is not running now." {
		t.Errorf("not listed: %q", text)
	}
}

func TestWaitStopsAtItsTimeLimitAndTheCap(t *testing.T) {
	e := newEnv(t)
	e.cfg.MaxWait = 50 * time.Millisecond
	c := e.start()
	start := time.Now()
	text, isErr := c.tool("arbor_wait", map[string]any{"name": "cx", "timeout_seconds": 3600})
	if isErr || !strings.Contains(text, "cx is still working") {
		t.Errorf("wait: %q %v", text, isErr)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("the cap did not hold: %v", d)
	}
	if text, isErr := c.tool("arbor_wait", map[string]any{"name": "cx", "timeout_seconds": 0}); !isErr {
		t.Errorf("a zero limit was taken: %q", text)
	}
}

func TestCancellingAWaitStopsItsPoll(t *testing.T) {
	e := newEnv(t)
	e.block = true
	e.cfg.MaxWait = time.Minute
	c := e.start()
	c.write(`{"jsonrpc":"2.0","id":"w","method":"tools/call","params":{"name":"arbor_wait","arguments":{"name":"cx","timeout_seconds":60}}}`)
	time.Sleep(20 * time.Millisecond)
	c.write(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":"w"}}`)
	select {
	case <-e.stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("the poll ran on after the wait was cancelled")
	}
	if m := c.request("ping", nil); m["result"] == nil {
		t.Fatalf("ping: %v", m)
	}
	time.Sleep(50 * time.Millisecond)
	if m := c.request("ping", nil); m["result"] == nil {
		t.Fatalf("ping: %v", m)
	}
	if _, ok := c.held[`"w"`]; ok {
		t.Errorf("a cancelled call was answered: %v", c.held)
	}
}

func TestStoppingTheServerStopsARunningPoll(t *testing.T) {
	e := newEnv(t)
	e.block = true
	inR, inW := io.Pipe()
	defer inW.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, inR, io.Discard, e.cfg) }()
	if _, err := io.WriteString(inW, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"arbor_wait","arguments":{"name":"cx"}}}`+"\n"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Serve: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not stop while its input stayed open")
	}
	select {
	case <-e.stopped:
	default:
		t.Error("the poll was left running")
	}
}

func TestSendGoesThroughArborSendAndIsLimited(t *testing.T) {
	e := newEnv(t)
	e.cfg.SendLimits = []Limit{{N: 2, Per: time.Hour}}
	c := e.start()
	text, isErr := c.tool("arbor_send", map[string]any{"to": "cx", "message": "please run the tests"})
	if isErr || !strings.Contains(text, "Sent to cx") {
		t.Fatalf("send: %q", text)
	}
	e.set(func() { e.sendErr = errors.New("cx is not running now") })
	if text, isErr := c.tool("arbor_send", map[string]any{"to": "cx", "message": "again"}); !isErr || !strings.Contains(text, "not running") {
		t.Errorf("refused send: %q", text)
	}
	e.set(func() { e.sendErr = nil })
	if _, isErr := c.tool("arbor_send", map[string]any{"to": "helper", "message": "two"}); isErr {
		t.Error("a refused send counted against the limit")
	}
	text, isErr = c.tool("arbor_send", map[string]any{"to": "cx", "message": "three"})
	if !isErr || !strings.Contains(text, "too many messages") {
		t.Errorf("third send: %q", text)
	}
	if len(e.sent) != 2 || e.sent[0] != "cx: please run the tests" {
		t.Errorf("sent %q", e.sent)
	}
	log := e.logText()
	if !strings.Contains(log, "MCP: boss used arbor_send") || !strings.Contains(log, "MCP: boss was refused arbor_send") {
		t.Errorf("log: %q", log)
	}
	if strings.Contains(log, "please run the tests") {
		t.Errorf("the log holds a message body: %q", log)
	}
}

func TestBriefReadAndLeadWrite(t *testing.T) {
	e := newEnv(t)
	c := e.start()
	text, isErr := c.tool("arbor_brief", nil)
	if isErr || !strings.Contains(text, "nothing written") {
		t.Errorf("empty brief: %q", text)
	}
	text, isErr = c.tool("arbor_brief", map[string]any{"text": "# Brief\n\n## Goal\nShip it."})
	if isErr || !strings.Contains(text, "Wrote the brief") {
		t.Fatalf("write: %q", text)
	}
	data, err := os.ReadFile(e.ws.BriefPath(e.web.ID))
	if err != nil || string(data) != "# Brief\n\n## Goal\nShip it.\n" {
		t.Errorf("brief %q %v", data, err)
	}
	if info, _ := os.Stat(e.ws.BriefPath(e.web.ID)); info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", info.Mode())
	}
	e.set(func() { e.me = "helper" })
	if text, isErr := c.tool("arbor_brief", nil); isErr || !strings.Contains(text, "Ship it.") {
		t.Errorf("read by another agent: %q", text)
	}
	if text, isErr := c.tool("arbor_brief", map[string]any{"text": strings.Repeat("x", MaxBrief+1)}); !isErr {
		t.Errorf("non-lead oversize write: %q", text)
	}
	e.set(func() { e.me = "boss" })
	if text, isErr := c.tool("arbor_brief", map[string]any{"text": strings.Repeat("x", MaxBrief+1)}); !isErr || !strings.Contains(text, "at most") {
		t.Errorf("oversize write: %q", text)
	}
	if text, isErr := c.tool("arbor_brief", map[string]any{"text": "  \n"}); !isErr {
		t.Errorf("empty write: %q", text)
	}
}

func TestTeamIsRead(t *testing.T) {
	e := newEnv(t)
	c := e.start()
	if text, _ := c.tool("arbor_team", nil); !strings.Contains(text, "no team list") {
		t.Errorf("missing team: %q", text)
	}
	if err := e.ws.WriteTeam(e.web.ID, "# Team\n\n- cx: tests\n"); err != nil {
		t.Fatal(err)
	}
	if err := e.ws.WriteTeam(e.other.ID, "# Team\n\n- far: secrets\n"); err != nil {
		t.Fatal(err)
	}
	text, isErr := c.tool("arbor_team", nil)
	if isErr || !strings.Contains(text, "cx: tests") || strings.Contains(text, "far") {
		t.Errorf("team: %q", text)
	}
}

func TestRequestsAreLeadOnly(t *testing.T) {
	e := newEnv(t)
	c := e.start()
	if text, isErr := c.tool("arbor_request_specialist", map[string]any{"identity": "Literature", "why": "papers"}); isErr || text != "Asked the owner." {
		t.Errorf("lead request: %q", text)
	}
	if text, isErr := c.tool("arbor_propose_identity", map[string]any{"name": "Stats", "text": "---\nname: Stats\n---\n"}); isErr || text != "Proposed." {
		t.Errorf("lead propose: %q", text)
	}
	e.set(func() { e.me = "helper" })
	for _, call := range []struct {
		name string
		args map[string]any
	}{
		{"arbor_request_specialist", map[string]any{"identity": "Literature", "why": "papers"}},
		{"arbor_propose_identity", map[string]any{"name": "Stats", "text": "x"}},
	} {
		if text, isErr := c.tool(call.name, call.args); !isErr || !strings.Contains(text, "only a project's lead") {
			t.Errorf("%s by a non-lead: %q", call.name, text)
		}
	}
	if len(e.asked) != 2 {
		t.Errorf("asked %q", e.asked)
	}
}

func TestRequestStatusIsTheOwnProjectsOnly(t *testing.T) {
	e := newEnv(t)
	if _, err := e.ws.WriteRoleExamples(""); err != nil {
		t.Fatal(err)
	}
	role := "---\nname: Literature\nkind: agent\nbackend: claudecode\nmodel: opus\neffort: high\npermission: plan\n---\nYou read papers.\n"
	if err := os.WriteFile(e.ws.RolePath("literature.md"), []byte(role), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	mine, err := e.ws.AskSpecialist(workspace.SpecialistAsk{ProjectID: e.web.ID, Lead: "boss", Craft: "Literature", Name: "web-literature", Why: "papers"}, now)
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := e.ws.AskSpecialist(workspace.SpecialistAsk{ProjectID: e.other.ID, Lead: "far", Craft: "Literature", Name: "api-literature", Why: "papers"}, now)
	if err != nil {
		t.Fatal(err)
	}
	c := e.start()
	text, isErr := c.tool("arbor_request_status", map[string]any{"id": mine.ID})
	if isErr || !strings.Contains(text, mine.ID) || !strings.Contains(text, "waiting") {
		t.Errorf("own: %q", text)
	}
	if text, isErr := c.tool("arbor_request_status", map[string]any{"id": theirs.ID}); !isErr || strings.Contains(text, "api-literature") {
		t.Errorf("another project's request: %q", text)
	}
	text, isErr = c.tool("arbor_request_status", nil)
	if isErr || !strings.Contains(text, mine.ID) || strings.Contains(text, theirs.ID) {
		t.Errorf("list: %q", text)
	}
}

func TestCallsRunInTheOrderTheyCame(t *testing.T) {
	e := newEnv(t)
	c := e.start()
	c.write(`{"jsonrpc":"2.0","id":"w","method":"tools/call","params":{"name":"arbor_brief","arguments":{"text":"# Brief\nin order\n"}}}` + "\n" +
		`{"jsonrpc":"2.0","id":"r","method":"tools/call","params":{"name":"arbor_brief","arguments":{}}}`)
	read := c.answer(`"r"`)
	text := read["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(text, "in order") {
		t.Errorf("the read ran before the write: %q", text)
	}
	c.answer(`"w"`)
}

func TestTheSendLimitHoldsAcrossServers(t *testing.T) {
	e := newEnv(t)
	e.cfg.SendLimits = []Limit{{N: 2, Per: time.Hour}}
	first := e.start()
	for _, msg := range []string{"one", "two"} {
		if text, isErr := first.tool("arbor_send", map[string]any{"to": "cx", "message": msg}); isErr {
			t.Fatalf("send %s: %q", msg, text)
		}
	}
	second := e.start()
	if text, isErr := second.tool("arbor_send", map[string]any{"to": "cx", "message": "three"}); !isErr || !strings.Contains(text, "too many messages") {
		t.Errorf("a new server reset the count: %q", text)
	}
	e.set(func() { e.me = "helper" })
	if text, isErr := second.tool("arbor_send", map[string]any{"to": "cx", "message": "mine"}); isErr {
		t.Errorf("another agent's count was used: %q", text)
	}
	info, err := os.Stat(filepath.Join(e.ws.Home(), StateFile))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("state file: %v %v", info, err)
	}
	if len(e.sent) != 3 {
		t.Errorf("sent %q", e.sent)
	}
}

func TestWritesNeedTheProvenPane(t *testing.T) {
	writes := []struct {
		name string
		args map[string]any
	}{
		{"arbor_send", map[string]any{"to": "cx", "message": "hi"}},
		{"arbor_brief", map[string]any{"text": "# Brief\ntaken over\n"}},
		{"arbor_request_specialist", map[string]any{"identity": "Literature", "why": "x"}},
		{"arbor_propose_identity", map[string]any{"name": "Stats", "text": "x"}},
	}
	for _, cs := range []struct {
		name   string
		prover string
		err    error
		want   string
	}{
		{"unprovable", "", errors.New("this server was not started from boss's pane"), "can't prove this call comes from boss's own pane"},
		{"another agent's pane", "cx", nil, "comes from cx's pane, not boss's"},
	} {
		t.Run(cs.name, func(t *testing.T) {
			e := newEnv(t)
			e.prover, e.proveErr = cs.prover, cs.err
			c := e.start()
			for _, w := range writes {
				if text, isErr := c.tool(w.name, w.args); !isErr || !strings.Contains(text, cs.want) {
					t.Errorf("%s: %q", w.name, text)
				}
			}
			for _, r := range []string{"arbor_whoami", "arbor_team", "arbor_brief", "arbor_request_status"} {
				if text, isErr := c.tool(r, nil); isErr {
					t.Errorf("read %s refused: %q", r, text)
				}
			}
			if len(e.sent) != 0 || len(e.asked) != 0 {
				t.Errorf("reached Arbor: %q %q", e.sent, e.asked)
			}
			if b, _ := e.ws.ReadBrief(e.web.ID); strings.Contains(b.Text, "taken over") {
				t.Error("the brief was written")
			}
		})
	}
}

func TestRefusalsOfAnUnknownCallerAreLoggedOncePerMinute(t *testing.T) {
	e := newEnv(t)
	e.me = "someone"
	e.cfg.Pane = "%7"
	clock := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	e.cfg.Now = func() time.Time {
		e.mu.Lock()
		defer e.mu.Unlock()
		return clock
	}
	c := e.start()
	for i := 0; i < 5; i++ {
		c.tool("arbor_whoami", nil)
	}
	if n := strings.Count(e.logText(), "could not identify"); n != 1 {
		t.Errorf("%d lines in a minute: %q", n, e.logText())
	}
	e.set(func() { clock = clock.Add(61 * time.Second) })
	c.tool("arbor_whoami", nil)
	c.tool("arbor_whoami", nil)
	if n := strings.Count(e.logText(), "could not identify"); n != 2 {
		t.Errorf("%d lines after a minute: %q", n, e.logText())
	}
}

func TestADamagedStateFileIsSetAsideAndLimitsHoldAfter(t *testing.T) {
	e := newEnv(t)
	e.cfg.SendLimits = []Limit{{N: 1, Per: time.Hour}}
	path := filepath.Join(e.ws.Home(), StateFile)
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := e.start()
	if text, isErr := c.tool("arbor_send", map[string]any{"to": "cx", "message": "one"}); isErr {
		t.Fatalf("send after damage: %q", text)
	}
	if text, isErr := c.tool("arbor_send", map[string]any{"to": "cx", "message": "two"}); !isErr || !strings.Contains(text, "too many messages") {
		t.Errorf("the limit stopped holding: %q", text)
	}
	aside, _ := filepath.Glob(path + ".damaged-*")
	if len(aside) != 1 {
		t.Errorf("set aside: %q", aside)
	} else if data, _ := os.ReadFile(aside[0]); string(data) != "{not json" {
		t.Errorf("the damaged file was not kept: %q", data)
	}
	if err := os.WriteFile(path, []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.set(func() { e.me = "nobody" })
	c.tool("arbor_whoami", nil)
	if !strings.Contains(e.logText(), "could not identify") {
		t.Errorf("refusal logging stopped: %q", e.logText())
	}
}

func TestABusyLockRefusesInsteadOfStalling(t *testing.T) {
	e := newEnv(t)
	old := LockWait
	LockWait = 100 * time.Millisecond
	t.Cleanup(func() { LockWait = old })
	lock, err := os.OpenFile(filepath.Join(e.ws.Home(), stateLockFile), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	c := e.start()
	start := time.Now()
	text, isErr := c.tool("arbor_send", map[string]any{"to": "cx", "message": "hi"})
	if !isErr || !strings.Contains(text, "busy") {
		t.Errorf("send under a held lock: %q", text)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("waited %v", d)
	}
	if len(e.sent) != 0 {
		t.Errorf("sent %q", e.sent)
	}
}

func TestAStuckCallDoesNotHoldUpStopping(t *testing.T) {
	e := newEnv(t)
	e.hang = make(chan struct{})
	inR, inW := io.Pipe()
	defer inW.Close()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, inR, io.Discard, e.cfg) }()
	if _, err := io.WriteString(inW, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"arbor_send","arguments":{"to":"cx","message":"hi"}}}`+"\n"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(stopGrace + 3*time.Second):
		t.Fatal("a stuck call kept the server from stopping")
	}
	close(e.hang)
	for end := time.Now().Add(5 * time.Second); !strings.Contains(e.logText(), "arbor_send") && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
}

func TestParentOfReadsTheKernel(t *testing.T) {
	got, err := ParentOf(os.Getpid())
	if err != nil || got != os.Getppid() {
		t.Errorf("parent %d %v, want %d", got, err, os.Getppid())
	}
	if _, err := ParentOf(1 << 30); err == nil {
		t.Error("a process that does not exist has a parent")
	}
}
