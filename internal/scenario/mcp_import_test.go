package scenario

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mcpEnvOf(d *Desk, name string) (env map[string]string, off, ok bool) {
	d.T.Helper()
	data, err := os.ReadFile(filepath.Join(d.ArborHome, "mcp.json"))
	if err != nil {
		return nil, false, false
	}
	var doc struct {
		Servers map[string]struct {
			Off    bool `json:"off"`
			Server struct {
				Env map[string]string `json:"env"`
			} `json:"server"`
		} `json:"servers"`
	}
	if json.Unmarshal(data, &doc) != nil {
		return nil, false, false
	}
	e, ok := doc.Servers[name]
	return e.Server.Env, e.Off, ok
}

func TestMCPTabImportsOtherProgramsServersAndAsksForTheWrittenValue(t *testing.T) {
	d, pane := open(t)
	codex := "[mcp_servers.files]\ncommand = \"/bin/echo\"\nenv = { API_KEY = \"sk-live-scenario\", REGION = \"${REGION}\" }\n"
	opencode := "{\n  // opencode\n  \"mcp\": {\"files\": {\"type\": \"local\", \"command\": [\"/bin/echo\"], \"environment\": {\"API_KEY\": \"another-written\", \"REGION\": \"{env:REGION}\"},},},\n}\n"
	files := map[string]string{
		filepath.Join(d.Home, ".codex", "config.toml"):                 codex,
		filepath.Join(d.Home, ".config", "opencode", "opencode.jsonc"): opencode,
	}
	for path, text := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	openMCPTab(d, pane)
	d.WaitText(pane, "files (Codex, OpenCode)")
	s := d.Press(pane, "j", "the imported server selected", func(s string) bool { return screenHas(s, "values to enter: env API_KEY") })
	if strings.Contains(s, "sk-live") {
		t.Fatalf("the imported server's detail:\n%s", s)
	}
	d.Keys(pane, "t")
	s = d.WaitText(pane, "Take over files into Arbor's list, saved off?")
	if strings.Contains(s, "sk-live") {
		t.Fatalf("the question shows a written value:\n%s", s)
	}
	answerY(d, pane)
	d.WaitText(pane, "Took over files (from Codex, OpenCode)")
	env, off, ok := mcpEnvOf(d, "files")
	if !ok || !off || env["API_KEY"] != "" || env["REGION"] != "${REGION}" {
		t.Fatalf("mcp.json: ok %v off %v env %v", ok, off, env)
	}

	d.WaitText(pane, "files: off")
	d.Press(pane, "k", "Arbor's own server selected", func(s string) bool { return screenHas(s, "w chooses where it goes") })
	d.Keys(pane, "Space")
	d.WaitText(pane, "Type the value of env API_KEY (1 of 1)")
	d.Type(pane, "typed-scenario-secret")
	s = d.WaitText(pane, "typed: 21 characters")
	if strings.Contains(s, "typed-scenario") {
		t.Fatalf("the box draws the value:\n%s", s)
	}
	d.Keys(pane, "Enter")
	s = d.WaitText(pane, "Turn files on for all projects?")
	if strings.Contains(s, "typed-scenario") {
		t.Fatalf("the question draws the value:\n%s", s)
	}
	answerY(d, pane)
	d.WaitText(pane, "files is now on for all projects")
	env, off, _ = mcpEnvOf(d, "files")
	if off || env["API_KEY"] != "typed-scenario-secret" {
		t.Fatalf("mcp.json: off %v env %v", off, env)
	}
	if got, _ := os.ReadFile(filepath.Join(d.Home, ".codex", "config.toml")); string(got) != codex {
		t.Fatalf("Codex's file changed:\n%s", got)
	}
}
