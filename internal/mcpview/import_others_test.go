package mcpview

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestImportMuseSettingsAndAntigravity(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".config", "muse", "settings.json"), `{
  "theme": "dark",
  "mcpServers": {
    "muse-one": {"command": "one", "args": ["--x"], "env": {"K": "${K}", "W": "written"}},
    "muse-web": {"type": "http", "url": "https://m.example.com", "headers": {"Authorization": "${MUSE_AUTH}"}}
  }
}`)
	writeFile(t, filepath.Join(home, ".gemini", "config", "mcp_config.json"), `{"mcpServers": {
  "agy-web": {"serverUrl": "https://a.example.com/mcp", "headers": {"X-Key": "written"}},
  "agy-local": {"command": "agy-tool", "env": {"T": "tok"}, "disabled": true}
}}`)
	servers, problems := importLook(t, ImportEnv{Home: home}, nil, nil)
	if len(problems) != 0 {
		t.Fatalf("problems: %v", problems)
	}
	for name, want := range map[string]string{
		"muse-one":  `{"args":["--x"],"command":"one","env":{"K":"${K}","W":""}}`,
		"muse-web":  `{"headers":{"Authorization":"${MUSE_AUTH}"},"type":"http","url":"https://m.example.com"}`,
		"agy-web":   `{"headers":{"X-Key":""},"type":"http","url":"https://a.example.com/mcp"}`,
		"agy-local": `{"command":"agy-tool","env":{"T":""}}`,
	} {
		if got := byName(t, servers, name); string(got.Def) != want || got.Problem != "" {
			t.Errorf("%s: %s (%q), want %s", name, got.Def, got.Problem, want)
		}
	}
	if p := byName(t, servers, "agy-web").Places[0]; p.Program != ProgramAntigravity {
		t.Fatalf("place: %+v", p)
	}
}

func TestImportEmptyAndBrokenFiles(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".gemini", "config", "mcp_config.json"), "")
	writeFile(t, filepath.Join(home, ".config", "muse", "settings.json"), "{not json")
	servers, problems := importLook(t, ImportEnv{Home: home}, nil, nil)
	if len(servers) != 0 || len(problems) != 1 || !strings.Contains(problems[0], "settings.json can't be read") {
		t.Fatalf("servers %v problems %v", servers, problems)
	}
}

func TestImportLeavesAProjectMCPJSONToTheClaudeRow(t *testing.T) {
	folder := t.TempDir()
	writeFile(t, filepath.Join(folder, ".mcp.json"), `{"mcpServers": {"both": {"command": "b"}, "museonly": {"command": "m"}}}`)
	projects := []workspace.Project{{ID: "p1", Name: "Proj", Path: folder}}
	claude := []ClaudeServer{{Name: "both", Scope: ScopeProject, Folder: folder}}
	servers, _ := importLook(t, ImportEnv{Home: t.TempDir()}, projects, claude)
	if len(servers) != 1 || servers[0].Name != "museonly" || servers[0].Places[0].Program != ProgramMuse {
		t.Fatalf("servers: %+v", servers)
	}
}

func TestImportRefusesWhatClaudeWouldNot(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".gemini", "config", "mcp_config.json"), `{"mcpServers": {"bad name": {"command": "x"}, "nothing": {"env": {"A": "b"}}}}`)
	servers, _ := importLook(t, ImportEnv{Home: home}, nil, nil)
	for _, s := range servers {
		if s.Problem == "" {
			t.Errorf("%s has no problem", s.Name)
		}
	}
	if len(servers) != 2 {
		t.Fatalf("servers: %+v", servers)
	}
}

func TestFillValuesSetsOnlyTheNamedOnes(t *testing.T) {
	def, err := workspace.ParseMCPDef(json.RawMessage(`{"type":"http","url":"https://h.example","headers":{"A":"","B":"${B}"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(ValuesToEnter(def, []string{"header A", "header B", "env Z"}), ","); got != "header A" {
		t.Fatalf("to enter: %q", got)
	}
	raw, err := FillValues(def, map[string]string{"header A": "typed", "header B": "ignored", "env Z": "no"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := workspace.ParseMCPDef(raw)
	if err != nil || got.Headers["A"] != "typed" || got.Headers["B"] != "${B}" {
		t.Fatalf("filled: %s %v", raw, err)
	}
	if _, err := FillValues(def, map[string]string{"header A": "line\nbreak"}); err == nil {
		t.Fatal("a value with a line break was taken")
	}
}
