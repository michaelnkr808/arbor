package agentsview

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/modellist"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func forgetHelperLists(t *testing.T) {
	t.Helper()
	clear := func() { helperLists.Lock(); defer helperLists.Unlock(); helperLists.by = nil }
	clear()
	was := lastRead
	lastRead = func(programs.Kind) (modellist.Result, bool) { return modellist.Result{}, false }
	t.Cleanup(func() { clear(); lastRead = was })
}

func helperAsks(t *testing.T, res modellist.Result, err error) *int {
	t.Helper()
	forgetHelperLists(t)
	was, asked := knownModels, 0
	knownModels = func(programs.Kind) (modellist.Result, bool) { return modellist.Result{}, false }
	restore := SetListModels(func(context.Context, programs.Kind) (modellist.Result, error) { asked++; return res, err })
	t.Cleanup(func() { knownModels = was; restore() })
	return &asked
}

func TestAFailedModelListIsRememberedAndSaid(t *testing.T) {
	asked := helperAsks(t, modellist.Result{}, errors.New("no answer"))
	if why := helperFits("codex", "gpt-a", "low"); why != "" {
		t.Errorf("before any start: %q", why)
	}
	loadHelperModels("codex")
	loadHelperModels("codex")
	if *asked != 1 {
		t.Errorf("asked %d times", *asked)
	}
	for _, model := range []string{"gpt-a", ""} {
		if why := helperFits("codex", model, "low"); !strings.Contains(why, "could not read Codex's model list") {
			t.Errorf("%q: %q", model, why)
		}
	}
	helperLists.Lock()
	l := helperLists.by["codex"]
	l.at = l.at.Add(-helperModelsAgain)
	helperLists.by["codex"] = l
	helperLists.Unlock()
	loadHelperModels("codex")
	if *asked != 2 {
		t.Errorf("asked %d times after the wait", *asked)
	}
}

func TestTheBuiltInModelListVouchesOnlyForWhatItNames(t *testing.T) {
	res := modellist.Result{Builtin: true, Models: []modellist.Model{{Name: "gpt-a", Efforts: []string{"low"}, DefaultEffort: "low"}}}
	asked := helperAsks(t, res, nil)
	loadHelperModels("codex")
	loadHelperModels("codex")
	if *asked != 1 {
		t.Errorf("asked %d times", *asked)
	}
	if why := helperFits("codex", "gpt-a", "low"); why != "" {
		t.Errorf("a model it names: %q", why)
	}
	if why := helperFits("codex", "gpt-c", "max"); !strings.Contains(why, "doesn't have the model gpt-c") {
		t.Errorf("one it does not: %q", why)
	}
	if helperListOld("codex") == "" || helperModelOf("codex", "gpt-a").Usual != "low" {
		t.Errorf("old %q, usual %q", helperListOld("codex"), helperModelOf("codex", "gpt-a").Usual)
	}
}

func TestAHiddenModelIsKnown(t *testing.T) {
	helperAsks(t, modellist.Result{
		Models:   []modellist.Model{{Name: "gpt-a", Efforts: []string{"low", "high"}}},
		Unlisted: []modellist.Model{{Name: "gpt-hidden", Efforts: []string{"low"}}},
	}, nil)
	loadHelperModels("codex")
	for pair, want := range map[[2]string]string{
		{"gpt-hidden", "low"}:  "",
		{"gpt-hidden", "high"}: "gpt-hidden doesn't take high",
		{"", "high"}:           "",
		{"gpt-gone", ""}:       "doesn't list the model gpt-gone",
	} {
		if why := helperFits("codex", pair[0], pair[1]); (why == "") != (want == "") || !strings.Contains(why, want) {
			t.Errorf("%q: %q, want %q", pair, why, want)
		}
	}
	if helperListOld("codex") != "" {
		t.Error("the current list counts as the built-in one")
	}
}

func TestAModelListThatHangsLeavesTimeForTheBuiltInOne(t *testing.T) {
	forgetHelperLists(t)
	dir := t.TempDir()
	script := "#!/bin/sh\n[ \"$3\" = --bundled ] || exec sleep 60\n" +
		"echo '{\"models\":[{\"slug\":\"gpt-a\",\"visibility\":\"list\",\"supported_reasoning_levels\":[{\"effort\":\"low\"}]}]}'\n"
	if err := os.WriteFile(filepath.Join(dir, "codex"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	loadHelperModels("codex")
	if why := helperFits("codex", "gpt-a", "low"); why != "" || helperListOld("codex") == "" {
		t.Errorf("%q, built in %q", why, helperListOld("codex"))
	}
	from := time.Now()
	helperLists.Lock()
	known := len(helperLists.by)
	helperLists.Unlock()
	loadHelperModels("codex")
	if took := time.Since(from); took > 2*time.Second || known != 1 {
		t.Errorf("the next start waited %s", took)
	}
}

func TestAGoodListReadLaterReplacesTheBadAnswer(t *testing.T) {
	real := lastRead
	forgetHelperLists(t)
	lastRead = real
	dir := t.TempDir()
	put := func(script string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "codex"), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	put("exit 1\n")
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	loadHelperModels("codex")
	if why := helperFits("codex", "gpt-a", "low"); !strings.Contains(why, "asks again in a few minutes") {
		t.Errorf("a failed read: %q", why)
	}
	put("echo '{\"models\":[{\"slug\":\"gpt-a\",\"visibility\":\"list\",\"supported_reasoning_levels\":[{\"effort\":\"low\"}]}]}'\n")
	if _, err := listModels(context.Background(), programs.ByID("codex")); err != nil {
		t.Fatal(err)
	}
	was := knownModels
	t.Cleanup(func() { knownModels = was })
	knownModels = func(programs.Kind) (modellist.Result, bool) { return modellist.Result{}, false }
	if why := helperFits("codex", "gpt-a", "low"); why != "" {
		t.Errorf("after the picker read a good one: %q", why)
	}
	for model, checked := range map[string]bool{"gpt-a-old": true, "mine/gpt-a": true, "qwen3": false} {
		if got := helperModelOf("codex", model); !got.Missing || got.Checked != checked {
			t.Errorf("%s: %+v", model, got)
		}
	}
}
