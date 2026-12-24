package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/inboxview"
)

func pipeExported(t *testing.T, m *Model) string {
	t.Helper()
	feed(m, pressCmd(m, "e"))
	files, err := filepath.Glob(filepath.Join(m.ws.ExportsDir(), "pipeline-*.txt"))
	if err != nil || len(files) != 1 {
		t.Fatalf("exported %v %v (notice %q)", files, err, m.notice)
	}
	b, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestADraftFromGitHubIsShownAsADraft(t *testing.T) {
	sc := pipeScene(t)
	m := sc.m
	pull := strings.Replace(flowPR("7", "first things", "arbor/first", []string{flowH1}), `"isDraft": false`, `"isDraft": true`, 1)
	alone := strings.Replace(flowPR("9", "the inbox", "fix-x", []string{flowK1}), `"isDraft": false`, `"isDraft": true`, 1)
	p := inboxview.Poller{
		LookPath: func(string) (string, error) { return "/fake/gh", nil },
		RepoOf:   func(context.Context, string) string { return "o/web" },
		Flow:     true,
		Run: func(_ context.Context, _, _ string, args ...string) ([]byte, error) {
			if strings.Contains(strings.Join(args, " "), "--state open") {
				return []byte("[" + pull + "," + alone + "]"), nil
			}
			return []byte("[]"), nil
		},
	}
	m.inbox.PRs = p.Poll(context.Background(), []inboxview.Project{{ID: sc.a.ID, Name: sc.a.Name, Dir: sc.a.Path}})
	team, _, _, _ := m.pipelineTeam()
	found := false
	for _, c := range team.Chips {
		if c.Item.PR != nil && c.Item.PR.Number == 7 {
			found = true
			if c.Text != "#7 draft" || !c.Pending {
				t.Errorf("the chip: %+v", c)
			}
		}
	}
	if !found {
		t.Fatalf("no chip for #7: %+v", team.Chips)
	}
	chips := map[string]bool{}
	for _, r := range m.pipelineStatus().Rows {
		chips[r.Chip] = true
	}
	if chips["#7 working"] || chips["#7 review"] {
		t.Errorf("the rows' chips: %v", chips)
	}
	if s := pipeExported(t, m); !strings.Contains(s, "#9 the inbox · draft") || strings.Contains(s, "#9 the inbox · in review") {
		t.Errorf("the picture's list of work:\n%s", s)
	}
}
