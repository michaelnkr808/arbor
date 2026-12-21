package codexcli

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseMCPListKeepsEnabledStdioServers(t *testing.T) {
	answer := `[
  {"name": "cua_repl", "enabled": true, "transport": {"type": "stdio", "command": "/Apps/node_repl", "args": ["--require-browser-access"], "cwd": null}},
  {"name": "node_repl", "enabled": true, "transport": {"type": "stdio", "command": "/Apps/node_repl", "args": [], "cwd": null}},
  {"name": "off", "enabled": false, "transport": {"type": "stdio", "command": "/Apps/off", "args": [], "cwd": null}},
  {"name": "web", "enabled": true, "transport": {"type": "streamable_http", "url": "https://example.com/mcp"}},
  {"name": "local", "enabled": true, "transport": {"type": "stdio", "command": "./serve", "args": ["-q"], "cwd": "tools"}}
]`
	got, err := parseMCPList([]byte(answer), "/work")
	if err != nil || len(got) != 3 {
		t.Fatalf("%v %+v", err, got)
	}
	if got[0].Args[0] != "--require-browser-access" || got[1].Cwd != "/work" || got[2].Cwd != "/work/tools" {
		t.Errorf("%+v", got)
	}
	if _, err := parseMCPList([]byte("Error: no config"), "/work"); err == nil {
		t.Error("an answer that is no list was read")
	}
}

func TestMCPServerRunsAsCodexStartsIt(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	npxPath := write("npx", "#!/usr/bin/env node\nrequire('x')\n")
	pyPath := write("serve.py", "#!/usr/bin/python3 -u\nprint(1)\n")
	direct := MCPServer{Command: "/Apps/node_repl", Cwd: dir}
	npx := MCPServer{Command: "npx", Args: []string{"-y", "docs-server"}, Cwd: dir}
	py := MCPServer{Command: pyPath, Cwd: dir}
	rel := MCPServer{Command: "./serve.py", Cwd: dir}
	for _, c := range []struct {
		s    MCPServer
		line string
		want bool
	}{
		{direct, "/Apps/node_repl", true},
		{direct, "/Apps/node_repl --other", false},
		{direct, "/Apps/node_repl2", false},
		{direct, "timeout 600 /Apps/node_repl", false},
		{npx, "npx -y docs-server", true},
		{npx, "node " + npxPath + " -y docs-server", true},
		{npx, "node " + npxPath + " -y docs-server-2", false},
		{npx, "timeout 600 " + npxPath + " -y docs-server", false},
		{npx, "/bin/bash -lc npx -y docs-server", false},
		{py, "/usr/bin/python3 -u " + pyPath, true},
		{py, "python3 " + pyPath, false},
		{rel, "./serve.py", true},
		{rel, pyPath, true},
		{rel, "/usr/bin/python3 -u ./serve.py", true},
		{npx, "sleep 600", false},
	} {
		if got := c.s.Runs(c.line); got != c.want {
			t.Errorf("%+v runs %q: %v, want %v", c.s, c.line, got, c.want)
		}
	}
}

func TestMCPListGivesNothingPastItsTime(t *testing.T) {
	dir := t.TempDir()
	codex := filepath.Join(dir, "codex")
	if err := os.WriteFile(codex, []byte("#!/bin/sh\nexec sleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	began := time.Now()
	if got, err := MCPList(ctx, codex, dir, dir); err == nil || got != nil {
		t.Fatalf("%v %+v", err, got)
	}
	if waited := time.Since(began); waited > 5*time.Second {
		t.Errorf("waited %v", waited)
	}
}
