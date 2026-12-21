package app

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/inboxview"
)

// pipeScene is the key scene with work in flight: the lead bg-one's first
// worker runs in a worktree of its own on arbor/first, which has a draft pull
// request, and a second pull request (#9, ready for review) has nobody on
// it. The page is open.
func pipeScene(t *testing.T) *keyScene {
	t.Helper()
	sc := oneSceneKeys(t, 120, 34)
	m := sc.m
	lead := m.agents.Inner().Crews["ag000001"]
	lead.Workers = append([]crew.Worker(nil), lead.Workers...)
	lead.Workers[0].WorktreePath = t.TempDir()
	lead.Workers[0].WorktreeBranch = "arbor/first"
	m.agents.Inner().Crews["ag000001"] = lead
	feed(m, command(m, "pipeline"))
	pipeFakePRs(m, sc.a.ID)
	m.View()
	if m.one.overlay != ovPipeline {
		t.Fatalf(":pipeline did not open the page (notice %q)", m.notice)
	}
	return sc
}

// pipeFakePRs puts a pull request read in place, as the inbox's read leaves
// it.
func pipeFakePRs(m *Model, projectID string) {
	now := m.oneNow()
	m.inbox.PRs = inboxview.PRResult{At: now, Repos: map[string]string{projectID: "o/web"}, PRs: []inboxview.PR{
		{Repo: "o/web", Number: 7, Title: "first things", URL: "https://github.com/o/web/pull/7", HeadRef: "arbor/first", Draft: true, ProjectID: projectID, Updated: now.Add(-time.Hour)},
		{Repo: "o/web", Number: 9, Title: "the inbox", URL: "https://github.com/o/web/pull/9", HeadRef: "fix-x", ProjectID: projectID, Updated: now.Add(-2 * time.Hour)},
	}}
}

// pipeSelect selects the box that carries the piece of work whose name
// starts with name: its agent's, or the step it waits in when nobody is on it.
func pipeSelect(t *testing.T, m *Model, name string) {
	t.Helper()
	team, _, _, _ := m.pipelineTeam()
	for _, c := range team.Chips {
		if strings.HasPrefix(c.Item.Name(), name) && c.From != "" && !strings.HasPrefix(c.From, "\x00") {
			m.pipe.box, m.pipe.boxAt, m.pipe.boxName = c.From, team.Index(c.From), team.Name(c.From)
			return
		}
	}
	for _, s := range team.Steps() {
		for _, it := range s.Items {
			if strings.HasPrefix(it.Name(), name) {
				m.pipe.box, m.pipe.boxAt, m.pipe.boxName = s.ID, team.Index(s.ID), s.Name
				return
			}
		}
	}
	t.Fatalf("no %q on the diagram", name)
}

// Opening the page reads as Tab does, plus the flow fields and today's
// merges.
func TestPipelineAddsNoGitHubCall(t *testing.T) {
	calls := func(open func(m *Model) tea.Cmd) []string {
		sc := oneSceneKeys(t, 120, 30)
		m := sc.m
		var mu sync.Mutex
		var got []string
		m.inboxPoller = &inboxview.Poller{
			LookPath: func(string) (string, error) { return "/fake/gh", nil },
			RepoOf:   func(context.Context, string) string { return "o/web" },
			FolderIn: func(context.Context, string) (string, bool) { return ".", true },
			Run: func(_ context.Context, _, _ string, args ...string) ([]byte, error) {
				mu.Lock()
				got = append(got, strings.Join(args, " "))
				mu.Unlock()
				if args[0] == "auth" {
					return nil, nil
				}
				return []byte("[]"), nil
			},
		}
		feed(m, open(m))
		mu.Lock()
		defer mu.Unlock()
		return got
	}
	tab := calls(func(m *Model) tea.Cmd { return pressCmd(m, "tab") })
	page := calls(func(m *Model) tea.Cmd { return command(m, "pipeline") })
	want := strings.ReplaceAll(strings.Join(tab, "\n"), inboxview.PRFields, inboxview.PRFlowFields+"\npr list -R o/web --state merged --search "+inboxview.MergedSearch(time.Now())+" --limit 11 --json "+inboxview.PRMergedFields)
	if len(tab) == 0 || strings.Join(page, "\n") != want {
		t.Errorf("the page's gh calls differ from Tab's:\npage %q\ntab  %q", page, tab)
	}
}

// W and the backtick are the two keys the page hands on, as every page does:
// they close it, and what they then do is what they do on the list. The page
// itself has acted on no agent when they arrive.
func TestPipelineWAndBacktickLeaveThePage(t *testing.T) {
	for _, key := range []string{nextUpKey, flipKey} {
		sc := pipeScene(t)
		m := sc.m
		tmux := len(sc.tmuxCalls(t))
		if cmd, ok := m.oneOverlayKey(keyOf(key)); cmd != nil || ok {
			t.Errorf("%q: the page kept it (ok %v) or acted (cmd %v)", key, ok, cmd != nil)
		}
		if m.one.overlay != ovNone || len(sc.tmuxCalls(t)) != tmux {
			t.Errorf("%q: the page did not close cleanly: overlay %q", key, m.one.overlay.name())
		}
	}
}

// Enter does what the list's Enter does on the work's agent and the page
// stays open; on work nobody is on it says so and stays.
func TestPipelineEnterGoesToTheAgent(t *testing.T) {
	sc := pipeScene(t)
	m := sc.m
	pipeSelect(t, m, "#9")
	press(m, "enter")
	if m.one.overlay != ovPipeline || !strings.Contains(m.notice, "Nobody is on #9") {
		t.Errorf("Enter on work nobody is on: overlay %q, notice %q", m.one.overlay.name(), m.notice)
	}
	list := pipeScene(t)
	press(list.m, "esc")
	if !list.m.agents.PointAtPipelineAgent("worker:ag000001:w1", "claude:ag000001") {
		t.Fatal("the worker is not on the list")
	}
	list.m.one.onPinned = false
	listTmux := len(list.tmuxCalls(t))
	pressCmd(list.m, "enter")
	listRow, _ := list.m.agents.CursorRow()
	tmux := len(sc.tmuxCalls(t))
	pipeSelect(t, m, "#7")
	pressCmd(m, "enter")
	row, _ := m.agents.CursorRow()
	if m.one.overlay != ovPipeline || row.Key != listRow.Key {
		t.Errorf("Enter: overlay %q, cursor on %q, the list's Enter put it on %q", m.one.overlay.name(), row.Key, listRow.Key)
	}
	if m.agents.IsShown() != list.m.agents.IsShown() || len(sc.tmuxCalls(t))-tmux != len(list.tmuxCalls(t))-listTmux {
		t.Errorf("Enter did not do what the list's Enter does: shown %v", m.agents.IsShown())
	}
}

// o opens the selected work's pull request in the browser.
func TestPipelineOOpensThePullRequest(t *testing.T) {
	m := pipeScene(t).m
	var opened []string
	m.inboxOpener = func(_ context.Context, url string) error {
		opened = append(opened, url)
		return nil
	}
	pipeSelect(t, m, "#9")
	feed(m, pressCmd(m, "o"))
	if len(opened) != 1 || opened[0] != "https://github.com/o/web/pull/9" {
		t.Errorf("opened %q (notice %q)", opened, m.notice)
	}
}

// The page reads again while it is open and stops when it closes.
func TestPipelineReadsAgainOnlyWhileOpen(t *testing.T) {
	m := pipeScene(t).m
	gen := m.pipe.gen
	if cmd, _ := m.pipelineUpdate(pipelineTickMsg{gen: gen}); cmd == nil {
		t.Error("a tick of the open page read nothing")
	}
	m.pipe.reading = false
	press(m, "esc")
	if cmd, _ := m.pipelineUpdate(pipelineTickMsg{gen: gen}); cmd != nil {
		t.Error("a tick after the page closed read again")
	}
}
