package tmuxdesk

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const workerPromptText = "Find papers; say it's \"why\" each matters.\nSecond line."

const helpWithPlugins = "Options:\n  --plugin-dir <path>  Load a plugin\n  --session-id <uuid>  Use a session ID\n"

func helpText(t *testing.T, text string, err error) {
	t.Helper()
	was := sessionIDHelp
	sessionIDHelp = func(context.Context, string) ([]byte, error) { return []byte(text), err }
	ResetSessionIDCheck()
	t.Cleanup(func() { sessionIDHelp = was; ResetSessionIDCheck() })
}

func helpersRig(t *testing.T, workers ...string) (*Desk, string) {
	t.Helper()
	d, log := fakeDesk(t, false)
	home := privateConfigHomes(t)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	bin := t.TempDir()
	for _, name := range []string{"claude", "codex", "opencode", "grok", "agy", "antigravity", "muse"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
	d.OpenCodeConfigDir = filepath.Join(home, "opencode-settings")
	withMCP(t, func(string, string) string { return "" })
	helpText(t, helpWithPlugins, nil)
	ws := workspace.Open(filepath.Join(home, "arbor"))
	for i, w := range workers {
		writeOwn(t, ws.RolePath(string(rune('a'+i))+".md"), w)
	}
	managed := workspace.ManagedMCPPaths
	workspace.ManagedMCPPaths = []string{filepath.Join(home, "managed", "managed-mcp.json")}
	HelpersFor = func(program string) ([]workspace.HelperWorker, []workspace.HelperLeft) {
		return ws.HelperWorkers(program, home)
	}
	HelpersDir = filepath.Join(home, "arbor", "helpers")
	prefsWas, watchWas := managedPreferences, helperWatch
	managedPreferences = func() []string { return nil }
	helperWatch = 0
	forgetLeft()
	ResetHelperNotes()
	t.Cleanup(func() {
		HelpersFor, HelpersDir, workspace.ManagedMCPPaths = nil, "", managed
		managedPreferences, helperWatch = prefsWas, watchWas
		forgetLeft()
		ResetHelperNotes()
	})
	return d, log
}

func forgetLeft() {
	lastLeft.Lock()
	defer lastLeft.Unlock()
	lastLeft.by = nil
}

func litFile(name string) string {
	return "---\nname: " + name + "\nkind: worker\nwhen: finding papers\n---\n" + workerPromptText + "\n"
}

func handedTo(t *testing.T, id string, o StartOptions, args []string) string {
	t.Helper()
	read := func(path string) string {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	for i, a := range args {
		switch programs.ByID(id).Launch().Helpers.Way {
		case programs.HelpersPlugin:
			if a == "--plugin-dir" {
				return read(filepath.Join(args[i+1], "agents", "lit-search.md"))
			}
		case programs.HelpersFiles:
			if v, ok := strings.CutPrefix(a, "agents.arbor-lit-search.config_file="); ok && args[i-1] == "-c" {
				var path string
				if err := json.Unmarshal([]byte(v), &path); err != nil {
					t.Fatal(err)
				}
				return read(path)
			}
		case programs.HelpersJSON:
			if a == "--agents" {
				return args[i+1]
			}
		case programs.HelpersSettings:
		}
	}
	if o.openCodeConfig != "" {
		return read(o.openCodeConfig)
	}
	return ""
}

func TestEveryProgramThatCanGetsTheWorkersAsItsOwnSubagents(t *testing.T) {
	want := map[string][]string{
		"claudecode":  {"name: \"lit-search\"\n", "description: \"finding papers\"\n", "---\n" + workerPromptText},
		"codex":       {"name = \"arbor-lit-search\"\n", "description = \"finding papers\"\n", "developer_instructions = \"Find papers; say it's \\\"why\\\" each matters.", "000ASecond line.\"\n"},
		"opencode":    {"\"agents\":{\"arbor-lit-search\":{", "\"mode\":\"subagent\"", "\"system\":\"Find papers;"},
		"muse":        {"{\"arbor-lit-search\":{", "\"description\":\"finding papers\"", "\"prompt\":\"Find papers;"},
		"grok":        nil,
		"antigravity": nil,
	}
	for _, id := range workspace.RoleBackends() {
		t.Run(id, func(t *testing.T) {
			d, _ := helpersRig(t, litFile("Lit search"))
			k, dir := programs.ByID(id), t.TempDir()
			parts, listed := want[id]
			resume := "00000000-0000-4000-8000-000000000001"
			if id == "opencode" {
				var err error
				if resume, err = NewOpenCodeSessionID(); err != nil {
					t.Fatal(err)
				}
			}
			if !listed {
				t.Fatalf("no answer for %s", id)
			}
			for what, o := range map[string]StartOptions{
				"new":    {Program: k.Program, Name: "x", Dir: dir},
				"resume": {Program: k.Program, Name: "x", Dir: dir, Resume: resume},
			} {
				o, args := preparedArgs(t, d, o)
				got := handedTo(t, id, o, args)
				if parts == nil && (got != "" || len(o.helpersHeld().workers) != 0) {
					t.Errorf("%s: handed %q", what, got)
				}
				for _, p := range parts {
					if !strings.Contains(got, p) {
						t.Errorf("%s: no %q in\n%s", what, p, got)
					}
				}
				if shown := strings.Contains(strings.Join(args, " "), "Find papers"); shown != (id == "muse") {
					t.Errorf("%s: the prompt in the start's words: %v", what, shown)
				}
			}
			if notes := TakeHelperNotes(); len(notes) != 0 {
				t.Errorf("notes %q", notes)
			}
		})
	}
}

func TestAStartWithNoWorkersIsAsBefore(t *testing.T) {
	for _, id := range workspace.RoleBackends() {
		d, _ := helpersRig(t)
		o := StartOptions{Program: programs.ByID(id).Program, Name: "x", Dir: t.TempDir()}
		_, with := preparedArgs(t, d, o)
		HelpersFor = nil
		if _, without := preparedArgs(t, d, o); !slices.Equal(with, without) {
			t.Errorf("%s: %q, want %q", id, with, without)
		}
		if _, err := os.Stat(HelpersDir); err == nil {
			t.Errorf("%s: a folder was made for no worker", id)
		}
	}
}

func TestEveryStartWithNoWorkerSavedSendsTmuxTheSameWords(t *testing.T) {
	for _, id := range workspace.RoleBackends() {
		t.Run(id, func(t *testing.T) {
			d, log := helpersRig(t)
			helperWatch = 10 * time.Second
			o := StartOptions{Program: programs.ByID(id).Program, Name: "x", Dir: t.TempDir()}
			sent := func() [][]string {
				_ = os.Remove(log)
				if _, err := d.Start(context.Background(), o); err != nil {
					t.Fatal(err)
				}
				return calls(t, log)
			}
			with := sent()
			HelpersFor = nil
			if without := sent(); !slices.EqualFunc(with, without, slices.Equal[[]string]) {
				t.Errorf("%q\nwant\n%q", with, without)
			}
			if notes := TakeHelperNotes(); len(notes) != 0 {
				t.Errorf("notes %q", notes)
			}
		})
	}
}

func TestAFailedStartDoesNotSayTheWorkersPrompt(t *testing.T) {
	d, _ := helpersRig(t, litFile("Lit search"))
	d.TmuxBin = filepath.Join(t.TempDir(), "gone")
	for _, id := range workspace.RoleBackends() {
		if _, err := d.Start(context.Background(), StartOptions{Program: programs.ByID(id).Program, Name: "x", Dir: t.TempDir()}); err == nil || strings.Contains(err.Error(), "Find papers") {
			t.Errorf("%s: %v", id, err)
		}
	}
}

func TestAWorkersModelAndEffortGoAlong(t *testing.T) {
	worker := "---\nname: Lit search\nkind: worker\nwhen: x\nmodel.claudecode: opus\neffort.claudecode: high\nmodel.codex: gpt-5\neffort.codex: low\nmodel.opencode: acme/m1\nmodel.muse: muse-large\neffort.muse: high\n---\nDo it.\n"
	for id, parts := range map[string][]string{
		"claudecode": {"model: \"opus\"\n", "effort: \"high\"\n"},
		"codex":      {"model = \"gpt-5\"\n", "model_reasoning_effort = \"low\"\n"},
		"opencode":   {"\"model\":{\"model\":\"m1\",\"providerID\":\"acme\"}"},
		"muse":       {"\"model\":\"muse-large\"", "\"effort\":\"high\""},
	} {
		d, _ := helpersRig(t, worker)
		o, args := preparedArgs(t, d, StartOptions{Program: programs.ByID(id).Program, Name: "x", Dir: t.TempDir()})
		got := handedTo(t, id, o, args)
		for _, p := range parts {
			if !strings.Contains(got, p) {
				t.Errorf("%s: no %q in\n%s", id, p, got)
			}
		}
	}
}

func TestClaudeCodeStartsWithoutThemAndSaysWhy(t *testing.T) {
	for what, c := range map[string]struct {
		set  func(home string)
		want string
	}{
		"an older one": {func(string) { helpText(t, "Options:\n  --session-id <uuid>  Use a session ID\n", nil) }, "a newer one has it"},
		"no help":      {func(string) { helpText(t, "", errors.New("exit status 1")) }, "a newer one has it"},
		"turned off by the organization": {func(string) {
			writeOwn(t, filepath.Join(filepath.Dir(workspace.ManagedMCPPaths[0]), "managed-settings.json"), "{\"disableSideloadFlags\": true}")
		}, "disableSideloadFlags"},
		"a plugin of that name": {func(home string) {
			writeOwn(t, filepath.Join(home, ".claude", "plugins", "installed_plugins.json"), "{\"plugins\":{\"arbor@mine\":[]}}")
		}, "of your own"},
	} {
		d, _ := helpersRig(t, litFile("Lit search"))
		c.set(os.Getenv("HOME"))
		for range 2 {
			if _, args := preparedArgs(t, d, StartOptions{Name: "x", Dir: t.TempDir()}); slices.Contains(args, "--plugin-dir") {
				t.Errorf("%s: %q", what, args)
			}
		}
		if notes := TakeHelperNotes(); len(notes) != 1 || !strings.Contains(notes[0], c.want) || !strings.Contains(notes[0], "Claude Code starts without your workers") {
			t.Errorf("%s: %q", what, notes)
		}
	}
}

func TestMuseCodeGetsTheWorkersThatFit(t *testing.T) {
	big := "---\nname: Big one\nkind: worker\nwhen: x\n---\n" + strings.Repeat("it's long. ", 900) + "\n"
	d, log := helpersRig(t, big, litFile("Lit search"))
	if _, err := d.Start(context.Background(), StartOptions{Program: programs.ByID("muse").Program, Name: "x", Dir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	args := newSession(t, log)
	at := slices.Index(args, "--agents")
	if at < 0 || !strings.Contains(args[at+1], "arbor-lit-search") || strings.Contains(args[at+1], "arbor-big-one") {
		t.Errorf("%q", args)
	}
	if notes := TakeHelperNotes(); len(notes) != 1 || !strings.Contains(notes[0], "Big one") || !strings.Contains(notes[0], "does not fit") {
		t.Errorf("%q", notes)
	}
}

func TestTheOthersTakeALongWorkerInAFile(t *testing.T) {
	big := "---\nname: Lit search\nkind: worker\nwhen: x\n---\n" + strings.Repeat("long words. ", 4000) + "\n"
	for _, id := range []string{"claudecode", "codex", "opencode"} {
		d, _ := helpersRig(t, big)
		o, args := preparedArgs(t, d, StartOptions{Program: programs.ByID(id).Program, Name: "x", Dir: t.TempDir()})
		if got := handedTo(t, id, o, args); len(got) < 40000 || len(strings.Join(args, " ")) > 2000 {
			t.Errorf("%s: %d bytes handed, %d on the line", id, len(got), len(strings.Join(args, " ")))
		}
	}
}

func TestTheSubagentFilesAreArborsOwnAndPrivate(t *testing.T) {
	d, _ := helpersRig(t, litFile("Lit search"))
	home := os.Getenv("HOME")
	for _, id := range workspace.RoleBackends() {
		preparedArgs(t, d, StartOptions{Program: programs.ByID(id).Program, Name: "x", Dir: t.TempDir()})
	}
	err := filepath.WalkDir(home, func(path string, e os.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		if !strings.HasPrefix(path, filepath.Join(home, "arbor")+"/") && !strings.HasPrefix(path, d.OpenCodeConfigDir+"/") {
			t.Errorf("written outside Arbor's folders: %s", path)
		}
		if info, err := e.Info(); strings.HasPrefix(path, HelpersDir) && (err != nil || info.Mode().Perm() != 0o600) {
			t.Errorf("%s: %v %v", path, info.Mode(), err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTheSubagentFilesAreReusedMendedAndSwept(t *testing.T) {
	d, _ := helpersRig(t, litFile("Lit search"))
	dirOf := func() string {
		_, args := preparedArgs(t, d, StartOptions{Name: "x", Dir: t.TempDir()})
		return args[slices.Index(args, "--plugin-dir")+1]
	}
	dir := dirOf()
	if again := dirOf(); again != dir {
		t.Errorf("%s, then %s", dir, again)
	}
	writeOwn(t, filepath.Join(dir, "agents", "lit-search.md"), "changed")
	if again := dirOf(); again != dir {
		t.Errorf("%s, then %s", dir, again)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "agents", "lit-search.md")); !strings.Contains(string(data), "Find papers") {
		t.Errorf("a changed file was handed over: %s", data)
	}
	later := time.Now().Add(25 * time.Hour)
	mine := filepath.Join(HelpersDir, "notes")
	if err := os.Mkdir(mine, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		commands []string
		now      time.Time
		there    bool
	}{{[]string{"zsh"}, time.Now(), true}, {nil, later, true}, {[]string{"claude --plugin-dir " + dir}, later, true}, {[]string{"zsh"}, later, false}} {
		PruneHelpers(HelpersDir, c.commands, c.now)
		if _, err := os.Stat(dir); (err == nil) != c.there {
			t.Errorf("%q: there %v", c.commands, err == nil)
		}
	}
	if _, err := os.Stat(mine); err != nil {
		t.Error("a folder Arbor did not name was swept")
	}
}

func TestOnlyArborsOwnPluginFolderIsLeftOutOfARestart(t *testing.T) {
	d, _ := helpersRig(t, litFile("Lit search"))
	_, args := preparedArgs(t, d, StartOptions{Name: "x", Dir: t.TempDir()})
	dir := args[slices.Index(args, "--plugin-dir")+1]
	got := WithoutArborHelpers([]string{"--plugin-dir", "/mine", "--plugin-dir", dir, "--plugin-dir=" + dir, "--ide", "--plugin-dir"})
	if want := []string{"--plugin-dir", "/mine", "--ide", "--plugin-dir"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

func TestOpenCodeWithTheOwnersOwnSettingsKeepsThemAndSaysWhatDoesNotFit(t *testing.T) {
	long := "---\nname: Lit search\nkind: worker\nwhen: x\n---\n" + strings.Repeat("long words. ", 1000) + "\n"
	for what, c := range map[string]struct {
		worker       string
		both, handed bool
		model, says  string
	}{
		"short":              {litFile("Lit search"), false, true, "", ""},
		"long":               {long, false, false, "acme/m1", "does not fit"},
		"both variables set": {litFile("Lit search"), true, false, "", "won't replace either of yours"},
	} {
		t.Run(what, func(t *testing.T) {
			d, log := helpersRig(t, c.worker)
			ownersTmux(t, d, c.both)
			if _, err := d.Start(context.Background(), StartOptions{Program: ProgramOpenCode, Name: "x", Dir: t.TempDir(), Model: c.model}); err != nil {
				t.Fatalf("%s: %v", what, err)
			}
			line := strings.Join(newSession(t, log), " ")
			if strings.Contains(line, "arbor-lit-search") != c.handed || strings.Contains(line, "OPENCODE_CONFIG=") || c.model != "" && !strings.Contains(line, c.model) {
				t.Errorf("%s: %.600s", what, line)
			}
			if notes := strings.Join(TakeHelperNotes(), "\n"); (notes == "") != c.handed || !strings.Contains(notes, c.says) {
				t.Errorf("%s: %q", what, notes)
			}
		})
	}
}

func TestAnAgentBroughtBackGetsTheWorkersAgain(t *testing.T) {
	marks := map[string]string{"claudecode": "--plugin-dir ", "codex": "agents.arbor-lit-search.config_file=", "opencode": "OPENCODE_CONFIG=", "muse": "arbor-lit-search", "grok": "", "antigravity": ""}
	for _, id := range workspace.RoleBackends() {
		d, log := helpersRig(t, litFile("Lit search"))
		resume := "00000000-0000-4000-8000-000000000001"
		if id == "opencode" {
			var err error
			if resume, err = NewOpenCodeSessionID(); err != nil {
				t.Fatal(err)
			}
		}
		o := StartOptions{Program: programs.ByID(id).Program, Name: "x", Dir: t.TempDir(), Resume: resume, NoLeftover: true}
		if _, _, err := d.RestoreRecorded(context.Background(), o, 0); err != nil {
			t.Errorf("%s: %v", id, err)
			continue
		}
		line := strings.Join(newSession(t, log), " ")
		mark, listed := marks[id]
		if !listed || mark != "" && !strings.Contains(line, mark) || mark == "" && (strings.Contains(line, "arbor-lit") || strings.Contains(line, "Find papers")) {
			t.Errorf("%s: %q", id, line)
		}
	}
}
