package mcpview

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func importLook(t *testing.T, env ImportEnv, projects []workspace.Project, claude []ClaudeServer) ([]ImportServer, []string) {
	t.Helper()
	return ImportLookWithin(context.Background(), env, projects, nil, claude)
}

func byName(t *testing.T, servers []ImportServer, name string) ImportServer {
	t.Helper()
	for _, s := range servers {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("no server %q in %d servers", name, len(servers))
	return ImportServer{}
}

const codexConfig = `
model = "gpt-5"

[mcp_servers.files]
command = "npx"
args = ["-y", "files-mcp"]
env_vars = ["FILES_TOKEN", "HOME_DIR"]
env = { API_KEY = "sk-live-codex-secret", REGION = "${REGION}" }
cwd = "/somewhere"

[mcp_servers.github]
url = "https://api.example.com/mcp"
bearer_token_env_var = "GH_TOKEN"
env_http_headers = { "X-Org" = "ORG_ID" }
http_headers = { "X-Plain" = "plain-secret-header" }
tool_timeout_sec = 30
`

func TestImportCodexTranslatesToClaudesForm(t *testing.T) {
	home := t.TempDir()
	codexHome := filepath.Join(t.TempDir(), "custom")
	writeFile(t, filepath.Join(codexHome, "config.toml"), codexConfig)
	servers, problems := importLook(t, ImportEnv{Home: home, CodexHome: codexHome}, nil, nil)
	if len(problems) != 0 {
		t.Fatalf("problems: %v", problems)
	}
	files := byName(t, servers, "files")
	want := `{"args":["-y","files-mcp"],"command":"npx","env":{"API_KEY":"","FILES_TOKEN":"${FILES_TOKEN}","HOME_DIR":"${HOME_DIR}","REGION":"${REGION}"}}`
	if string(files.Def) != want || files.Problem != "" {
		t.Fatalf("files: %s (%q)", files.Def, files.Problem)
	}
	gh := byName(t, servers, "github")
	want = `{"headers":{"Authorization":"Bearer ${GH_TOKEN}","X-Org":"${ORG_ID}","X-Plain":""},"timeout":30000,"type":"http","url":"https://api.example.com/mcp"}`
	if string(gh.Def) != want || gh.Problem != "" {
		t.Fatalf("github: %s (%q)", gh.Def, gh.Problem)
	}
	for _, s := range servers {
		if strings.Contains(string(s.Def), "secret") {
			t.Fatalf("a written value was carried: %s", s.Def)
		}
	}
	def, err := workspace.ParseMCPDef(files.Def)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(ValuesToEnter(def, files.Emptied), ","); got != "env API_KEY" {
		t.Fatalf("values to enter: %q", got)
	}
	def, _ = workspace.ParseMCPDef(gh.Def)
	if got := strings.Join(ValuesToEnter(def, gh.Emptied), ","); got != "header X-Plain" {
		t.Fatalf("values to enter: %q", got)
	}
	if got := strings.Join(files.Notes, ";"); got != "not carried over: cwd" {
		t.Fatalf("notes: %q", got)
	}
	if p := files.Places[0]; p.Program != ProgramCodex || p.Path != filepath.Join(codexHome, "config.toml") || p.Folder != "" {
		t.Fatalf("place: %+v", p)
	}
}

func TestImportCodexFindsItsFolderUnderHome(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".codex", "config.toml"), codexConfig)
	servers, _ := importLook(t, ImportEnv{Home: home}, nil, nil)
	if len(servers) != 2 {
		t.Fatalf("servers: %+v", servers)
	}
}

func TestImportNeverWritesTheProgramsFiles(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".codex", "config.toml")
	writeFile(t, path, codexConfig)
	before, _ := os.Stat(path)
	importLook(t, ImportEnv{Home: home}, nil, nil)
	after, _ := os.Stat(path)
	data, _ := os.ReadFile(path)
	if string(data) != codexConfig || !before.ModTime().Equal(after.ModTime()) {
		t.Fatal("the file changed")
	}
	entries, _ := os.ReadDir(filepath.Join(home, ".codex"))
	if len(entries) != 1 {
		t.Fatalf("a file was added next to it: %v", entries)
	}
}

func TestImportCodexBrokenFileIsNamedAndMissingIsNot(t *testing.T) {
	home := t.TempDir()
	if _, problems := importLook(t, ImportEnv{Home: home}, nil, nil); len(problems) != 0 {
		t.Fatalf("missing files are no problem: %v", problems)
	}
	writeFile(t, filepath.Join(home, ".codex", "config.toml"), "[mcp_servers.x\ncommand = ")
	_, problems := importLook(t, ImportEnv{Home: home}, nil, nil)
	if len(problems) != 1 || !strings.Contains(problems[0], filepath.Join(home, ".codex", "config.toml")+" can't be read") {
		t.Fatalf("problems: %v", problems)
	}
}

func TestImportGrokUserAndProjectFiles(t *testing.T) {
	home := t.TempDir()
	folder := t.TempDir()
	writeFile(t, filepath.Join(home, ".grok", "config.toml"), `
[mcp_servers.remote]
url = "https://grok.example.com/mcp"
headers = { Authorization = "Bearer ${GROK_TOKEN}", "X-Key" = "written" }
`)
	writeFile(t, filepath.Join(folder, ".grok", "config.toml"), `
[mcp_servers.local]
command = "my-tool"
env = { K = "written" }
`)
	projects := []workspace.Project{{ID: "p1", Name: "Proj", Path: folder}}
	servers, _ := importLook(t, ImportEnv{Home: home}, projects, nil)
	remote := byName(t, servers, "remote")
	if want := `{"headers":{"Authorization":"Bearer ${GROK_TOKEN}","X-Key":""},"type":"http","url":"https://grok.example.com/mcp"}`; string(remote.Def) != want {
		t.Fatalf("remote: %s", remote.Def)
	}
	if !remote.UserLevel() || remote.Places[0].Program != ProgramGrok {
		t.Fatalf("remote places: %+v", remote.Places)
	}
	local := byName(t, servers, "local")
	if local.UserLevel() || strings.Join(local.ProjectIDs(), ",") != "p1" || local.Places[0].ProjectName != "Proj" {
		t.Fatalf("local places: %+v", local.Places)
	}
}
