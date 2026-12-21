package settingsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/mcpview"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func init() {
	mcpImportEnv = func(string) mcpview.ImportEnv { return mcpview.ImportEnv{} }
}

const importCodexFile = `
[mcp_servers.files]
command = "files-mcp"
env = { API_KEY = "sk-live-codex-secret", REGION = "${REGION}" }

[mcp_servers.both]
command = "both-mcp"
`

const importOpenCodeFile = `{
  // opencode
  "mcp": {
    "both": {"type": "local", "command": ["both-mcp"],},
    "remote": {"type": "remote", "url": "https://r.example/mcp", "headers": {"Authorization": "Bearer {env:R_TOKEN}"}},
  },
}`

func (e *mcpEnv) otherPrograms() (codex, opencode string) {
	e.t.Helper()
	home := e.t.TempDir()
	codex = filepath.Join(home, ".codex", "config.toml")
	opencode = filepath.Join(home, ".config", "opencode", "opencode.jsonc")
	for path, text := range map[string]string{codex: importCodexFile, opencode: importOpenCodeFile} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			e.t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			e.t.Fatal(err)
		}
	}
	was := mcpImportEnv
	mcpImportEnv = func(string) mcpview.ImportEnv { return mcpview.ImportEnv{Home: home} }
	e.t.Cleanup(func() { mcpImportEnv = was })
	e.reload()
	return codex, opencode
}

func (e *mcpEnv) typeText(text string) {
	e.t.Helper()
	e.s.HandleKey(e.h, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text)})
	e.settle()
}

func TestMCPTabListsOtherProgramsServersOnceEach(t *testing.T) {
	e := newMCPEnv(t, "")
	e.otherPrograms()
	rows := strings.Join(mcpRowTexts(e.s), "\n")
	for _, want := range []string{"both (Codex, OpenCode)", "files (Codex)", "remote (OpenCode)"} {
		if !strings.Contains(rows, want) {
			t.Fatalf("no row %q in:\n%s", want, rows)
		}
	}
	if strings.Count(rows, "both (") != 1 {
		t.Fatalf("a server found twice is listed twice:\n%s", rows)
	}
	e.to("files (")
	shown := e.shown()
	for _, want := range []string{"Codex: ", "values to enter: env API_KEY", "t takes it over"} {
		if !strings.Contains(shown, want) {
			t.Fatalf("the detail lacks %q:\n%s", want, shown)
		}
	}
	if strings.Contains(shown, "sk-live") {
		t.Fatalf("the detail shows a written value:\n%s", shown)
	}
	e.to("both (")
	if shown := e.shown(); !strings.Contains(shown, "Codex: ") || !strings.Contains(shown, "OpenCode: ") {
		t.Fatalf("both places are named:\n%s", shown)
	}
}

func TestMCPTabTakesOverAnImportedServerSavedOffWithItsValueEmpty(t *testing.T) {
	e := newMCPEnv(t, "")
	codex, _ := e.otherPrograms()
	before, _ := os.ReadFile(codex)
	e.to("files (")
	e.keys("t")
	q := e.question()
	if !strings.Contains(q, "Take over files into Arbor's list, saved off?") || !strings.Contains(e.shown(), "Turning it on asks for them.") {
		t.Fatalf("the question:\n%s", e.shown())
	}
	e.keys("y")
	sv, ok := e.server("files")
	if !ok || !sv.Off || !sv.All {
		t.Fatalf("not saved off, for all: %+v %v", sv.MCPEntry, ok)
	}
	if sv.Def.Env["API_KEY"] != "" || sv.Def.Env["REGION"] != "${REGION}" {
		t.Fatalf("env: %v", sv.Def.Env)
	}
	data, _ := os.ReadFile(e.ws.MCPPath())
	if strings.Contains(string(data), "sk-live") {
		t.Fatalf("the written value reached mcp.json:\n%s", data)
	}
	if after, _ := os.ReadFile(codex); string(after) != string(before) {
		t.Fatal("Codex's file changed")
	}
	e.to("files (")
	e.keys("t")
	if e.s.page.mcp.mode != mcpBrowse {
		t.Fatal("a name Arbor's list has was offered again")
	}
}

func TestMCPTabTurnOnAsksForTheEmptyValueInABoxThatShowsNothing(t *testing.T) {
	e := newMCPEnv(t, "")
	e.otherPrograms()
	e.to("files (")
	e.keys("t", "y")
	e.to("files: off")
	e.keys(" ")
	if !e.s.MCPAddOpen() || !strings.Contains(e.shown(), "Type the value of env API_KEY (1 of 1)") {
		t.Fatalf("the box did not open:\n%s", e.shown())
	}
	e.typeText("typed-secret-9")
	if strings.Contains(e.shown(), "typed-secret") || strings.Contains(e.frame, "typed-secret") || !strings.Contains(e.shown(), "typed: 14 characters") {
		t.Fatalf("the box shows the value:\n%s", e.shown())
	}
	e.keys("enter")
	if !strings.HasPrefix(e.question(), "Turn files on for all projects?") {
		t.Fatalf("the turn-on question did not follow: %q", e.question())
	}
	if strings.Contains(e.shown(), "typed-secret") {
		t.Fatalf("the question shows the value:\n%s", e.shown())
	}
	sv, _ := e.server("files")
	if sv.Def.Env["API_KEY"] != "typed-secret-9" || !sv.Off {
		t.Fatalf("the value is saved, the server still off until y: %v off=%v", sv.Def.Env, sv.Off)
	}
	e.keys("y")
	if sv, _ := e.server("files"); sv.Off || !mcpview.IsOn(sv.MCPEntry, nil) {
		t.Fatalf("not on: %+v", sv.MCPEntry)
	}
	e.keys(" ")
	e.keys(" ")
	if e.s.MCPAddOpen() {
		t.Fatal("it asked again for a value it has")
	}
}

func TestMCPTabEscInTheValueBoxSavesNothing(t *testing.T) {
	e := newMCPEnv(t, "")
	e.otherPrograms()
	e.to("files (")
	e.keys("t", "y")
	e.to("files: off")
	stamp := mcpStamp(e.ws.MCPPath())
	e.keys(" ")
	e.typeText("half")
	e.keys("esc")
	if e.s.page.mcp.mode != mcpBrowse || mcpStamp(e.ws.MCPPath()) != stamp {
		t.Fatal("Esc left the box open or changed the list")
	}
	if sv, _ := e.server("files"); sv.Def.Env["API_KEY"] != "" {
		t.Fatalf("a half-typed value was saved: %v", sv.Def.Env)
	}
}

func TestMCPTabEmptyValueLeftEmptyAsksAgainNextTime(t *testing.T) {
	e := newMCPEnv(t, "")
	e.otherPrograms()
	e.to("files (")
	e.keys("t", "y")
	e.to("files: off")
	e.keys(" ", "enter")
	if !strings.HasPrefix(e.question(), "Turn files on") {
		t.Fatalf("question: %q", e.question())
	}
	e.keys("n")
	e.to("files: off")
	e.keys(" ")
	if !e.s.MCPAddOpen() {
		t.Fatal("a value left empty was not asked for again")
	}
}

func TestMCPTabTakesOverAProjectFileServerToThatProjectOnly(t *testing.T) {
	e := newMCPEnv(t, "")
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(e.proj.Path, "opencode.json"), []byte(`{"mcp": {"here": {"type": "local", "command": ["here-mcp"]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	was := mcpImportEnv
	mcpImportEnv = func(string) mcpview.ImportEnv { return mcpview.ImportEnv{Home: home} }
	t.Cleanup(func() { mcpImportEnv = was })
	e.reload()
	e.to("here (")
	e.keys("t")
	if !strings.Contains(e.shown(), "a file of the repository") {
		t.Fatalf("no repository warning:\n%s", e.shown())
	}
	e.keys("y")
	sv, ok := e.server("here")
	if !ok || sv.All || !sv.Projects[e.proj.ID] || !sv.Off {
		t.Fatalf("entry: %+v", sv.MCPEntry)
	}
}

func TestMCPTabImportQuestionClosesWhenTheFileChanges(t *testing.T) {
	e := newMCPEnv(t, "")
	codex, _ := e.otherPrograms()
	e.to("files (")
	e.keys("t")
	if err := os.WriteFile(codex, []byte("[mcp_servers.files]\ncommand = \"changed\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.s.page.mcp.reading = mcpReadWanted
	e.settle()
	if e.s.page.mcp.mode != mcpBrowse {
		t.Fatalf("the question stayed open over a changed file:\n%s", e.shown())
	}
	if _, ok := e.server("files"); ok {
		t.Fatal("it was taken over")
	}
}

func TestMCPTabNamesAnImportFileItCannotRead(t *testing.T) {
	e := newMCPEnv(t, "")
	home := t.TempDir()
	path := filepath.Join(home, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("[mcp_servers.x"), 0o600); err != nil {
		t.Fatal(err)
	}
	was := mcpImportEnv
	mcpImportEnv = func(string) mcpview.ImportEnv { return mcpview.ImportEnv{Home: home} }
	t.Cleanup(func() { mcpImportEnv = was })
	e.reload()
	if rows := strings.Join(mcpRowTexts(e.s), "\n"); !strings.Contains(rows, "Can't read: "+path+" can't be read") {
		t.Fatalf("rows:\n%s", rows)
	}
	var _ workspace.MCPEntry
}

func TestMCPTabDoesNotAskForAnOlderServersDeliberatelyEmptyValue(t *testing.T) {
	e := newMCPEnv(t, `{"version": 1, "servers": {"old": {"all": true, "off": true, "server": {"command": "old-mcp", "env": {"FLAG": ""}}}}}`)
	e.to("old: off")
	e.keys(" ")
	if e.s.MCPAddOpen() || !strings.HasPrefix(e.question(), "Turn old on") {
		t.Fatalf("a value nobody emptied was asked for:\n%s", e.shown())
	}
}

func TestMCPTabAsksForSecretsInAnAddressAndArguments(t *testing.T) {
	e := newMCPEnv(t, "")
	home := t.TempDir()
	path := filepath.Join(home, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	toml := "[mcp_servers.web]\nurl = \"https://api.example.com/mcp?key=urlsecret1&mode=fast\"\n\n[mcp_servers.tool]\ncommand = \"tool\"\nargs = [\"--api-key\", \"argsecret1\"]\nenabled = false\n"
	if err := os.WriteFile(path, []byte(toml), 0o600); err != nil {
		t.Fatal(err)
	}
	was := mcpImportEnv
	mcpImportEnv = func(string) mcpview.ImportEnv { return mcpview.ImportEnv{Home: home} }
	t.Cleanup(func() { mcpImportEnv = was })
	e.reload()
	e.to("tool (")
	if shown := e.shown(); strings.Contains(shown, "argsecret1") || !strings.Contains(shown, "values to enter: arg 2") || !strings.Contains(shown, "not carried over: enabled") {
		t.Fatalf("the detail:\n%s", shown)
	}
	e.keys("t", "y")
	e.to("web (")
	e.keys("t", "y")
	data, _ := os.ReadFile(e.ws.MCPPath())
	if strings.Contains(string(data), "secret1") {
		t.Fatalf("a secret reached mcp.json:\n%s", data)
	}
	e.to("tool: off")
	e.keys(" ")
	if !strings.Contains(e.shown(), "Type the value of arg 2 (1 of 1)") {
		t.Fatalf("no box for the argument:\n%s", e.shown())
	}
	e.typeText("typed-arg")
	e.keys("enter", "y")
	if sv, _ := e.server("tool"); strings.Join(sv.Def.Args, " ") != "--api-key typed-arg" || sv.Off {
		t.Fatalf("tool: %v off=%v", sv.Def.Args, sv.Off)
	}
	e.to("web: off")
	e.keys(" ")
	if !strings.Contains(e.shown(), "Type the value of url query 1 (1 of 1)") {
		t.Fatalf("no box for the address:\n%s", e.shown())
	}
	if !e.s.MCPAddValues() {
		t.Fatal("the values box is not said to be open")
	}
	e.typeText("urlvalue")
	e.keys("enter", "y")
	sv, _ := e.server("web")
	if sv.Def.URL != "https://api.example.com/mcp?key=urlvalue&mode=fast" {
		t.Fatalf("url: %s", sv.Def.URL)
	}
}

func TestMCPTabNeverWritesATypedValueIntoTheRecord(t *testing.T) {
	e := newMCPEnv(t, "")
	home := t.TempDir()
	path := filepath.Join(home, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("[mcp_servers.two]\ncommand = \"two\"\nenv = { A = \"wa\", B = \"wb\" }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	was := mcpImportEnv
	mcpImportEnv = func(string) mcpview.ImportEnv { return mcpview.ImportEnv{Home: home} }
	t.Cleanup(func() { mcpImportEnv = was })
	e.reload()
	e.to("two (")
	e.keys("t", "y")
	e.to("two: off")
	e.keys(" ")
	e.typeText("typed-first-secret")
	e.keys("enter", "enter")
	data, err := os.ReadFile(mcpview.PendingFile(filepath.Dir(e.ws.MCPPath())))
	if err != nil || strings.Contains(string(data), "typed-first-secret") {
		t.Fatalf("the record: %v %s", err, data)
	}
	e.keys("n")
	e.to("two: off")
	e.keys(" ")
	if !strings.Contains(e.shown(), "Type the value of env B (1 of 1)") {
		t.Fatalf("the value left empty is not asked for again alone:\n%s", e.shown())
	}
}
