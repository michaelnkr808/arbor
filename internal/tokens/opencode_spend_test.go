package tokens

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenCodeSpendReadsEverySessionOfTheFolderAndItsSubAgents(t *testing.T) {
	start, err := OpenCodeSpend("testdata/spend_start.db", "/work/a")
	if err != nil || len(start) != 1 || start["ses_old"] != 1.25 {
		t.Fatalf("start %v %v", start, err)
	}
	later, err := OpenCodeSpend("testdata/spend_later.db", "/work/a/")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]float64{"ses_old": 1.5, "ses_new": 0.4, "ses_sub": 0.2, "ses_subsub": 0.05}
	if len(later) != len(want) {
		t.Fatalf("later %v", later)
	}
	for id, c := range want {
		if math.Abs(later[id]-c) > 1e-9 {
			t.Errorf("%s: %v, want %v", id, later[id], c)
		}
	}
}

func TestOpenCodeSpendFailsWhenItCantKnowTheCost(t *testing.T) {
	for name, c := range map[string]struct{ db, dir, want string }{
		"a model with no price": {"testdata/spend_noprice.db", "/work/a", "OpenCode gives no cost for llamacpp/local"},
		"no database":           {filepath.Join(t.TempDir(), "none.db"), "/work/a", ""},
		"not OpenCode's":        {"testdata/antigravity.db", "/work/a", "no sessions table"},
		"no folder":             {"testdata/spend_start.db", "", "doesn't know the agent's folder"},
	} {
		got, err := OpenCodeSpend(c.db, c.dir)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
}

func TestOpenCodeSpendTakesFreeAndLocalModelsFromOpenCodesOwnList(t *testing.T) {
	cfg := "testdata/opencode_local.jsonc"
	got, err := OpenCodeSpend("testdata/spend_free.db", "/work/a", filepath.Join(t.TempDir(), "none.json"))
	if err == nil || !strings.Contains(err.Error(), "mybox/llama") {
		t.Fatalf("a custom provider with no config: %v %v", got, err)
	}
	got, err = OpenCodeSpend("testdata/spend_free.db", "/work/a", cfg)
	if err != nil || len(got) != 1 || got["ses_paid"] != 1.0 {
		t.Fatalf("free, local by the list and local by the config: %v %v", got, err)
	}
	for name, c := range map[string]struct{ db, want string }{
		"not in the list":         {"testdata/spend_unlisted.db", "mystery/model, and its model list shows it neither free nor local"},
		"priced by date":          {"testdata/spend_dated.db", "opencode/dated"},
		"a priced model at $0":    {"testdata/spend_zeroed.db", "anthropic/sonnet"},
		"no list in the database": {"testdata/spend_noprice.db", "holds no model list"},
	} {
		if got, err := OpenCodeSpend(c.db, "/work/a"); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
}

func TestOpenCodeSpendCountsFreeAndLocalModelsAsNothing(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "opencode.json")
	if err := os.WriteFile(cfg, []byte(`{"provider": {"mybox": {"options": {"baseURL": "http://[::1]:8080/v1"}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := OpenCodeSpend("testdata/spend_free.db", "/work/a", cfg)
	if err != nil || len(got) != 1 || got["ses_paid"] != 1.0 {
		t.Errorf("%v %v", got, err)
	}
}

func TestPlainJSONDropsCommentsAndTrailingCommas(t *testing.T) {
	in := `{"a": "x // not a comment, /* nor this */", // gone
  "b": [1, 2,], /* gone */ "c": {"d": "\"",},}`
	var v map[string]any
	if err := json.Unmarshal(plainJSON([]byte(in)), &v); err != nil || v["a"] != "x // not a comment, /* nor this */" || v["c"].(map[string]any)["d"] != "\"" {
		t.Errorf("%v %v: %s", v, err, plainJSON([]byte(in)))
	}
}
