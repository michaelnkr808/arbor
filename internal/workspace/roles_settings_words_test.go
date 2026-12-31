package workspace

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestASettingKeptBackIsSaidInPlainWords(t *testing.T) {
	r, err := parseRole("w.md", replacing("Mine", "own", "model.codex: gpt-6\neffort.codex: medium\n"))
	if err != nil {
		t.Fatal(err)
	}
	def := programs.ByID("codex").HelperDefaults()
	whole := "a helper given the whole conversation gets nothing of your worker Mine, as this Codex is older than 0.175.0"
	for what, c := range map[string]struct {
		left        HelperLeft
		line, place string
	}{
		"their model": {HelperLeft{Native: []string{def.Model}, Own: "/c.toml"},
			"On Codex, some helpers get your own model and the rest of your worker Mine: " + def.Model + " in /c.toml. They are " + def.Beyond,
			"this Worker (gpt-6, medium effort); some helpers get your own model: /c.toml"},
		"their effort": {HelperLeft{Native: []string{def.Effort}, Own: "/c.toml"},
			"On Codex, some helpers get your own effort and the rest of your worker Mine: " + def.Effort + " in /c.toml. They are " + def.Beyond,
			"this Worker (gpt-6, medium effort); some helpers get your own effort: /c.toml"},
		"their prompt in one project": {HelperLeft{Native: []string{def.Prompt}, Own: "/p/c.toml", In: "/p"},
			"On Codex in /p, some helpers get your own prompt and the rest of your worker Mine: " + def.Prompt + " in /p/c.toml. They are " + def.Beyond,
			"this Worker (gpt-6, medium effort); in /p some helpers get your own prompt: /p/c.toml"},
		"all of theirs": {HelperLeft{Native: def.Keys(), Own: "/c.toml"},
			"On Codex, some helpers get your own prompt, model and effort, not those of your worker Mine: " + strings.Join(def.Keys()[:2], ", ") + " and " + def.Effort + " in /c.toml. They are " + def.Beyond,
			"this Worker (gpt-6, medium effort); some helpers get your own prompt, model and effort: /c.toml"},
		"an effort that would not work": {HelperLeft{Native: []string{def.Effort}, Why: "gpt-6 lacks it"},
			"On Codex, helpers get your worker Mine without its effort: gpt-6 lacks it",
			"this Worker (gpt-6); without its effort, as gpt-6 lacks it"},
		"an effort only the files keep": {HelperLeft{Native: []string{def.Effort}, Why: "qwen3 lacks it", InFiles: true},
			"On Codex, some helpers get your worker Mine without its effort: qwen3 lacks it. They are " + def.Beyond,
			"this Worker (gpt-6, medium effort); some helpers go without its effort, as qwen3 lacks it"},
		"an older Codex": {HelperLeft{Native: def.Keys(), Why: whole},
			"On Codex, " + whole, "this Worker (gpt-6, medium effort); " + whole},
	} {
		c.left.File, c.left.Worker = "w.md", "Mine"
		if got := c.left.Line("codex"); got != c.line {
			t.Errorf("%s: %q, want %q", what, got, c.line)
		}
		on := map[string]HelperAnswer{"codex": {Calls: map[string]string{"w.md": "default and worker"}, Kept: []HelperLeft{c.left}}}
		got, _ := placeParts(NewHelperAnswers([]Role{r}, on), r, "codex", "this Worker", func(path string) string { return path })
		if got != c.place {
			t.Errorf("%s: the page %q, want %q", what, got, c.place)
		}
	}
	if line := (HelperLeft{Worker: strings.Repeat("n", 40), Native: def.Keys(), Why: strings.Replace(whole, "Mine", strings.Repeat("n", 40), 1)}).Line("codex"); len(line) > 200 {
		t.Errorf("%d characters: %q", len(line), line)
	}
}
