package tmuxdesk

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const (
	promptKey = "features.multi_agent_v2.subagent_developer_instructions"
	modelKey  = "agents.default_subagent_model"
	effortKey = "agents.default_subagent_reasoning_effort"
	onCodex   = "model.codex: gpt-5\neffort.codex: low\n"
)

var settingWord = map[string]string{promptKey: "prompt", modelKey: "model", effortKey: "effort"}

func codexRig(t *testing.T, version string, workers ...string) (*Desk, string) {
	t.Helper()
	d, log := placeRig(t, workers...)
	path, err := exec.LookPath("codex")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n[ \"$1\" = --version ] && echo 'codex-cli "+version+"'\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	fits, load, was := HelperFits, LoadHelperModels, systemRoot
	HelperFits, LoadHelperModels, systemRoot = nil, nil, t.TempDir()
	t.Cleanup(func() { HelperFits, LoadHelperModels, systemRoot = fits, load, was })
	return d, log
}

func codexSettings(t *testing.T, args []string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for i, a := range args {
		key, value, _ := strings.Cut(a, "=")
		if i == 0 || args[i-1] != "-c" || !slices.Contains([]string{promptKey, modelKey, effortKey}, key) {
			continue
		}
		var doc struct{ X string }
		if _, err := toml.Decode("X = "+value, &doc); err != nil {
			t.Fatalf("%s: %v", a, err)
		}
		if _, twice := out[key]; twice {
			t.Errorf("%s is there twice", key)
		}
		out[key] = doc.X
	}
	return out
}

func wantSettings(t *testing.T, got map[string]string, want map[string]string) {
	t.Helper()
	for _, key := range []string{promptKey, modelKey, effortKey} {
		if got[key] != want[key] {
			t.Errorf("%s is %.200q, want %.200q", key, got[key], want[key])
		}
	}
}

func codexStart(t *testing.T, d *Desk, o StartOptions) map[string]string {
	t.Helper()
	o.Program, o.Name = ProgramCodex, "x"
	if o.Dir == "" {
		o.Dir = repoIn(t, t.TempDir())
	}
	_, args := preparedArgs(t, d, o)
	return codexSettings(t, args)
}

func pageOf(d *Desk, dirs ...string) string {
	var said []string
	for _, l := range d.HelperAnswers(context.Background(), dirs...)["codex"].Kept {
		said = append(said, l.Line("codex"))
	}
	return strings.Join(said, "\n")
}

func TestEveryCodexStartHandsTheWorkerOverAsSettings(t *testing.T) {
	d, log := codexRig(t, "0.180.0", ownFileOf("Mine", onCodex), litFile("Lit search"))
	all := map[string]string{promptKey: workerPromptText, modelKey: "gpt-5", effortKey: "low"}
	id := "00000000-0000-4000-8000-000000000001"
	for what, o := range map[string]StartOptions{
		"new":    {},
		"resume": {Resume: id},
		"branch": {Fork: &ForkOptions{From: id, Instruction: "go on"}},
	} {
		t.Run(what, func(t *testing.T) { wantSettings(t, codexStart(t, d, o), all) })
	}
	if _, _, err := d.RestoreRecorded(context.Background(), StartOptions{Program: ProgramCodex, Name: "x", Dir: t.TempDir(), Resume: id, NoLeftover: true}, 0); err != nil {
		t.Fatal(err)
	}
	wantSettings(t, codexSettings(t, newSession(t, log)), all)
	if notes := TakeHelperNotes(); len(notes) != 0 {
		t.Errorf("notes %q", notes)
	}
	if page := pageOf(d); page != "" {
		t.Errorf("the page says %q", page)
	}
}

func TestOnlyTheWorkerInPlaceIsHandedOverAsSettings(t *testing.T) {
	for what, worker := range map[string]string{
		"another worker":        litFile("Lit search"),
		"a worker that is off":  strings.Replace(ownFileOf("Mine", onCodex), "replaces: own", "replaces: off", 1),
		"one for other program": ownFileOf("Mine", "backend: muse\n"),
	} {
		d, _ := codexRig(t, "0.180.0", worker)
		if got := codexStart(t, d, StartOptions{}); len(got) != 0 {
			t.Errorf("%s: %q", what, got)
		}
	}
}

func TestAModelOrAnEffortAloneIsHandedOverAlone(t *testing.T) {
	for more, want := range map[string]map[string]string{
		"":                          {promptKey: workerPromptText},
		"model.codex: gpt-5\n":      {promptKey: workerPromptText, modelKey: "gpt-5"},
		"effort.codex: high\n":      {promptKey: workerPromptText, effortKey: "high"},
		"model.muse: other\n":       {promptKey: workerPromptText},
		"effort.claudecode: high\n": {promptKey: workerPromptText},
	} {
		d, _ := codexRig(t, "0.180.0", ownFileOf("Mine", more))
		wantSettings(t, codexStart(t, d, StartOptions{}), want)
	}
}

func TestTheWorkersPromptSurvivesCodexsSettings(t *testing.T) {
	prompt := "# Title \"quoted\" and '''single''' # not a comment\n\tback\\slash \\n \x01\x7f = [x] {y}\n\n\"\"\"\nséance ends;"
	d, log := codexRig(t, "0.180.0", "---\nname: Mine\nkind: worker\nwhen: any task\nreplaces: own\n---\n"+prompt+"\n")
	if _, err := d.Start(context.Background(), StartOptions{Program: ProgramCodex, Name: "x", Dir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	args := newSession(t, log)
	if got := codexSettings(t, args)[promptKey]; got != prompt {
		t.Errorf("%q\nwant\n%q", got, prompt)
	}
	if slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, promptKey) && strings.ContainsAny(a, "\n\t\x01\x7f") }) {
		t.Error("a control character is on the command line")
	}
}

func TestAPersonsOwnCodexSettingWinsOneAtATime(t *testing.T) {
	all := map[string]string{promptKey: workerPromptText, modelKey: "gpt-5", effortKey: "low"}
	texts := map[string]string{
		promptKey: "[features.multi_agent_v2]\nsubagent_developer_instructions = \"mine\"\n",
		modelKey:  "[agents]\ndefault_subagent_model = \"gpt-mine\"\n",
		effortKey: "agents.default_subagent_reasoning_effort = \"high\"\n",
	}
	places := map[string]func(dir string) string{
		"home":         func(string) string { return filepath.Join(os.Getenv("CODEX_HOME"), "config.toml") },
		"home managed": func(string) string { return filepath.Join(os.Getenv("CODEX_HOME"), "managed_config.toml") },
		"project":      func(dir string) string { return filepath.Join(dir, ".codex", "config.toml") },
		"system":       func(string) string { return inSystem("codex", "config.toml") },
		"organization": func(string) string { return inSystem("codex", "managed_config.toml") },
	}
	for where, at := range places {
		for key, text := range texts {
			t.Run(where+" "+key, func(t *testing.T) {
				d, _ := codexRig(t, "0.180.0", ownFileOf("Mine", onCodex))
				dir := repoIn(t, t.TempDir())
				path := at(dir)
				writeOwn(t, path, text)
				want := map[string]string{}
				for k, v := range all {
					if k != key {
						want[k] = v
					}
				}
				wantSettings(t, codexStart(t, d, StartOptions{Dir: dir}), want)
				said := "On Codex, some helpers get your own " + settingWord[key] + " and the rest of your worker Mine: " + key + " in " + path + ". They are " + programs.ByID("codex").HelperDefaults().Beyond
				if notes := TakeHelperNotes(); !slices.Equal(notes, []string{said}) {
					t.Errorf("notes %q, want %q", notes, said)
				}
				page := pageOf(d, dir)
				if where == "project" {
					said = strings.Replace(said, "On Codex,", "On Codex in "+dir+",", 1)
				}
				if page != said {
					t.Errorf("the page says %q, want %q", page, said)
				}
			})
		}
	}
}

func TestWhatAnOrganizationSendsKeepsItsCodexSetting(t *testing.T) {
	d, _ := codexRig(t, "0.180.0", ownFileOf("Mine", onCodex))
	path := filepath.Join(os.Getenv("CODEX_HOME"), "cloud-config-bundle-cache.json")
	writeOwn(t, path, "{\"signed_payload\":{\"bundle\":{\"config_toml\":{\"enterprise_managed\":[{\"contents\":\"agents.default_subagent_model = 'theirs'\"}]}}}}")
	wantSettings(t, codexStart(t, d, StartOptions{}), map[string]string{promptKey: workerPromptText, effortKey: "low"})
	if notes := strings.Join(TakeHelperNotes(), "\n"); !strings.Contains(notes, modelKey) || !strings.Contains(notes, path) {
		t.Errorf("notes %q", notes)
	}
}

func TestCodexSettingsThatCannotBeReadGetNoSettingsEither(t *testing.T) {
	d, _ := codexRig(t, "0.180.0", ownFileOf("Mine", onCodex))
	writeOwn(t, filepath.Join(os.Getenv("CODEX_HOME"), "config.toml"), "not = [settings")
	if got := codexStart(t, d, StartOptions{}); len(got) != 0 {
		t.Errorf("%q", got)
	}
	if notes := strings.Join(TakeHelperNotes(), "\n"); !strings.Contains(notes, "can't read") {
		t.Errorf("notes %q", notes)
	}
}

func TestAPlainYesOrNoForCodexsHelpersIsLeftToCodexsMerge(t *testing.T) {
	for _, set := range []string{"true", "false"} {
		d, _ := codexRig(t, "0.180.0", ownFileOf("Mine", ""))
		writeOwn(t, filepath.Join(os.Getenv("CODEX_HOME"), "config.toml"), "[features]\nmulti_agent_v2 = "+set+"\n")
		dir := t.TempDir()
		_, args := preparedArgs(t, d, StartOptions{Program: ProgramCodex, Name: "x", Dir: dir})
		wantSettings(t, codexSettings(t, args), map[string]string{promptKey: workerPromptText})
		for _, a := range args {
			if strings.HasPrefix(a, "features.multi_agent_v2") && !strings.HasPrefix(a, promptKey+"=") {
				t.Errorf("%s: Arbor set %q", set, a)
			}
		}
		if notes := TakeHelperNotes(); len(notes) != 0 {
			t.Errorf("%s: notes %q", set, notes)
		}
	}
}

func TestOnlyACodexThatKnowsTheSettingsGetsThem(t *testing.T) {
	since := programs.ByID("codex").HelperDefaults().Since
	for version, c := range map[string]struct{ handed, said bool }{
		since:           {true, false},
		"1.0.0":         {true, false},
		"0.174.0":       {false, true},
		"0.144.0":       {false, true},
		"0.0.0":         {false, false},
		"0.180.0-alpha": {false, false},
		"":              {false, false},
	} {
		t.Run("version "+version, func(t *testing.T) {
			d, _ := codexRig(t, version, ownFileOf("Mine", onCodex))
			if got := codexStart(t, d, StartOptions{}); (len(got) == 3) != c.handed || (len(got) == 0) == c.handed {
				t.Errorf("%q", got)
			}
			if got := handedNames(t, d, "codex", StartOptions{}); !slices.Equal(got, nativeOf["codex"]) {
				t.Errorf("the files: %q", got)
			}
			for what, text := range map[string]string{"notes": strings.Join(TakeHelperNotes(), "\n"), "page": pageOf(d)} {
				if strings.Contains(text, "older than "+since) != c.said || (text != "") != c.said {
					t.Errorf("%s %q", what, text)
				}
			}
		})
	}
}

func fitsOnly(pairs ...string) func(string, string, string) string {
	return func(program, model, effort string) string {
		if program == "codex" && slices.Contains(pairs, strings.TrimSpace(model+" "+effort)) {
			return ""
		}
		return "no fit for " + model + " " + effort
	}
}

func TestAModelOrEffortCodexWouldRefuseIsLeftOutAndSaid(t *testing.T) {
	theirs := func(line string) string { return "[agents]\n" + line + "\n" }
	for what, c := range map[string]struct {
		more, config, lead string
		fits               []string
		want               map[string]string
		left               string
	}{
		"both fit":                        {onCodex, "", "", []string{"gpt-5", "gpt-5 low"}, map[string]string{modelKey: "gpt-5", effortKey: "low"}, ""},
		"the effort does not":             {onCodex, "", "", []string{"gpt-5"}, map[string]string{modelKey: "gpt-5"}, "effort"},
		"the model is not listed":         {onCodex, "", "", nil, nil, "model and effort"},
		"an effort for the lead's model":  {"effort.codex: low\n", "", "gpt-lead", []string{"gpt-lead low"}, map[string]string{effortKey: "low"}, ""},
		"an effort the lead's lacks":      {"effort.codex: low\n", "", "gpt-lead", []string{"low"}, nil, "effort"},
		"an effort, no model known":       {"effort.codex: low\n", "", "", []string{"low"}, map[string]string{effortKey: "low"}, ""},
		"an effort not every model takes": {"effort.codex: low\n", "", "", nil, nil, "effort"},
		"beside a model of the person's":  {onCodex, theirs("default_subagent_model = \"mine\""), "", []string{"gpt-5", "gpt-5 low"}, nil, "effort"},
		"that model takes it":             {onCodex, theirs("default_subagent_model = \"mine\""), "", []string{"mine low"}, map[string]string{effortKey: "low"}, ""},
		"beside an effort of theirs":      {onCodex, theirs("default_subagent_reasoning_effort = \"max\""), "", []string{"gpt-5", "gpt-5 low"}, nil, "model"},
	} {
		t.Run(what, func(t *testing.T) {
			d, _ := codexRig(t, "0.180.0", ownFileOf("Mine", c.more))
			HelperFits = fitsOnly(c.fits...)
			if c.config != "" {
				writeOwn(t, filepath.Join(os.Getenv("CODEX_HOME"), "config.toml"), c.config)
			}
			want := map[string]string{promptKey: workerPromptText}
			for k, v := range c.want {
				want[k] = v
			}
			wantSettings(t, codexStart(t, d, StartOptions{Model: c.lead}), want)
			notes := strings.Join(TakeHelperNotes(), "\n")
			if said := strings.Contains(notes, "On Codex, some helpers get your worker Mine without its "+c.left+": no fit"); said != (c.left != "") || strings.Contains(notes, "no fit") != said {
				t.Errorf("notes %q", notes)
			}
			if page := pageOf(d); c.lead == "" && strings.Contains(page, "no fit") != (c.left != "") {
				t.Errorf("the page says %q", page)
			}
		})
	}
}

func TestTheFilesLeaveOutAnEffortTheirModelLacks(t *testing.T) {
	d, _ := codexRig(t, "0.180.0", ownFileOf("Mine", onCodex))
	HelperFits = fitsOnly("gpt-5")
	was := HelperModelOf
	t.Cleanup(func() { HelperModelOf = was })
	HelperModelOf = func(string, string) HelperModel { return HelperModel{Listed: true} }
	o, args := preparedArgs(t, d, StartOptions{Program: ProgramCodex, Name: "x", Dir: t.TempDir()})
	for name, text := range namesHanded(t, "codex", o, args) {
		if strings.Contains(text, "model_reasoning_effort") || !strings.Contains(text, "model = \"gpt-5\"") {
			t.Errorf("%s: %q", name, text)
		}
	}
}

func TestCodexsModelsAreAskedForOnlyWhenAStartNeedsThem(t *testing.T) {
	for what, c := range map[string]struct {
		version, more string
		want          int
	}{
		"a model and an effort": {"0.180.0", onCodex, 1},
		"neither":               {"0.180.0", "", 0},
		"an older Codex":        {"0.174.0", onCodex, 0},
	} {
		d, _ := codexRig(t, c.version, ownFileOf("Mine", c.more))
		asked := 0
		LoadHelperModels = func(string) { asked++ }
		pageOf(d)
		if asked != 0 {
			t.Errorf("%s: the page asked", what)
		}
		codexStart(t, d, StartOptions{})
		if asked != c.want {
			t.Errorf("%s: asked %d times, want %d", what, asked, c.want)
		}
	}
}

func TestAPromptWithNoRoomStaysInTheFilesAndIsSaid(t *testing.T) {
	d, log := codexRig(t, "0.180.0", ownFileOf("Mine", onCodex)+strings.Repeat("long words. ", 1000))
	if _, err := d.Start(context.Background(), StartOptions{Program: ProgramCodex, Name: "x", Dir: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	args := newSession(t, log)
	wantSettings(t, codexSettings(t, args), map[string]string{modelKey: "gpt-5", effortKey: "low"})
	if n := len(tmuxCommand(args)); n > MaxSendBytes {
		t.Errorf("%d bytes", n)
	}
	for name, text := range namesHanded(t, "codex", StartOptions{}, args) {
		if len(text) < 12000 {
			t.Errorf("%s has %d bytes", name, len(text))
		}
	}
	for what, text := range map[string]string{"notes": strings.Join(TakeHelperNotes(), "\n"), "page": pageOf(d)} {
		if strings.Count(text, "does not fit") != 1 || !strings.Contains(text, "without its prompt") {
			t.Errorf("%s %q", what, text)
		}
	}
}

func TestAPromptOnlyTheLastStartHadNoRoomForIsOnThePage(t *testing.T) {
	d, _ := codexRig(t, "0.180.0", ownFileOf("Mine", onCodex)+strings.Repeat("words ", 700))
	dir := t.TempDir()
	if page := pageOf(d); page != "" {
		t.Fatalf("a plain start has room: %q", page)
	}
	o := StartOptions{Dir: dir, Fork: &ForkOptions{From: "00000000-0000-4000-8000-000000000001", Instruction: strings.Repeat("told. ", 500)}}
	wantSettings(t, codexStart(t, d, o), map[string]string{modelKey: "gpt-5", effortKey: "low"})
	a := d.HelperAnswers(context.Background())["codex"]
	if page := pageOf(d); strings.Count(page, "does not fit") != 1 || a.Calls["a.md"] != "default and worker" {
		t.Errorf("the page says %q, %q", page, a.Calls["a.md"])
	}
	codexStart(t, d, StartOptions{Dir: dir})
	if page := pageOf(d); page != "" {
		t.Errorf("after a start with room: %q", page)
	}
}

func TestAPersonsOwnHelpersUnderBothNamesGetNoSettings(t *testing.T) {
	d, _ := codexRig(t, "0.180.0", ownFileOf("Mine", onCodex))
	home := filepath.Join(os.Getenv("CODEX_HOME"), "agents")
	writeOwn(t, filepath.Join(home, "a.toml"), "name = \"default\"\n")
	wantSettings(t, codexStart(t, d, StartOptions{}), map[string]string{promptKey: workerPromptText, modelKey: "gpt-5", effortKey: "low"})
	writeOwn(t, filepath.Join(home, "b.toml"), "name = \"worker\"\n")
	if got := codexStart(t, d, StartOptions{}); len(got) != 0 {
		t.Errorf("%q", got)
	}
}

func TestAFailedCodexStartDoesNotSayTheWorkersPrompt(t *testing.T) {
	d, _ := codexRig(t, "0.180.0", ownFileOf("Mine", ""))
	d.TmuxBin = filepath.Join(t.TempDir(), "gone")
	if _, err := d.Start(context.Background(), StartOptions{Program: ProgramCodex, Name: "x", Dir: t.TempDir()}); err == nil || strings.Contains(err.Error(), "Find papers") {
		t.Errorf("%v", err)
	}
}

func TestACodexPaneWithAPromptOfJobWordsIsStillAnAgent(t *testing.T) {
	real, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux is not installed")
	}
	prompt := "You review code; exec \"tests\" -- it's 50% of $HOME #{pane_id} \\ done.\nresume login help"
	d, tmux := refusingClaude(t, "unused", 1)
	writeOwn(t, filepath.Join(filepath.Dir(HelpersDir), "roles", "a.md"), "---\nname: Mine\nkind: worker\nwhen: any task\nreplaces: own\n---\n"+prompt+"\n")
	path, err := exec.LookPath("codex")
	if err != nil {
		t.Fatal(err)
	}
	got := filepath.Join(t.TempDir(), "argv")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n[ \"$1\" = --version ] && echo 'codex-cli 0.180.0' && exit 0\nprintf '%s\\n' \"$@\" > '"+got+"'\nexec sleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	d.TmuxBin = real
	name, err := d.Start(context.Background(), StartOptions{Program: ProgramCodex, Name: "first", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the start's words", 10*time.Second, func() bool {
		data, err := os.ReadFile(got)
		if err != nil {
			return false
		}
		args := strings.Split(string(data), "\n")
		return codexSettings(t, args)[promptKey] == prompt
	})
	start := tmux("list-panes", "-t", "="+name+":", "-F", "#{pane_start_command}")
	if !strings.Contains(start, promptKey) || !IsCodexCommand("sleep", start) {
		t.Errorf("not an agent's pane: %q", start)
	}
}

func TestOnlyCodexHasHelperSettings(t *testing.T) {
	for _, id := range workspace.RoleBackends() {
		if def := programs.ByID(id).HelperDefaults(); def.Set() != (id == "codex") {
			t.Errorf("%s: %+v", id, def)
		}
	}
}
