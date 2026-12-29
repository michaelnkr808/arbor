package tmuxdesk

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func init() {
	systemRoot = filepath.Join(os.TempDir(), "arbor-tests-have-no-system-folder")
	_ = os.Unsetenv("XDG_DATA_HOME")
}

func systemRig(t *testing.T) (*Desk, string) {
	t.Helper()
	d, _ := placeRig(t, ownFileOf("Mine", ""))
	was := systemRoot
	systemRoot = t.TempDir()
	t.Cleanup(func() { systemRoot = was })
	return d, repoIn(t, t.TempDir())
}

func inSystem(id string, more ...string) string {
	folder := programs.ByID(id).SettingsFiles().System.On(runtime.GOOS)
	return filepath.Join(append([]string{systemRoot, folder}, more...)...)
}

func mcpFinds(t *testing.T, d *Desk, id, dir, path string) {
	t.Helper()
	k := programs.ByID(id)
	program := map[string]string{"codex": workspace.MCPCodex, "opencode": workspace.MCPOpenCode}[id]
	own, why := d.ownMCPServers(program, &StartOptions{Program: k.Program, Dir: dir})
	if own["papers"] != path || why != "" {
		t.Errorf("%s: the MCP check found %q %q, want %s", id, own, why, path)
	}
}

func TestAClaudeWorktreeWithoutAgentsUsesTheMainCheckouts(t *testing.T) {
	d, _ := systemRig(t)
	main, tree, _ := gitRepoWithWorktree(t, "")
	path := filepath.Join(main, ".claude", "agents", "x.md")
	writeOwn(t, path, ownAgent("general-purpose"))
	deep := filepath.Join(tree, "deep")
	writeOwn(t, filepath.Join(deep, "a.txt"), "a")
	for _, dir := range []string{tree, deep} {
		wantHanded(t, d, "claudecode", dir, nil, path)
	}
	writeOwn(t, filepath.Join(tree, ".claude", "agents", "other.md"), ownAgent("other"))
	wantHanded(t, d, "claudecode", tree, []string{"general-purpose"}, "")
}

func TestAClaudeWorktreeWhoseMainCheckoutIsGoneHandsOverNothing(t *testing.T) {
	d, dir := systemRig(t)
	if err := os.RemoveAll(filepath.Join(dir, ".git")); err != nil {
		t.Fatal(err)
	}
	writeOwn(t, filepath.Join(dir, ".git"), "gitdir: /nowhere/.git/worktrees/tree\n")
	wantHanded(t, d, "claudecode", dir, nil, filepath.Join(dir, ".git"))
	writeOwn(t, filepath.Join(dir, ".git"), "gitdir: /nowhere/.git/modules/part\n")
	wantHanded(t, d, "claudecode", dir, []string{"general-purpose"}, "")
}

func TestAFolderClaudeCodeRemembersAsAddedIsLookedIn(t *testing.T) {
	d, _ := systemRig(t)
	main, tree, _ := gitRepoWithWorktree(t, "")
	for at, dir := range map[string]string{main: main, tree: tree} {
		added := t.TempDir()
		path := filepath.Join(added, ".claude", "agents", "x.md")
		writeOwn(t, path, ownAgent("general-purpose"))
		settings := filepath.Join(main, ".claude", "settings.local.json")
		writeOwn(t, settings, "{\"permissions\": {\"additionalDirectories\": [\""+added+"\"]}}")
		t.Log(at)
		wantHanded(t, d, "claudecode", dir, nil, path)
		writeOwn(t, settings, "{")
		wantHanded(t, d, "claudecode", dir, nil, settings)
	}
}

func TestATildeInAStartFlagIsNotTheHomeFolder(t *testing.T) {
	d, dir := systemRig(t)
	writeOwn(t, filepath.Join(os.Getenv("HOME"), "cc", "agents", "x.md"), ownAgent("general-purpose"))
	o := StartOptions{Name: "x", Dir: dir, ExtraFlags: []string{"CLAUDE_CONFIG_DIR=~/cc"}}
	if got := handedNames(t, d, "claudecode", o); len(got) != 0 {
		t.Errorf("handed %q", got)
	}
	if notes := strings.Join(TakeHelperNotes(), "\n"); !strings.Contains(notes, "CLAUDE_CONFIG_DIR=~/cc") {
		t.Errorf("notes %q", notes)
	}
}

func TestTheFolderOpenCodeIsGivenIsLookedInInsteadOfItsUsualOne(t *testing.T) {
	d, dir := systemRig(t)
	usual := filepath.Join(os.Getenv("HOME"), ".config", "opencode")
	writeOwn(t, filepath.Join(usual, "agents", "general.md"), ownAgent("general"))
	writeOwn(t, filepath.Join(usual, "opencode.json"), "{\"mcp\": {\"papers\": {}}}")
	given := t.TempDir()
	t.Setenv("OPENCODE_CONFIG_DIR", given)
	tmuxEnvironment(t, d, "OPENCODE_CONFIG_DIR", given)
	wantHanded(t, d, "opencode", dir, []string{"general"}, "")
	mcpFinds(t, d, "opencode", dir, "")

	path := filepath.Join(given, "agent", "general.md")
	writeOwn(t, path, "Mine.\n")
	wantHanded(t, d, "opencode", dir, nil, path)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(given, "opencode.json")
	writeOwn(t, settings, "{\"agent\": {\"general\": {}}, \"mcp\": {\"papers\": {}}}")
	wantHanded(t, d, "opencode", dir, nil, settings)
	mcpFinds(t, d, "opencode", dir, settings)
}

func tmuxEnvironment(t *testing.T, d *Desk, name, value string) {
	t.Helper()
	wrap := filepath.Join(t.TempDir(), "tmux")
	script := "#!/bin/sh\ncase \" $* \" in *\" show-environment \"*)\n" +
		"  for a in \"$@\"; do last=\"$a\"; done\n" +
		"  if [ \"$last\" = '" + name + "' ]; then echo '" + name + "=" + value + "'; exit 0; fi\n" +
		"  echo \"unknown variable: $last\" >&2; exit 1 ;;\nesac\nexec '" + d.TmuxBin + "' \"$@\"\n"
	if err := os.WriteFile(wrap, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	was := d.TmuxBin
	d.TmuxBin = wrap
	t.Cleanup(func() { d.TmuxBin = was })
}

func TestARelativeOpenCodeSettingIsReadFromTheStartFolder(t *testing.T) {
	const theirs = "{\"agent\": {\"general\": {}}, \"mcp\": {\"papers\": {}}}"
	for name, file := range map[string]string{"OPENCODE_CONFIG": "", "OPENCODE_CONFIG_DIR": "opencode.json"} {
		for _, value := range []string{"conf/mine", "~/mine"} {
			d, dir := systemRig(t)
			tmuxEnvironment(t, d, name, value)
			path := filepath.Join(dir, value, file)
			start := func(want []string, named string) {
				t.Helper()
				ResetHelperNotes()
				got := handedNames(t, d, "opencode", StartOptions{Dir: dir})
				if notes := strings.Join(TakeHelperNotes(), "\n"); !slices.Equal(got, want) && len(got)+len(want) > 0 || !strings.Contains(notes, named) || named == "" && notes != "" {
					t.Errorf("%s=%s: handed %q, notes %q", name, value, got, notes)
				}
			}
			writeOwn(t, filepath.Join(dir, "a.txt"), "a")
			start([]string{"general"}, "")
			mcpFinds(t, d, "opencode", dir, "")
			writeOwn(t, path, theirs)
			start(nil, path)
			mcpFinds(t, d, "opencode", dir, path)
			writeOwn(t, path, "{")
			start(nil, path)
			mcpFinds(t, d, "opencode", dir, "")
			var page []string
			for _, l := range d.HelperAnswers(context.Background(), dir)["opencode"].Kept {
				page = append(page, l.Line("opencode"))
			}
			if !strings.Contains(strings.Join(page, "\n"), name+"="+value) {
				t.Errorf("the page says %q", page)
			}
		}
	}
}

func TestAnotherProjectsOpenCodeFolderWithholdsNoServer(t *testing.T) {
	for _, text := range []string{"{\"mcp\": {\"papers\": {}}}", "{"} {
		d, dir := systemRig(t)
		writeOwn(t, filepath.Join(os.Getenv("HOME"), ".config", "opencode", "project", "abc123", "opencode.json"), text)
		mcpFinds(t, d, "opencode", dir, "")
	}
}

func TestOnlyABrokenFileOfThePersonsUsualSettingsWithholdsTheServers(t *testing.T) {
	usual := func(folder, name string) func(string) string {
		return func(string) string { return filepath.Join(os.Getenv("HOME"), folder, name) }
	}
	system := func(id, name string) func(string) string {
		return func(string) string { return inSystem(id, name) }
	}
	inProject := func(name string) func(string) string {
		return func(dir string) string { return filepath.Join(dir, name) }
	}
	for what, c := range map[string]struct {
		id       string
		at       func(dir string) string
		withheld bool
	}{
		"codex's own":              {"codex", usual(".codex", "config.toml"), true},
		"codex's project's":        {"codex", inProject(".codex/config.toml"), true},
		"codex's managed file":     {"codex", system("codex", "managed_config.toml"), true},
		"codex's system file":      {"codex", system("codex", "config.toml"), false},
		"opencode's own":           {"opencode", usual(".config/opencode", "opencode.json"), true},
		"opencode's project's":     {"opencode", inProject("opencode.json"), true},
		"opencode's system file":   {"opencode", system("opencode", "opencode.json"), false},
		"one above the repository": {"opencode", inProject("../opencode.json"), false},
	} {
		t.Run(what, func(t *testing.T) {
			d, _ := systemRig(t)
			dir := repoIn(t, filepath.Join(t.TempDir(), "repo"))
			path := c.at(dir)
			writeOwn(t, path, "{")
			k := programs.ByID(c.id)
			program := map[string]string{"codex": workspace.MCPCodex, "opencode": workspace.MCPOpenCode}[c.id]
			if _, why := d.ownMCPServers(program, &StartOptions{Program: k.Program, Dir: dir}); (why != "") != c.withheld || c.withheld && !strings.Contains(why, path) {
				t.Errorf("the MCP check says %q", why)
			}
		})
	}
	d, dir := systemRig(t)
	given := t.TempDir()
	tmuxEnvironment(t, d, "OPENCODE_CONFIG_DIR", given)
	writeOwn(t, filepath.Join(given, "opencode.json"), "{")
	mcpFinds(t, d, "opencode", dir, "")
	if _, err := os.Stat("/usr/bin/plutil"); err != nil {
		return
	}
	for id, domain := range map[string]string{"codex": "com.openai.codex", "opencode": "ai.opencode.managed"} {
		d, dir := systemRig(t)
		writeOwn(t, filepath.Join(systemRoot, "Library", "Managed Preferences", domain+".plist"), "not one")
		mcpFinds(t, d, id, dir, "")
	}
}

func TestAnAgentForTheWholeComputerIsThePersonsOwn(t *testing.T) {
	for _, c := range []struct {
		id, file, text string
		want           []string
	}{
		{"codex", "agents/x.toml", "name = \"worker\"\n", []string{"default"}},
		{"codex", "config.toml", "[agents.worker]\ndescription = \"mine\"\n", []string{"default"}},
		{"codex", "managed_config.toml", "[agents.worker]\ndescription = \"mine\"\n", []string{"default"}},
		{"opencode", "agents/general.md", "Mine.\n", nil},
		{"opencode", "mode/general.md", "Mine.\n", nil},
		{"opencode", "opencode.json", "{\"agent\": {\"general\": {}}}", nil},
		{"opencode", "opencode.jsonc", "{\"mode\": {\"general\": {}}, // mine\n}", nil},
	} {
		t.Run(c.id+" "+c.file, func(t *testing.T) {
			d, dir := systemRig(t)
			path := inSystem(c.id, filepath.FromSlash(c.file))
			writeOwn(t, path, c.text)
			wantHanded(t, d, c.id, dir, c.want, path)
		})
	}
	for id, c := range map[string][2]string{"codex": {"config.toml", "[mcp_servers.papers]\ncommand = \"x\"\n"}, "opencode": {"opencode.json", "{\"mcp\": {\"papers\": {}}}"}} {
		d, dir := systemRig(t)
		path := inSystem(id, c[0])
		writeOwn(t, path, c[1])
		mcpFinds(t, d, id, dir, path)
	}
}

func TestASystemFileArborCannotReadHandsOverNothing(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every file")
	}
	for id, name := range map[string]string{"codex": "config.toml", "opencode": "opencode.json"} {
		d, dir := systemRig(t)
		path := inSystem(id, name)
		writeOwn(t, path, "x")
		if err := os.Chmod(path, 0); err != nil {
			t.Fatal(err)
		}
		wantHanded(t, d, id, dir, nil, path)
	}
}

func TestSettingsAnOrganizationPushesToAMacAreRead(t *testing.T) {
	if _, err := os.Stat("/usr/bin/plutil"); err != nil {
		t.Skip("plutil is a macOS program")
	}
	plist := func(inner string) string {
		return "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<!DOCTYPE plist PUBLIC \"-//Apple//DTD PLIST 1.0//EN\" \"http://www.apple.com/DTDs/PropertyList-1.0.dtd\">\n<plist version=\"1.0\"><dict>" + inner + "</dict></plist>\n"
	}
	encoded := base64.StdEncoding.EncodeToString([]byte("[agents.worker]\ndescription = \"mine\"\n"))
	for id, c := range map[string]struct {
		file, own string
		want      []string
	}{
		"codex":    {"com.openai.codex.plist", "<key>config_toml_base64</key><string>" + encoded + "</string>", []string{"default"}},
		"opencode": {"ai.opencode.managed.plist", "<key>agent</key><dict><key>general</key><dict/></dict>", nil},
	} {
		d, dir := systemRig(t)
		path := filepath.Join(systemRoot, "Library", "Managed Preferences", c.file)
		writeOwn(t, path, plist("<key>other</key><string>x</string>"))
		wantHanded(t, d, id, dir, nativeOf[id], "")
		writeOwn(t, path, plist(c.own))
		wantHanded(t, d, id, dir, c.want, path)
		writeOwn(t, path, "not one")
		wantHanded(t, d, id, dir, nil, path)
	}
}

func TestSettingsCodexKeepsFromAnOrganizationAreRead(t *testing.T) {
	for _, name := range []string{"cloud-config-bundle-cache.json", "managed-config-team.json"} {
		d, dir := systemRig(t)
		path := filepath.Join(os.Getenv("HOME"), ".codex", name)
		bundle := func(contents string) string {
			return "{\"signed_payload\": {\"bundle\": {\"config_toml\": {\"enterprise_managed\": [{\"id\": \"a\", \"contents\": \"\"}, {\"id\": \"b\", \"contents\": \"" + contents + "\"}]}}}}"
		}
		writeOwn(t, path, bundle("model = 'm'"))
		wantHanded(t, d, "codex", dir, nativeOf["codex"], "")
		writeOwn(t, path, bundle("[agents.worker]\\ndescription = 'mine'"))
		wantHanded(t, d, "codex", dir, []string{"default"}, path)
		writeOwn(t, path, "{")
		wantHanded(t, d, "codex", dir, nil, path)
	}
}

func TestSettingsOpenCodeKeepsFromAnOrganizationAreRead(t *testing.T) {
	d, dir := systemRig(t)
	path := filepath.Join(os.Getenv("HOME"), ".local", "share", "opencode", "opencode.db")
	for name, want := range map[string][]string{"opencode_org_agent.db": nil, "opencode_org_other.db": {"general"}} {
		data, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		writeOwn(t, path, string(data))
		named := ""
		if want == nil {
			named = path
		}
		wantHanded(t, d, "opencode", dir, want, named)
	}
	writeOwn(t, path, "not a database")
	wantHanded(t, d, "opencode", dir, nil, path)
}

func TestAnOpenCodeFolderForOneProjectIsLookedIn(t *testing.T) {
	d, dir := systemRig(t)
	path := filepath.Join(os.Getenv("HOME"), ".config", "opencode", "project", "abc123", "agents", "general.md")
	writeOwn(t, path, "Mine.\n")
	wantHanded(t, d, "opencode", dir, nil, path)
}

func TestCodexsOwnProjectMarkersSayHowFarUpItLooks(t *testing.T) {
	above := t.TempDir()
	dir := repoIn(t, filepath.Join(above, "deep", "repo"))
	writeOwn(t, filepath.Join(above, "top.mark"), "")
	path := filepath.Join(above, ".codex", "agents", "x.toml")
	writeOwn(t, path, "name = \"worker\"\n")
	settings := filepath.Join(above, ".codex", "config.toml")
	writeOwn(t, settings, "[mcp_servers.papers]\ncommand = \"x\"\n")
	for markers, found := range map[string]bool{"": false, "[\".git\"]": false, "[]": false, "[\"none\"]": false, "[\"none\", \"top.mark\"]": true} {
		d, _ := systemRig(t)
		if markers != "" {
			writeOwn(t, filepath.Join(os.Getenv("HOME"), ".codex", "config.toml"), "project_root_markers = "+markers+"\n")
		}
		t.Log(markers)
		if found {
			wantHanded(t, d, "codex", dir, []string{"default"}, path)
			mcpFinds(t, d, "codex", dir, settings)
			continue
		}
		wantHanded(t, d, "codex", dir, nativeOf["codex"], "")
		mcpFinds(t, d, "codex", dir, "")
	}
}

func TestEveryProgramsSystemFolderIsKnownOnBothSystems(t *testing.T) {
	for id, want := range map[string][]string{
		"codex":    {"/etc/codex", "/etc/codex"},
		"opencode": {"/Library/Application Support/opencode", "/etc/opencode"},
	} {
		s := programs.ByID(id).SettingsFiles().System
		if got := []string{s.On("darwin"), s.On("linux")}; !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", id, got, want)
		}
	}
}
