package codexcli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// MCPServer is one MCP server Codex starts as a program of its own: its
// command and arguments, and the folder it starts it in.
type MCPServer struct {
	Command string
	Args    []string
	Cwd     string
}

// mcpListMax is the most bytes of "codex mcp list --json" that are read.
const mcpListMax = 1 << 20

// MCPList asks the Codex program codex which MCP servers a Codex in dir
// starts as programs of its own, in Codex's folder home ("" for its own
// choice): "codex mcp list --json", which reads nothing but the person's
// configuration and plugins and asks nothing. Only enabled servers of the
// stdio transport are given, each with the folder Codex starts it in (its
// cwd, else dir). Any failure, or an answer that does not read, is an error:
// then nothing is taken for an MCP server.
func MCPList(ctx context.Context, codex, home, dir string) ([]MCPServer, error) {
	if codex == "" || !filepath.IsAbs(codex) || dir == "" {
		return nil, errors.New("no Codex program or folder to ask")
	}
	cmd := exec.CommandContext(ctx, codex, "mcp", "list", "--json")
	cmd.Dir = dir
	cmd.Env = os.Environ()
	if home != "" {
		cmd.Env = append(cmd.Env, "CODEX_HOME="+home)
	}
	cmd.WaitDelay = time.Second
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	data, readErr := io.ReadAll(io.LimitReader(out, mcpListMax+1))
	if err := cmd.Wait(); err != nil {
		return nil, err
	}
	if readErr != nil || len(data) > mcpListMax {
		return nil, errors.New("codex mcp list gave no answer Arbor can read")
	}
	return parseMCPList(data, dir)
}

// parseMCPList reads the answer of "codex mcp list --json".
func parseMCPList(data []byte, dir string) ([]MCPServer, error) {
	var entries []struct {
		Enabled   bool `json:"enabled"`
		Transport struct {
			Type    string   `json:"type"`
			Command string   `json:"command"`
			Args    []string `json:"args"`
			Cwd     *string  `json:"cwd"`
		} `json:"transport"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(data), &entries); err != nil {
		return nil, errors.New("codex mcp list gave no answer Arbor can read")
	}
	var out []MCPServer
	for _, e := range entries {
		t := e.Transport
		if !e.Enabled || t.Type != "stdio" || t.Command == "" {
			continue
		}
		s := MCPServer{Command: t.Command, Args: t.Args, Cwd: dir}
		if t.Cwd != nil && *t.Cwd != "" {
			s.Cwd = *t.Cwd
			if !filepath.IsAbs(s.Cwd) {
				s.Cwd = filepath.Join(dir, s.Cwd)
			}
		}
		out = append(out, s)
	}
	return out, nil
}

// Runs reports whether a process's command line, as ps prints it (its
// arguments joined by spaces), is this server as Codex starts it. On Unix
// Codex runs the command itself, with no shell, in its folder and in a
// process group of its own (codex-rs/rmcp-client stdio_server_launcher.rs,
// launch_server), so the line is the command (as given, or a relative one
// as its folder resolves it) and then the arguments, exactly. A script the
// kernel runs through the interpreter its own #! line names (as npx is) has
// that interpreter's words first (the words after env when the line runs
// env), then the script's path (the command, or, for a bare name, a path
// ending in "/" and the name), then the arguments.
func (s MCPServer) Runs(line string) bool {
	tail := ""
	if len(s.Args) > 0 {
		tail = " " + strings.Join(s.Args, " ")
	}
	rest, ok := strings.CutSuffix(line, tail)
	if !ok {
		return false
	}
	resolved := s.Command
	if strings.Contains(s.Command, "/") && !filepath.IsAbs(s.Command) {
		resolved = filepath.Join(s.Cwd, s.Command)
	}
	if rest == s.Command || rest == resolved {
		return true
	}
	for j := 1; j < len(rest); j++ {
		if rest[j-1] != ' ' {
			continue
		}
		script, prefix := rest[j:], strings.TrimSpace(rest[:j-1])
		switch {
		case script == s.Command, script == resolved:
		case !strings.Contains(s.Command, "/") && filepath.IsAbs(script) && strings.HasSuffix(script, "/"+s.Command):
		default:
			continue
		}
		file := script
		if !filepath.IsAbs(file) {
			file = filepath.Join(s.Cwd, file)
		}
		if want := shebangOf(file); want != "" && prefix == want {
			return true
		}
	}
	return false
}

// shebangOf is the interpreter's words of the script at path as the kernel
// starts them (its #! line), or the words env starts when that line runs
// env; "" for a file with no #! line.
func shebangOf(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	head := make([]byte, 256)
	n, _ := io.ReadFull(f, head)
	first, _, _ := strings.Cut(string(head[:n]), "\n")
	words := strings.Fields(strings.TrimPrefix(first, "#!"))
	if !strings.HasPrefix(first, "#!") || len(words) == 0 {
		return ""
	}
	if filepath.Base(words[0]) == "env" {
		words = words[1:]
		if len(words) > 0 && words[0] == "-S" {
			words = words[1:]
		}
		if len(words) == 0 || strings.HasPrefix(words[0], "-") || strings.Contains(words[0], "=") {
			return ""
		}
	}
	return strings.Join(words, " ")
}
