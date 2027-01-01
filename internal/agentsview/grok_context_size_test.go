package agentsview

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

func grokRowSize(t *testing.T, screen string) (string, string) {
	t.Helper()
	const id = "5b6c7d8e-4444-4abc-9def-0123456789ab"
	home := t.TempDir()
	usage := tokens.GrokUsageFile(home, id)
	if err := os.MkdirAll(filepath.Dir(usage), 0o700); err != nil {
		t.Fatal(err)
	}
	body := `{"session":{"inputTokens":973051,"outputTokens":426},"turns":[{"inputTokens":973051,"outputTokens":426,"totalTokens":973477,"modelCalls":4}]}`
	if err := os.WriteFile(usage, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	k := programs.ByID(programs.IDGrok)
	pane := CodexPane{Name: "gk", Path: "/work/g", Runtime: k.Runtime}
	pane.takeNote(k.Program, screenLook(k.Program)(screen))
	panes := []CodexPane{pane}
	into := map[string]tokens.Figure{}
	mergePrograms(readPrograms(&tokens.Cache{}, programTargets(home, nil, panes, func(string) string { return id }, nil)), into, map[string]string{})
	mergeScreenSizes(panes, into)
	fig := into[k.RowKey("gk")]
	return fig.Text(), fig.Spent.Text()
}

func TestAGrokRowShowsWhatGrokShows(t *testing.T) {
	for name, c := range map[string]struct{ screen, want string }{
		"the top line":        {"  main /p/t/gk                    245k / 500k │ [Dashboard]\n\n  hello\n", "245k"},
		"with a place":        {"  A name │ main /p/t/g… 245k / 500k │ ‹ 1/2 › │ [Dashboard]\n", "245k"},
		"a new session":       {"  main /p/t/gk                       0 / 500k │ [Dashboard]\n", "0"},
		"under a thousand":    {"  main /p/t/gk                     980 / 500k │ [Dashboard]\n", "980"},
		"with a decimal":      {"  main /p/t/gk                   14.3k / 500k │ [Dashboard]\n", "14k"},
		"millions":            {"  main /p/t/gk                      1.2M / 2M │ [Dashboard]\n", "1.2M"},
		"no screen":           {"", "243k"},
		"a card over the top": {"  Allow this command? 3 / 4\n  > Yes, proceed\n", "243k"},
		"cut on the right":    {"  main /p/t/gk                    245k / 5…\n", "243k"},
		"a cut figure":        {"  main /p/t/gk                    24… / 500k │ [Dashboard]\n", "243k"},
		"no figure":           {"  main /p/t/gk                              [Dashboard]\n", "243k"},
	} {
		size, spent := grokRowSize(t, c.screen)
		if size != c.want || spent != "973k in · 426 out" {
			t.Errorf("%s: %q (%q), want %q", name, size, spent, c.want)
		}
	}
}

func TestEveryProgramWithASizeOnScreenHasItsReader(t *testing.T) {
	for _, k := range programs.All() {
		if k.ScreenSize != (screenSizes[k.ID] != nil) {
			t.Errorf("%s: in the table %v, reader %v", k.Name, k.ScreenSize, screenSizes[k.ID] != nil)
		}
	}
}
