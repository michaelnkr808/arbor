package pipeline

import (
	"strings"
	"testing"
	"time"
)

var crewNow = time.Date(2026, 12, 17, 10, 0, 0, 0, time.Local)

func crewFacts() Facts {
	return Facts{
		Now:      crewNow,
		Projects: []Project{{ID: "p1", Name: "web", Repo: "o/web", Git: GitYes}, {ID: "p2", Name: "garden", Git: GitNo}},
		Agents: []Agent{
			{Key: "boss", ProjectID: "p1", Name: "boss", Role: "lead", State: StateIdle},
			{Key: "w1", ProjectID: "p1", Name: "w1", Role: "worker", LeadKey: "boss", Branch: "feat", State: StateWorking},
			{Key: "rev", ProjectID: "p1", Name: "rev", Role: "worker", LeadKey: "boss", Branch: "rev-branch", State: StateWorking},
			{Key: "tst", ProjectID: "p1", Name: "tst", Role: "worker", LeadKey: "boss", Branch: "tst-branch", State: StateIdle},
			{Key: "asker", ProjectID: "p1", Name: "asker", Role: "agent", State: StateNeedsYou},
		},
		PRs: []PR{
			{Repo: "o/web", Number: 12, Title: "feature", HeadRef: "feat", ProjectID: "p1"},
			{Repo: "o/web", Number: 30, Title: "lonely", HeadRef: "other", ProjectID: "p1"},
		},
		GH: GH{Status: GHOK, ReadAt: crewNow, GoodAt: crewNow},
		Helpers: []HelperFact{
			{ProjectID: "p1", Key: "rev", Task: "review #12", PRs: []int{12}},
			{ProjectID: "p1", Key: "tst", Task: "test #12", Test: true, PRs: []int{12}},
		},
	}
}

func itemNamed(t *testing.T, b Board, prefix string) Item {
	t.Helper()
	for _, it := range b.Items() {
		if strings.HasPrefix(it.Name(), prefix) {
			return it
		}
	}
	t.Fatalf("no %q on the board", prefix)
	return Item{}
}

func crewWords(crew []Member) string {
	var out []string
	for _, m := range crew {
		out = append(out, m.Agent.Key+"="+m.Role)
	}
	return strings.Join(out, " ")
}

func TestCrewIsTheWorkersHelpersAndLead(t *testing.T) {
	f := crewFacts()
	b := BuildFlow(f)[0]
	crew := CrewOf(b, f)
	if got := crewWords(crew[itemNamed(t, b, "#12").ID]); got != "w1=worker rev=reviewer tst=tester boss=lead" {
		t.Errorf("#12's crew is %q", got)
	}
	if got := crewWords(crew[itemNamed(t, b, "#30").ID]); got != "" {
		t.Errorf("a pull request nobody is on has a crew %q", got)
	}
	if got := crewWords(crew[itemNamed(t, b, "rev-branch").ID]); got != "rev=worker boss=lead" {
		t.Errorf("the reviewer's own branch has the crew %q", got)
	}
}

func TestChosenIsTheKeyThenTheWorksOwnAgent(t *testing.T) {
	lead := Member{Agent: Agent{Key: "boss", State: StateNeedsYou}, Role: "lead"}
	crew := []Member{{Agent: Agent{Key: "a"}, Own: true}, {Agent: Agent{Key: "b", State: StateNeedsYou}, Own: true}, lead}
	for _, c := range []struct {
		key  string
		want int
	}{{"boss", 2}, {"a", 0}, {"", 1}, {"gone", 1}} {
		if got := Chosen(crew, c.key); got != c.want {
			t.Errorf("Chosen(%q) = %d, want %d", c.key, got, c.want)
		}
	}
	if got := Chosen([]Member{{Agent: Agent{Key: "w1", State: StateWorking}, Own: true}, lead}, ""); got != 0 {
		t.Errorf("a lead that asks took the work from its worker: %d", got)
	}
	if got := Chosen([]Member{{Agent: Agent{Key: "rev", State: StateNeedsYou}, Role: "reviewer"}, {Agent: Agent{Key: "w1"}, Own: true}}, ""); got != 1 {
		t.Errorf("a reviewer that asks took the work from its worker: %d", got)
	}
	if got := Chosen(nil, "a"); got != -1 {
		t.Errorf("with nobody on it: %d", got)
	}
}

func TestCrewMarksTheWorksOwnAgents(t *testing.T) {
	f := crewFacts()
	f.Agents[0].State = StateNeedsYou
	b := BuildFlow(f)[0]
	crew := CrewOf(b, f)[itemNamed(t, b, "#12").ID]
	var own []string
	for _, m := range crew {
		if m.Own {
			own = append(own, m.Agent.Key)
		}
	}
	if got := strings.Join(own, " "); got != "w1" {
		t.Errorf("own agents of #12: %q", got)
	}
	if at := Chosen(crew, ""); at < 0 || crew[at].Agent.Key != "w1" {
		t.Errorf("the asking lead is the default on its worker's #12: %d", at)
	}
}

func TestNeedsAreAlwaysOnTheDiagramOnce(t *testing.T) {
	f := crewFacts()
	f.Agents = append(f.Agents, Agent{Key: "w9", ProjectID: "p1", Name: "w9", Role: "worker", LeadKey: "boss", Branch: "stuck", State: StateNeedsYou})
	boards := BuildFlow(f)
	before := len(boards[0].Items())
	needs := []Need{
		{Key: "agent:asker", ProjectID: "p1", Name: "asker", Line: "may I?", When: crewNow, AgentKey: "asker"},
		{Key: "agent:w9", ProjectID: "p1", Name: "w9", AgentKey: "w9"},
		{Key: "request:r1", ProjectID: "p1", Name: "boss asks for a tester", RequestID: "r1"},
		{Key: "agent:g", ProjectID: "p2", Name: "gardener", AgentKey: "g"},
		{Key: "agent:remote:studio:claude:a", Name: "alpha", AgentKey: "remote:studio:claude:a"},
		{Key: "agent:remote:studio:claude:b", ProjectID: "elsewhere", Name: "beta", AgentKey: "remote:studio:claude:b"},
	}
	out := WithNeeds(boards, needs, f.Agents)
	if len(boards[0].Items()) != before {
		t.Error("WithNeeds changed the boards it was given")
	}
	if len(out) != 3 || !out[2].Elsewhere || out[2].Project.Name != ElsewhereName {
		t.Fatalf("boards %d, the last one %+v", len(out), out[len(out)-1].Project)
	}
	var web []string
	for _, it := range out[0].Items() {
		if it.Block == NeedsYou {
			web = append(web, it.Label()+":"+it.Mark())
		}
	}
	if got := strings.Join(web, ","); got != "stuck:◆,asker:◆,boss asks for a tester:◆" {
		t.Errorf("web's needs you: %q", got)
	}
	if out[0].Flow.Waiting != boards[0].Flow.Waiting+2 {
		t.Errorf("you count %d waiting, was %d", out[0].Flow.Waiting, boards[0].Flow.Waiting)
	}
	garden := out[1].Items()
	if len(garden) != 1 || garden[0].Need == nil || garden[0].Agents[0].Key != "g" || garden[0].Agents[0].State != StateNeedsYou {
		t.Errorf("a project with no git repository lost its need: %+v", garden)
	}
	var far []string
	for _, it := range out[2].Items() {
		far = append(far, it.Label())
	}
	if got := strings.Join(far, ","); got != "alpha,beta" {
		t.Errorf("other computers: %q", got)
	}
	crew := CrewOf(out[0], f)
	if got := crewWords(crew[NeedItemID("agent:asker")]); got != "asker=agent" {
		t.Errorf("the asker's crew %q", got)
	}
	if got := crewWords(crew[NeedItemID("request:r1")]); got != "" {
		t.Errorf("a request has a crew %q", got)
	}
}
