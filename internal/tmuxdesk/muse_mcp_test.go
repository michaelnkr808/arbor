package tmuxdesk

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func museServerWords(args []string) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, v := range pairsAfter(args, "-c", "mcpServers.") {
		name, def, _ := strings.Cut(strings.TrimPrefix(v, "mcpServers."), "=")
		var m map[string]any
		if json.Unmarshal([]byte(def), &m) == nil {
			out[name] = m
		}
	}
	return out
}

func TestAMuseAgentIsHandedArborsServersBeforeItsPrompt(t *testing.T) {
	d, _ := fakeDesk(t, false)
	stand := standIn(t, "muse")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	home, print := arborList(t, d, handedServers)
	o, args := preparedArgs(t, d, StartOptions{Program: "muse", Name: "mu", Dir: t.TempDir(), SkipPermissions: true, Args: []string{"You are Mx."}})
	handed := museServerWords(args)
	fs := handed["fs"]
	if fs["command"] != arborExe || strings.Join(anyStrings(fs["args"]), " ") != strings.Join([]string{"mcp", "run", "--home", home, print, "fs"}, " ") {
		t.Errorf("fs %v", fs)
	}
	if tools := handed["arbor"]; tools["command"] != arborExe || strings.Join(anyStrings(tools["args"]), " ") != "--config-dir "+home+" mcp serve" {
		t.Errorf("arbor %v", tools)
	}
	if _, ok := handed["web"]; ok {
		t.Errorf("web needs a variable tmux does not have, yet it was handed: %q", args)
	}
	at := slices.Index(args, stand)
	if at < 0 || args[at+1] != "-c" || !slices.Equal(args[len(args)-3:], []string{"--disable-approval", "--", "You are Mx."}) {
		t.Errorf("args %q", args)
	}
	if got := recordOf(o, args); got != "#{pane_id}:"+print+":" {
		t.Errorf("record %q", got)
	}
}

func TestAMuseAgentIsNotHandedAServerItsOwnListNames(t *testing.T) {
	d, _ := fakeDesk(t, false)
	standIn(t, "muse")
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("HOME", t.TempDir())
	arborList(t, d, map[string]string{
		"fs":   handedServers["fs"],
		"repo": `{"command":"repo-server"}`,
		"own":  `{"command":"own-server"}`,
	})
	if err := os.MkdirAll(filepath.Join(cfg, "muse"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg, "muse", "settings.json"), []byte(`{"mcpServers":{"own":{"command":"x"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	dir := filepath.Join(repo, "sub")
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".mcp.json"), []byte(`{"mcpServers":{"repo":{"command":"y"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, args := preparedArgs(t, d, StartOptions{Program: "muse", Name: "mu", Dir: dir})
	handed := museServerWords(args)
	if len(handed) != 2 || handed["fs"] == nil || handed["arbor"] == nil {
		t.Errorf("handed %v: %q", handed, args)
	}
}

func TestAResumedMuseAgentIsHandedArborsServersBeforeResume(t *testing.T) {
	d, _ := fakeDesk(t, false)
	stand := standIn(t, "muse")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	_, print := arborList(t, d, handedServers)
	id := "0b7c7d5e-1111-4222-8333-944455556666"
	o, args := preparedArgs(t, d, StartOptions{Program: "muse", Name: "mu", Dir: t.TempDir(), Resume: id})
	handed := museServerWords(args)
	if handed["fs"] == nil || handed["arbor"] == nil {
		t.Errorf("handed %v: %q", handed, args)
	}
	at, resume := slices.Index(args, stand), slices.Index(args, "resume")
	if at < 0 || args[at+1] != "-c" || resume < at || !slices.Equal(args[resume:], []string{"resume", id}) {
		t.Errorf("args %q", args)
	}
	if got := recordOf(o, args); got != "#{pane_id}:"+print+":" {
		t.Errorf("record %q", got)
	}
}

func anyStrings(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, x := range list {
		s, _ := x.(string)
		out = append(out, s)
	}
	return out
}
