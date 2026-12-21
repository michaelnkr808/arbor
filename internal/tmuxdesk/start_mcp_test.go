package tmuxdesk

import (
	"slices"
	"strings"
	"testing"
)

// withMCP makes every start name file for its servers, for one test.
func withMCP(t *testing.T, file func(projectID, dir string) string) {
	t.Helper()
	was, wasDir := MCPConfigFor, MCPConfigDir
	MCPConfigFor, MCPConfigDir = file, "/arbor/mcp"
	t.Cleanup(func() { MCPConfigFor, MCPConfigDir = was, wasDir })
}

func TestEveryClaudeStartGetsArborsMCPFile(t *testing.T) {
	var asked []string
	withMCP(t, func(projectID, dir string) string {
		asked = append(asked, projectID+"@"+dir)
		return "/arbor/mcp/abc.json"
	})
	dir := t.TempDir()
	starts := map[string]StartOptions{
		"fresh":  {Dir: dir, ProjectID: "p1", Args: []string{"--effort", "high"}},
		"resume": {Dir: dir, Resume: "id-1"},
		"fork":   {Dir: dir, Fork: &ForkOptions{From: "id-1", Instruction: "go on"}},
		"flags":  {Dir: dir, Resume: "id-1", ExtraFlags: []string{"A=1", "--mcp-config", "/mine.json", "--verbose"}},
	}
	for name, o := range starts {
		args := startArgs("c1", "/bin/claude", o)
		i := slices.Index(args, "--mcp-config")
		if i < 0 || args[i+1] != "/arbor/mcp/abc.json" {
			t.Errorf("%s: no --mcp-config of Arbor's in %q", name, args)
			continue
		}
		// A flag always follows it, or the line ends: the flag takes several
		// files and must not swallow a word that is not one.
		if i+2 < len(args) && !strings.HasPrefix(args[i+2], "-") {
			t.Errorf("%s: %q follows --mcp-config", name, args[i+2])
		}
	}
	// The owner's own --mcp-config stays as well.
	flags := startArgs("c1", "/bin/claude", starts["flags"])
	if !slices.Contains(flags, "/mine.json") || slices.Index(flags, "/arbor/mcp/abc.json") > slices.Index(flags, "/mine.json") {
		t.Errorf("owner's flag lost or Arbor's after it: %q", flags)
	}
	if !slices.Contains(asked, "p1@"+dir) {
		t.Errorf("the project was not passed: %q", asked)
	}
	codex := startArgs("c1", "/bin/codex", StartOptions{Program: ProgramCodex, Dir: dir})
	if slices.Contains(codex, "--mcp-config") {
		t.Errorf("a Codex agent got the flag: %q", codex)
	}
}

func TestNoMCPFileNoFlag(t *testing.T) {
	dir := t.TempDir()
	if args := startArgs("c1", "/bin/claude", StartOptions{Dir: dir}); slices.Contains(args, "--mcp-config") {
		t.Fatalf("no hook, yet %q", args)
	}
	withMCP(t, func(string, string) string { return "" })
	if args := startArgs("c1", "/bin/claude", StartOptions{Dir: dir}); slices.Contains(args, "--mcp-config") {
		t.Fatalf("an empty answer must add nothing: %q", args)
	}
	withMCP(t, func(string, string) string { return "-x" })
	if args := startArgs("c1", "/bin/claude", StartOptions{Dir: dir}); slices.Contains(args, "--mcp-config") {
		t.Fatalf("a path like a flag must add nothing: %q", args)
	}
}

func TestWithoutArborMCP(t *testing.T) {
	withMCP(t, nil)
	cases := map[string]string{
		"--mcp-config /arbor/mcp/a.json --resume x":        "--resume x",
		"--model m --mcp-config /arbor/mcp/a.json":         "--model m",
		"--mcp-config=/arbor/mcp/a.json --verbose":         "--verbose",
		"--mcp-config /mine.json --resume x":               "--mcp-config /mine.json --resume x",
		"--mcp-config /arbor/mcp/a.json /mine.json":        "--mcp-config /arbor/mcp/a.json /mine.json",
		"--mcp-config /arbor/mcp/sub/a.json --verbose":     "--mcp-config /arbor/mcp/sub/a.json --verbose",
		"--mcp-config /arbor/mcp/a.json --mcp-config /m.j": "--mcp-config /m.j",
	}
	for in, want := range cases {
		if got := strings.Join(WithoutArborMCP(strings.Fields(in)), " "); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}
