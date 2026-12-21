package pipeline

import (
	"strings"
	"testing"
	"time"
)

var statusNow = time.Date(2026, 12, 16, 15, 0, 0, 0, time.Local)

func TestDoingTakesTheFirstLineThatIsThere(t *testing.T) {
	at := statusNow.Add(-time.Minute)
	full := TeamAgent{
		Asks:    TeamLine{Text: "Bash command: rm x", At: at},
		Task:    TeamLine{Text: "fix the parser", At: at},
		Message: TeamLine{Text: "→ to tester: run it", At: at},
		Recap:   TeamLine{Text: "the parser works", At: at},
		Last:    TeamLine{Text: "done for now", At: at},
	}
	want := []struct {
		src  LineSource
		text string
	}{
		{LineAsks, "Bash command: rm x"},
		{LineTask, "fix the parser"},
		{LineMessage, "→ to tester: run it"},
		{LineRecap, "the parser works"},
		{LineLast, "done for now"},
		{LineNone, ""},
	}
	a := full
	for i, w := range want {
		l, src := a.Doing()
		if src != w.src || l.Text != w.text {
			t.Errorf("step %d: got %v %q, want %v %q", i, src, l.Text, w.src, w.text)
		}
		switch i {
		case 0:
			a.Asks = TeamLine{Text: "  "}
		case 1:
			a.Task = TeamLine{}
		case 2:
			a.Message = TeamLine{}
		case 3:
			a.Recap = TeamLine{}
		case 4:
			a.Last = TeamLine{}
		}
	}
	if l, _ := full.Doing(); !l.At.Equal(at) {
		t.Errorf("the line lost its time: %v", l.At)
	}
}

func statusFacts() StatusFacts {
	return StatusFacts{
		Now:      statusNow,
		Projects: []Project{{ID: "p1", Name: "web", Lead: "boss"}, {ID: "p2", Name: "garden"}},
		Agents: []TeamAgent{
			{Key: "solo", ProjectID: "p1", Name: "solo", Role: RoleAgent, Word: "idle"},
			{Key: "rev", ProjectID: "p1", Name: "rev", Role: RoleSpecialist, Word: "work", Working: true},
			{Key: "boss", ProjectID: "p1", Name: "boss", Role: RoleLead, Word: "asks", Needs: true, Asks: TeamLine{Text: "merge #203?"}},
			{Key: "lit", ProjectID: "p1", Name: "lit", Role: RoleSpecialist, Word: "idle"},
			{Key: "w1", ProjectID: "p1", Name: "w1", Role: RoleWorker, OwnerKey: "boss", Word: "running", Working: true, Task: TeamLine{Text: "first"}},
			{Key: "w2", ProjectID: "p1", Name: "w2", Role: RoleWorker, OwnerKey: "boss", Word: "BLOCKED", Needs: true},
			{Key: "dig", ProjectID: "p2", Name: "digger", Role: RoleAgent, Word: "work", Working: true},
			{Key: "far", ProjectID: "p9", Name: "far", Role: RoleAgent, Word: "work", Working: true},
		},
		Needs: []StatusNeed{
			{ProjectID: "p1", Name: "boss", Line: "merge #203?", When: statusNow.Add(-2 * time.Hour)},
			{ProjectID: "p1", Name: "boss asks for a specialist", Line: "a tester", When: statusNow.Add(-time.Hour), Request: true},
		},
		Finished: []FinishedRun{
			{ProjectID: "p1", Name: "old-one", How: "finished", Ended: statusNow.Add(-3 * time.Hour)},
			{ProjectID: "p1", Name: "yesterday", How: "finished", Ended: StartOfDay(statusNow).Add(-time.Minute)},
			{ProjectID: "p9", Name: "elsewhere", How: "finished", Ended: statusNow.Add(-time.Hour)},
		},
		Reports: []WorkerReport{
			{ProjectID: "p1", Name: "w3", OwnerKey: "boss", At: statusNow.Add(-30 * time.Minute)},
			{ProjectID: "p1", Name: "w0", OwnerKey: "boss", At: statusNow.Add(-30 * time.Hour)},
		},
		Merged: []MergedPR{
			{Repo: "o/web", Number: 201, Title: "lead rules", ProjectID: "p1", MergedAt: statusNow.Add(-10 * time.Minute)},
		},
	}
}

func TestStatusCountsTodayAndTheOpenProjectsOnly(t *testing.T) {
	s := BuildStatus(statusFacts())
	if len(s.Needs) != 2 || !s.Needs[0].Request {
		t.Errorf("needs %+v, want the request first (newest)", s.Needs)
	}
	if s.Merged != 1 || s.Runs != 1 || s.Reports != 1 || len(s.Done) != 3 {
		t.Errorf("done: merged %d runs %d reports %d (%d items), want 1 1 1", s.Merged, s.Runs, s.Reports, len(s.Done))
	}
	var order []string
	for _, d := range s.Done {
		order = append(order, d.Text)
	}
	if got := strings.Join(order, ", "); got != "#201 lead rules merged, w3 DONE, old-one finished" {
		t.Errorf("done order %q", got)
	}
	if s.Working != 3 || s.Asks != 1 || s.Idle != 3 {
		t.Errorf("doing now: %d working, %d asks, %d idle; want 3 1 3", s.Working, s.Asks, s.Idle)
	}
}

func TestStatusTreeIsYouLeadSpecialistsWorkersThenAgents(t *testing.T) {
	f := statusFacts()
	describe := func(s Status) string {
		var out []string
		for _, r := range s.Rows {
			switch r.Kind {
			case RowProject:
				out = append(out, "["+r.Project.Name+"]")
			case RowYou:
				out = append(out, "you")
			case RowWorkers:
				out = append(out, strings.Repeat(">", r.Depth)+"workers")
			case RowAgent:
				out = append(out, strings.Repeat(">", r.Depth)+r.Agent.Name)
			}
		}
		return strings.Join(out, " ")
	}
	if got, want := describe(BuildStatus(f)), "[web] you >>boss >>>workers >>>lit >>>rev >>solo [garden] you >>digger"; got != want {
		t.Errorf("tree\n got %s\nwant %s", got, want)
	}
	f.Open = map[string]bool{"boss": true}
	if got, want := describe(BuildStatus(f)), "[web] you >>boss >>>workers >>>>w2 >>>>w1 >>>lit >>>rev >>solo [garden] you >>digger"; got != want {
		t.Errorf("open workers\n got %s\nwant %s", got, want)
	}
	f.Folded = map[string]bool{"p1": true}
	if got, want := describe(BuildStatus(f)), "[web] [garden] you >>digger"; got != want {
		t.Errorf("folded\n got %s\nwant %s", got, want)
	}
	s := BuildStatus(statusFacts())
	if s.Rows[0].Agents != 6 || s.Rows[0].Needs != 1 || s.Rows[0].Working != 2 {
		t.Errorf("heading counts %+v", s.Rows[0])
	}
	for _, r := range s.Rows {
		if r.Kind == RowWorkers && (r.Workers != 2 || r.Needs != 1 || r.Working != 1) {
			t.Errorf("workers line %+v", r)
		}
	}
}

func TestStatusWithoutALeadKeepsSpecialistsAtTheTop(t *testing.T) {
	f := statusFacts()
	var agents []TeamAgent
	for _, a := range f.Agents {
		if a.Key != "boss" {
			agents = append(agents, a)
		}
	}
	f.Agents = agents
	shown := false
	for _, r := range BuildStatus(f).Rows {
		if r.Kind == RowAgent && r.Agent.Key == "w1" {
			shown = true
		}
		if r.Kind == RowAgent && r.Agent.Role == RoleSpecialist && r.Depth != 2 {
			t.Errorf("%s at depth %d with no lead", r.Agent.Name, r.Depth)
		}
	}
	if !shown {
		t.Error("a worker whose owner is gone is not shown")
	}
}

func TestChipsNameThePullRequestStepWithItsMarks(t *testing.T) {
	boards := []Board{{Blocks: []BlockItems{
		{Block: Block{ID: InReview, Place: Main}, Items: []Item{
			{ID: "a", Block: InReview, PR: &PR{Number: 203}, Agents: []Agent{{Key: "boss"}, {Key: "w1"}}, Flow: &Placement{Reported: true}},
			{ID: "b", Block: InReview, PR: &PR{Number: 205}, Agents: []Agent{{Key: "solo"}}, Linked: true, Flow: &Placement{}},
		}},
		{Block: Block{ID: Working, Place: Main}, Items: []Item{{ID: "c", Block: Working, Branch: "x", Agents: []Agent{{Key: "lit"}}}}},
		{Block: Block{ID: NeedsYou, Place: Side}, Items: []Item{{ID: "d", Block: NeedsYou, From: InFix, PR: &PR{Number: 7}, Agents: []Agent{{Key: "rev"}}, Flow: &Placement{Guessed: true}}}},
	}}}
	got := Chips(boards)
	want := map[string]string{"boss": "#203 review†", "w1": "#203 review†", "solo": "#205 review≈", "rev": "#7 fix≈"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: chip %q, want %q", k, got[k], v)
		}
	}
	if c, ok := got["lit"]; ok {
		t.Errorf("work with no pull request has a chip %q", c)
	}
}

func TestStatusCountsABlockedWorkerOnceThroughItsLead(t *testing.T) {
	f := StatusFacts{
		Now:      statusNow,
		Projects: []Project{{ID: "p1", Name: "web"}},
		Agents: []TeamAgent{
			{Key: "boss", ProjectID: "p1", Name: "boss", Role: RoleLead, Needs: true},
			{Key: "asker", ProjectID: "p1", Name: "asker", Role: RoleAgent, Needs: true},
			{Key: "w2", ProjectID: "p1", Name: "w2", Role: RoleWorker, OwnerKey: "boss", Needs: true},
		},
		Needs: []StatusNeed{{ProjectID: "p1", Name: "boss"}, {ProjectID: "p1", Name: "asker"}},
	}
	s := BuildStatus(f)
	if s.Asks != len(s.Needs) {
		t.Errorf("DOING NOW says %d ask, NEEDS YOU %d", s.Asks, len(s.Needs))
	}
	for _, r := range s.Rows {
		if (r.Kind == RowProject || r.Kind == RowYou) && r.Needs != len(s.Needs) {
			t.Errorf("line %v says %d need you, NEEDS YOU says %d", r.Kind, r.Needs, len(s.Needs))
		}
		if r.Kind == RowWorkers && r.Needs != 1 {
			t.Errorf("the workers line lost its blocked worker: %+v", r)
		}
	}
}
