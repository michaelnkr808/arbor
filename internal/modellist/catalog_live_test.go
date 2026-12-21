package modellist

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func twoListCodex(t *testing.T, live string) string {
	t.Helper()
	data, _ := filepath.Abs("testdata")
	calls := filepath.Join(t.TempDir(), "calls")
	codexStandIn(t, "echo \"$*\" >> '"+calls+"'\n"+
		"case \"$*\" in\n"+
		"\"debug models\") "+live+" ;;\n"+
		"\"debug models --bundled\") cat '"+filepath.Join(data, "codex-bundled-0.166.0-trimmed.json")+"' ;;\n"+
		"*) exit 9 ;;\n"+
		"esac")
	return calls
}

func liveCatalog(t *testing.T) string {
	t.Helper()
	data, _ := filepath.Abs("testdata")
	return "cat '" + filepath.Join(data, "codex-live-0.166.0-trimmed.json") + "'"
}

func callsOf(t *testing.T, path string) []string {
	t.Helper()
	data, _ := os.ReadFile(path)
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

func TestCodexCatalogRowAsksTheRefreshedListThenTheBuiltInOne(t *testing.T) {
	cat := mustCatalog(t)
	if !slices.Equal(cat.Args, []string{"debug", "models"}) || !slices.Equal(cat.Fallback, []string{"debug", "models", "--bundled"}) {
		t.Fatalf("catalog %+v", cat)
	}
	for _, k := range programs.All() {
		if c, ok := k.ModelCatalog(); ok && !k.IsCodex() && c.Fallback != nil {
			t.Errorf("%s has a fallback list", k.Name)
		}
	}
}

func TestListedGivesCodexsLiveListInItsOwnOrder(t *testing.T) {
	calls := twoListCodex(t, liveCatalog(t))
	res, err := fresh().lookup(context.Background(), codex(), mustCatalog(t))
	if err != nil || res.Builtin {
		t.Fatalf("err %v builtin %v", err, res.Builtin)
	}
	want := []string{"gpt-6.2-sol", "gpt-6.2-astra", "gpt-6.1-terra", "gpt-6.1-sol", "gpt-6-astra", "gpt-6-sol", "gpt-6-luna", "gpt-5.6-luna"}
	if !slices.Equal(res.Names, want) || len(res.Models) != len(want) {
		t.Fatalf("names %q models %d", res.Names, len(res.Models))
	}
	if m := res.Models[0]; m.Name != "gpt-6.2-sol" || m.Shown() != "GPT-6.2-Sol" || m.DefaultEffort != "low" {
		t.Errorf("first %+v", m)
	}
	if got := callsOf(t, calls); !slices.Equal(got, []string{"debug models"}) {
		t.Errorf("calls %q", got)
	}
}

func TestListedFallsBackToTheBuiltInListAndSaysSo(t *testing.T) {
	cases := map[string]string{
		"exit":  "echo 'cannot refresh' >&2; exit 1",
		"junk":  "echo 'not json'",
		"large": "head -c 3000000 /dev/zero",
	}
	for name, live := range cases {
		t.Run(name, func(t *testing.T) {
			calls := twoListCodex(t, live)
			res, err := fresh().lookup(context.Background(), codex(), mustCatalog(t))
			if err != nil || !res.Builtin || !slices.Contains(res.Names, "gpt-5.5") || slices.Contains(res.Names, "gpt-6.2-sol") {
				t.Fatalf("err %v builtin %v names %q", err, res.Builtin, res.Names)
			}
			if got := callsOf(t, calls); !slices.Equal(got, []string{"debug models", "debug models --bundled"}) {
				t.Errorf("calls %q", got)
			}
		})
	}
}

func TestListedFallsBackWhenTheRefreshTimesOut(t *testing.T) {
	twoListCodex(t, "exec sleep 30")
	l := fresh()
	l.timeout = 0
	cat := mustCatalog(t)
	cat.Timeout = 300 * time.Millisecond
	start := time.Now()
	res, err := l.lookup(context.Background(), codex(), cat)
	if err != nil || !res.Builtin || len(res.Names) == 0 {
		t.Fatalf("err %v builtin %v names %q", err, res.Builtin, res.Names)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("took %v", took)
	}
}

func TestListedKeepsAnEmptyRefreshedListWithoutFallingBack(t *testing.T) {
	calls := twoListCodex(t, "printf '%s' '{\"models\":[{\"slug\":\"x\",\"visibility\":\"hide\"}]}'")
	_, err := fresh().lookup(context.Background(), codex(), mustCatalog(t))
	if !errors.Is(err, ErrNoModels) {
		t.Fatalf("err %v", err)
	}
	if got := callsOf(t, calls); len(got) != 1 {
		t.Errorf("calls %q", got)
	}
}

func TestListedGivesTheRefreshErrorWhenBothFail(t *testing.T) {
	codexStandIn(t, "if [ \"$3\" = --bundled ]; then exit 5; fi; echo 'refresh failed' >&2; exit 2")
	_, err := fresh().lookup(context.Background(), codex(), mustCatalog(t))
	var ee *ExitError
	if !errors.As(err, &ee) || ee.Code != 2 || ee.Stderr != "refresh failed" {
		t.Fatalf("err %v", err)
	}
}

func TestEffortsKeepOnlyLevelsTheStartTakes(t *testing.T) {
	k := codex()
	luna := Model{Name: "gpt-6-luna", Efforts: []string{"low", "medium", "high", "xhigh", "max", "turbo"}}
	sol := Model{Name: "gpt-6-sol", Efforts: []string{"low", "ultra"}}
	if got := Efforts(k, luna); !slices.Equal(got, []string{"low", "medium", "high", "xhigh", "max"}) {
		t.Errorf("luna %q", got)
	}
	if got := AnyEfforts(k, []Model{sol, luna}); !slices.Equal(got, []string{"low", "medium", "high", "xhigh", "max", "ultra"}) {
		t.Errorf("any %q", got)
	}
}

func TestFreshAsksEveryTime(t *testing.T) {
	calls := twoListCodex(t, liveCatalog(t))
	for range 2 {
		if _, err := Fresh(context.Background(), codex()); err != nil {
			t.Fatal(err)
		}
	}
	if got := callsOf(t, calls); len(got) != 2 {
		t.Errorf("calls %q", got)
	}
	if _, err := Fresh(context.Background(), programs.ByID(programs.IDClaudeCode)); !errors.Is(err, ErrNoCommand) {
		t.Errorf("Claude Code: %v", err)
	}
}

func TestCachedResultsDoNotShareTheirLevels(t *testing.T) {
	twoListCodex(t, liveCatalog(t))
	l := fresh()
	a, err := l.lookup(context.Background(), codex(), mustCatalog(t))
	if err != nil {
		t.Fatal(err)
	}
	a.Models[0].Efforts[0] = "changed"
	b, _ := l.lookup(context.Background(), codex(), mustCatalog(t))
	if b.Models[0].Efforts[0] != "low" {
		t.Errorf("cache changed: %q", b.Models[0].Efforts)
	}
}
