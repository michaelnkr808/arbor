package mcpview

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func importedOne(t *testing.T, codexTOML string) (ImportServer, workspace.MCPDef) {
	t.Helper()
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".codex", "config.toml"), codexTOML)
	servers, problems := importLook(t, ImportEnv{Home: home}, nil, nil)
	if len(problems) != 0 || len(servers) != 1 {
		t.Fatalf("servers %+v problems %v", servers, problems)
	}
	def, err := workspace.ParseMCPDef(servers[0].Def)
	if err != nil {
		t.Fatal(err)
	}
	return servers[0], def
}

func TestImportEmptiesSecretsInAnAddress(t *testing.T) {
	s, def := importedOne(t, `
[mcp_servers.web]
url = "https://bob:hunter2@api.example.com/mcp/sk-pathsecret1/x?key=abc123&mode=fast&ref=${REF}&empty=&key=second"
`)
	if def.URL != "https://@api.example.com/mcp//x?key=&mode=fast&ref=${REF}&empty=&key=" {
		t.Fatalf("url: %s", def.URL)
	}
	if got := strings.Join(s.Emptied, ","); got != "url login,url path 2,url query 1,url query 5" {
		t.Fatalf("slots: %q", got)
	}
	for _, secret := range []string{"hunter2", "abc123", "second", "sk-pathsecret1"} {
		if strings.Contains(string(s.Def), secret) {
			t.Fatalf("a secret was carried: %s", s.Def)
		}
	}
	raw, err := FillValues(def, map[string]string{"url login": "bob:hunter2", "url path 2": "p/q", "url query 1": "a b&c", "url query 5": "two"})
	if err != nil {
		t.Fatal(err)
	}
	filled, _ := workspace.ParseMCPDef(raw)
	if filled.URL != "https://bob:hunter2@api.example.com/mcp/p%2Fq/x?key=a+b%26c&mode=fast&ref=${REF}&empty=&key=two" {
		t.Fatalf("filled url: %s", filled.URL)
	}
	if got := ValuesToEnter(filled, s.Emptied); len(got) != 0 {
		t.Fatalf("still to enter: %v", got)
	}
}

func TestImportKeepsAnAddressWithOnlyReferences(t *testing.T) {
	s, def := importedOne(t, `
[mcp_servers.web]
url = "https://api.example.com/mcp?key=${K}"
`)
	if def.URL != "https://api.example.com/mcp?key=${K}" || len(s.Emptied) != 0 {
		t.Fatalf("url %s slots %v", def.URL, s.Emptied)
	}
}

func TestImportEmptiesSecretArguments(t *testing.T) {
	s, def := importedOne(t, `
[mcp_servers.tool]
command = "tool"
args = ["--api-key", "plain-secret", "--token=tok123", "--region", "eu", "--auth", "${A}", "sk-abcdef", "ghp_abc", "github_pat_x", "xoxb-1", "glpat-z", "AKIAIOSFODNN7EXAMPLE", "eyJhbGciOi.eyJzdWIi.sig", "Zk3Qx9Lm2Vb7Nc4Rt8Yw1Hd6Jp5Sg0Ae9Uo", "/usr/local/lib/some/very/long/path/to/a/package", "@scope/a-rather-long-descriptive-package-name", "--keyboard", "layout"]
`)
	want := []string{"--api-key", "", "--token=", "--region", "eu", "--auth", "${A}", "", "", "", "", "", "", "", "", "/usr/local/lib/some/very/long/path/to/a/package", "@scope/a-rather-long-descriptive-package-name", "--keyboard", ""}
	if strings.Join(def.Args, "|") != strings.Join(want, "|") {
		t.Fatalf("args: %q", def.Args)
	}
	if got := strings.Join(s.Emptied, ","); got != "arg 2,arg 3,arg 8,arg 9,arg 10,arg 11,arg 12,arg 13,arg 14,arg 15,arg 19" {
		t.Fatalf("slots: %s", got)
	}
	raw, err := FillValues(def, map[string]string{"arg 2": "secret-two", "arg 3": "tok-three", "arg 8": "sk-new"})
	if err != nil {
		t.Fatal(err)
	}
	filled, _ := workspace.ParseMCPDef(raw)
	if filled.Args[1] != "secret-two" || filled.Args[2] != "--token=tok-three" || filled.Args[7] != "sk-new" || filled.Args[3] != "--region" {
		t.Fatalf("filled args: %q", filled.Args)
	}
}

func TestImportLooksForAKeyOnlyInPlacesThatCanHoldOne(t *testing.T) {
	_, def := importedOne(t, `
[mcp_servers.tool]
command = "tool"
args = ["--verbose", "--name=server", "short-token-like", "--region", "eu", "mode=fast", "--mode=fast", "--level", "high"]
`)
	if got := strings.Join(def.Args, "|"); got != "--verbose|--name=server|short-token-like|--region|eu|mode=fast|--mode=fast|--level|high" {
		t.Fatalf("a plain argument was emptied: %s", got)
	}
}

func TestImportEmptiesHeaderAndEnvArguments(t *testing.T) {
	s, def := importedOne(t, `
[mcp_servers.tool]
command = "docker"
args = ["run", "-H", "Authorization: Bearer abc", "--header", "X-Plain: ${P}", "--header=X-Key: secretval", "-e", "TOKEN=zzz", "--env", "MODE=${MODE}", "--env=PASS=qqq", "-e", "NOEQUALS", "-H", "Accept: json"]
`)
	want := "run|-H|Authorization: |--header|X-Plain: ${P}|--header=X-Key: |-e|TOKEN=|--env|MODE=${MODE}|--env=PASS=|-e|NOEQUALS|-H|Accept: "
	if strings.Join(def.Args, "|") != want {
		t.Fatalf("args: %q", def.Args)
	}
	if got := strings.Join(s.Emptied, ","); got != "arg 3,arg 6,arg 8,arg 11,arg 15" {
		t.Fatalf("slots: %s", got)
	}
	raw, err := FillValues(def, map[string]string{"arg 3": "Bearer new", "arg 6": "v", "arg 8": "t", "arg 11": "p", "arg 15": "json"})
	if err != nil {
		t.Fatal(err)
	}
	filled, _ := workspace.ParseMCPDef(raw)
	if got := strings.Join(filled.Args, "|"); got != "run|-H|Authorization: Bearer new|--header|X-Plain: ${P}|--header=X-Key: v|-e|TOKEN=t|--env|MODE=${MODE}|--env=PASS=p|-e|NOEQUALS|-H|Accept: json" {
		t.Fatalf("filled: %s", got)
	}
}

func TestPendingRecordKeepsNoValueAndFollowsTheDefinition(t *testing.T) {
	dir := t.TempDir()
	def, _ := workspace.ParseMCPDef(json.RawMessage(`{"command":"x","args":["--api-key",""],"env":{"A":"","B":""}}`))
	if got := PendingSlots(dir, "s", def); got != nil {
		t.Fatalf("a server nothing was recorded for is asked about: %v", got)
	}
	if err := RememberPending(dir, "s", def, []string{"env A", "env B", "arg 2"}); err != nil {
		t.Fatal(err)
	}
	filled, err := FillValues(def, map[string]string{"env A": "typed-secret-a", "arg 2": "typed-secret-b"})
	if err != nil {
		t.Fatal(err)
	}
	after, _ := workspace.ParseMCPDef(filled)
	if got := PendingSlots(dir, "s", after); strings.Join(got, ",") != "env B" {
		t.Fatalf("slots after typing two of three: %v", got)
	}
	data, _ := os.ReadFile(PendingFile(dir))
	if strings.Contains(string(data), "typed-secret") || strings.Contains(string(data), "\"command\"") {
		t.Fatalf("the record holds a value or a definition: %s", data)
	}
	other, _ := workspace.ParseMCPDef(json.RawMessage(`{"command":"y","args":["--api-key",""],"env":{"A":"","B":""}}`))
	if got := PendingSlots(dir, "s", other); got != nil {
		t.Fatalf("a changed definition is still asked about: %v", got)
	}
	if err := RememberPending(dir, "s", def, nil); err != nil {
		t.Fatal(err)
	}
	if got := PendingSlots(dir, "s", def); got != nil {
		t.Fatalf("a finished record is kept: %v", got)
	}
}
