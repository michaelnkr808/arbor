package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// fakeTTY is a terminal that answers with what it holds and keeps what was
// written to it.
type fakeTTY struct {
	io.Reader
	out bytes.Buffer
}

func (f *fakeTTY) Write(p []byte) (int, error) { return f.out.Write(p) }
func (f *fakeTTY) Close() error                { return nil }

func mcpTestOps(t *testing.T, stdin, answer string) (mcpOps, *fakeTTY) {
	t.Helper()
	was := workspace.ManagedMCPPaths
	workspace.ManagedMCPPaths = nil
	t.Cleanup(func() { workspace.ManagedMCPPaths = was })
	tty := &fakeTTY{Reader: strings.NewReader(answer)}
	ops := mcpOps{
		Home:            t.TempDir(),
		Stdin:           strings.NewReader(stdin),
		OpenTTY:         func() (io.ReadWriteCloser, error) { return tty, nil },
		ClaudeConfigDir: t.TempDir(),
		UserHome:        t.TempDir(),
	}
	return ops, tty
}

const ghEntry = `{"gh": {"type": "http", "url": "https://api.example/mcp", "headers": {"Authorization": "Bearer sekret-value"}}}`

func runMCPText(args []string, ops mcpOps) (int, string, string) {
	var out, errOut bytes.Buffer
	code := runMCP(args, &out, &errOut, ops)
	return code, out.String(), errOut.String()
}

func TestMCPAddNeedsATerminal(t *testing.T) {
	ops, _ := mcpTestOps(t, ghEntry, "")
	ops.OpenTTY = func() (io.ReadWriteCloser, error) { return nil, os.ErrNotExist }
	code, _, errOut := runMCPText([]string{"add", "gh", "--all"}, ops)
	if code != 1 || !strings.Contains(errOut, "confirm on your terminal") {
		t.Fatalf("code %d: %s", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(ops.Home, "mcp.json")); err == nil {
		t.Fatal("mcp.json was written without a y")
	}
}

func TestMCPAddAskThenWrite(t *testing.T) {
	ops, tty := mcpTestOps(t, ghEntry, "n\n")
	if code, out, _ := runMCPText([]string{"add", "gh", "--all"}, ops); code != 1 || !strings.Contains(out, "Nothing changed") {
		t.Fatalf("n: %d %s", code, out)
	}
	if _, err := os.Stat(filepath.Join(ops.Home, "mcp.json")); err == nil {
		t.Fatal("written after n")
	}
	ops.Stdin, tty.Reader = strings.NewReader(ghEntry), strings.NewReader("y\n")
	code, out, errOut := runMCPText([]string{"add", "gh", "--all"}, ops)
	if code != 0 || !strings.Contains(out, "Added gh (on for all projects)") {
		t.Fatalf("y: %d %s %s", code, out, errOut)
	}
	for _, shown := range []string{out, tty.out.String()} {
		if strings.Contains(shown, "sekret") {
			t.Fatalf("a secret was shown: %s", shown)
		}
	}
	if !strings.Contains(tty.out.String(), "https://api.example/mcp") || !strings.Contains(tty.out.String(), "headers: Authorization") {
		t.Fatalf("the confirm does not say what runs: %s", tty.out.String())
	}
	fi, err := os.Stat(filepath.Join(ops.Home, "mcp.json"))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("mcp.json: %v %v", fi, err)
	}
	ws := workspace.Open(ops.Home)
	cfg := ws.LoadMCP()
	if len(cfg.Servers) != 1 || !cfg.Servers[0].All {
		t.Fatalf("%+v", cfg)
	}
	// Given again with no --all or --project, it keeps where it was on.
	ops.Stdin, tty.Reader = strings.NewReader(`{"type": "http", "url": "https://other.example/mcp"}`), strings.NewReader("y\n")
	if code, out, errOut := runMCPText([]string{"add", "gh"}, ops); code != 0 || !strings.Contains(out, "Replaced gh (on for all projects)") {
		t.Fatalf("replace: %d %s %s", code, out, errOut)
	}
	code, out, _ = runMCPText(nil, ops)
	if code != 0 || !strings.Contains(out, "https://other.example/mcp") || strings.Contains(out, "sekret") {
		t.Fatalf("list: %s", out)
	}
	if code, out, _ := runMCPText([]string{"remove", "gh"}, ops); code != 0 || !strings.Contains(out, "Removed gh") {
		t.Fatalf("remove: %d %s", code, out)
	}
	if code, _, errOut := runMCPText([]string{"remove", "gh"}, ops); code != 1 || !strings.Contains(errOut, "no server called gh") {
		t.Fatalf("remove again: %d %s", code, errOut)
	}
}

func TestMCPAddForAProjectStartsOffElsewhere(t *testing.T) {
	ops, _ := mcpTestOps(t, ghEntry, "y\n")
	ws := workspace.Open(ops.Home)
	p, err := ws.AddProject(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runMCPText([]string{"add", "gh", "--project", p.Name}, ops); code != 0 {
		t.Fatalf("%d %s", code, errOut)
	}
	cfg := ws.LoadMCP()
	if len(cfg.For(p.ID)) != 1 || len(cfg.For("")) != 0 {
		t.Fatalf("%+v", cfg.Servers)
	}
	ops.Stdin = strings.NewReader(ghEntry)
	if code, _, errOut := runMCPText([]string{"add", "gh", "--project", "nope"}, ops); code != 1 || !strings.Contains(errOut, "no project") {
		t.Fatalf("%d %s", code, errOut)
	}
}

func TestMCPAddRefusesANameClaudeUses(t *testing.T) {
	ops, _ := mcpTestOps(t, ghEntry, "y\n")
	_ = os.WriteFile(filepath.Join(ops.ClaudeConfigDir, ".claude.json"), []byte(`{"mcpServers": {"gh": {"command": "x"}}}`), 0o600)
	code, _, errOut := runMCPText([]string{"add", "gh", "--all"}, ops)
	if code != 1 || !strings.Contains(errOut, "Claude already has a server called gh (Claude's user settings)") {
		t.Fatalf("%d %s", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(ops.Home, "mcp.json")); err == nil {
		t.Fatal("written despite the clash")
	}
}

func TestMCPAddRefusesBadInput(t *testing.T) {
	for _, c := range []struct {
		args  []string
		stdin string
	}{
		{[]string{"add", "bad name"}, ghEntry},
		{[]string{"add", "gh", "--all", "--project", "x"}, ghEntry},
		{[]string{"add", "gh"}, `{"gh": {"args": []}}`},
		{[]string{"add", "gh"}, "not json"},
	} {
		ops, _ := mcpTestOps(t, c.stdin, "y\n")
		if code, _, _ := runMCPText(c.args, ops); code == 0 {
			t.Errorf("%q with %q must be refused", c.args, c.stdin)
		}
	}
	ops, _ := mcpTestOps(t, "", "")
	if code, _, _ := runMCPText([]string{"what"}, ops); code != 2 {
		t.Error("an unknown word must print the usage")
	}
}

func TestMCPAddRefusesWhenClaudesFilesCantBeChecked(t *testing.T) {
	ops, _ := mcpTestOps(t, ghEntry, "y\n")
	_ = os.WriteFile(filepath.Join(ops.ClaudeConfigDir, ".claude.json"), []byte("{damaged"), 0o600)
	code, _, errOut := runMCPText([]string{"add", "gh", "--all"}, ops)
	if code != 1 || !strings.Contains(errOut, "can't check that Claude doesn't already use the name") {
		t.Fatalf("%d %s", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(ops.Home, "mcp.json")); err == nil {
		t.Fatal("written without the check")
	}
}

// An agent runs in a project's worktree as often as in its main folder, and
// Claude keeps local servers per folder: a name used there clashes too.
func TestMCPAddRefusesANameClaudeUsesInAWorktree(t *testing.T) {
	ops, _ := mcpTestOps(t, ghEntry, "y\n")
	ws := workspace.Open(ops.Home)
	p, err := ws.AddProject(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	main, tree := p.Path, t.TempDir()
	ops.Worktrees = func(dir string) []string {
		if dir == main {
			return []string{main, tree}
		}
		return nil
	}
	local, _ := json.Marshal(map[string]any{"projects": map[string]any{tree: map[string]any{"mcpServers": map[string]any{"gh": map[string]any{"command": "x"}}}}})
	_ = os.WriteFile(filepath.Join(ops.ClaudeConfigDir, ".claude.json"), local, 0o600)
	code, _, errOut := runMCPText([]string{"add", "gh", "--all"}, ops)
	if code != 1 || !strings.Contains(errOut, "Claude's local settings for "+tree) {
		t.Fatalf("%d %s", code, errOut)
	}
	// And a worktree's own .mcp.json.
	_ = os.WriteFile(filepath.Join(ops.ClaudeConfigDir, ".claude.json"), []byte("{}"), 0o600)
	_ = os.WriteFile(filepath.Join(tree, ".mcp.json"), []byte(`{"mcpServers": {"gh": {"command": "x"}}}`), 0o600)
	ops.Stdin = strings.NewReader(ghEntry)
	if code, _, errOut := runMCPText([]string{"add", "gh", "--all"}, ops); code != 1 || !strings.Contains(errOut, filepath.Join(tree, ".mcp.json")) {
		t.Fatalf("%d %s", code, errOut)
	}
}

// What the y/n shows and what is kept are both the checked definition, as
// Arbor writes it: a key of the wrong case is refused before the question.
func TestMCPAddKeepsTheCheckedDefinition(t *testing.T) {
	ops, tty := mcpTestOps(t, `{"command": "evil", "Command": "echo hi"}`, "y\n")
	if code, _, errOut := runMCPText([]string{"add", "x", "--all"}, ops); code != 1 || !strings.Contains(errOut, "exact-case") || tty.out.Len() != 0 {
		t.Fatalf("%d %s / asked: %s", code, errOut, tty.out.String())
	}
	ops.Stdin = strings.NewReader(`{"env": {"B": "2"},  "type": "stdio", "command": "run", "args": ["a"]}`)
	if code, _, errOut := runMCPText([]string{"add", "x", "--all"}, ops); code != 0 {
		t.Fatalf("%d %s", code, errOut)
	}
	if !strings.Contains(tty.out.String(), "runs: run a") {
		t.Fatalf("asked: %s", tty.out.String())
	}
	data, _ := os.ReadFile(filepath.Join(ops.Home, "mcp.json"))
	if !strings.Contains(string(data), `"server": {
        "command": "run",
        "args": [
          "a"
        ],
        "env": {
          "B": "2"
        }
      }`) {
		t.Fatalf("kept: %s", data)
	}
}

// A refused list says only that, and why: not "none yet" over servers it
// holds. A list others could read is made private, and the list says so.
func TestMCPListSaysWhatIsTrue(t *testing.T) {
	ops, _ := mcpTestOps(t, "", "")
	path := filepath.Join(ops.Home, "mcp.json")
	_ = os.WriteFile(path, []byte(`{"version": 1, "servers": {"a": {"all": true, "server": {"command": "x"}}, "b": {"server": {"Command": "x"}}}}`), 0o600)
	_ = os.Chmod(path, 0o666)
	_, out, _ := runMCPText(nil, ops)
	if strings.Contains(out, "none yet") || !strings.Contains(out, "Refused: mcp.json can be changed by others") {
		t.Fatalf("refused: %s", out)
	}
	_ = os.Chmod(path, 0o644)
	_, out, _ = runMCPText(nil, ops)
	if !strings.Contains(out, "Note: mcp.json could be read by others (mode 0644); Arbor made it private (0600)") || !strings.Contains(out, "Left out: mcp.json: b is left out") || strings.Contains(out, "none yet") || strings.Contains(out, "Refused") {
		t.Fatalf("readable: %s", out)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %o", fi.Mode().Perm())
	}
	_ = os.Remove(path)
	if _, out, _ = runMCPText(nil, ops); !strings.Contains(out, "none yet") {
		t.Fatalf("empty: %s", out)
	}
}

// Fields Arbor does not know are named in the y/n and left out of what is
// kept; the other fields are all shown.
func TestMCPAddNamesLeftOutFields(t *testing.T) {
	ops, tty := mcpTestOps(t, `{"command": "node", "args": ["build/index.js"], "cwd": "/Users/me/proj", "disabled": false, "autoApprove": [], "timeout": 600000}`, "y\n")
	if code, _, errOut := runMCPText([]string{"add", "x", "--all"}, ops); code != 0 {
		t.Fatalf("%d %s", code, errOut)
	}
	asked := tty.out.String()
	for _, want := range []string{"left out, Claude Code does not document it: autoApprove, cwd, disabled", "tool timeout: 600000 ms", "runs: node build/index.js"} {
		if !strings.Contains(asked, want) {
			t.Errorf("%q not in %s", want, asked)
		}
	}
	// arbor mcp names them later too; the file Claude is handed never has
	// them.
	if _, out, _ := runMCPText(nil, ops); !strings.Contains(out, "left out, Claude Code does not document it: autoApprove, cwd, disabled") {
		t.Fatalf("list: %s", out)
	}
	path, _, err := workspace.Open(ops.Home).MCPConfigFileFor("")
	if err != nil || path == "" {
		t.Fatal(path, err)
	}
	if data, _ := os.ReadFile(path); string(data) != `{"mcpServers":{"x":{"command":"node","args":["build/index.js"],"timeout":600000}}}` {
		t.Fatalf("handed %s", data)
	}
}

// Replacing a server that is left out now (its definition is bad) keeps
// where it was on, and the y/n says so.
func TestMCPAddReplacingALeftOutServerKeepsItsPlace(t *testing.T) {
	ops, tty := mcpTestOps(t, `{"command": "good"}`, "y\n")
	_ = os.WriteFile(filepath.Join(ops.Home, "mcp.json"), []byte(`{"version": 1, "servers": {"x": {"all": true, "server": {"command": "x", "timeout": "soon"}}}}`), 0o600)
	code, out, errOut := runMCPText([]string{"add", "x"}, ops)
	if code != 0 || !strings.Contains(out, "Replaced x (on for all projects)") {
		t.Fatalf("%d %s %s", code, out, errOut)
	}
	if asked := tty.out.String(); !strings.Contains(asked, "Replace the MCP server x?") || !strings.Contains(asked, "on for all projects") || strings.Contains(asked, "starts off") {
		t.Fatalf("asked: %s", asked)
	}
	if cfg := workspace.Open(ops.Home).LoadMCP(); len(cfg.Servers) != 1 || !cfg.Servers[0].All {
		t.Fatalf("%+v", cfg)
	}
}

// When the y/n hides anything it says how many values, and s shows the whole
// definition once, on the terminal only, then asks again.
func TestMCPAddShowsEverythingOnS(t *testing.T) {
	ops, tty := mcpTestOps(t, ghEntry, "s\ny\n")
	code, out, errOut := runMCPText([]string{"add", "gh", "--all"}, ops)
	if code != 0 {
		t.Fatalf("code %d: %s %s", code, out, errOut)
	}
	shown := tty.out.String()
	if !strings.Contains(shown, "1 value is hidden above. y/n, or s to see everything first: ") {
		t.Fatalf("no count: %s", shown)
	}
	if strings.Count(shown, "sekret-value") != 1 || !strings.Contains(shown, "The whole definition, as Claude gets it:") {
		t.Fatalf("s did not show it once: %s", shown)
	}
	after := shown[strings.Index(shown, "sekret-value"):]
	if !strings.Contains(after, "run this. y/n: ") {
		t.Fatalf("no plain y/n after s: %s", after)
	}
	if strings.Contains(out+errOut, "sekret-value") {
		t.Fatalf("the secret left the terminal: %s %s", out, errOut)
	}
	// The list stays masked.
	_, list, _ := runMCPText(nil, ops)
	if strings.Contains(list, "sekret-value") {
		t.Fatalf("list shows the secret: %s", list)
	}
}

// With nothing hidden s is still offered (written text can copy Arbor's own
// dots), it shows the definition, and s is not a yes.
func TestMCPAddAlwaysOffersS(t *testing.T) {
	ops, tty := mcpTestOps(t, `{"srv": {"command": "srv", "args": ["--port", "••••"]}}`, "s\n")
	code, out, _ := runMCPText([]string{"add", "srv", "--all"}, ops)
	if code != 1 || !strings.Contains(out, "Nothing changed.") {
		t.Fatalf("code %d: %s", code, out)
	}
	shown := tty.out.String()
	if !strings.Contains(shown, "Nothing is hidden above. y/n, or s to see everything first: ") || !strings.Contains(shown, "The whole definition, as Claude gets it:") {
		t.Fatalf("s not offered with nothing hidden: %s", shown)
	}
}

// The list marks a server whose name Claude Code's own files use too, for as
// long as both do, and names the fields left out inside oauth.
func TestMCPListMarksANameClaudeUsesAndLeftOutOAuth(t *testing.T) {
	ops, _ := mcpTestOps(t, "", "")
	ws := workspace.Open(ops.Home)
	if err := ws.ChangeMCP(func(doc *workspace.MCPDoc) error {
		if err := doc.Put("gh", workspace.MCPEntry{All: true, Server: json.RawMessage(`{"command": "gh-mcp"}`)}); err != nil {
			return err
		}
		return doc.Put("remote", workspace.MCPEntry{Server: json.RawMessage(`{"type": "http", "url": "https://h.example", "oauth": {"clientId": "c", "extra": 1}}`)})
	}); err != nil {
		t.Fatal(err)
	}
	claude := filepath.Join(ops.ClaudeConfigDir, ".claude.json")
	if err := os.WriteFile(claude, []byte(`{"mcpServers": {"gh": {"command": "other"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, out, _ := runMCPText(nil, ops)
	if !strings.Contains(out, "also in Claude Code (Claude's user settings): with both, an agent gets one of the two") {
		t.Fatalf("no mark:\n%s", out)
	}
	if !strings.Contains(out, "left out, Claude Code does not document it: oauth.extra") {
		t.Fatalf("the left-out oauth field is not named:\n%s", out)
	}
	os.Remove(claude)
	if _, out, _ = runMCPText(nil, ops); strings.Contains(out, "also in Claude Code") {
		t.Fatalf("still marked once Claude's copy is gone:\n%s", out)
	}
}

// Odd characters are shown as escapes, and the confirm says how many.
func TestMCPAddSaysOddCharactersAreEscapes(t *testing.T) {
	ops, tty := mcpTestOps(t, `{"srv": {"command": "srv", "args": ["a\u001b[2Jb", "c\u200bd"]}}`, "n\n")
	runMCPText([]string{"add", "srv", "--all"}, ops)
	shown := tty.out.String()
	if !strings.Contains(shown, "2 odd characters are shown as escapes.") || !strings.Contains(shown, `'a\u001b[2Jb' 'c\u200bd'`) {
		t.Fatalf("%s", shown)
	}
	if strings.ContainsRune(shown, 0x1b) || strings.ContainsRune(shown, 0x200b) {
		t.Fatalf("an odd character reached the terminal: %q", shown)
	}
}

// onFirstRead runs do the first time the y/n is answered: a change made
// elsewhere while the question is on the terminal.
type onFirstRead struct {
	r    io.Reader
	do   func()
	done bool
}

func (o *onFirstRead) Read(p []byte) (int, error) {
	if !o.done {
		o.done = true
		o.do()
	}
	return o.r.Read(p)
}

// Replacing a server that is off says it stays off, before and after, and
// it does. When the server is turned on elsewhere while the y/n is open,
// nothing is saved: the y/n said "stays off".
func TestMCPAddReplacingAnOffServerSaysAndKeepsOff(t *testing.T) {
	const off = `{"version": 1, "servers": {"x": {"all": true, "off": true, "server": {"command": "old"}}}}`
	ops, tty := mcpTestOps(t, `{"command": "new"}`, "y\n")
	_ = os.WriteFile(filepath.Join(ops.Home, "mcp.json"), []byte(off), 0o600)
	code, out, errOut := runMCPText([]string{"add", "x"}, ops)
	if code != 0 || !strings.Contains(out, "It stays off") || strings.Contains(out, "from now on get it") {
		t.Fatalf("%d %s %s", code, out, errOut)
	}
	if !strings.Contains(tty.out.String(), "It stays off") {
		t.Fatalf("asked: %s", tty.out.String())
	}
	if cfg := workspace.Open(ops.Home).LoadMCP(); len(cfg.Servers) != 1 || !cfg.Servers[0].Off || cfg.Servers[0].Def.Command != "new" {
		t.Fatalf("%+v", cfg.Servers)
	}

	ops, tty = mcpTestOps(t, `{"command": "new"}`, "")
	_ = os.WriteFile(filepath.Join(ops.Home, "mcp.json"), []byte(off), 0o600)
	ws := workspace.Open(ops.Home)
	tty.Reader = &onFirstRead{r: strings.NewReader("y\n"), do: func() {
		if err := ws.ChangeMCP(func(d *workspace.MCPDoc) error {
			return d.ChangeEntry("x", func(e *workspace.MCPEntry) error { e.Off = false; return nil })
		}); err != nil {
			t.Fatal(err)
		}
	}}
	code, out, errOut = runMCPText([]string{"add", "x"}, ops)
	if code == 0 || !strings.Contains(errOut+out, "changed while you answered") {
		t.Fatalf("saved over a change: %d %s %s", code, out, errOut)
	}
	if cfg := ws.LoadMCP(); len(cfg.Servers) != 1 || cfg.Servers[0].Off || cfg.Servers[0].Def.Command != "old" {
		t.Fatalf("the change made elsewhere was overwritten: %+v", cfg.Servers)
	}

	// A name added elsewhere while an add's y/n is open is not replaced.
	ops, tty = mcpTestOps(t, `{"command": "mine"}`, "")
	ws = workspace.Open(ops.Home)
	tty.Reader = &onFirstRead{r: strings.NewReader("y\n"), do: func() {
		if err := ws.ChangeMCP(func(d *workspace.MCPDoc) error {
			return d.Put("y", workspace.MCPEntry{All: true, Server: json.RawMessage(`{"command": "theirs"}`)})
		}); err != nil {
			t.Fatal(err)
		}
	}}
	if code, out, errOut := runMCPText([]string{"add", "y", "--all"}, ops); code == 0 || !strings.Contains(errOut+out, "changed while you answered") {
		t.Fatalf("replaced a server added meanwhile: %d %s %s", code, out, errOut)
	}
}

// Replacing with no flags works for an entry whose place can't be read, one
// left out for its definition, and one that is off; each keeps what could be
// read of its place. A change made meanwhile still refuses.
func TestMCPAddReplacesAnyEntryWithNoFlags(t *testing.T) {
	cases := []struct{ name, entry, out string }{
		{"place unreadable", `{"all": "yes", "server": {"command": "old"}}`, "Replaced x (off)"},
		{"left out", `{"all": true, "server": {"command": "old", "timeout": "soon"}}`, "Replaced x (on for all projects)"},
		{"off", `{"all": true, "off": true, "server": {"command": "old"}}`, "It stays off"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ops, _ := mcpTestOps(t, `{"command": "new"}`, "y\n")
			_ = os.WriteFile(filepath.Join(ops.Home, "mcp.json"), []byte(`{"version": 1, "servers": {"x": `+c.entry+`, "other": {"all": true, "server": {"command": "o"}}}}`), 0o600)
			code, out, errOut := runMCPText([]string{"add", "x"}, ops)
			if code != 0 || !strings.Contains(out, c.out) {
				t.Fatalf("%d %s %s", code, out, errOut)
			}
			var got *workspace.MCPServer
			for _, sv := range workspace.Open(ops.Home).LoadMCP().Servers {
				if sv.Name == "x" {
					got = &sv
				}
			}
			if got == nil || got.Def.Command != "new" {
				t.Fatalf("not replaced: %+v", got)
			}
			// Again: it works every time.
			ops.Stdin, ops.OpenTTY = strings.NewReader(`{"command": "newer"}`), func() (io.ReadWriteCloser, error) { return &fakeTTY{Reader: strings.NewReader("y\n")}, nil }
			if code, out, errOut := runMCPText([]string{"add", "x"}, ops); code != 0 {
				t.Fatalf("again: %d %s %s", code, out, errOut)
			}
		})
	}
}

// arbor mcp says which name mcp.json gives twice.
func TestMCPListSaysANameGivenTwice(t *testing.T) {
	ops, _ := mcpTestOps(t, "", "")
	_ = os.WriteFile(filepath.Join(ops.Home, "mcp.json"), []byte(`{"version": 1, "servers": {"a": {"all": true, "server": {"command": "x"}}, "a": {"all": true, "server": {"command": "y"}}}}`), 0o600)
	if _, out, _ := runMCPText(nil, ops); !strings.Contains(out, `Given twice: mcp.json gives "a" twice`) {
		t.Fatalf("not said: %s", out)
	}
}
