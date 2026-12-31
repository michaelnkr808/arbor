package tmuxdesk

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

var levelsOf = map[string][]string{
	"gpt-5":    {"low", "high", "max"},
	"gpt-old":  {"low", "high"},
	"gpt-deep": {"max"},
}

func codexTakes(t *testing.T) {
	t.Helper()
	fits, usual, old := HelperFits, HelperUsualEffort, HelperListOld
	t.Cleanup(func() { HelperFits, HelperUsualEffort, HelperListOld = fits, usual, old })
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
	HelperUsualEffort = func(_, model string) string {
		if levels := levelsOf[model]; len(levels) > 0 {
			return levels[0]
		}
		return ""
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
		"continued, no model named":            {home: model("gpt-5"), start: StartOptions{Resume: id}, said: "which model this conversation runs on"},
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
				if strings.Contains(text, "model_reasoning_effort") != c.handed {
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
		"only a model Codex doesn't know":     {both, "model = \"qwen3\"\n", nil, modelKey},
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
					if strings.Contains(text, "\nmodel = ") != (got[modelKey] != "") || strings.Contains(text, "model_reasoning_effort") != (got[effortKey] != "") {
						t.Errorf("%s does not match the settings: %q", name, text)
					}
				}
				for place, text := range map[string]string{"notes": strings.Join(TakeHelperNotes(), "\n"), "page": pageOf(d)} {
					if (text == "") != (c.left == "") || c.left != "" && (!strings.Contains(text, "without its "+settingWord[c.left]) || !strings.Contains(text, path)) {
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
		"a model Codex doesn't know":    {both, "model.codex: gpt-new\n", "", map[string]string{}, "gpt-new", ""},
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
	if !strings.HasPrefix(before, "On Codex in "+dir+", helpers get your worker Mine without its effort") || strings.Count(before, "without its") != 1 {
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
