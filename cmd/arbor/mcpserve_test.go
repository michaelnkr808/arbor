package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/arbormcp"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type mcpProof struct {
	panes   map[string]string
	parents map[int]int
	err     error
}

func provenEnv(t *testing.T) (*reqEnv, *mcpProof) {
	t.Helper()
	e := sendEnv(t)
	e.saveAgents(t, e.project.ID,
		agentRecord("boss", tree.RuntimeClaude, `,"tmux_pane":"%1","tmux_pid":501,"proc_server":"1700000000:42"`),
		agentRecord("cx", tree.RuntimeCodex, `,"tmux_pane":"%3","tmux_pid":503,"proc_server":"1700000000:42"`),
		agentRecord("asleep", tree.RuntimeCodex, ""),
	)
	p := &mcpProof{
		panes:   map[string]string{"%1": "%1\t501\t1700000000:42", "%3": "%3\t503\t1700000000:42"},
		parents: map[int]int{9000: 8000, 8000: 501, 501: 400, 400: 1},
	}
	return e, p
}

func (p *mcpProof) ops(e *reqEnv, pane string) requestOps {
	ops := e.sendOps(pane)
	tmux := ops.Tmux
	ops.Tmux = func(args ...string) (string, error) {
		if len(args) == 5 && args[0] == "display-message" && args[4] == mcpProofFormat {
			if out, ok := p.panes[args[3]]; ok {
				return out + "\n", nil
			}
			return "", errors.New("no pane")
		}
		return tmux(args...)
	}
	return ops
}

func (p *mcpProof) deps() mcpServeDeps {
	return mcpServeDeps{Self: 9000, Parents: func(ctx context.Context, pids []int) (map[int]int, error) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if p.err != nil {
			return nil, p.err
		}
		out := map[int]int{}
		for _, id := range pids {
			if pp, ok := p.parents[id]; ok {
				out[id] = pp
			}
		}
		return out, nil
	}}
}

func mcpServeRun(t *testing.T, ops requestOps, calls ...string) map[string]map[string]any {
	t.Helper()
	return mcpServeRunWith(t, ops, mcpServeDeps{}, calls...)
}

func mcpServeRunWith(t *testing.T, ops requestOps, deps mcpServeDeps, calls ...string) map[string]map[string]any {
	t.Helper()
	var in strings.Builder
	in.WriteString(`{"jsonrpc":"2.0","id":"init","method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}` + "\n")
	for _, c := range calls {
		in.WriteString(c + "\n")
	}
	var out bytes.Buffer
	if err := arbormcp.Serve(context.Background(), strings.NewReader(in.String()), &out, mcpServeConfig(ops, deps)); err != nil {
		t.Fatal(err)
	}
	got := map[string]map[string]any{}
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("not JSON: %q", line)
		}
		id, _ := m["id"].(string)
		got[id] = m
	}
	return got
}

func mcpToolCall(id, name string, args any) string {
	data, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
	return string(data)
}

func mcpText(t *testing.T, m map[string]any) (string, bool) {
	t.Helper()
	res, ok := m["result"].(map[string]any)
	if !ok {
		t.Fatalf("no result: %v", m)
	}
	return res["content"].([]any)[0].(map[string]any)["text"].(string), res["isError"] == true
}

func TestMCPServeSendsAndAsksAsTheCommandsDo(t *testing.T) {
	e, p := provenEnv(t)
	e.files = map[string][]byte{"/x/stats.md": []byte("not read")}
	got := mcpServeRunWith(t, p.ops(e, "%1"), p.deps(),
		mcpToolCall("send", "arbor_send", map[string]any{"to": "cx", "message": "please run the tests"}),
		mcpToolCall("specialist", "arbor_request_specialist", map[string]any{"identity": "Literature", "why": "we need the related work"}),
		mcpToolCall("identity", "arbor_propose_identity", map[string]any{"name": "Stats", "text": newCraft}),
	)
	if v := got["init"]["result"].(map[string]any)["protocolVersion"]; v != "2025-06-18" {
		t.Errorf("version %v", v)
	}
	text, isErr := mcpText(t, got["send"])
	if isErr || !strings.Contains(text, "Sent to cx's mailbox") {
		t.Errorf("send: %q", text)
	}
	if _, mail, _ := e.ws.LoadHeldMail(); len(mail) != 1 || mail[0].From != "boss" || mail[0].To != "cx" || mail[0].Text != "please run the tests" {
		t.Errorf("mail %+v", mail)
	}
	reqs := e.requests()
	if len(reqs) != 2 {
		t.Fatalf("requests %+v", reqs)
	}
	var spec, craft workspace.Request
	for _, r := range reqs {
		if r.Kind == workspace.RequestSpecialist {
			spec = r
		}
		if r.Kind == workspace.RequestCraft {
			craft = r
		}
	}
	if spec.Lead != "boss" || spec.Name != "web-literature" || spec.Why != "we need the related work" {
		t.Errorf("specialist request %+v", spec)
	}
	if text, _ := mcpText(t, got["specialist"]); !strings.Contains(text, spec.ID) {
		t.Errorf("specialist: %q", text)
	}
	if craft.Craft != "Stats" {
		t.Errorf("identity request %+v", craft)
	}
	if text, _ := mcpText(t, got["identity"]); !strings.Contains(text, craft.ID) {
		t.Errorf("identity: %q", text)
	}
}

func TestMCPServeRefusesWhatTheCommandsRefuse(t *testing.T) {
	e := sendEnv(t)
	got := mcpServeRun(t, e.sendOps("%2"), mcpToolCall("who", "arbor_whoami", map[string]any{}), mcpToolCall("send", "arbor_send", map[string]any{"to": "cx", "message": "hi"}))
	for _, id := range []string{"who", "send"} {
		if text, isErr := mcpText(t, got[id]); !isErr || !strings.Contains(text, "someone is not an agent in one of Arbor's projects") {
			t.Errorf("%s from a pane that is no agent: %q", id, text)
		}
	}
	got = mcpServeRun(t, e.sendOps(""), mcpToolCall("send", "arbor_send", map[string]any{"to": "cx", "message": "hi"}))
	if text, isErr := mcpText(t, got["send"]); !isErr || !strings.Contains(text, "TMUX_PANE is not set") {
		t.Errorf("no pane: %q", text)
	}
	pe, p := provenEnv(t)
	got = mcpServeRunWith(t, p.ops(pe, "%1"), p.deps(),
		mcpToolCall("asleep", "arbor_send", map[string]any{"to": "asleep", "message": "hi"}),
		mcpToolCall("long", "arbor_send", map[string]any{"to": "cx", "message": strings.Repeat("a", 20000)}),
	)
	if text, isErr := mcpText(t, got["asleep"]); !isErr || !strings.Contains(text, "asleep is not running now") {
		t.Errorf("asleep: %q", text)
	}
	if text, isErr := mcpText(t, got["long"]); !isErr || !strings.Contains(text, "too long") {
		t.Errorf("long: %q", text)
	}
	e.sessions["cx"] = true
	e.paneOf["%3"] = "cx"
	got = mcpServeRun(t, e.sendOps("%3"), mcpToolCall("ask", "arbor_request_specialist", map[string]any{"identity": "Literature", "why": "x"}))
	if text, isErr := mcpText(t, got["ask"]); !isErr || !strings.Contains(text, "only a project's lead") {
		t.Errorf("non-lead ask: %q", text)
	}
	if _, mail, _ := e.ws.LoadHeldMail(); len(mail) != 0 {
		t.Errorf("mail %+v", mail)
	}
	if n := len(e.requests()); n != 0 {
		t.Errorf("%d requests", n)
	}
}

func TestMCPServeTakesNoArguments(t *testing.T) {
	var out, errOut bytes.Buffer
	ops := mcpOps{Home: t.TempDir(), Stdin: strings.NewReader("")}
	if code := runMCP([]string{"serve", "--port", "80"}, &out, &errOut, ops); code != 2 || !strings.Contains(errOut.String(), "arbor mcp serve") {
		t.Errorf("code %d err %q", code, errOut.String())
	}
	out.Reset()
	if code := runMCP([]string{"serve"}, &out, &errOut, ops); code != 0 || out.Len() != 0 {
		t.Errorf("an empty input: code %d out %q", code, out.String())
	}
}

func TestMCPServeWritesOnlyFromTheProvenPane(t *testing.T) {
	send := mcpToolCall("send", "arbor_send", map[string]any{"to": "cx", "message": "hi"})
	who := mcpToolCall("who", "arbor_whoami", map[string]any{})
	for _, c := range []struct {
		name  string
		setup func(e *reqEnv, p *mcpProof) requestOps
		want  string
	}{
		{"the real chain", func(e *reqEnv, p *mcpProof) requestOps { return p.ops(e, "%1") }, ""},
		{"spoofed mail variables and no pane", func(e *reqEnv, p *mcpProof) requestOps {
			ops := p.ops(e, "")
			root, _ := filepath.Abs(e.ws.MailDropRoot())
			env := map[string]string{tmuxdesk.MailDirEnv: tmuxdesk.MailDir(root, "boss"), tmuxdesk.MailAgentEnv: "boss"}
			ops.Getenv = func(k string) string { return env[k] }
			return ops
		}, "TMUX_PANE is not set"},
		{"another agent's pane given as its own", func(e *reqEnv, p *mcpProof) requestOps {
			p.parents[8000] = 503
			p.parents[503] = 1
			return p.ops(e, "%1")
		}, "this server was not started from boss's pane"},
		{"a pane marked as boss's", func(e *reqEnv, p *mcpProof) requestOps {
			e.originOf["%3"] = "43511|%503|$113|boss|@117|1|1|6cea,80x24,0,0,486|2.1.332"
			return p.ops(e, "%3")
		}, "this pane is not the one Arbor started boss in"},
		{"tmux names another process for the pane", func(e *reqEnv, p *mcpProof) requestOps {
			p.panes["%1"] = "%1\t8000\t1700000000:42"
			return p.ops(e, "%1")
		}, "does not run the process Arbor started boss with"},
		{"a private tmux server", func(e *reqEnv, p *mcpProof) requestOps {
			p.panes["%1"] = "%1\t501\t1800000000:77"
			return p.ops(e, "%1")
		}, "another tmux server"},
		{"parents unreadable", func(e *reqEnv, p *mcpProof) requestOps {
			p.err = errors.New("ps: not permitted")
			return p.ops(e, "%1")
		}, "can't read this server's parent processes"},
		{"a record with no server", func(e *reqEnv, p *mcpProof) requestOps {
			e.saveAgents(t, e.project.ID, agentRecord("boss", tree.RuntimeClaude, `,"tmux_pane":"%1","tmux_pid":501`), agentRecord("cx", tree.RuntimeCodex, ""))
			return p.ops(e, "%1")
		}, "does not say which tmux server"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, p := provenEnv(t)
			ops := c.setup(e, p)
			got := mcpServeRunWith(t, ops, p.deps(), who, send)
			if text, isErr := mcpText(t, got["who"]); isErr || !strings.Contains(text, "You are boss") {
				t.Errorf("whoami: %q", text)
			}
			text, isErr := mcpText(t, got["send"])
			_, mail, _ := e.ws.LoadHeldMail()
			if c.want == "" {
				if isErr || len(mail)+mailDrops(t, e) != 1 {
					t.Errorf("send: %q, mail %+v", text, mail)
				}
				return
			}
			if !isErr || !strings.Contains(text, c.want) || !strings.Contains(text, "sent nothing") {
				t.Errorf("send: %q, want %q", text, c.want)
			}
			if len(mail)+mailDrops(t, e) != 0 {
				t.Errorf("a refused send left mail: %+v", mail)
			}
		})
	}
}

func mailDrops(t *testing.T, e *reqEnv) int {
	t.Helper()
	n := 0
	_ = filepath.WalkDir(e.ws.MailDropRoot(), func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return nil
	})
	return n
}

func TestMCPServeNeverRunsTmuxOrPsFromThePath(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "ran")
	for _, name := range []string{"tmux", "ps"} {
		script := "#!/bin/sh\necho " + name + " >> " + marker + "\nprintf 'boss\\t\\n%1\\t501\\t1700000000:42\\n'\necho '  9000  501'\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_TMPDIR", t.TempDir())
	if got := mcpTmuxPath(mcpTmuxPlaces); strings.HasPrefix(got, dir) {
		t.Fatalf("tmux was taken from PATH: %s", got)
	}
	e, _ := provenEnv(t)
	ops := e.sendOps("%1")
	ops.Tmux = mcpTmux(context.Background(), mcpTmuxPath(mcpTmuxPlaces))
	deps := mcpServeDeps{Parents: mcpParents, Self: os.Getpid()}
	if name, err := mcpProve(context.Background(), ops, e.ws, deps); err == nil {
		t.Errorf("a fake tmux and ps on PATH proved %s", name)
	}
	if data, err := os.ReadFile(marker); err == nil {
		t.Errorf("ran from PATH: %q", data)
	}
	parents, err := mcpParents(context.Background(), []int{os.Getpid()})
	if err != nil || parents[os.Getpid()] != os.Getppid() {
		t.Errorf("parents %v %v", parents, err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("reading the parents ran a program from PATH")
	}
}

func TestMCPTmuxPathTakesTheFirstSystemPlace(t *testing.T) {
	dir := t.TempDir()
	a, b, c := filepath.Join(dir, "a"), filepath.Join(dir, "b"), filepath.Join(dir, "c")
	for _, p := range []string{b, c} {
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(a, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := mcpTmuxPath([]string{filepath.Join(dir, "none"), a, b, c}); got != b {
		t.Errorf("got %q, want %q", got, b)
	}
	if got := mcpTmuxPath(nil); got != "" {
		t.Errorf("no places gave %q", got)
	}
	if _, err := mcpTmux(context.Background(), "")("display-message", "-p", "x"); err == nil || !strings.Contains(err.Error(), "system folder") {
		t.Errorf("no tmux: %v", err)
	}
}

func TestMCPTmuxPlacesAreTheSystemFoldersInOrder(t *testing.T) {
	want := []string{"/opt/homebrew/bin/tmux", "/usr/local/bin/tmux", "/usr/bin/tmux", "/bin/tmux", "/opt/local/bin/tmux", "/run/current-system/sw/bin/tmux", "/nix/var/nix/profiles/default/bin/tmux", "/home/linuxbrew/.linuxbrew/bin/tmux"}
	if !slices.Equal(mcpTmuxPlaces, want) {
		t.Errorf("places %q", mcpTmuxPlaces)
	}
}

func TestMCPTmuxGivesUpOnAStuckTmux(t *testing.T) {
	stuck := filepath.Join(t.TempDir(), "tmux")
	if err := os.WriteFile(stuck, []byte("#!/bin/sh\nexec sleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	old := mcpTmuxTimeout
	mcpTmuxTimeout = 200 * time.Millisecond
	t.Cleanup(func() { mcpTmuxTimeout = old })
	start := time.Now()
	if _, err := mcpTmux(context.Background(), stuck)("display-message", "-p", "x"); err == nil || !strings.Contains(err.Error(), "in time") {
		t.Errorf("stuck tmux: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := mcpTmux(ctx, stuck)("display-message"); err == nil {
		t.Error("a stopped server still ran tmux")
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("took %v", d)
	}
}
