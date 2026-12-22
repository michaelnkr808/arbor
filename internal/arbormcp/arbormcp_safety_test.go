package arbormcp

import (
	"errors"
	"os"
	"slices"
	"sort"
	"strings"
	"testing"
)

var allowedTools = []string{"arbor_agents", "arbor_brief", "arbor_propose_identity", "arbor_request_specialist", "arbor_request_status", "arbor_request_worker", "arbor_send", "arbor_team", "arbor_wait", "arbor_whoami"}

func TestEveryForbiddenActionHasNoTool(t *testing.T) {
	e := newEnv(t)
	c := e.start()
	m := c.request("tools/list", map[string]any{})
	var names []string
	for _, raw := range m["result"].(map[string]any)["tools"].([]any) {
		tl := raw.(map[string]any)
		names = append(names, tl["name"].(string))
		schema := tl["inputSchema"].(map[string]any)
		if schema["type"] != "object" || schema["additionalProperties"] != false {
			t.Errorf("%s takes arguments it does not name: %v", tl["name"], schema)
		}
		for prop := range schema["properties"].(map[string]any) {
			for _, bad := range []string{"command", "cmd", "shell", "machine", "host", "remote", "project", "path", "file", "pane", "session", "transcript", "screen"} {
				if prop == bad {
					t.Errorf("%s takes %q", tl["name"], prop)
				}
			}
		}
	}
	sort.Strings(names)
	if !slices.Equal(names, allowedTools) {
		t.Fatalf("tools %q, want exactly %q", names, allowedTools)
	}
	for _, name := range []string{
		"arbor_start", "arbor_stop", "arbor_restart", "arbor_pause", "arbor_resume", "arbor_delete", "arbor_kill", "arbor_move",
		"arbor_approve", "arbor_answer", "arbor_decline", "arbor_reply",
		"arbor_mcp_add", "arbor_mcp_remove", "arbor_hooks", "arbor_settings", "arbor_keys", "arbor_roles", "arbor_identity_install",
		"arbor_transcript", "arbor_screen", "arbor_capture", "arbor_peek",
		"arbor_projects", "arbor_machines", "arbor_attach", "arbor_run", "arbor_exec", "arbor_shell",
	} {
		r := c.request("tools/call", map[string]any{"name": name, "arguments": map[string]any{}})
		if errorCode(r) != codeInvalidParams {
			t.Errorf("%s: %v", name, r)
		}
	}
}

func TestAnUnprovenCallerIsRefusedEverything(t *testing.T) {
	cases := []struct {
		name  string
		me    string
		idErr error
		want  string
	}{
		{"no pane", "", errors.New("run this from your own tmux pane (TMUX_PANE is not set)"), "TMUX_PANE is not set"},
		{"not an agent", "someone", nil, "someone is not an agent in one of Arbor's projects"},
		{"not a name", "boss:0", nil, "not one it starts agents under"},
	}
	calls := map[string]map[string]any{
		"arbor_whoami":             {},
		"arbor_agents":             {},
		"arbor_wait":               {"name": "cx", "timeout_seconds": 1},
		"arbor_send":               {"to": "cx", "message": "hi"},
		"arbor_brief":              {"text": "taken over"},
		"arbor_team":               {},
		"arbor_request_specialist": {"identity": "Literature", "why": "x"},
		"arbor_propose_identity":   {"name": "Stats", "text": "x"},
		"arbor_request_status":     {},
	}
	for _, cs := range cases {
		t.Run(cs.name, func(t *testing.T) {
			e := newEnv(t)
			e.me, e.idErr = cs.me, cs.idErr
			c := e.start()
			for _, name := range allowedTools {
				text, isErr := c.tool(name, calls[name])
				if !isErr || !strings.Contains(text, cs.want) || !strings.Contains(text, "did nothing") {
					t.Errorf("%s: %q", name, text)
				}
			}
			if len(e.sent) != 0 || len(e.asked) != 0 {
				t.Errorf("an unproven caller reached Arbor: %q %q", e.sent, e.asked)
			}
			if b, _ := e.ws.ReadBrief(e.web.ID); strings.Contains(b.Text, "taken over") {
				t.Error("an unproven caller wrote the brief")
			}
			if n := strings.Count(e.logText(), "MCP: a caller Arbor could not identify was refused"); n != 1 {
				t.Errorf("log: %q", e.logText())
			}
		})
	}
}

func TestACallerListedInTwoProjectsIsRefused(t *testing.T) {
	e := newEnv(t)
	saveAgents(t, e.ws, e.other.ID, record("far", "claude"), record("boss", "claude"))
	c := e.start()
	if text, isErr := c.tool("arbor_whoami", nil); !isErr || !strings.Contains(text, "more than one project") {
		t.Errorf("whoami: %q", text)
	}
}

func TestAnotherProjectsAgentIsRefused(t *testing.T) {
	e := newEnv(t)
	c := e.start()
	for _, call := range []struct {
		name string
		args map[string]any
	}{
		{"arbor_send", map[string]any{"to": "far", "message": "hi"}},
		{"arbor_wait", map[string]any{"name": "far", "timeout_seconds": 1}},
	} {
		if text, isErr := c.tool(call.name, call.args); !isErr || !strings.Contains(text, "far is not an agent of web") {
			t.Errorf("%s: %q", call.name, text)
		}
	}
	if text, isErr := c.tool("arbor_send", map[string]any{"to": "boss", "message": "hi"}); !isErr || !strings.Contains(text, "own name") {
		t.Errorf("to self: %q", text)
	}
	if len(e.sent) != 0 {
		t.Errorf("sent %q", e.sent)
	}
}

func TestARemoteTargetIsRefused(t *testing.T) {
	e := newEnv(t)
	c := e.start()
	for _, to := range []string{"far-mac:cx", "cx@far-mac", "far-mac/cx", "ssh://far-mac/cx", "=cx:", "%3"} {
		if text, isErr := c.tool("arbor_send", map[string]any{"to": to, "message": "hi"}); !isErr || !strings.Contains(text, "not an agent's name") {
			t.Errorf("send to %q: %q", to, text)
		}
		if text, isErr := c.tool("arbor_wait", map[string]any{"name": to}); !isErr {
			t.Errorf("wait for %q: %q", to, text)
		}
	}
	for _, extra := range []string{"machine", "host", "project"} {
		if text, isErr := c.tool("arbor_send", map[string]any{"to": "cx", "message": "hi", extra: "far-mac"}); !isErr || !strings.Contains(text, "don't fit") {
			t.Errorf("send with %s: %q", extra, text)
		}
	}
	if len(e.sent) != 0 {
		t.Errorf("sent %q", e.sent)
	}
}

func TestANonLeadCannotWriteTheBrief(t *testing.T) {
	e := newEnv(t)
	if err := os.WriteFile(e.ws.BriefPath(e.web.ID), []byte("# Brief\nthe lead's words\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.me = "helper"
	c := e.start()
	text, isErr := c.tool("arbor_brief", map[string]any{"text": "# Brief\nmine now\n"})
	if !isErr || !strings.Contains(text, "only the project's lead (boss) writes the brief") {
		t.Errorf("write: %q", text)
	}
	if data, _ := os.ReadFile(e.ws.BriefPath(e.web.ID)); string(data) != "# Brief\nthe lead's words\n" {
		t.Errorf("brief changed: %q", data)
	}
	if !strings.Contains(e.logText(), "MCP: helper was refused arbor_brief") {
		t.Errorf("log: %q", e.logText())
	}
}

func TestMalformedAndOversizedMessagesAreAnsweredWithoutACrash(t *testing.T) {
	e := newEnv(t)
	c := e.start()
	for _, cs := range []struct {
		line string
		code int
	}{
		{"not json", codeParse},
		{"{\"jsonrpc\":\"2.0\",", codeParse},
		{"\x00\xff\xfe", codeParse},
		{"[]", codeInvalidRequest},
		{`[{"jsonrpc":"2.0","id":1,"method":"ping"}]`, codeInvalidRequest},
		{`{"jsonrpc":"2.0","id":{},"method":"ping"}`, codeInvalidRequest},
		{`{"jsonrpc":"2.0","id":null,"method":"ping"}`, codeInvalidRequest},
		{`{"jsonrpc":"2.0","id":true,"method":"ping"}`, codeInvalidRequest},
		{`{"jsonrpc":"1.0","id":7,"method":"ping"}`, codeInvalidRequest},
		{`{"jsonrpc":"2.0","id":8}`, codeInvalidRequest},
		{`{"jsonrpc":"2.0","id":9,"method":"resources/list"}`, codeNoMethod},
		{`{"jsonrpc":"2.0","id":10,"method":"tools/call","params":"x"}`, codeInvalidParams},
		{`{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":"arbor_nothing"}}`, codeInvalidParams},
		{`"just a string"`, codeParse},
		{strings.Repeat("x", MaxLine+10), codeInvalidRequest},
		{`{"jsonrpc":"2.0","id":12,"method":"tools/call","params":{"name":"arbor_send","arguments":{"to":"cx","message":"` + strings.Repeat("y", MaxLine) + `"}}}`, codeInvalidRequest},
	} {
		c.write(cs.line)
		m := c.read()
		if got := errorCode(m); got != cs.code {
			t.Errorf("%.60q: code %d, want %d (%v)", cs.line, got, cs.code, m)
		}
	}
	c.write(`{"jsonrpc":"2.0","method":"notifications/whatever"}`)
	c.write(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":"nobody"}}`)
	c.write(`{"jsonrpc":"2.0","id":5,"result":{}}`)
	c.write("")
	if m := c.request("ping", nil); m["result"] == nil {
		t.Fatalf("the server stopped answering: %v", m)
	}
	if text, isErr := c.tool("arbor_send", "not an object"); !isErr || !strings.Contains(text, "don't fit") {
		t.Errorf("bad arguments: %q", text)
	}
	if len(e.sent) != 0 {
		t.Errorf("sent %q", e.sent)
	}
}
