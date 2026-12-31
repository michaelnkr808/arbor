package tmuxdesk

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

var levelsOf = map[string][]string{
	"gpt-5":    {"low", "high", "max"},
	"gpt-old":  {"low", "high"},
	"gpt-deep": {"max"},
}

func codexTakes(t *testing.T) {
	t.Helper()
	fits, of, old := HelperFits, HelperModelOf, HelperListOld
	t.Cleanup(func() { HelperFits, HelperModelOf, HelperListOld = fits, of, old })
	HelperFits = func(_, model, effort string) string {
		levels, known := levelsOf[model]
		switch {
		case model == "" && effort != "":
			for _, l := range levelsOf {
				if !slices.Contains(l, effort) {
					return "not every model takes " + effort
				}
			}
		case model != "" && !known:
			return "unknown " + model
		case effort != "" && !slices.Contains(levels, effort):
			return model + " lacks " + effort
		}
		return ""
	}
	HelperModelOf = func(_, model string) HelperModel {
		if levels := levelsOf[model]; len(levels) > 0 {
			return HelperModel{Listed: true, Checked: true, Usual: levels[0]}
		}
		return HelperModel{Missing: true}
	}
}

func inHome(parts ...string) string {
	return filepath.Join(append([]string{os.Getenv("CODEX_HOME")}, parts...)...)
}

func filesOf(t *testing.T, d *Desk, o StartOptions) (map[string]string, map[string]string) {
	t.Helper()
	o.Program, o.Name = ProgramCodex, "x"
	if o.Dir == "" {
		o.Dir = repoIn(t, t.TempDir())
	}
	o, args := preparedArgs(t, d, o)
	return codexSettings(t, args), namesHanded(t, "codex", o, args)
}

func TestAnEffortAloneFollowsTheModelTheLeadRunsOn(t *testing.T) {
	model := func(name string) string { return "model = \"" + name + "\"\n" }
	id := "00000000-0000-4000-8000-000000000001"
	for what, c := range map[string]struct {
		home, project, system, managed string
		start                          StartOptions
		old                            string
		handed                         bool
		said                           string
	}{
		"a provider of their own":              {home: model("qwen3-coder"), said: "unknown qwen3-coder"},
		"the settings' model takes it":         {home: model("gpt-5"), handed: true},
		"the settings' model lacks it":         {home: model("gpt-old"), said: "gpt-old lacks max"},
		"the start's goes before":              {home: model("qwen3-coder"), start: StartOptions{Model: "gpt-5"}, handed: true},
		"home goes before the computer's":      {home: model("gpt-5"), system: model("qwen3-coder"), handed: true},
		"the organization's before home":       {home: model("gpt-5"), managed: model("qwen3-coder"), said: "unknown qwen3-coder"},
		"a good one of the organization's":     {home: model("qwen3-coder"), managed: model("gpt-5"), handed: true},
		"a project's lacks it":                 {home: model("gpt-5"), project: model("gpt-old"), said: "gpt-old lacks max"},
		"a project Codex may not trust":        {home: model("gpt-old"), project: model("gpt-5"), said: "gpt-old lacks max"},
		"no model anywhere":                    {said: "not every model takes max"},
		"continued, no model named":            {home: model("gpt-5"), start: StartOptions{Resume: id}, said: "not every model takes max"},
		"continued with a model":               {start: StartOptions{Resume: id, Model: "gpt-5"}, handed: true},
		"only the list built into the program": {home: model("gpt-5"), old: "only the built-in list", said: "only the built-in list"},
	} {
		t.Run(what, func(t *testing.T) {
			d, _ := codexRig(t, "0.180.0", ownFileOf("Mine", "effort.codex: max\n"))
			codexTakes(t)
			HelperListOld = func(string) string { return c.old }
			c.start.Dir = repoIn(t, t.TempDir())
			for path, text := range map[string]string{
				inHome("config.toml"): c.home, filepath.Join(c.start.Dir, ".codex", "config.toml"): c.project,
				inSystem("codex", "config.toml"): c.system, inSystem("codex", "managed_config.toml"): c.managed,
			} {
				if text != "" {
					writeOwn(t, path, text)
				}
			}
			got, files := filesOf(t, d, c.start)
			want := map[string]string{promptKey: workerPromptText}
			if c.handed {
				want[effortKey] = "max"
			}
			wantSettings(t, got, want)
			for name, text := range files {
				if lost := c.said == "gpt-old lacks max" && c.project == ""; strings.Contains(text, "model_reasoning_effort") == lost {
					t.Errorf("%s: %q", name, text)
				}
			}
			if notes := strings.Join(TakeHelperNotes(), "\n"); (notes == "") != c.handed || !strings.Contains(notes, c.said) {
				t.Errorf("notes %q, want %q", notes, c.said)
			}
		})
	}
}

func TestTheWorkersSettingsNeverSpoilAHelperOfTheirOwn(t *testing.T) {
	both := "model.codex: gpt-5\neffort.codex: max\n"
	for what, c := range map[string]struct {
		more, role string
		want       map[string]string
		left       string
	}{
		"only a model that lacks the effort":  {both, "model = \"gpt-old\"\n", map[string]string{modelKey: "gpt-5"}, effortKey},
		"only a model that takes it":          {both, "model = \"gpt-deep\"\n", map[string]string{modelKey: "gpt-5", effortKey: "max"}, ""},
		"only a model Codex doesn't know":     {both, "model = \"qwen3\"\n", map[string]string{modelKey: "gpt-5", effortKey: "max"}, ""},
		"only an effort the model lacks":      {"model.codex: gpt-old\neffort.codex: low\n", "model_reasoning_effort = \"max\"\n", nil, modelKey},
		"both, whatever they are":             {both, "model = \"gpt-old\"\nmodel_reasoning_effort = \"high\"\n", map[string]string{modelKey: "gpt-5", effortKey: "max"}, ""},
		"neither":                             {both, "", map[string]string{modelKey: "gpt-5", effortKey: "max"}, ""},
		"a model that lacks the usual effort": {"model.codex: gpt-5\n", "model = \"gpt-deep\"\n", nil, modelKey},
		"a model that takes the usual effort": {"model.codex: gpt-5\n", "model = \"gpt-old\"\n", map[string]string{modelKey: "gpt-5"}, ""},
	} {
		for where, declared := range map[string]bool{"in the folder": false, "in the settings": true} {
			t.Run(what+" "+where, func(t *testing.T) {
				d, _ := codexRig(t, "0.180.0", ownFileOf("Mine", c.more))
				codexTakes(t)
				path := inHome("agents", "reviewer.toml")
				if declared {
					path = inHome("mine", "reviewer.toml")
					writeOwn(t, inHome("config.toml"), "[agents.reviewer]\nconfig_file = \"mine/reviewer.toml\"\n")
				}
				writeOwn(t, path, "name = \"reviewer\"\n"+c.role)
				got, files := filesOf(t, d, StartOptions{})
				want := map[string]string{promptKey: workerPromptText}
				for k, v := range c.want {
					want[k] = v
				}
				wantSettings(t, got, want)
				for name, text := range files {
					if !strings.Contains(text, "\nmodel = ") || strings.Contains(text, "model_reasoning_effort") != strings.Contains(c.more, "effort.codex") {
						t.Errorf("%s lost a line that works: %q", name, text)
					}
				}
				for place, text := range map[string]string{"notes": strings.Join(TakeHelperNotes(), "\n"), "page": pageOf(d)} {
					if (text == "") != (c.left == "") || c.left != "" && (!strings.Contains(text, "some helpers get your worker Mine without its "+settingWord[c.left]) || !strings.Contains(text, path) || strings.Contains(text, "low, the usual effort of gpt-5") != (what == "a model that lacks the usual effort")) {
						t.Errorf("%s %q", place, text)
					}
				}
			})
		}
	}
}

func TestAnotherWorkersFileIsMadeWhole(t *testing.T) {
	second := func(more string) string { return strings.Replace(litFile("Lit search"), "when:", more+"when:", 1) }
	both := "model.codex: gpt-5\neffort.codex: max\n"
	for what, c := range map[string]struct {
		mine, second, lead string
		want               map[string]string
		model, effort      string
	}{
		"only a model":                  {both, "model.codex: gpt-old\n", "", map[string]string{modelKey: "gpt-5", effortKey: "max"}, "gpt-old", "low"},
		"a model that takes the effort": {both, "model.codex: gpt-deep\n", "", map[string]string{modelKey: "gpt-5", effortKey: "max"}, "gpt-deep", ""},
		"a model Codex doesn't know":    {both, "model.codex: gpt-new\n", "", map[string]string{modelKey: "gpt-5", effortKey: "max"}, "gpt-new", ""},
		"only an effort, lead known":    {"model.codex: gpt-old\n", "effort.codex: max\n", "gpt-5", map[string]string{modelKey: "gpt-old"}, "gpt-5", "max"},
		"only an effort, lead unknown":  {"model.codex: gpt-old\n", "effort.codex: max\n", "", map[string]string{}, "", "max"},
	} {
		t.Run(what, func(t *testing.T) {
			d, _ := codexRig(t, "0.180.0", ownFileOf("Mine", c.mine), second(c.second))
			codexTakes(t)
			got, files := filesOf(t, d, StartOptions{Model: c.lead})
			c.want[promptKey] = workerPromptText
			wantSettings(t, got, c.want)
			text := files["arbor-lit-search"]
			for key, value := range map[string]string{"model": c.model, "model_reasoning_effort": c.effort} {
				if strings.Contains(text, "\n"+key+" = ") != (value != "") || value != "" && !strings.Contains(text, "\n"+key+" = \""+value+"\"\n") {
					t.Errorf("%s is not %q in %q", key, value, text)
				}
			}
		})
	}
}

func TestAProjectsOwnHelperIsOnThePageWithItsProject(t *testing.T) {
	d, _ := codexRig(t, "0.180.0", ownFileOf("Mine", "model.codex: gpt-5\neffort.codex: max\n"))
	codexTakes(t)
	dir := repoIn(t, t.TempDir())
	writeOwn(t, filepath.Join(dir, ".codex", "agents", "reviewer.toml"), "name = \"reviewer\"\nmodel = \"gpt-old\"\n")
	if page := pageOf(d); page != "" {
		t.Errorf("without the project: %q", page)
	}
	before := pageOf(d, dir)
	if !strings.HasPrefix(before, "On Codex in "+dir+", some helpers get your worker Mine without its effort") || strings.Count(before, "without its effort") != 1 {
		t.Errorf("the page says %q", before)
	}
	codexStart(t, d, StartOptions{Dir: dir})
	if after := pageOf(d, dir); after != before {
		t.Errorf("after a start there: %q", after)
	}
}

func TestEverythingAStartLeftOutIsOnThePage(t *testing.T) {
	d, _ := codexRig(t, "0.180.0", ownFileOf("Mine", "effort.codex: max\n")+strings.Repeat("long words. ", 1000))
	codexTakes(t)
	codexStart(t, d, StartOptions{Model: "gpt-old"})
	if page := pageOf(d); !strings.Contains(page, "gpt-old lacks max") || !strings.Contains(page, "does not fit") {
		t.Errorf("the page says %q", page)
	}
}

func TestEveryReleaseBeforeTheSettingsCountsAsOlder(t *testing.T) {
	d, _ := codexRig(t, "0.174.5", ownFileOf("Mine", onCodex))
	if got := codexStart(t, d, StartOptions{}); len(got) != 0 {
		t.Errorf("%q", got)
	}
	if notes := strings.Join(TakeHelperNotes(), "\n"); !strings.Contains(notes, "is older than 0.175.0") {
		t.Errorf("notes %q", notes)
	}
}

func TestTheModelListIsAskedForAWorkerThatStandsIn(t *testing.T) {
	d, _ := codexRig(t, "0.180.0", ownFileOf("Mine", onCodex))
	was := HelpersFor
	t.Cleanup(func() { HelpersFor = was })
	HelpersFor = func(program string) ([]workspace.HelperWorker, []workspace.HelperLeft) {
		workers, _ := was(program)
		if len(workers) == 0 {
			return nil, nil
		}
		spare := workers[0]
		workers[0].Model, workers[0].Effort = "", ""
		return workers, []workspace.HelperLeft{{File: "b.md", Worker: "Spare", Native: spare.Native, Why: "waits", Spare: &spare}}
	}
	asked := 0
	LoadHelperModels = func(string) { asked++ }
	codexStart(t, d, StartOptions{})
	if asked != 1 {
		t.Errorf("asked %d times", asked)
	}
	_ = d.HelperAnswers(context.Background())
}

func TestAWorkerOnAModelTheLeadsProviderMayLack(t *testing.T) {
	d, _ := codexRig(t, "0.180.0", ownFileOf("Mine", "model.codex: gpt-5\neffort.codex: low\n"))
	codexTakes(t)
	writeOwn(t, inHome("config.toml"), "model = \"qwen3\"\nmodel_provider = \"ollama\"\n")
	for what, o := range map[string]StartOptions{"new": {}, "continued": {Resume: "00000000-0000-4000-8000-000000000001"}} {
		got, files := filesOf(t, d, o)
		wantSettings(t, got, map[string]string{promptKey: workerPromptText})
		if text := files["default"]; !strings.Contains(text, "\nmodel = \"gpt-5\"") || !strings.Contains(text, "_effort = \"low\"") {
			t.Errorf("%s: %q", what, text)
		}
		if notes := strings.Join(TakeHelperNotes(), "\n"); !strings.Contains(notes, "its lead runs on qwen3, which Codex doesn't list") {
			t.Errorf("%s: notes %q", what, notes)
		}
	}
}

func TestTheFilesKeepTheWorkersModelBesideAnOwnDefault(t *testing.T) {
	d, _ := codexRig(t, "0.180.0", ownFileOf("Mine", "model.codex: gpt-5\neffort.codex: max\n"))
	codexTakes(t)
	writeOwn(t, inHome("config.toml"), "[agents]\ndefault_subagent_model = \"gpt-deep\"\n")
	_, files := filesOf(t, d, StartOptions{})
	if text := files["default"]; !strings.Contains(text, "\nmodel = \"gpt-5\"") || !strings.Contains(text, "_effort = \"max\"") {
		t.Errorf("%q", text)
	}
}

type pair struct{ model, effort string }

func codexStarts(set, role, lead pair) bool {
	runs := lead
	takes := func(model, effort string) bool { return slices.Contains(levelsOf[model], effort) }
	if set.model != "" {
		if levelsOf[set.model] == nil || levelsOf[lead.model] == nil {
			return false
		}
		runs = pair{set.model, levelsOf[set.model][0]}
	}
	if set.effort != "" {
		if runs.effort = set.effort; !takes(runs.model, runs.effort) {
			return false
		}
	}
	before := runs
	if role.model != "" {
		runs.model = role.model
	}
	if role.effort != "" {
		runs.effort = role.effort
	}
	return runs == before || levelsOf[runs.model] == nil || takes(runs.model, runs.effort)
}

func TestNoHelperFailsThatStartedAndNothingIsLeftOutForNothing(t *testing.T) {
	d, _ := codexRig(t, "0.180.0")
	codexTakes(t)
	program, err := d.lookProgram("codex")
	if err != nil {
		t.Fatal(err)
	}
	every := []string{"low", "high", "max"}
	breaks := func(set, was, now pair, lead string, efforts []string) bool {
		return slices.ContainsFunc(efforts, func(effort string) bool {
			return codexStarts(pair{}, was, pair{lead, effort}) && !codexStarts(set, now, pair{lead, effort})
		})
	}
	var all []pair
	for _, model := range []string{"", "gpt-5", "gpt-old", "gpt-deep", "qwen3"} {
		for _, effort := range []string{"", "low", "max"} {
			all = append(all, pair{model, effort})
		}
	}
	for _, role := range all {
		writeOwn(t, inHome("agents", "reviewer.toml"), "name = \"reviewer\"\nmodel = \""+role.model+"\"\nmodel_reasoning_effort = \""+role.effort+"\"\n")
		for _, mine := range all {
			for _, lead := range []string{"gpt-5", "gpt-old", "qwen3"} {
				for _, second := range []bool{false, true} {
					workers := []workspace.HelperWorker{{File: "a.md", Worker: "Mine", Native: []string{"default"}, Model: mine.model, Effort: mine.effort}}
					o, now := StartOptions{Program: ProgramCodex, Model: lead}, role
					if second {
						o.ExtraEnv = map[string]string{"CODEX_HOME": filepath.Dir(HelpersDir)}
						workers = append(workers, workspace.HelperWorker{File: "b.md", Worker: "Other", Slug: "other", Model: role.model, Effort: role.effort})
					}
					files, given, _, err := d.helperDefaults(programs.ByID("codex"), workers, o, program)
					if err != nil {
						t.Fatal(err)
					}
					if second {
						now = pair{files[1].Model, files[1].Effort}
					}
					set, own := pair{given.model, given.effort}, pair{files[0].Model, files[0].Effort}
					spoils := func(set pair, efforts []string) bool {
						return breaks(set, pair{}, pair{}, lead, efforts) || breaks(set, role, now, lead, efforts)
					}
					real := every
					if levelsOf[lead] != nil {
						real = levelsOf[lead]
					}
					where := fmt.Sprintf("%q", []any{mine, pair{lead, ""}, role, set, own})
					if spoils(set, real) || breaks(set, mine, own, lead, real) {
						t.Errorf("a helper that started fails: %s", where)
					}
					if set.model != mine.model && !spoils(pair{mine.model, set.effort}, every) || set.model == mine.model && set.effort != mine.effort && !spoils(pair{set.model, mine.effort}, every) {
						t.Errorf("a setting is left out for nothing: %s", where)
					}
					if own.effort != "" && !codexStarts(set, own, pair{lead, "none"}) {
						t.Errorf("the files keep a line Codex refuses: %s", where)
					}
					if own != mine && codexStarts(set, mine, pair{lead, "low"}) {
						t.Errorf("a line is taken out of the files for nothing: %s", where)
					}
				}
			}
		}
	}
}

func TestAContinuedConversationIsJudgedLikeAPlainStart(t *testing.T) {
	id := "00000000-0000-4000-8000-000000000001"
	for effort, handed := range map[string]bool{"low": true, "max": false} {
		d, _ := codexRig(t, "0.180.0", ownFileOf("Mine", "effort.codex: "+effort+"\n"))
		HelperFits = fitsOnly("low", "gpt-5 low", "gpt-5 max")
		for what, c := range map[string]struct {
			o      StartOptions
			handed bool
		}{
			"plain":     {StartOptions{}, handed},
			"continued": {StartOptions{Resume: id}, handed},
			"branch":    {StartOptions{Fork: &ForkOptions{From: id, Instruction: "go"}}, handed},
		} {
			if got := codexStart(t, d, c.o); (got[effortKey] == effort) != c.handed {
				t.Errorf("%s at %s: %q", what, effort, got[effortKey])
			}
		}
	}
}

func TestABranchIsJudgedByTheSettingsFilesNotItsParent(t *testing.T) {
	d, _ := codexRig(t, "0.180.0", ownFileOf("Mine", "effort.codex: max\n"))
	HelperFits = fitsOnly("max", "gpt-parent max", "gpt-5 max")
	from := &ForkOptions{From: "00000000-0000-4000-8000-000000000001", Instruction: "go"}
	for model, want := range map[string]string{"gpt-5": "max", "gpt-old": ""} {
		writeOwn(t, inHome("config.toml"), "model = \""+model+"\"\n")
		if got := codexStart(t, d, StartOptions{Fork: from})[effortKey]; got != want {
			t.Errorf("%s in the settings: %q, want %q", model, got, want)
		}
	}
}
