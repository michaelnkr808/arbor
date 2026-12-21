package scenario

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Arbor's MCP servers (mcp.json in its home, docs/reference/mcp.md) reach the
// agents it starts as --mcp-config and a private file: at the start, at a
// :restart, which picks up a change, and at a resume (w); a server turned
// off is gone from the next start.

// writeMCPList puts mcp.json in Arbor's home, mode 0600.
func writeMCPList(d *Desk, text string) {
	d.T.Helper()
	if err := os.WriteFile(filepath.Join(d.ArborHome, "mcp.json"), []byte(text), 0o600); err != nil {
		d.T.Fatal(err)
	}
}

// agentStarts are the stand-in claude's interactive starts, oldest first: the
// words after "::" of every call that is not a one-shot or a listing.
func agentStarts(d *Desk) []string {
	var out []string
	for _, l := range strings.Split(d.Calls(), "\n") {
		_, args, ok := strings.Cut(l, " :: ")
		if !ok || !strings.HasPrefix(args, "-") || strings.HasPrefix(args, "-p") || strings.HasPrefix(args, "--version") ||
			strings.HasPrefix(args, "--warm-up") || strings.Contains(" "+args+" ", " -p ") {
			continue
		}
		out = append(out, args)
	}
	return out
}

// waitStarts waits for the n-th start and returns the file it was handed with
// --mcp-config ("" for none).
func waitStarts(d *Desk, what string, n int) string {
	d.T.Helper()
	d.Wait(what, Timeout, func() bool { return len(agentStarts(d)) >= n })
	starts := agentStarts(d)
	if len(starts) != n {
		d.T.Fatalf("%s: %d starts, want %d:\n%s", what, len(starts), n, strings.Join(starts, "\n"))
	}
	words := strings.Fields(starts[n-1])
	for i, w := range words {
		if w == "--mcp-config" && i+1 < len(words) {
			return words[i+1]
		}
	}
	return ""
}

// mcpServerNames are the servers in a handed-out file, and checks its mode.
func mcpServerNames(d *Desk, path string) string {
	d.T.Helper()
	fi, err := os.Stat(path)
	if err != nil || fi.Mode().Perm() != 0o600 {
		d.T.Fatalf("the servers' file %s: %v %v", path, fi, err)
	}
	if !strings.HasPrefix(path, filepath.Join(d.ArborHome, "mcp")+string(filepath.Separator)) {
		d.T.Fatalf("the servers' file %s is not in Arbor's home", path)
	}
	data, _ := os.ReadFile(path)
	var names []string
	for _, n := range []string{"probe", "second"} {
		if strings.Contains(string(data), `"`+n+`"`) {
			names = append(names, n)
		}
	}
	return strings.Join(names, ",")
}

// mcpLog is the stand-in claude's record of the servers it was handed.
func mcpLog(d *Desk) string {
	data, _ := os.ReadFile(filepath.Join(d.Home, ".fakeclaude", "mcp.log"))
	return string(data)
}

const mcpProbe = `{"version": 1, "servers": {"probe": {"all": true, "server": {"command": "/bin/echo", "env": {"PROBE_TOKEN": "s3cret"}}}}}`

func arborToolsOff(d *Desk) {
	d.T.Helper()
	path := filepath.Join(d.ArborHome, "settings.json")
	settings := map[string]any{}
	if data, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(data, &settings); err != nil {
			d.T.Fatal(err)
		}
	}
	settings["arbor_tools_off"] = true
	data, err := json.Marshal(settings)
	if err != nil {
		d.T.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		d.T.Fatal(err)
	}
}

func TestMCPServersReachStartResumeAndRestart(t *testing.T) {
	d, pane := open(t)
	arborToolsOff(d)
	writeMCPList(d, mcpProbe)
	name := startAgent(d, pane)
	file := waitStarts(d, "the start", 1)
	if file == "" || mcpServerNames(d, file) != "probe" {
		t.Fatalf("the start got %q:\n%s", file, d.Calls())
	}
	d.Wait("the stand-in to read the servers' file", Timeout, func() bool { return strings.Contains(mcpLog(d), " probe\n") })
	reply(d, pane, name, "first message for "+name)
	old, _, _ := agentIn(d, name)

	// A second server: :restart hands the new list, in a new file, and not
	// the old file as well.
	writeMCPList(d, `{"version": 1, "servers": {
  "probe": {"all": true, "server": {"command": "/bin/echo", "env": {"PROBE_TOKEN": "s3cret"}}},
  "second": {"all": true, "server": {"type": "http", "url": "https://example.invalid/mcp"}}}}`)
	selectRow(d, pane, name)
	commandUntil(d, pane, "restart", "y/n")
	confirm(d, pane, "y/n")
	old = waitSameConversation(d, name, old)
	next := waitStarts(d, "the restart", 2)
	if next == "" || next == file || mcpServerNames(d, next) != "probe,second" {
		t.Fatalf("the restart got %q (before %q)", next, file)
	}
	if strings.Count(agentStarts(d)[1], "--mcp-config") != 1 {
		t.Fatalf("the old file was carried over too: %s", agentStarts(d)[1])
	}
	waitRow(d, pane, name, "idle")
	d.Wait("the stand-in to read both servers", Timeout, func() bool { return strings.Contains(mcpLog(d), " probe,second\n") })

	// w pauses and resumes: the resume gets the same file.
	selectRow(d, pane, name)
	d.Keys(pane, "w")
	confirm(d, pane, "Pause "+name+"?")
	d.Wait(name+" to stop", Timeout, func() bool { _, _, ok := agentIn(d, name); return !ok })
	waitRow(d, pane, name, "paused")
	selectRow(d, pane, name)
	d.Keys(pane, "w")
	waitSameConversation(d, name, old)
	if got := waitStarts(d, "the resume", 3); got != next {
		t.Fatalf("the resume got %q, want %q", got, next)
	}
	waitRow(d, pane, name, "idle")

	// Both off: a new agent gets no --mcp-config at all.
	writeMCPList(d, `{"version": 1, "servers": {"probe": {"all": false, "server": {"command": "/bin/echo"}}}}`)
	other := startAgent(d, pane)
	if got := waitStarts(d, "a start after turning it off", 4); got != "" {
		t.Fatalf("a server turned off was still passed: %q", got)
	}
	noCopies(d, name, other)
	if strings.Contains(d.Calls(), "s3cret") {
		t.Fatal("a secret reached claude's command line")
	}
}

// A broken mcp.json never stops a start: the agent starts without Arbor's
// servers, and the status bar says why.
func TestABrokenMCPListNeverBlocksAStart(t *testing.T) {
	d, pane := open(t)
	arborToolsOff(d)
	writeMCPList(d, "{broken")
	d.WaitText(pane, "mcp.json is damaged")
	startAgent(d, pane)
	if got := waitStarts(d, "the start", 1); got != "" {
		t.Fatalf("a broken list passed %q", got)
	}
}
