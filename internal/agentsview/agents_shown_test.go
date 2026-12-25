package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

func TestThePollReadsTheSessionAGrokProcessHasOpen(t *testing.T) {
	const own, other = "6f1e2d3c-1111-4abc-8def-0123456789ab", "019b1a2c-0000-7000-8000-00000000000a"
	home := t.TempDir()
	path := tokens.GrokOpenFile(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	list := `[{"session_id":"` + other + `","pid":101},{"session_id":"` + own + `","pid":300}]`
	if err := os.WriteFile(path, []byte(list), 0o600); err != nil {
		t.Fatal(err)
	}
	desk := tmuxdesk.New()
	desk.ReadProcessTable = func(context.Context) (map[int]int, error) {
		return map[int]int{100: 1, 101: 100, 300: 1}, nil
	}
	panes := []CodexPane{{Name: "mine", Runtime: programs.ByID(programs.IDGrok).Runtime, PaneID: "%1", proc: 100}}
	markShownSessions(context.Background(), desk, &shownMemo{}, home, nil, panes, nil, func(string) string { return own }, nil)
	if panes[0].shown != other || panes[0].shownFrom != own {
		t.Errorf("shown %q from %q", panes[0].shown, panes[0].shownFrom)
	}
}

func TestThePollTellsWhichSessionAnOpenCodePaneShows(t *testing.T) {
	home := resumedHome(t)
	panes := []CodexPane{{Name: "mine", Runtime: programs.ByID(programs.IDOpenCode).Runtime, Path: "/work/new", PaneID: "%1", proc: 100}}
	named := map[string]string{"mine": ocSes("C")}
	memo := &shownMemo{}
	for _, c := range []struct{ title, want string }{
		{"OC | Fix the login page", ocSes("C")},
		{"OC | Add the missing tests", ocSes("D")},
		{"OpenCode", ""},
	} {
		seen := &openCodeSeen{named: named, titles: map[string]string{"%1": c.title}}
		markShownSessions(context.Background(), nil, memo, home, panes, nil, named, nil, seen)
		if panes[0].shown != c.want || panes[0].shownFrom != ocSes("C") {
			t.Errorf("%s: shown %q from %q, want %q", c.title, panes[0].shown, panes[0].shownFrom, c.want)
		}
	}

	s, _, alpha, _ := newState(t)
	p := panes[0]
	p.Path, p.ProjectID, p.ProjectName, p.Found, p.shown = alpha.Path, alpha.ID, "alpha", true, ocSes("D")
	s.agents.OpenCodePanes = []CodexPane{p}
	if es := s.TreeEntriesByProject()[alpha.ID]; len(es) != 1 || es[0].ShownConv != ocSes("D") || es[0].ShownConvFrom != ocSes("C") || es[0].ShownConvPID != 100 {
		t.Errorf("entries %+v", es)
	}
}
