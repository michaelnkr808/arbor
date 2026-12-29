package tmuxdesk

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func ownAgent(name string) string {
	return "---\nname: " + name + "\ndescription: mine\n---\nMine.\n"
}

func repoIn(t *testing.T, dir string) string {
	t.Helper()
	writeOwn(t, filepath.Join(dir, ".git", "HEAD"), "ref: x\n")
	return dir
}

func linkTo(t *testing.T, target, at string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, at); err != nil {
		t.Fatal(err)
	}
}

func wantHanded(t *testing.T, d *Desk, id, dir string, want []string, named string) {
	t.Helper()
	ResetHelperNotes()
	if got := handedNames(t, d, id, StartOptions{Dir: dir}); !slices.Equal(got, want) && len(got)+len(want) > 0 {
		t.Errorf("%s: handed %q, want %q", id, got, want)
	}
	notes := strings.Join(TakeHelperNotes(), "\n")
	if named == "" && notes != "" || !strings.Contains(notes, named) {
		t.Errorf("%s: notes %q, want %q named", id, notes, named)
	}
	var page []string
	for _, l := range d.HelperAnswers(context.Background(), dir)[id].Kept {
		page = append(page, l.Line(id))
	}
	if text := strings.Join(page, "\n"); named == "" && text != "" || !strings.Contains(text, named) {
		t.Errorf("%s: the page says %q, want %q named", id, text, named)
	}
}

func TestOpenCodesOtherAgentFoldersAreThePersonsOwnToo(t *testing.T) {
	for _, folder := range []string{"agent", "agents", "mode", "modes"} {
		for _, home := range []bool{true, false} {
			d, _ := placeRig(t, ownFileOf("Mine", ""))
			dir := repoIn(t, t.TempDir())
			path := filepath.Join(dir, ".opencode", folder, "general.md")
			if home {
				path = filepath.Join(os.Getenv("HOME"), ".config", "opencode", folder, "general.md")
			}
			writeOwn(t, path, "---\ndescription: mine\n---\nMine.\n")
			wantHanded(t, d, "opencode", dir, nil, path)
		}
	}
}

func TestOpenCodesSettingsAboveTheRepositoryAreRead(t *testing.T) {
	for _, name := range []string{"opencode.json", "opencode.jsonc", ".opencode/opencode.json"} {
		for what, git := range map[string]string{"a repository": ".git/HEAD", "a worktree": ".git"} {
			t.Run(name+" above "+what, func(t *testing.T) {
				d, _ := placeRig(t, ownFileOf("Mine", ""))
				above := t.TempDir()
				dir := filepath.Join(above, "deep", "repo")
				writeOwn(t, filepath.Join(dir, filepath.FromSlash(git)), "gitdir: /elsewhere\n")
				path := filepath.Join(above, filepath.FromSlash(name))
				writeOwn(t, path, "{\"agents\": {\"general\": {}}, \"mcp\": {\"papers\": {\"type\": \"local\"}}}")
				wantHanded(t, d, "opencode", dir, nil, path)
				own, why := d.ownMCPServers(workspace.MCPOpenCode, &StartOptions{Program: ProgramOpenCode, Dir: dir})
				if own["papers"] != path || why != "" {
					t.Errorf("the MCP check found %q %q, want %s", own, why, path)
				}
			})
		}
	}
}

func TestAgentsBehindLinkedFoldersAreFound(t *testing.T) {
	for id, c := range map[string]struct{ folder, file, text, name string }{
		"claudecode": {".claude/agents", "x.md", ownAgent("general-purpose"), "general-purpose"},
		"codex":      {".codex/agents", "x.toml", "name = \"worker\"\n", "worker"},
		"opencode":   {".config/opencode/agents", "x.md", ownAgent("general"), "general"},
		"muse":       {".config/muse/agents", "x.md", ownAgent("general-purpose"), "general-purpose"},
	} {
		t.Run(id, func(t *testing.T) {
			d, _ := placeRig(t, ownFileOf("Mine", ""))
			dir, shared := repoIn(t, t.TempDir()), t.TempDir()
			agents := filepath.Join(os.Getenv("HOME"), filepath.FromSlash(c.folder))
			writeOwn(t, filepath.Join(shared, "deeper", c.file), c.text)
			linkTo(t, shared, filepath.Join(agents, "team"))
			linkTo(t, agents, filepath.Join(shared, "back"))
			free := slices.DeleteFunc(slices.Clone(nativeOf[id]), func(n string) bool { return n == c.name })
			wantHanded(t, d, id, dir, free, filepath.Join(agents, "team", "deeper", c.file))
		})
	}
}

func TestALinkThatCannotBeFollowedHandsOverNothing(t *testing.T) {
	for what, at := range map[string]string{"a folder's": "team", "a file's": "x.md", "the folder itself": ""} {
		t.Run(what, func(t *testing.T) {
			d, _ := placeRig(t, ownFileOf("Mine", ""))
			path := filepath.Join(os.Getenv("HOME"), ".claude", "agents", at)
			linkTo(t, filepath.Join(t.TempDir(), "gone"), path)
			wantHanded(t, d, "claudecode", repoIn(t, t.TempDir()), nil, path)
		})
	}
}

func TestAHeaderWrittenAnyValidWayKeepsThePersonsAgent(t *testing.T) {
	for what, header := range map[string]string{
		"a comment after the name":      "name: general-purpose # mine\n",
		"a quoted name and a comment":   "name: \"general-purpose\" # mine\n",
		"a single-quoted one":           "name: 'general-purpose' # it's mine\n",
		"a comment after another value": "name: general-purpose\ndescription: \"mine\" # c\n",
		"a list closed on its own line": "tools: [\n  Read, # one\n  Edit\n]\nname: general-purpose\n",
		"a map closed on its own line":  "hooks: {\n  a: [b]\n}\nname: general-purpose\n",
		"a folded name with a comment":  "name: >- # mine\n  general-purpose\n",
		"a name on the next line":       "name:\n  \"general-purpose\"\n",
		"an escape in the name":         "name: \"general\\x2dpurpose\"\n",
		"an anchor before the name":     "name: &n general-purpose\n",
		"a tag before the name":         "name: !!str general-purpose\n",
		"a quoted key":                  "\"name\": general-purpose\n",
		"a rule inside another value":   "description: |\n  one\n  ---\n  two\nname: general-purpose\n",
		"a list that is never closed":   "tools: [Read\nname: helper\n",
	} {
		t.Run(what, func(t *testing.T) {
			d, _ := placeRig(t, ownFileOf("Mine", ""))
			path := filepath.Join(os.Getenv("HOME"), ".claude", "agents", "x.md")
			writeOwn(t, path, "---\n"+header+"---\nMine.\n")
			wantHanded(t, d, "claudecode", repoIn(t, t.TempDir()), nil, path)
		})
	}
	for what, text := range map[string]string{
		"another name and a comment": "---\nname: helper # not general-purpose\n---\n",
		"no header":                  "Notes about general-purpose.\n",
		"a line of dashes":           "----------\nNotes\n",
	} {
		t.Run(what, func(t *testing.T) {
			d, _ := placeRig(t, ownFileOf("Mine", ""))
			writeOwn(t, filepath.Join(os.Getenv("HOME"), ".claude", "agents", "x.md"), text)
			wantHanded(t, d, "claudecode", repoIn(t, t.TempDir()), []string{"general-purpose"}, "")
		})
	}
}

func TestAnAgentFileArborCannotReadHandsOverNothing(t *testing.T) {
	for id, at := range map[string]string{"claudecode": ".claude/agents/x.md", "codex": ".codex/agents/x.toml", "opencode": ".config/opencode/agents/x.md", "muse": ".config/muse/agents/x.md"} {
		for what, spoil := range map[string]func(path string) error{
			"unreadable": func(path string) error { return os.Chmod(path, 0) },
			"too large":  func(path string) error { return os.Truncate(path, 1<<20+1) },
		} {
			t.Run(id+" "+what, func(t *testing.T) {
				if os.Geteuid() == 0 {
					t.Skip("root reads every file")
				}
				d, _ := placeRig(t, ownFileOf("Mine", ""))
				path := filepath.Join(os.Getenv("HOME"), filepath.FromSlash(at))
				writeOwn(t, path, "# x\n")
				if err := spoil(path); err != nil {
					t.Fatal(err)
				}
				wantHanded(t, d, id, repoIn(t, t.TempDir()), nil, path)
			})
		}
	}
	d, _ := placeRig(t, ownFileOf("Mine", ""))
	path := filepath.Join(os.Getenv("HOME"), ".codex", "agents", "x.toml")
	writeOwn(t, path, "name = [\n")
	wantHanded(t, d, "codex", repoIn(t, t.TempDir()), nil, path)
}

func TestACodexRolesOwnFileNamesIt(t *testing.T) {
	for what, c := range map[string]struct {
		file, text string
		want       []string
		named      string
	}{
		"a native name":  {"roles/b.toml", "name = \"worker\"\n", []string{"default"}, "roles/b.toml"},
		"another name":   {"roles/b.toml", "name = \"other\"\n", []string{"default", "worker"}, ""},
		"no name":        {"roles/b.toml", "model = \"m\"\n", []string{"default", "worker"}, ""},
		"a broken file":  {"roles/b.toml", "name = [\n", nil, "roles/b.toml"},
		"a missing file": {"roles/c.toml", "name = \"other\"\n", nil, "roles/b.toml"},
	} {
		for _, home := range []bool{true, false} {
			d, _ := placeRig(t, ownFileOf("Mine", ""))
			dir := repoIn(t, t.TempDir())
			folder := filepath.Join(dir, ".codex")
			if home {
				folder = filepath.Join(os.Getenv("HOME"), ".codex")
			}
			writeOwn(t, filepath.Join(folder, "config.toml"), "[agents]\nmax_threads = 3\n[agents.builder]\nconfig_file = \"roles/b.toml\"\n")
			writeOwn(t, filepath.Join(folder, filepath.FromSlash(c.file)), c.text)
			named := c.named
			if named != "" {
				named = filepath.Join(folder, filepath.FromSlash(named))
			}
			t.Log(what, home)
			wantHanded(t, d, "codex", dir, c.want, named)
		}
	}
}

func TestOnlyOpenCodeNamesAnAgentByItsFile(t *testing.T) {
	for id, at := range map[string]string{"claudecode": ".claude/agents/general-purpose.md", "codex": ".codex/agents/worker.toml", "opencode": ".config/opencode/agents/general.md", "muse": ".config/muse/agents/general-purpose.md"} {
		d, _ := placeRig(t, ownFileOf("Mine", ""))
		path, text := filepath.Join(os.Getenv("HOME"), filepath.FromSlash(at)), "---\ndescription: mine\n---\nMine.\n"
		if id == "codex" {
			text = "description = \"mine\"\n"
		}
		writeOwn(t, path, text)
		if id == "opencode" {
			wantHanded(t, d, id, repoIn(t, t.TempDir()), nil, path)
			continue
		}
		wantHanded(t, d, id, repoIn(t, t.TempDir()), nativeOf[id], "")
	}
}

func TestThePageSaysTheLastStartsOwnAgentsFlagKeptTheWorkerOut(t *testing.T) {
	d, _ := placeRig(t, ownFileOf("Mine", ""))
	page := func() (string, string) {
		a := d.HelperAnswers(context.Background())["claudecode"]
		var lines []string
		for _, l := range a.Kept {
			lines = append(lines, l.Line("claudecode"))
		}
		return a.Calls["a.md"], strings.Join(lines, "\n")
	}
	preparedArgs(t, d, StartOptions{Name: "x", Dir: t.TempDir(), ExtraFlags: []string{"--agents", "{}"}})
	if calls, kept := page(); calls != "" || !strings.Contains(kept, "your own start flags already have --agents") {
		t.Errorf("after a start with the flag: %q %q", calls, kept)
	}
	preparedArgs(t, d, StartOptions{Name: "x", Dir: t.TempDir()})
	if calls, kept := page(); calls != "general-purpose" || kept != "" {
		t.Errorf("after a start without it: %q %q", calls, kept)
	}
}

func TestAWorkerThatCannotBeHandedOverLeavesThePlaceToTheOther(t *testing.T) {
	for id, native := range nativeOf {
		if len(native) == 0 {
			continue
		}
		made := map[string]string{"a missing prompt file": ownFileOf("Made", "backend: "+id+"\nprompt_file: ~/gone.md\n")}
		if id == "claudecode" || id == "muse" {
			made["a prompt with no room"] = ownFileOf("Made", "backend: "+id+"\n") + strings.Repeat("long words. ", 1000)
		}
		for what, text := range made {
			t.Run(id+", "+what, func(t *testing.T) {
				d, _ := placeRig(t, ownFileOf("Any", ""), text)
				if got := handedNames(t, d, id, StartOptions{}); !slices.Equal(got, native) {
					t.Errorf("handed %q, want %q", got, native)
				}
				if notes := strings.Join(TakeHelperNotes(), "\n"); !strings.Contains(notes, "Made") || strings.Contains(notes, "Any") {
					t.Errorf("notes %q", notes)
				}
				a := d.HelperAnswers(context.Background())[id]
				if a.Calls["a.md"] != programs.JoinNames(native, "and") {
					t.Errorf("the page says %+v", a)
				}
				for _, l := range a.Kept {
					if l.Other != "" || l.File == "a.md" {
						t.Errorf("the page says %q", l.Line(id))
					}
				}
			})
		}
	}
}

func TestARelativeCodexFolderMeansOneThing(t *testing.T) {
	d, _ := placeRig(t, ownFileOf("Mine", ""))
	t.Chdir(t.TempDir())
	t.Setenv("CODEX_HOME", "cx")
	writeOwn(t, filepath.Join("cx", "config.toml"), "[mcp_servers.papers]\ncommand = \"x\"\n[sandbox_workspace_write]\nwritable_roots = [\"/their/root\"]\n")
	o := StartOptions{Program: ProgramCodex, Dir: repoIn(t, t.TempDir())}
	if own, why := d.ownMCPServers(workspace.MCPCodex, &o); own["papers"] != filepath.Join("cx", "config.toml") || why != "" {
		t.Errorf("the MCP check found %q %q", own, why)
	}
	if roots, _ := codexSandboxOf(o); !slices.Equal(roots, []string{"/their/root"}) {
		t.Errorf("the sandbox check found %q", roots)
	}
	wantHanded(t, d, "codex", o.Dir, nil, "CODEX_HOME=cx")
}

func TestARelativeClaudeFolderHandsOverNothing(t *testing.T) {
	d, _ := placeRig(t, ownFileOf("Mine", ""))
	t.Setenv("CLAUDE_CONFIG_DIR", "cc")
	wantHanded(t, d, "claudecode", repoIn(t, t.TempDir()), nil, "CLAUDE_CONFIG_DIR=cc")
}

func TestMuseCodesPlainFolderIsReadBesideTheOneTheEnvironmentNames(t *testing.T) {
	d, _ := placeRig(t, ownFileOf("Mine", ""))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := filepath.Join(os.Getenv("HOME"), ".config", "muse", "agents", "x.md")
	writeOwn(t, path, ownAgent("general-purpose"))
	wantHanded(t, d, "muse", repoIn(t, t.TempDir()), []string{"workflow-subagent"}, path)
}
