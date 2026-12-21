package tmuxdesk

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func handedOpenCodeSettings(t *testing.T, o StartOptions, args []string) map[string]json.RawMessage {
	t.Helper()
	at := slices.Index(args, "-e")
	if at < 0 || !strings.HasPrefix(args[at+1], "OPENCODE_CONFIG=") {
		t.Fatalf("no OPENCODE_CONFIG: %q", args)
	}
	path := strings.TrimPrefix(args[at+1], "OPENCODE_CONFIG=")
	if path != o.openCodeConfig {
		t.Fatalf("%q is not the file written, %q", path, o.openCodeConfig)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", info.Mode())
	}
	var settings map[string]json.RawMessage
	if err := json.Unmarshal(data, &settings); err != nil {
		t.Fatalf("%s: %v", data, err)
	}
	return settings
}

func TestAnOpenCodeAgentIsHandedArborsServersInItsSettingsFile(t *testing.T) {
	d, _ := fakeDesk(t, false)
	privateConfigHomes(t)
	stand := standIn(t, "opencode")
	d.OpenCodeConfigDir = t.TempDir()
	home, print := arborList(t, d, handedServers)
	for _, model := range []string{"", "opencode/big-pickle"} {
		o, args := preparedArgs(t, d, StartOptions{Program: ProgramOpenCode, Name: "oc", Dir: t.TempDir(), Model: model})
		settings := handedOpenCodeSettings(t, o, args)
		if (model != "") != (settings["model"] != nil) {
			t.Errorf("model %q: settings %s", model, settings)
		}
		var mcp map[string]struct {
			Type        string            `json:"type"`
			Command     []string          `json:"command"`
			URL         string            `json:"url"`
			Headers     map[string]string `json:"headers"`
			Environment map[string]string `json:"environment"`
			Enabled     bool              `json:"enabled"`
		}
		if err := json.Unmarshal(settings["mcp"], &mcp); err != nil {
			t.Fatalf("mcp %s: %v", settings["mcp"], err)
		}
		fs, web, tools := mcp["fs"], mcp["web"], mcp["arbor"]
		if tools.Type != "local" || !tools.Enabled || !slices.Equal(tools.Command, []string{arborExe, "--config-dir", home, "mcp", "serve"}) || tools.Environment["TMUX_PANE"] != "{env:TMUX_PANE}" {
			t.Errorf("arbor %+v", tools)
		}
		if fs.Type != "local" || !fs.Enabled || !slices.Equal(fs.Command, []string{arborExe, "mcp", "run", "--home", home, print, "fs"}) {
			t.Errorf("fs %+v", fs)
		}
		if web.Type != "remote" || web.URL != "https://mcp.example.invalid/mcp" || web.Headers["Authorization"] != "Bearer {env:WEB_TOKEN}" {
			t.Errorf("web %+v", web)
		}
		if args[len(args)-2] != stand || args[len(args)-1] != "--standalone" {
			t.Errorf("args %q", args)
		}
		if got := recordOf(o, args); got != "#{pane_id}:"+print+":" {
			t.Errorf("record %q", got)
		}
	}
}

func TestAnOpenCodeAgentWithNoServersGetsNoSettingsFileAndRecordsNone(t *testing.T) {
	d, _ := fakeDesk(t, false)
	standIn(t, "opencode")
	d.OpenCodeConfigDir = t.TempDir()
	withMCP(t, func(string, string) string { return "" })
	o, args := preparedArgs(t, d, StartOptions{Program: ProgramOpenCode, Name: "oc", Dir: t.TempDir()})
	if strings.Contains(strings.Join(args, " "), "OPENCODE_CONFIG") {
		t.Errorf("args %q", args)
	}
	if got := recordOf(o, args); got != "#{pane_id}:"+MCPNone+":" {
		t.Errorf("record %q", got)
	}
}

func TestAnOpenCodeStartIsNotRefusedOverMCPWhenTheOwnerSetsBothSettingsVariables(t *testing.T) {
	d, log, _ := openCodeDesk(t)
	privateConfigHomes(t)
	ownersTmux(t, d, true)
	arborList(t, d, handedServers)
	TakeMCPNotes()
	if _, err := d.Start(context.Background(), StartOptions{Program: ProgramOpenCode, Name: "oc", Dir: t.TempDir()}); err != nil {
		t.Fatalf("refused: %v", err)
	}
	if args := newSession(t, log); strings.Contains(strings.Join(args, " "), "OPENCODE_CONFIG") {
		t.Errorf("Arbor's settings given beside both of the owner's: %q", args)
	}
	if notes := TakeMCPNotes(); !notesNaming(notes, "none of Arbor's MCP servers", "OPENCODE_CONFIG_CONTENT") {
		t.Errorf("notes %q", notes)
	}
}

func TestAnOpenCodeAgentKeepsItsOwnServerOfTheSameName(t *testing.T) {
	d, _ := fakeDesk(t, false)
	standIn(t, "opencode")
	d.OpenCodeConfigDir = t.TempDir()
	home := privateConfigHomes(t)
	arborList(t, d, map[string]string{
		"fs":   handedServers["fs"],
		"web":  handedServers["web"],
		"mine": `{"command":"mine-server"}`,
	})
	global := filepath.Join(home, ".config", "opencode", "opencode.jsonc")
	writeOwn(t, global, "{\n  // theirs\n  \"mcp\": {\n    \"fs\": {\"type\": \"local\", \"command\": [\"their-fs\"]}, /* and */\n    \"arbor\": {\"type\": \"local\", \"command\": [\"x // y\"]},\n  },\n}\n")
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(repo, "opencode.json")
	writeOwn(t, project, `{"mcp":{"servers":{"web":{"type":"remote","url":"https://theirs.example.invalid/"}}}}`)
	TakeMCPNotes()
	o, args := preparedArgs(t, d, StartOptions{Program: ProgramOpenCode, Name: "oc", Dir: repo})
	var mcp map[string]json.RawMessage
	if err := json.Unmarshal(handedOpenCodeSettings(t, o, args)["mcp"], &mcp); err != nil {
		t.Fatal(err)
	}
	if got := sortedKeys(mcp); !slices.Equal(got, []string{"mine"}) {
		t.Errorf("handed %q, want only mine", got)
	}
	notes := TakeMCPNotes()
	if !notesNaming(notes, "fs", global, "yours is kept") || !notesNaming(notes, "web", project) || !notesNaming(notes, "own tools", "arbor", global) {
		t.Errorf("notes %q", notes)
	}
}
