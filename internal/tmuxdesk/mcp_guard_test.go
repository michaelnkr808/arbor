package tmuxdesk

import (
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// TestNoClaudeStartMissesTheMCPFlag holds the line mcp.go draws: Arbor's MCP
// servers reach every Claude agent because every Claude command line is built
// by startArgs (through claudeFlags, which adds --mcp-config). So claudeFlags
// may be called from startArgs only, and a tmux command that starts a program
// (new-session, new-window, split-window, respawn-pane, respawn-window,
// display-popup, by full or short name, in a function or a package-level
// const or var: starters) may be built only in the places listed here. A new way to start claude fails this test until it
// goes through startArgs or is added here knowingly (one that never runs
// claude: Arbor itself, a viewer's ssh, the stand-in pane).
func TestNoClaudeStartMissesTheMCPFlag(t *testing.T) {
	allowed := map[string]bool{
		"internal/tmuxdesk/start.go startArgs":          true, // every Claude and Codex agent
		"internal/tmuxdesk/restore.go respawnIn":        true, // the same, in a leftover pane (through startArgs)
		"internal/tmuxdesk/viewer.go StartViewer":       true, // ssh to another computer
		"internal/tmuxdesk/loginpane.go OpenLoginPane":  true, // a program's own sign-in beside Arbor, never claude
		"internal/tmuxdesk/sidebar.go splitHolder":      true, // the stand-in pane
		"internal/tmuxdesk/sidebar.go switchLocked":     true, // the stand-in pane
		"internal/tmuxdesk/sidebar.go recreateSession":  true, // the stand-in pane
		"cmd/arbor/selfstart.go plan":                   true, // Arbor itself
		"cmd/arbor/selfstart.go restart":                true, // Arbor itself
		"cmd/arbor/selfstart.go reuse":                  true, // Arbor itself
		"internal/scenario/harness.go StartArbor":       true, // the test harness starting Arbor
		"internal/scenario/harness.go StartArborWindow": true, // the test harness starting Arbor
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	fset := token.NewFileSet()
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "testdata" || strings.HasPrefix(d.Name(), ".")) && path != root {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		starts, flagCalls := startSites(rel, f)
		found = append(found, starts...)
		for _, where := range flagCalls {
			if where != "internal/tmuxdesk/start.go startArgs" {
				t.Errorf("%s calls claudeFlags: only startArgs may", where)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(found)
	found = slices.Compact(found)
	for _, w := range found {
		if !allowed[w] {
			t.Errorf("%s builds a tmux command that starts a program: a Claude agent started there would miss Arbor's MCP servers; build it with startArgs, or list it in this test if it never runs claude", w)
		}
	}
	for w := range allowed {
		if !slices.Contains(found, w) {
			t.Errorf("%s is listed but builds no such command any more: take it off the list", w)
		}
	}
}

// Every tmux command that starts a program, by its full name and its
// short names (tmux takes either, and any unique prefix of a full name,
// which these cover as far as code would write them).
var starters = map[string]bool{
	"new-session": true, "new": true,
	"new-window": true, "neww": true,
	"split-window": true, "splitw": true,
	"respawn-pane": true, "respawnp": true,
	"respawn-window": true, "respawnw": true,
	"display-popup": true, "popup": true,
}

// startSites are the places in a file ("FILE FUNC", or "FILE package level"
// for a package's const and var) that name a tmux command which starts a
// program, and those that call claudeFlags.
func startSites(rel string, f *ast.File) (starts, flagCalls []string) {
	for _, decl := range f.Decls {
		// A function's body, or a package-level const or var (a command
		// name kept in a constant counts where the constant is).
		var body ast.Node
		where := rel + " package level"
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Body == nil {
				continue
			}
			body, where = d.Body, rel+" "+d.Name.Name
		case *ast.GenDecl:
			body = d
		default:
			continue
		}
		ast.Inspect(body, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.BasicLit:
				if s, err := strconv.Unquote(n.Value); err == nil && n.Kind == token.STRING && starters[s] {
					starts = append(starts, where)
				}
			case *ast.CallExpr:
				if id, ok := n.Fun.(*ast.Ident); ok && id.Name == "claudeFlags" {
					flagCalls = append(flagCalls, where)
				}
			}
			return true
		})
	}
	return starts, flagCalls
}

// The guard sees a command by a short name, in a package-level constant or
// variable, and the commands beyond the four long ones.
func TestStartSitesSeesShortNamesAndConstants(t *testing.T) {
	src := `package x
const c = "neww"
var v = []string{"respawn-window"}
func a() { _ = []string{"splitw", "-t", "x"} }
func b() { _ = "display-popup" }
func d() { _ = "respawnp" }
func e() { _ = "send-keys" }
func g() { claudeFlags(nil) }
`
	f, err := parser.ParseFile(token.NewFileSet(), "x.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	starts, calls := startSites("x.go", f)
	if got := strings.Join(starts, ","); got != "x.go package level,x.go package level,x.go a,x.go b,x.go d" {
		t.Fatalf("starts %s", got)
	}
	if len(calls) != 1 || calls[0] != "x.go g" {
		t.Fatalf("claudeFlags calls %v", calls)
	}
}

var pathBeforeHiding = os.Getenv("PATH")

func realCodex() string {
	for _, dir := range filepath.SplitList(pathBeforeHiding) {
		p := filepath.Join(dir, "codex")
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() && fi.Mode()&0o111 != 0 && filepath.IsAbs(p) {
			return p
		}
	}
	return ""
}

func TestCodexStillTakesMCPServersByDashC(t *testing.T) {
	codex := realCodex()
	if codex == "" {
		t.Skip("codex is not installed")
	}
	home := t.TempDir()
	var servers []workspace.MCPServer
	for name, raw := range map[string]string{"fs": handedServers["fs"], "web": handedServers["web"]} {
		def, err := workspace.ParseMCPDef(json.RawMessage(raw))
		if err != nil {
			t.Fatal(err)
		}
		servers = append(servers, workspace.MCPServer{Name: name, Def: def})
	}
	h, err := workspace.MCPHandoffFor(workspace.MCPCodex, servers, arborExe, home, "0123456789abcdef")
	if err != nil || len(h.Args) != 4 {
		t.Fatalf("handoff %q %v", h.Args, err)
	}
	tools := &mcpGiven{}
	d := &Desk{ReportExe: arborExe, ReportHome: home}
	if why := d.addArborTools(workspace.MCPCodex, tools, &StartOptions{}); why != "" {
		t.Fatal(why)
	}
	words := append(append([]string{}, h.Args...), tools.args...)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, codex, append(words, "mcp", "list", "--json")...)
	cmd.Dir = t.TempDir()
	cmd.Env = []string{"HOME=" + home, "CODEX_HOME=" + t.TempDir(), "PATH=" + pathBeforeHiding}
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("codex refused Arbor's -c mcp_servers words %q: %v\n%s", words, err, out)
	}
	var listed []struct {
		Name      string `json:"name"`
		Enabled   bool   `json:"enabled"`
		Transport struct {
			Type              string   `json:"type"`
			Command           string   `json:"command"`
			Args              []string `json:"args"`
			EnvVars           []string `json:"env_vars"`
			URL               string   `json:"url"`
			BearerTokenEnvVar string   `json:"bearer_token_env_var"`
		} `json:"transport"`
	}
	if err := json.Unmarshal(out, &listed); err != nil {
		t.Fatalf("codex mcp list --json: %v\n%s", err, out)
	}
	got := map[string]int{}
	for i, s := range listed {
		got[s.Name] = i
	}
	fs, okFS := got["fs"]
	web, okWeb := got["web"]
	at, okTools := got["arbor"]
	if !okFS || !okWeb || !okTools {
		t.Fatalf("codex did not list Arbor's servers: %s", out)
	}
	f, w := listed[fs], listed[web]
	if !f.Enabled || f.Transport.Type != "stdio" || f.Transport.Command != arborExe ||
		!slices.Equal(f.Transport.Args, []string{"mcp", "run", "--home", home, "0123456789abcdef", "fs"}) || !slices.Equal(f.Transport.EnvVars, []string{"FS_TOKEN"}) {
		t.Errorf("fs as codex reads it: %+v", f)
	}
	if a := listed[at]; !a.Enabled || a.Transport.Command != arborExe || !slices.Equal(a.Transport.Args, []string{"--config-dir", home, "mcp", "serve"}) || !slices.Equal(a.Transport.EnvVars, arborToolsEnv) {
		t.Errorf("arbor as codex reads it: %+v", a)
	}
	if !w.Enabled || w.Transport.Type != "streamable_http" || w.Transport.URL != "https://mcp.example.invalid/mcp" || w.Transport.BearerTokenEnvVar != "WEB_TOKEN" {
		t.Errorf("web as codex reads it: %+v", w)
	}
}

func TestAStartSaysWhichServerItCouldNotHand(t *testing.T) {
	d, _ := fakeDesk(t, false)
	standIn(t, "codex")
	privateConfigHomes(t)
	arborList(t, d, handedServers)
	TakeMCPNotes()
	preparedArgs(t, d, StartOptions{Program: ProgramCodex, Name: "cx", Dir: t.TempDir()})
	notes := TakeMCPNotes()
	if len(notes) != 1 || !strings.HasPrefix(notes[0], "Codex was not handed the MCP server old: ") {
		t.Errorf("notes %q", notes)
	}
	if again := TakeMCPNotes(); len(again) != 0 {
		t.Errorf("said twice: %q", again)
	}
}

func TestEveryProgramThatTakesServersIsHandedThemOnEveryStartPath(t *testing.T) {
	for _, program := range []string{ProgramCodex, ProgramOpenCode, "muse"} {
		if mcpProgramOf(startKind(program)) == "" {
			t.Errorf("%s is handed no servers", program)
		}
	}
	for _, program := range []string{ProgramClaude, "grok", "agy"} {
		if mcpProgramOf(startKind(program)) != "" {
			t.Errorf("%s is handed servers in another program's form", program)
		}
	}
	src, err := os.ReadFile("start.go")
	if err != nil {
		t.Fatal(err)
	}
	f, err := parser.ParseFile(token.NewFileSet(), "start.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	prepared := false
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "programWritten" {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "prepareMCP" {
					prepared = true
				}
			}
			return true
		})
	}
	if !prepared {
		t.Error("programWritten, which every start goes through, no longer calls prepareMCP")
	}
}

func TestAClaudeStartGetsArborsOwnToolsInAFileOfTheirOwn(t *testing.T) {
	d, _ := fakeDesk(t, false)
	home, print := arborList(t, d, map[string]string{"fs": handedServers["fs"]})
	o, args := preparedArgs(t, d, StartOptions{Name: "cl", Dir: t.TempDir()})
	var files []string
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--mcp-config" {
			files = append(files, args[i+1])
		}
	}
	if len(files) != 2 || MCPPrintOfPath(files[0]) != print || !IsArborMCPConfig(files[1]) {
		t.Fatalf("files %q in %q", files, args)
	}
	data, err := os.ReadFile(files[1])
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		MCPServers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &doc); err != nil || doc.MCPServers["arbor"].Command != arborExe || !slices.Equal(doc.MCPServers["arbor"].Args, []string{"--config-dir", home, "mcp", "serve"}) {
		t.Errorf("tools file %s %v", data, err)
	}
	if info, _ := os.Stat(files[1]); info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", info.Mode())
	}
	if got := recordOf(o, args); got != "#{pane_id}:"+print+":" {
		t.Errorf("record %q", got)
	}
	if rest := WithoutArborMCP(args[slices.Index(args, "--mcp-config"):]); slices.Contains(rest, "--mcp-config") {
		t.Errorf("a restart keeps Arbor's files: %q", rest)
	}
}
