package tmuxdesk

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const helpWithAgents = helpWithPlugins + "  --agents <json>  JSON object defining custom agents\n"

func ownFileOf(name, more string) string {
	return "---\nname: " + name + "\nkind: worker\nwhen: any task\nreplaces: own\n" + more + "---\n" + workerPromptText + "\n"
}

func placeRig(t *testing.T, workers ...string) (*Desk, string) {
	t.Helper()
	d, log := helpersRig(t, workers...)
	helpText(t, helpWithAgents, nil)
	return d, log
}

func namesHanded(t *testing.T, id string, o StartOptions, args []string) map[string]string {
	t.Helper()
	out := map[string]string{}
	agents := func(text string) {
		var all map[string]json.RawMessage
		if err := json.Unmarshal([]byte(text), &all); err != nil {
			t.Fatal(err)
		}
		for n, a := range all {
			out[n] = string(a)
		}
	}
	for i, a := range args {
		switch {
		case a == "--agents":
			agents(args[i+1])
		case a == "--plugin-dir":
			files, err := os.ReadDir(filepath.Join(args[i+1], "agents"))
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range files {
				out["arbor:"+strings.TrimSuffix(f.Name(), ".md")] = "plugin"
			}
		case strings.HasPrefix(a, "agents.") && strings.Contains(a, ".config_file="):
			name, v, _ := strings.Cut(strings.TrimPrefix(a, "agents."), ".config_file=")
			var path string
			if err := json.Unmarshal([]byte(v), &path); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			out[name] = string(data)
		}
	}
	if o.openCodeConfig != "" {
		data, err := os.ReadFile(o.openCodeConfig)
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Agents map[string]json.RawMessage `json:"agents"`
		}
		if err := json.Unmarshal(data, &doc); err != nil {
			t.Fatal(err)
		}
		for n, a := range doc.Agents {
			out[n] = string(a)
		}
	}
	return out
}

func handedNames(t *testing.T, d *Desk, id string, o StartOptions) []string {
	t.Helper()
	o.Program, o.Name = programs.ByID(id).Program, "x"
	if o.Dir == "" {
		o.Dir = t.TempDir()
	}
	o, args := preparedArgs(t, d, o)
	names := []string{}
	for n := range namesHanded(t, id, o, args) {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

var nativeOf = map[string][]string{
	"claudecode":  {"general-purpose"},
	"codex":       {"default", "worker"},
	"opencode":    {"general"},
	"muse":        {"general-purpose", "workflow-subagent"},
	"grok":        {},
	"antigravity": {},
}

func TestAReplacingWorkerIsHandedUnderEachProgramsOwnNames(t *testing.T) {
	beside := map[string]string{"claudecode": "arbor:lit-search", "codex": "arbor-lit-search", "opencode": "arbor-lit-search", "muse": "arbor-lit-search"}
	for _, id := range workspace.RoleBackends() {
		t.Run(id, func(t *testing.T) {
			native, listed := nativeOf[id]
			if !listed {
				t.Fatalf("no answer for %s", id)
			}
			d, _ := placeRig(t, ownFileOf("Mine", ""), litFile("Lit search"))
			want := slices.Clone(native)
			if beside[id] != "" {
				want = append(want, beside[id])
			}
			slices.Sort(want)
			if got := handedNames(t, d, id, StartOptions{}); !slices.Equal(got, want) {
				t.Errorf("%q, want %q", got, want)
			}
			if notes := TakeHelperNotes(); len(notes) != 0 {
				t.Errorf("notes %q", notes)
			}
			a := d.HelperAnswers(context.Background())[id]
			if want := programs.JoinNames(native, "and"); a.Calls["a.md"] != want || len(a.Kept) != 0 {
				t.Errorf("the page says %q %v, want %q", a.Calls["a.md"], a.Kept, want)
			}
		})
	}
}

func TestAReplacingWorkerCarriesItsPromptModelAndEffort(t *testing.T) {
	more := "model.claudecode: opus\neffort.claudecode: high\nmodel.codex: gpt-5\neffort.codex: low\nmodel.opencode: acme/m1\nmodel.muse: muse-large\neffort.muse: high\n"
	for id, parts := range map[string][]string{
		"claudecode": {"\"model\":\"opus\"", "\"effort\":\"high\"", "Find papers"},
		"codex":      {"model = \"gpt-5\"", "model_reasoning_effort = \"low\"", "Find papers", "fork_turns at \\\"none\\\""},
		"opencode":   {"\"providerID\":\"acme\"", "Find papers"},
		"muse":       {"\"model\":\"muse-large\"", "\"effort\":\"high\"", "Find papers"},
	} {
		d, _ := placeRig(t, ownFileOf("Mine", more))
		o, args := preparedArgs(t, d, StartOptions{Program: programs.ByID(id).Program, Name: "x", Dir: t.TempDir()})
		got := namesHanded(t, id, o, args)
		for _, n := range nativeOf[id] {
			for _, p := range append(parts, "any task") {
				if !strings.Contains(got[n], p) {
					t.Errorf("%s %s: no %q in\n%s", id, n, p, got[n])
				}
			}
		}
	}
}

func TestAPersonsOwnAgentUnderTheNameWins(t *testing.T) {
	md := func(name string) string { return "---\nname: " + name + "\ndescription: mine\n---\nMine.\n" }
	plain := "---\ndescription: mine\n---\nMine.\n"
	for what, c := range map[string]struct {
		id, at, text string
		home         bool
		want         []string
	}{
		"claude home":          {"claudecode", ".claude/agents/x.md", md("general-purpose"), true, nil},
		"claude home, deeper":  {"claudecode", ".claude/agents/team/x.md", md("general-purpose"), true, nil},
		"claude project":       {"claudecode", ".claude/agents/x.md", md("general-purpose"), false, nil},
		"claude organization":  {"claudecode", "managed/.claude/agents/x.md", md("general-purpose"), true, nil},
		"codex home file":      {"codex", ".codex/agents/x.toml", "name = \"worker\"\n", true, []string{"default"}},
		"codex project file":   {"codex", ".codex/agents/x.toml", "name = \"default\"\n", false, []string{"worker"}},
		"codex home table":     {"codex", ".codex/config.toml", "[agents.worker]\ndescription = \"mine\"\n", true, []string{"default"}},
		"codex project table":  {"codex", ".codex/config.toml", "[agents.default]\ndescription = \"mine\"\n", false, []string{"worker"}},
		"opencode home file":   {"opencode", ".config/opencode/agents/general.md", plain, true, nil},
		"opencode project":     {"opencode", ".opencode/agents/general.md", plain, false, nil},
		"opencode home key":    {"opencode", ".config/opencode/opencode.jsonc", "{\"agents\": {\"general\": {}}, // mine\n}", true, nil},
		"opencode older key":   {"opencode", "opencode.json", "{\"agent\": {\"general\": {}}}", false, nil},
		"muse home":            {"muse", ".config/muse/agents/x.md", md("general-purpose"), true, []string{"workflow-subagent"}},
		"muse project":         {"muse", ".agents/agents/x.md", md("workflow-subagent"), false, []string{"general-purpose"}},
		"claude other name":    {"claudecode", ".claude/agents/general-purpose.md", md("helper"), true, []string{"general-purpose"}},
		"codex other settings": {"codex", ".codex/config.toml", "model = \"m\"\n", true, []string{"default", "worker"}},
	} {
		t.Run(what, func(t *testing.T) {
			d, _ := placeRig(t, ownFileOf("Mine", ""))
			dir := t.TempDir()
			writeOwn(t, filepath.Join(dir, ".git", "HEAD"), "ref: x\n")
			root := dir
			if c.home {
				root = os.Getenv("HOME")
			}
			path := filepath.Join(root, filepath.FromSlash(c.at))
			writeOwn(t, path, c.text)
			if got := handedNames(t, d, c.id, StartOptions{Dir: dir}); !slices.Equal(got, c.want) && len(got)+len(c.want) > 0 {
				t.Errorf("%q, want %q", got, c.want)
			}
			kept := !slices.Equal(c.want, nativeOf[c.id])
			notes := strings.Join(TakeHelperNotes(), "\n")
			if strings.Contains(notes, path) != kept || (notes != "") != kept {
				t.Errorf("notes %q", notes)
			}
			a := d.HelperAnswers(context.Background(), dir)[c.id]
			if said := slices.ContainsFunc(a.Kept, func(l workspace.HelperLeft) bool { return l.Own == path }); said != kept {
				t.Errorf("the page says %+v", a.Kept)
			}
		})
	}
}

func TestSettingsArborCannotReadHandOverNothing(t *testing.T) {
	for id, at := range map[string]string{"codex": ".codex/config.toml", "opencode": ".config/opencode/opencode.json"} {
		d, _ := placeRig(t, ownFileOf("Mine", ""))
		writeOwn(t, filepath.Join(os.Getenv("HOME"), filepath.FromSlash(at)), "{ not = [settings")
		if got := handedNames(t, d, id, StartOptions{}); len(got) != 0 {
			t.Errorf("%s: %q", id, got)
		}
		if notes := strings.Join(TakeHelperNotes(), "\n"); !strings.Contains(notes, "can't read") || !strings.Contains(notes, "keeps its own") {
			t.Errorf("%s: %q", id, notes)
		}
	}
}

func TestClaudeCodeKeepsItsOwnWhenTheFlagCannotBeUsed(t *testing.T) {
	for what, c := range map[string]struct {
		set   func(*testing.T)
		flags []string
		more  string
		want  string
	}{
		"the person's own flag": {nil, []string{"--agents", "{\"mine\":{\"description\":\"x\",\"prompt\":\"y\"}}"}, "", "your own start flags already have --agents"},
		"the same, joined":      {nil, []string{"--agents={}"}, "", "your own start flags already have --agents"},
		"an older Claude Code":  {func(t *testing.T) { helpText(t, helpWithPlugins, nil) }, nil, "", "could not find --agents"},
		"turned off": {func(t *testing.T) {
			writeOwn(t, filepath.Join(filepath.Dir(workspace.ManagedMCPPaths[0]), "managed-settings.json"), "{\"disableSideloadFlags\": true}")
		}, nil, "", "turn --agents off"},
		"a prompt with no room": {nil, nil, strings.Repeat("long words. ", 1000), "does not fit"},
	} {
		t.Run(what, func(t *testing.T) {
			d, _ := placeRig(t, ownFileOf("Mine", "")+c.more)
			if c.set != nil {
				c.set(t)
			}
			_, args := preparedArgs(t, d, StartOptions{Name: "x", Dir: t.TempDir(), ExtraFlags: c.flags})
			if strings.Contains(strings.Join(args, " "), "Find papers") {
				t.Errorf("handed: %.300q", args)
			}
			if notes := TakeHelperNotes(); len(notes) != 1 || !strings.Contains(notes[0], c.want) || !strings.Contains(notes[0], "Claude Code keeps its own general-purpose") {
				t.Errorf("%q", notes)
			}
		})
	}
}

func TestTheOtherWorkersStillGoWhenTheReplacingOneCannot(t *testing.T) {
	d, _ := placeRig(t, ownFileOf("Mine", ""), litFile("Lit search"))
	helpText(t, helpWithPlugins, nil)
	if got := handedNames(t, d, "claudecode", StartOptions{}); !slices.Equal(got, []string{"arbor:lit-search"}) {
		t.Errorf("%q", got)
	}
	helpText(t, strings.ReplaceAll(helpWithAgents, "--plugin-dir", "--other"), nil)
	if got := handedNames(t, d, "claudecode", StartOptions{}); !slices.Equal(got, []string{"general-purpose"}) {
		t.Errorf("%q", got)
	}
}

func TestEqualClaimsHandOverNeitherAndSaySo(t *testing.T) {
	for _, id := range workspace.RoleBackends() {
		d, _ := placeRig(t, ownFileOf("One", ""), ownFileOf("Two", ""))
		if got := handedNames(t, d, id, StartOptions{}); len(got) != 0 {
			t.Errorf("%s: %q", id, got)
		}
		notes := strings.Join(TakeHelperNotes(), "\n")
		if said := strings.Contains(notes, "One") && strings.Contains(notes, "Two"); said != (len(nativeOf[id]) > 0) {
			t.Errorf("%s: %q", id, notes)
		}
	}
}

func TestTheWorkerMadeForAProgramTakesThePlaceThere(t *testing.T) {
	for id, native := range nativeOf {
		if len(native) == 0 {
			continue
		}
		made := strings.Replace(ownFileOf("Made for it", "backend: "+id+"\n"), "Find papers", "Made words", 1)
		d, _ := placeRig(t, ownFileOf("Any", ""), made)
		o, args := preparedArgs(t, d, StartOptions{Program: programs.ByID(id).Program, Name: "x", Dir: t.TempDir()})
		got := namesHanded(t, id, o, args)
		for _, n := range native {
			if !strings.Contains(got[n], "Made words") {
				t.Errorf("%s: %s is %q", id, n, got[n])
			}
		}
		if notes := TakeHelperNotes(); len(notes) != 0 {
			t.Errorf("%s: %q", id, notes)
		}
	}
}

func TestAWorkerThatIsOffChangesNoStart(t *testing.T) {
	for _, id := range workspace.RoleBackends() {
		d, _ := placeRig(t, strings.Replace(ownFileOf("Mine", ""), "replaces: own", "replaces: off", 1))
		o := StartOptions{Program: programs.ByID(id).Program, Name: "x", Dir: t.TempDir()}
		_, with := preparedArgs(t, d, o)
		HelpersFor = nil
		if _, without := preparedArgs(t, d, o); !slices.Equal(with, without) {
			t.Errorf("%s: %q, want %q", id, with, without)
		}
		if notes := TakeHelperNotes(); len(notes) != 0 {
			t.Errorf("%s: %q", id, notes)
		}
	}
}

func TestARestartDropsOnlyArborsOwnAgentsFlag(t *testing.T) {
	d, _ := placeRig(t, ownFileOf("Mine", ""))
	_, args := preparedArgs(t, d, StartOptions{Name: "x", Dir: t.TempDir()})
	arbors := args[slices.Index(args, "--agents")+1]
	mine := "{\"general-purpose\":{\"description\":\"mine\",\"prompt\":\"y\"}}"
	got := WithoutArborHelpers([]string{"--agents", arbors, "--ide", "--agents=" + arbors, "--agents", mine, "--agents=" + mine})
	if want := []string{"--ide", "--agents", mine, "--agents=" + mine}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

func TestARefusedAgentsFlagIsReadFromThePane(t *testing.T) {
	for screen, want := range map[string]string{
		"--agents is turned off by disableSideloadFlags":       "--agents",
		"--plugin-dir is turned\n off by disableSideloadFlags": "--plugin-dir",
		"--agents: bad JSON":                "",
		"disableSideloadFlags --mcp-config": "",
	} {
		if got := sideloadRefused(screen); got != want {
			t.Errorf("%q: %q, want %q", screen, got, want)
		}
	}
	d, _ := placeRig(t, ownFileOf("Mine", ""))
	o, _ := preparedArgs(t, d, StartOptions{Name: "x", Dir: t.TempDir()})
	if !o.helpersHeld().sideloaded() || o.helpersHeld().claude != "" {
		t.Errorf("%+v", o.helpersHeld())
	}
	if err := rememberRefused(HelpersDir); err != nil {
		t.Fatal(err)
	}
	if got := handedNames(t, d, "claudecode", StartOptions{}); len(got) != 0 {
		t.Errorf("handed after a refusal: %q", got)
	}
}

func TestAStartThatRefusesTheAgentsFlagIsFollowedByOneWithoutIt(t *testing.T) {
	d, tmux := refusingClaude(t, "unused", 1)
	helpText(t, helpWithAgents, nil)
	writeOwn(t, filepath.Join(filepath.Dir(HelpersDir), "roles", "a.md"), ownFileOf("Mine", ""))
	script := "#!/bin/sh\nfor a in \"$@\"; do\n  if [ \"$a\" = --agents ]; then sleep 1; echo '--agents is disabled by managed settings (disableSideloadFlags)' >&2; exit 1; fi\ndone\nexec sleep 60\n"
	if err := os.WriteFile(d.ClaudeBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Start(context.Background(), StartOptions{Name: "first", Dir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the refusal to be noticed", 15*time.Second, func() bool { return refusedLately(HelpersDir, time.Now()) })
	waitFor(t, "the notice", 10*time.Second, func() bool {
		return strings.Contains(strings.Join(TakeHelperNotes(), "\n"), "turned --agents off")
	})
	second, err := d.Start(context.Background(), StartOptions{Name: "second", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(1500 * time.Millisecond)
	if !slices.Contains(strings.Fields(tmux("list-sessions", "-F", "#{session_name}")), second) {
		t.Error("the second start did not stay up")
	}
	if notes := strings.Join(TakeHelperNotes(), "\n"); !strings.Contains(notes, "keeps its own general-purpose") {
		t.Errorf("notes %q", notes)
	}
}

func TestMuseCodeTakesTheNamesThatFitAndThePageSaysSo(t *testing.T) {
	long := strings.TrimSuffix(ownFileOf("Mine", ""), "\n") + " " + strings.Repeat("words ", 700) + "\n"
	d, _ := placeRig(t, long)
	if _, err := d.Start(context.Background(), StartOptions{Program: programs.ByID("muse").Program, Name: "x", Dir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if notes := TakeHelperNotes(); len(notes) != 1 || !strings.Contains(notes[0], "keeps its own workflow-subagent") || !strings.Contains(notes[0], "does not fit") {
		t.Errorf("%q", notes)
	}
	a := d.HelperAnswers(context.Background())["muse"]
	if a.Calls["a.md"] != "general-purpose" || len(a.Kept) != 1 || !slices.Equal(a.Kept[0].Native, []string{"workflow-subagent"}) {
		t.Errorf("%+v", a)
	}
}
