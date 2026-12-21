package mcpview

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

const openCodeJSONC = `{
  // the servers
  "$schema": "https://opencode.ai/config.json",
  "mcp": {
    "docs": {
      "type": "remote",
      "url": "https://docs.example.com/mcp", /* a // inside text stays */
      "headers": {
        "Authorization": "Bearer {env:DOCS_TOKEN}",
        "X-Written": "abc",
        "X-File": "{file:~/.secret}",
      },
    },
    "local": {
      "type": "local",
      "command": ["npx", "-y", "local-mcp", "--root", "{env:ROOT}"],
      "environment": { "TOKEN": "{env:LOCAL_TOKEN}", "MODE": "fast", },
      "enabled": true,
      "timeout": 5000,
    },
  },
}`

func TestImportOpenCodeJSONCTranslates(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".config", "opencode", "opencode.jsonc"), openCodeJSONC)
	servers, problems := importLook(t, ImportEnv{Home: home}, nil, nil)
	if len(problems) != 0 {
		t.Fatalf("problems: %v", problems)
	}
	docs := byName(t, servers, "docs")
	want := `{"headers":{"Authorization":"Bearer ${DOCS_TOKEN}","X-File":"","X-Written":""},"type":"http","url":"https://docs.example.com/mcp"}`
	if string(docs.Def) != want || docs.Problem != "" {
		t.Fatalf("docs: %s (%q)", docs.Def, docs.Problem)
	}
	local := byName(t, servers, "local")
	want = `{"args":["-y","local-mcp","--root","${ROOT}"],"command":"npx","env":{"MODE":"","TOKEN":"${LOCAL_TOKEN}"}}`
	if string(local.Def) != want || local.Problem != "" {
		t.Fatalf("local: %s (%q)", local.Def, local.Problem)
	}
	if got := strings.Join(local.Notes, ";"); got != "not carried over: enabled, timeout" {
		t.Fatalf("notes: %q", got)
	}
}

func TestImportOpenCodeReadsGlobalProjectAndNamedFiles(t *testing.T) {
	home := t.TempDir()
	folder := t.TempDir()
	named := filepath.Join(t.TempDir(), "mine.json")
	same := `{"mcp": {"shared": {"type": "local", "command": ["shared-mcp"]}}}`
	writeFile(t, filepath.Join(home, ".config", "opencode", "opencode.json"), same)
	writeFile(t, filepath.Join(folder, "opencode.jsonc"), "// project\n"+same)
	writeFile(t, named, same)
	writeFile(t, filepath.Join(folder, "opencode.json"), `{"mcp": {"only-here": {"type": "local", "command": ["x"]}}}`)
	projects := []workspace.Project{{ID: "p1", Name: "Proj", Path: folder}}
	servers, problems := importLook(t, ImportEnv{Home: home, OpenCodeConfig: named}, projects, nil)
	if len(problems) != 0 {
		t.Fatalf("problems: %v", problems)
	}
	if len(servers) != 2 {
		t.Fatalf("the same server is listed once: %+v", servers)
	}
	shared := byName(t, servers, "shared")
	if len(shared.Places) != 3 || !shared.UserLevel() {
		t.Fatalf("places: %+v", shared.Places)
	}
	only := byName(t, servers, "only-here")
	if only.UserLevel() || strings.Join(only.ProjectIDs(), ",") != "p1" {
		t.Fatalf("only-here: %+v", only.Places)
	}
}

func TestImportOpenCodeHonoursXDGConfigHome(t *testing.T) {
	xdg := t.TempDir()
	writeFile(t, filepath.Join(xdg, "opencode", "opencode.json"), `{"mcp": {"x": {"type": "local", "command": ["x"]}}}`)
	servers, _ := importLook(t, ImportEnv{Home: t.TempDir(), XDGConfigHome: xdg}, nil, nil)
	if len(servers) != 1 || servers[0].Name != "x" {
		t.Fatalf("servers: %+v", servers)
	}
}

func TestStripJSONC(t *testing.T) {
	cases := [][2]string{
		{"{\"a\": 1, // c\n\"b\": [1, 2,],}", "{\"a\": 1, \n\"b\": [1, 2]}"},
		{`{"u": "http://x/*y*/", "t": "a,}"}`, `{"u": "http://x/*y*/", "t": "a,}"}`},
		{"\xef\xbb\xbf{/* c */\"a\": \"q\\\"//\"}", "{ \"a\": \"q\\\"//\"}"},
	}
	for _, c := range cases {
		if got := string(StripJSONC([]byte(c[0]))); got != c[1] {
			t.Errorf("StripJSONC(%q) = %q, want %q", c[0], got, c[1])
		}
	}
}
