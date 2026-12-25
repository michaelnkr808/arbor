package app

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/inboxview"
	"github.com/michaelnkr808/arbor/internal/pipeline"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func pipelineHintWords(m *Model) string {
	var words []string
	for _, h := range m.pipelineReadHints() {
		words = append(words, h.Text())
	}
	return strings.Join(words, "   ")
}

func pagePanel(m *Model) string {
	_, after, _ := strings.Cut(oneScreenText(m), "▸ ")
	var out []string
	for i, l := range strings.Split(after, "\n") {
		l = strings.TrimSpace(strings.Trim(strings.TrimSpace(l), "│"))
		if i > 0 && (l == "" || strings.HasPrefix(l, "◆ needs you")) {
			break
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

func TestTheSummaryFollowsTheSelectionAndReadsAWorkersOwnWords(t *testing.T) {
	sc := flowTeamScene(t)
	m := sc.m
	now := m.oneNow()
	path := filepath.Join(t.TempDir(), "agent-first.jsonl")
	line := `{"type":"assistant","timestamp":"` + now.Add(-14*time.Minute).UTC().Format("2006-01-02T15:04:05.000Z") + `","message":{"id":"a","content":[{"type":"text","text":"The form saves. Now the footer."}]}}` + "\n"
	if err := os.WriteFile(path, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	in := m.agents.Inner()
	lead := in.Crews["ag000001"]
	lead.Workers = append([]crew.Worker(nil), lead.Workers...)
	lead.Workers[0].Transcript = path
	lead.Workers[1].Description = "Tidy the guide"
	in.Crews["ag000001"] = lead
	m.pipe.reading = false
	feed(m, m.pipelineRead())
	flowTeamBox(t, m, "first")
	if got := pagePanel(m); !strings.HasPrefix(got, "first · ") || !strings.HasSuffix(got, "\nThe form saves. Now the footer. (14m ago)") {
		t.Errorf("the worker's own words: %q", got)
	}
	seen := map[string]bool{}
	team, _, _, _ := m.pipelineTeam()
	for range team.Nodes {
		press(m, "j")
		n, ok := team.Node(m.pipe.box)
		if !ok {
			t.Fatalf("no box %q", m.pipe.box)
		}
		seen[n.ID] = true
		got := pagePanel(m)
		if n.Kind != pipeline.NodeStep && n.Kind != pipeline.NodeYou && (!strings.HasPrefix(got, n.Name+" · ") || !strings.Contains(got, "\n")) {
			t.Errorf("after j on %s: %q", n.Name, got)
		}
	}
	if len(seen) < 4 {
		t.Errorf("j reached only %d boxes", len(seen))
	}
}

func TestTheSummaryWorksForAnAgentOfEveryProgram(t *testing.T) {
	d := newQuietDesk(t)
	d.quietPoll(t, 0)
	m := d.m
	in := m.agents.Inner()
	in.CodexPanes, in.OpenCodePanes, in.BasicPanes = nil, nil, nil
	in.Last, in.LastAt = map[string]string{}, map[string]time.Time{}
	for i, k := range programs.All() {
		if k.IsClaudeCode() {
			continue
		}
		p := agentsview.CodexPane{Name: "pane-" + k.ID, State: agentsview.CodexIdle, PaneID: "%9" + string(rune('0'+i)), Path: d.a.Path, Runtime: k.Runtime, Created: d.now}
		p.ProjectID, p.ProjectName, p.Found = d.a.ID, d.a.Name, true
		switch {
		case k.IsOpenCode():
			in.OpenCodePanes = append(in.OpenCodePanes, p)
		case k.Limited():
			in.BasicPanes = append(in.BasicPanes, p)
		default:
			in.CodexPanes = append(in.CodexPanes, p)
		}
	}
	for _, r := range m.agents.AgentRows() {
		k := programs.ByID(strings.TrimPrefix(r.Name, "pane-"))
		if r.Name == "arbor-live-one" || k.Lacks(programs.LastMessage) == "" {
			in.Last[r.Key], in.LastAt[r.Key] = "Words of "+r.Name+".", m.oneNow()
		}
	}
	said := func() map[string]pipeline.Said {
		out := map[string]pipeline.Said{}
		m.pipe.project = d.a.ID
		boards, facts := m.pipelineBoards()
		for _, b := range boards {
			for _, n := range pipeline.BuildTeam(m.pipelineTeamFacts(b, facts)).Nodes {
				out[n.Name] = n.Said
			}
		}
		return out
	}
	got := said()
	for _, k := range programs.All() {
		name := "pane-" + k.ID
		if k.IsClaudeCode() {
			name = "arbor-live-one"
		}
		want := pipeline.Said{Kind: pipeline.SaidWords, Text: "Words of " + name + ".", At: m.oneNow()}
		if reason := k.Lacks(programs.LastMessage); reason != "" {
			want = pipeline.Said{Kind: pipeline.SaidUnread, Text: reason}
		}
		if s, ok := got[name]; !ok || s.Kind != want.Kind || s.Text != want.Text {
			t.Errorf("%s: %+v (on the page %v), want %+v", k.Name, s, ok, want)
		}
	}
	in.Last = map[string]string{}
	m.pipe.tasks = map[string]string{}
	for _, k := range programs.All() {
		m.pipe.tasks[workerTaskKey(d.a.ID, "pane-"+k.ID)] = "Task of " + k.Name
	}
	got = said()
	for _, k := range programs.All() {
		if k.IsClaudeCode() {
			continue
		}
		if s := got["pane-"+k.ID]; s.Kind != pipeline.SaidTask || s.Text != "Task of "+k.Name {
			t.Errorf("%s with only a task: %+v", k.Name, s)
		}
	}
}

func TestAStartedWorkersTaskComesFromItsRequest(t *testing.T) {
	m := flowTeamScene(t).m
	dir := filepath.Join(m.ws.Home(), workspace.RequestsDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	now := m.oneNow()
	for i, r := range []workspace.Request{
		{Kind: workspace.RequestWorker, State: workspace.RequestStarted, Outcome: "w1", Task: "the older task", Decided: now.Add(-time.Hour)},
		{Kind: workspace.RequestWorker, State: workspace.RequestStarted, Outcome: "w1", Task: "fix the flaky test", Decided: now},
		{Kind: workspace.RequestWorker, State: workspace.RequestDeclined, Outcome: "w2", Task: "not started"},
		{Kind: workspace.RequestSpecialist, State: workspace.RequestStarted, Outcome: "w3", Task: "not a worker"},
	} {
		r.ID, r.ProjectID = "r20261223-10000"+string(rune('1'+i))+"-abcdef", "p1"
		data, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		if !workspace.ValidRequestID(r.ID) {
			t.Fatalf("%s is not a request id", r.ID)
		}
		if err := os.WriteFile(filepath.Join(dir, r.ID+".json"), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got := workerTasks(m.ws)
	if len(got) != 1 || got[workerTaskKey("p1", "w1")] != "fix the flaky test" {
		t.Errorf("%q", got)
	}
}

func TestAnAgentWhoseConversationIsNotKnownSaysSoOnEveryProgram(t *testing.T) {
	for _, k := range programs.All() {
		lost := pipelineUnread(k, agentsview.PipelineAgent{Unread: agentsview.UnreadLost}, true)
		want := "Arbor can't tell which " + k.Name + " conversation is this agent's"
		if reason := k.Lacks(programs.LastMessage); reason != "" {
			want = reason
		}
		if lost != want {
			t.Errorf("%s: %q, want %q", k.Name, lost, want)
		}
	}
	worker := agentsview.PipelineAgent{Row: agentsview.Row{Worker: true}}
	claude := programs.ByID(programs.IDClaudeCode)
	if got := pipelineUnread(claude, worker, false); got != "not read yet" {
		t.Errorf("a worker before the page's first read: %q", got)
	}
	if got := pipelineUnread(claude, worker, true); got != "" {
		t.Errorf("a worker read with nothing said: %q", got)
	}
}

func TestTheTieToAPullRequestIsKeptWhileThePageRuns(t *testing.T) {
	m := &Model{}
	work := &pipeline.BranchWork{On: "worktree-x"}
	pr := &pipeline.PR{Number: 7, HeadRef: "site"}
	m.pipelineKeepPushed([]pipeline.Board{{Blocks: []pipeline.BlockItems{{Items: []pipeline.Item{
		{ID: "a", PR: pr, Linked: true, Agents: []pipeline.Agent{{Key: "k1", Work: work}, {Key: "k2"}}},
		{ID: "b", PR: pr, Agents: []pipeline.Agent{{Key: "k3", Work: work}}},
	}}}}})
	if len(m.pipe.pushed) != 1 || m.pipe.pushed[pipelinePushedKey("k1", "worktree-x")] != "site" {
		t.Errorf("%q", m.pipe.pushed)
	}
}

func TestAWorkersPullRequestUnderAnotherNameIsOnItsBox(t *testing.T) {
	sc := flowTeamScene(t)
	m := sc.m
	repo := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q", "-b", "main")
	git("commit", "-q", "--allow-empty", "-m", "base")
	git("checkout", "-q", "-b", "first")
	base := git("rev-parse", "HEAD")
	in := m.agents.Inner()
	lead := in.Crews["ag000001"]
	lead.Workers = append([]crew.Worker(nil), lead.Workers...)
	lead.Workers[0].WorktreePath, lead.Workers[0].WorktreeBranch = repo, "first"
	in.Crews["ag000001"] = lead
	look := func(head string) string {
		t.Helper()
		m.inbox.PRs = inboxview.PRResult{At: m.oneNow(), Flow: true, Repos: map[string]string{sc.a.ID: "o/web"}, PRs: []inboxview.PR{
			{Repo: "o/web", Number: 77, Title: "summary", HeadRef: "pipeline-summary", ProjectID: sc.a.ID, Updated: m.oneNow(),
				Pull: &pipeline.GHPull{Number: 77, HeadRefOid: head, Commits: []pipeline.GHCommit{{Oid: head}}}},
		}}
		m.pipe.reading = false
		feed(m, m.pipelineRead())
		box := flowTeamBox(t, m, "first")
		team, _, _, _ := m.pipelineTeam()
		var chips []string
		for _, c := range team.Chips {
			if c.From == box.ID || c.To == box.ID {
				chips = append(chips, c.Text)
			}
		}
		return strings.Join(chips, "|")
	}
	if got := look(base); got != "" {
		t.Errorf("a branch that only starts at #77: %q", got)
	}
	git("commit", "-q", "--allow-empty", "-m", "mine")
	mine := git("rev-parse", "HEAD")
	if got := look(strings.Repeat("9", 40)); got != "no PR yet" {
		t.Errorf("its own commit, not pushed: %q", got)
	}
	git("commit", "-q", "--allow-empty", "-m", "ahead")
	if got := look(mine); !strings.HasPrefix(got, "#77") {
		t.Errorf("a commit ahead of its pull request: %q", got)
	}
	if got := look(strings.Repeat("8", 40)); !strings.HasPrefix(got, "#77") {
		t.Errorf("after GitHub moved the head: %q", got)
	}
}

func TestThePageSaysWhenItCannotTellWhichConversationIsAnAgents(t *testing.T) {
	m := flowTeamScene(t).m
	flowTeamBox(t, m, "arbor-live-one")
	if got := pagePanel(m); !strings.HasSuffix(got, "\nArbor can't tell which Claude Code conversation is this agent's") {
		t.Errorf("%q", got)
	}
}

func TestAMessageShowsAboveTheOldWordsOfEveryProgramUntilItSpeaks(t *testing.T) {
	for _, k := range programs.All() {
		d := newQuietDesk(t)
		d.quietPoll(t, 0)
		m := d.m
		now := m.oneNow()
		in := m.agents.Inner()
		name := "arbor-live-one"
		if !k.IsClaudeCode() {
			name = "pane-" + k.ID
			p := agentsview.CodexPane{Name: name, State: agentsview.CodexIdle, PaneID: "%91", Path: d.a.Path, Runtime: k.Runtime, Created: now.Add(-time.Hour)}
			p.ProjectID, p.ProjectName, p.Found = d.a.ID, d.a.Name, true
			switch {
			case k.IsOpenCode():
				in.OpenCodePanes = []agentsview.CodexPane{p}
			case k.Limited():
				in.BasicPanes = []agentsview.CodexPane{p}
			default:
				in.CodexPanes = []agentsview.CodexPane{p}
			}
		}
		key := ""
		for _, r := range m.agents.AgentRows() {
			if r.Name == name {
				key = r.Key
			}
		}
		reads := k.Lacks(programs.LastMessage) == ""
		in.Last, in.LastAt, in.Unread = map[string]string{}, map[string]time.Time{}, nil
		if reads {
			in.Last[key], in.LastAt[key] = "Old words.", now.Add(-5*time.Minute)
		}
		in.Answer.Held.Passes = map[string][]workspace.Delivered{d.a.ID: {{ID: "d1", From: "tester", To: name, At: now.Add(-2 * time.Minute)}, {ID: "d2", From: name, To: "tester", At: now.Add(-time.Minute)}}}
		node := func() pipeline.TeamNode {
			t.Helper()
			m.pipe.project = d.a.ID
			boards, facts := m.pipelineBoards()
			for _, b := range boards {
				for _, n := range pipeline.BuildTeam(m.pipelineTeamFacts(b, facts).WithoutPasses()).Nodes {
					if n.Name == name {
						return n
					}
				}
			}
			t.Fatalf("%s: no box", k.Name)
			return pipeline.TeamNode{}
		}
		if n := node(); n.Got.Text != "tester" || !n.Got.At.Equal(now.Add(-2*time.Minute)) || reads && n.Said.Text != "Old words." {
			t.Errorf("%s: got %+v beside %+v", k.Name, n.Got, n.Said)
		}
		if !reads {
			continue
		}
		in.LastAt[key] = now
		if n := node(); n.Got.Text != "" {
			t.Errorf("%s spoke since, yet %+v", k.Name, n.Got)
		}
	}
}
