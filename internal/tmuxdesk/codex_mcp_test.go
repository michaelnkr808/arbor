package tmuxdesk

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

const arborExe = "/opt/arbor/bin/arbor"

var handedServers = map[string]string{
	"fs":  `{"command":"npx","args":["-y","fs-server"],"env":{"TOKEN":"${FS_TOKEN}"}}`,
	"web": `{"type":"http","url":"https://mcp.example.invalid/mcp","headers":{"Authorization":"Bearer ${WEB_TOKEN}"}}`,
	"old": `{"type":"sse","url":"https://sse.example.invalid/"}`,
}

func arborList(t *testing.T, d *Desk, servers map[string]string) (string, string) {
	t.Helper()
	home := t.TempDir()
	ws := workspace.Open(home)
	if err := ws.ChangeMCP(func(doc *workspace.MCPDoc) error {
		for name, def := range servers {
			if err := doc.Put(name, workspace.MCPEntry{All: true, Server: json.RawMessage(def)}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	path, _, err := ws.MCPConfigFileFor("")
	if err != nil || path == "" {
		t.Fatalf("no file: %q %v", path, err)
	}
	withMCP(t, func(string, string) string { return path })
	MCPConfigDir = ws.MCPDir()
	d.ReportExe, d.ReportHome = arborExe, home
	return home, MCPPrintOfPath(path)
}

func standIn(t *testing.T, name string) string {
	t.Helper()
	bin := t.TempDir()
	stand := filepath.Join(bin, name)
	if err := os.WriteFile(stand, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
	return stand
}

func preparedArgs(t *testing.T, d *Desk, o StartOptions) (StartOptions, []string) {
	t.Helper()
	name, err := checkStartOptions(&o)
	if err != nil {
		t.Fatal(err)
	}
	program, _, err := d.programWritten(&o)
	if err != nil {
		t.Fatal(err)
	}
	return o, startArgs(name, program, o)
}

func pairsAfter(args []string, flag, prefix string) []string {
	var out []string
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag && strings.HasPrefix(args[i+1], prefix) {
			out = append(out, args[i+1])
		}
	}
	return out
}

func recordOf(o StartOptions, args []string) string {
	a := mcpOptionArgs("%7", o, args)
	if slices.Contains(a, "-u") {
		return ""
	}
	return a[len(a)-1]
}

func TestACodexAgentIsHandedArborsServersAndRecordsTheList(t *testing.T) {
	d, _ := fakeDesk(t, false)
	standIn(t, "codex")
	privateConfigHomes(t)
	home, print := arborList(t, d, handedServers)
	launch := fmt.Sprintf(`args = ["mcp", "run", "--home", %q, %q, "fs"]`, home, print)
	want := []string{
		`mcp_servers.fs={command = "` + arborExe + `",` + launch + `,env_vars = ["FS_TOKEN"]}`,
		`mcp_servers.web={url = "https://mcp.example.invalid/mcp",bearer_token_env_var = "WEB_TOKEN"}`,
		fmt.Sprintf(`mcp_servers.arbor={command = "%s",args = ["--config-dir", %q, "mcp", "serve"],env_vars = ["TMUX", "TMUX_PANE", "ARBOR_MAIL_DIR", "ARBOR_AGENT"]}`, arborExe, home),
	}
	dir := t.TempDir()
	starts := map[string]StartOptions{
		"fresh":  {Program: ProgramCodex, Name: "cx", Dir: dir, Model: "gpt-5", Effort: "high"},
		"resume": {Program: ProgramCodex, Name: "cx", Dir: dir, Resume: "thread-1"},
		"fork":   {Program: ProgramCodex, Name: "cx", Dir: dir, Fork: &ForkOptions{From: "thread-1", Instruction: "carry on"}},
	}
	for what, o := range starts {
		o, args := preparedArgs(t, d, o)
		if got := pairsAfter(args, "-c", "mcp_servers."); !slices.Equal(got, want) {
			t.Errorf("%s: handed %q, want %q (all %q)", what, got, want, args)
		}
		if what == "fork" && args[len(args)-1] != "carry on" {
			t.Errorf("fork: the instruction is not last: %q", args)
		}
		if got := recordOf(o, args); got != "#{pane_id}:"+print+":" {
			t.Errorf("%s: record %q", what, got)
		}
	}
}

func TestACodexAgentWithNoServersRecordsNone(t *testing.T) {
	d, _ := fakeDesk(t, false)
	standIn(t, "codex")
	withMCP(t, func(string, string) string { return "" })
	o, args := preparedArgs(t, d, StartOptions{Program: ProgramCodex, Name: "cx", Dir: t.TempDir()})
	if got := pairsAfter(args, "-c", "mcp_servers."); len(got) > 0 {
		t.Errorf("handed %q", got)
	}
	if got := recordOf(o, args); got != "#{pane_id}:"+MCPNone+":" {
		t.Errorf("record %q", got)
	}
}

func TestACodexStartGoesToTmuxWithArborsServers(t *testing.T) {
	d, log := fakeDesk(t, false)
	standIn(t, "codex")
	privateConfigHomes(t)
	_, print := arborList(t, d, handedServers)
	if _, err := d.Start(context.Background(), StartOptions{Program: ProgramCodex, Name: "cx", Dir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	args := newSession(t, log)
	if got := pairsAfter(args, "-c", "mcp_servers."); len(got) != 3 || !strings.Contains(got[0], print) {
		t.Errorf("handed %q", got)
	}
}

func TestArborsOwnToolsAreLeftOutWhenSettingsTurnThemOffOrTheListHasTheName(t *testing.T) {
	d, _ := fakeDesk(t, false)
	standIn(t, "codex")
	privateConfigHomes(t)
	home, _ := arborList(t, d, map[string]string{"fs": handedServers["fs"]})
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"arbor_tools_off": true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, args := preparedArgs(t, d, StartOptions{Program: ProgramCodex, Name: "cx", Dir: t.TempDir()})
	if got := pairsAfter(args, "-c", "mcp_servers.arbor="); len(got) > 0 {
		t.Errorf("turned off, yet handed %q", got)
	}
	d2, _ := fakeDesk(t, false)
	arborList(t, d2, map[string]string{"arbor": `{"command":"mine"}`})
	_, args = preparedArgs(t, d2, StartOptions{Program: ProgramCodex, Name: "cx", Dir: t.TempDir()})
	got := pairsAfter(args, "-c", "mcp_servers.arbor=")
	if len(got) != 1 || !strings.Contains(got[0], "mcp\", \"run\"") {
		t.Errorf("the list's own arbor must be the one handed: %q", got)
	}
}

func privateConfigHomes(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	return home
}

func writeOwn(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func notesNaming(notes []string, words ...string) bool {
	for _, n := range notes {
		ok := true
		for _, w := range words {
			ok = ok && strings.Contains(n, w)
		}
		if ok {
			return true
		}
	}
	return false
}

func TestACodexAgentKeepsItsOwnServerOfTheSameName(t *testing.T) {
	d, _ := fakeDesk(t, false)
	standIn(t, "codex")
	home := privateConfigHomes(t)
	arborList(t, d, map[string]string{
		"fs":   handedServers["fs"],
		"web":  handedServers["web"],
		"mine": `{"command":"mine-server"}`,
	})
	user := filepath.Join(home, ".codex", "config.toml")
	writeOwn(t, user, "model = \"gpt-5\"\n[mcp_servers.fs]\ncommand = \"their-fs\"\n[mcp_servers.arbor]\ncommand = \"their-arbor\"\n")
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeOwn(t, filepath.Join(repo, ".codex", "config.toml"), "[mcp_servers.web]\nurl = \"https://theirs.example.invalid/\"\n")
	TakeMCPNotes()
	_, args := preparedArgs(t, d, StartOptions{Program: ProgramCodex, Name: "cx", Dir: repo})
	var names []string
	for _, p := range pairsAfter(args, "-c", "mcp_servers.") {
		name, _, _ := strings.Cut(strings.TrimPrefix(p, "mcp_servers."), "=")
		names = append(names, name)
	}
	if !slices.Equal(names, []string{"mine"}) {
		t.Errorf("handed %q, want only mine (all %q)", names, args)
	}
	notes := TakeMCPNotes()
	if !notesNaming(notes, "fs", user, "yours is kept") || !notesNaming(notes, "web", filepath.Join(repo, ".codex", "config.toml")) || !notesNaming(notes, "own tools", "arbor", user) {
		t.Errorf("notes %q", notes)
	}
}

func TestACodexAgentIsHandedNothingWhenItsOwnSettingsCantBeRead(t *testing.T) {
	d, _ := fakeDesk(t, false)
	standIn(t, "codex")
	home := privateConfigHomes(t)
	arborList(t, d, map[string]string{"fs": handedServers["fs"]})
	writeOwn(t, filepath.Join(home, ".codex", "config.toml"), "[mcp_servers.fs\n")
	TakeMCPNotes()
	_, args := preparedArgs(t, d, StartOptions{Program: ProgramCodex, Name: "cx", Dir: t.TempDir()})
	if got := pairsAfter(args, "-c", "mcp_servers."); len(got) > 0 {
		t.Errorf("handed %q", got)
	}
	if notes := TakeMCPNotes(); !notesNaming(notes, "fs", "can't read") {
		t.Errorf("notes %q", notes)
	}
}
