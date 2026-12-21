package app

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/inboxview"
)

const (
	flowH1 = "a1b2c3d4e5f6a7b8c9d0a1b2c3d4e5f6a7b8c9d1"
	flowH2 = "a1b2c3d4e5f6a7b8c9d0a1b2c3d4e5f6a7b8c9d2"
	flowK1 = "b1b2c3d4e5f6a7b8c9d0a1b2c3d4e5f6a7b8c9d1"
	flowM1 = "c1b2c3d4e5f6a7b8c9d0a1b2c3d4e5f6a7b8c9d1"
	flowM2 = "c1b2c3d4e5f6a7b8c9d0a1b2c3d4e5f6a7b8c9d2"
)

func flowComment(at, body string) string {
	return `{"id": "c-` + at + `", "author": {"login": "made-up"}, "authorAssociation": "OWNER", "body": "` + body + `", "createdAt": "` + at + `"}`
}

func flowPR(n, title, head string, commits []string, comments ...string) string {
	var cs []string
	for i, c := range commits {
		cs = append(cs, `{"oid": "`+c+`", "committedDate": "2026-12-10T0`+string(rune('1'+i))+`:00:00Z"}`)
	}
	return `{"number": ` + n + `, "title": "` + title + `", "url": "https://github.com/o/web/pull/` + n + `", "updatedAt": "2026-12-10T09:00:00Z",
  "comments": [` + strings.Join(comments, ",") + `], "headRefName": "` + head + `", "isDraft": false, "headRefOid": "` + commits[len(commits)-1] + `",
  "commits": [` + strings.Join(cs, ",") + `], "reviews": [], "statusCheckRollup": []}`
}

var flowOpenJSON = "[" + strings.Join([]string{
	flowPR("12", "parser loop", "parser-loop", []string{flowH1, flowH2},
		flowComment("2026-12-10T05:00:00Z", "Review #12 at "+flowH1+": findings"),
		flowComment("2026-12-10T06:00:00Z", "Review #12 at "+flowH2+": findings"),
		flowComment("2026-12-10T06:30:00Z", "Looked again, notes below")),
	flowPR("13", "key table", "key-table", []string{flowK1},
		flowComment("2026-12-10T05:00:00Z", "Test #13 at "+flowK1+": clean")),
	flowPR("14", "settings reset", "settings-reset", []string{flowM1, flowM2},
		flowComment("2026-12-10T05:00:00Z", "Test #14 at "+flowM1+": findings")),
}, ",") + "]"

func flowPoller(calls *[]string, mu *sync.Mutex) *inboxview.Poller {
	return &inboxview.Poller{
		LookPath: func(string) (string, error) { return "/fake/gh", nil },
		RepoOf:   func(context.Context, string) string { return "o/web" },
		FolderIn: func(context.Context, string) (string, bool) { return ".", true },
		Run: func(_ context.Context, _, _ string, args ...string) ([]byte, error) {
			mu.Lock()
			*calls = append(*calls, strings.Join(args, " "))
			mu.Unlock()
			switch {
			case args[0] == "auth":
				return nil, nil
			case strings.Contains(strings.Join(args, " "), "--state merged"):
				return []byte("[]"), nil
			}
			return []byte(flowOpenJSON), nil
		},
	}
}

func TestPipelineAsksForTheFlowOnlyWhileOpen(t *testing.T) {
	sc := oneSceneKeys(t, 120, 34)
	m := sc.m
	var calls []string
	var mu sync.Mutex
	m.inboxPoller = flowPoller(&calls, &mu)
	feed(m, pressCmd(m, "tab"))
	mu.Lock()
	tab := strings.Join(calls, "\n")
	calls = nil
	mu.Unlock()
	if strings.Contains(tab, "headRefOid") || strings.Contains(tab, "merged") {
		t.Fatalf("Tab asked for the page's fields:\n%s", tab)
	}
	press(m, "tab")
	feed(m, command(m, "pipeline"))
	mu.Lock()
	page := strings.Join(calls, "\n")
	mu.Unlock()
	if !strings.Contains(page, inboxview.PRFlowFields) || !strings.Contains(page, "--state merged") {
		t.Fatalf("opening the page right after Tab's plain read did not read the flow:\n%s", page)
	}
	if !m.inbox.PRs.Flow {
		t.Error("the page's read did not land as a flow read")
	}
	press(m, "esc")
	if m.pipelineFlowDue() || m.pipe.open {
		t.Error("the page still asks for the flow after it closed")
	}
}

func TestPipelineLeadQuestionHasNoMadeUpTime(t *testing.T) {
	sc := oneSceneKeys(t, 120, 34)
	m := sc.m
	asks := blocked("ag000002", "needy", sc.a.Path)
	asks.Waiting = "may I merge #9 now"
	sc.listing(working("ag000001", "bg-one", sc.a.Path), asks)
	sc.poll(t)
	sc.pointAgents(t, "needy", func(r agentsview.Row) bool { return r.Name == "needy" })
	feed(m, command(m, "lead"))
	feed(m, command(m, "pipeline"))
	pipeFakePRs(m, sc.a.ID)
	f := m.pipelineFacts()
	if len(f.Questions) != 1 || f.Questions[0].PRs[0] != 9 {
		t.Fatalf("the lead's question naming #9 was not read: %+v", f.Questions)
	}
	if !f.Questions[0].At.IsZero() {
		t.Errorf("the lead's question carries a time Arbor does not know: %v", f.Questions[0].At)
	}
}
