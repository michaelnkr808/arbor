package modellist

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

const agyModelsOutput = "gemini-4-hydrogen-high\tGemini 4 Hydrogen (High)\ngemini-4-hydrogen-xhigh\tGemini 4 Hydrogen (XHigh)\ngemini-4-hydrogen-medium\tGemini 4 Hydrogen (Medium)\ngemini-4-hydrogen-low\tGemini 4 Hydrogen (Low)\n"

func agy() programs.Kind { return programs.ByID(programs.IDAntigravity) }

func TestTabLinesFoldTheLevelsOfOneBaseModel(t *testing.T) {
	models := ParseTabLines(agyModelsOutput, "")
	if len(models) != 1 {
		t.Fatalf("models %+v", models)
	}
	m := models[0]
	if m.Name != "gemini-4-hydrogen-high" || m.Display != "Gemini 4 Hydrogen" || !slices.Equal(m.Efforts, []string{"low", "medium", "high", "xhigh"}) || m.DefaultEffort != "high" {
		t.Errorf("model %+v", m)
	}
	want := map[string]string{"low": "gemini-4-hydrogen-low", "medium": "gemini-4-hydrogen-medium", "high": "gemini-4-hydrogen-high", "xhigh": "gemini-4-hydrogen-xhigh"}
	if !maps.Equal(m.Variants, want) {
		t.Errorf("variants %v", m.Variants)
	}
}

func TestTabLinesSkipWhatIsNoModelAndKeepTheRestApart(t *testing.T) {
	out := "no tab here\n\n" +
		"\tNo name\n" +
		"gemini-4-hydrogen-low\tGemini 4 Hydrogen (Low)\n" +
		"gemini-4-hydrogen-low\tGemini 4 Hydrogen (Low)\n" +
		"plain-model\tPlain Model\n" +
		"gemini-4-hydrogen-high\tGemini 4 Hydrogen (High)\r\n" +
		"lone-high\tLone (High)\n" +
		"odd-fast\tOdd (Fast)\n" +
		"odd-slow\tOdd (Slow)\n" +
		"mix-low\tMix (Low)\n" +
		"mix-top-high\tMix (High)\n"
	models := ParseTabLines(out, "")
	var names []string
	for _, m := range models {
		names = append(names, m.Name)
	}
	if want := []string{"gemini-4-hydrogen-low", "plain-model", "lone-high", "odd-fast", "odd-slow", "mix-low", "mix-top-high"}; !slices.Equal(names, want) {
		t.Fatalf("names %q", names)
	}
	if models[1].Efforts != nil || models[1].Variants != nil || models[1].Display != "Plain Model" || models[2].Efforts != nil {
		t.Errorf("unfolded %+v %+v", models[1], models[2])
	}
	if !slices.Equal(models[0].Efforts, []string{"low", "high"}) {
		t.Errorf("folded %+v", models[0])
	}
}

func TestTabLinesStartAtTheLevelOfTheSavedModel(t *testing.T) {
	if m := ParseTabLines(agyModelsOutput, "Gemini 4 Hydrogen (Medium)")[0]; m.DefaultEffort != "medium" {
		t.Errorf("saved medium: %q", m.DefaultEffort)
	}
	if m := ParseTabLines(agyModelsOutput, "Something Else (Low)")[0]; m.DefaultEffort != "high" {
		t.Errorf("unknown saved: %q", m.DefaultEffort)
	}
}

func agyStandIn(t *testing.T, body string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "agy"), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
}

func TestAgyModelsAreReadFromAgyAndTheSavedModelPicksTheLevel(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(home, ".gemini", "antigravity-cli"), 0o755); err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")
	if err := os.WriteFile(settings, []byte(`{"model": "Gemini 4 Hydrogen (Low)"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	agyStandIn(t, `[ "$*" = "models" ] || exit 9
echo "Fetching available models..." >&2
printf '%b' 'gemini-4-hydrogen-high\tGemini 4 Hydrogen (High)\ngemini-4-hydrogen-xhigh\tGemini 4 Hydrogen (XHigh)\ngemini-4-hydrogen-medium\tGemini 4 Hydrogen (Medium)\ngemini-4-hydrogen-low\tGemini 4 Hydrogen (Low)\n'`)
	res, err := Fresh(context.Background(), agy())
	if err != nil || len(res.Names) != 1 || res.Names[0] != "gemini-4-hydrogen-low" || !res.Models[0].Saved || len(res.Models) != 1 || res.Models[0].DefaultEffort != "low" {
		t.Fatalf("res %+v err %v", res, err)
	}
	if got, _ := os.ReadFile(settings); string(got) != `{"model": "Gemini 4 Hydrogen (Low)"}` {
		t.Errorf("settings changed: %q", got)
	}
}

func TestAgyWithNothingListedIsNoModels(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	agyStandIn(t, "echo 'Fetching available models...' >&2")
	if _, err := Fresh(context.Background(), agy()); err == nil {
		t.Error("an empty list was taken for models")
	}
}

func TestTabLinesNameTheSavedModel(t *testing.T) {
	out := agyModelsOutput + "plain\tPlain Model\n"
	models := ParseTabLines(out, "Plain Model")
	if len(models) != 2 || models[0].Saved || !models[1].Saved {
		t.Errorf("saved plain %+v", models)
	}
	models = ParseTabLines(out, "Gemini 4 Hydrogen (XHigh)")
	if !models[0].Saved || models[0].Name != "gemini-4-hydrogen-xhigh" || models[1].Saved {
		t.Errorf("saved folded %+v", models)
	}
	if models = ParseTabLines(out, ""); models[0].Saved || models[1].Saved {
		t.Errorf("nothing saved %+v", models)
	}
}

func TestAgyFailureQuotesItsErrorNotItsProgressLine(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	agyStandIn(t, "echo 'Fetching available models...' >&2\necho 'not signed in' >&2\nexit 1")
	_, err := Fresh(context.Background(), agy())
	var ee *ExitError
	if !errors.As(err, &ee) || ee.Stderr != "not signed in" {
		t.Errorf("err %v", err)
	}
}
