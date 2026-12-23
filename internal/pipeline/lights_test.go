package pipeline

import (
	"testing"
	"time"
)

var lightNow = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

func lightFacts() TeamFacts {
	agent := func(key, name, role string, st AgentState) Agent {
		return Agent{Key: key, ProjectID: "p1", Name: name, Role: role, State: st}
	}
	worker := agent("k-w", "builder", "worker", StateIdle)
	worker.LeadKey = "k-lead"
	return TeamFacts{Now: lightNow, Looked: lightNow.Add(-time.Hour), Specialists: []string{"tester", "auditor"},
		Board: Board{Project: Project{ID: "p1", Name: "web", Lead: "boss"}},
		Members: []TeamMember{
			{Agent: agent("k-lead", "boss", "lead", StateIdle)},
			{Agent: worker},
			{Agent: agent("k-test", "tester", "agent", StateIdle), Specialist: true},
			{Agent: agent("k-aud", "auditor", "agent", StateIdle), Specialist: true},
		}}
}

func (f TeamFacts) with(key string, change func(*TeamMember)) TeamFacts {
	f.Members = append([]TeamMember(nil), f.Members...)
	for i := range f.Members {
		if f.Members[i].Agent.Key == key {
			change(&f.Members[i])
		}
	}
	return f
}

func lightsOf(kind LightKind, all []Light) []Light {
	var out []Light
	for _, l := range all {
		if l.Kind == kind {
			out = append(out, l)
		}
	}
	return out
}

func TestAWorkingAgentsPipeIsLitForAsLongAsItWorks(t *testing.T) {
	f := lightFacts().with("k-test", func(m *TeamMember) { m.Agent.State = StateWorking })
	team := BuildTeam(f)
	mo := WatchFrom("p1", lightNow).Observe(team, Sight{}, lightNow)
	var last float64
	for i := range 40 {
		at := lightNow.Add(time.Duration(i) * WorkLap / 20)
		got := mo.Lights(team, at)
		if len(got) != 1 || got[0].Kind != LightWork || got[0].Route[len(got[0].Route)-1] != "k-test" || got[0].At < 0 || got[0].At >= 1 {
			t.Fatalf("at %d: %+v", i, got)
		}
		if i > 0 {
			step := got[0].At - last
			if step < 0 {
				step++
			}
			if step < 0.04 || step > 0.06 {
				t.Fatalf("the light jumped by %.3f of the pipe", step)
			}
		}
		last = got[0].At
	}
	if still := BuildTeam(lightFacts()); len(mo.Lights(still, lightNow)) != 0 || still.Busy() {
		t.Error("the pipe stays lit after the work ended")
	}
}

func TestAgentsThatDoNotWorkAreDark(t *testing.T) {
	for _, st := range []AgentState{StateIdle, StateNeedsYou} {
		f := lightFacts().with("k-test", func(m *TeamMember) { m.Agent.State = st })
		team := BuildTeam(f)
		mo := WatchFrom("p1", lightNow).Observe(team, Sight{}, lightNow)
		if got := mo.Lights(team, lightNow.Add(time.Second)); len(got) != 0 || mo.Running(lightNow) || team.Busy() {
			t.Errorf("state %v: %+v", st, got)
		}
	}
}

func handed(out bool, other string, at time.Time) func(*TeamMember) {
	return func(m *TeamMember) {
		m.Handoffs = append(append([]TeamHandoff(nil), m.Handoffs...), TeamHandoff{Out: out, Other: other, At: at})
	}
}

func TestAPassRunsOnceAndOneFromBeforeThePageOpenedNever(t *testing.T) {
	old := lightFacts().with("k-lead", handed(true, "tester", lightNow.Add(-time.Minute)))
	mo := WatchFrom("p1", lightNow).Observe(BuildTeam(old), Sight{}, lightNow)
	if mo.Running(lightNow) {
		t.Fatal("a pass from before the page opened runs")
	}
	late := old.with("k-lead", handed(true, "auditor", lightNow.Add(-time.Second)))
	if mo.Observe(BuildTeam(late), Sight{}, lightNow.Add(time.Second)).Running(lightNow.Add(time.Second)) {
		t.Error("an old pass read late runs")
	}
	at := lightNow.Add(5 * time.Second)
	fresh := old.with("k-lead", handed(true, "tester", at))
	team := BuildTeam(fresh)
	mo = mo.Observe(team, Sight{}, at)
	got := lightsOf(LightPass, mo.Lights(team, at.Add(200*time.Millisecond)))
	if len(got) != 1 || got[0].Route[0] != "k-lead" || got[0].Route[len(got[0].Route)-1] != "k-test" {
		t.Fatalf("the pass: %+v", got)
	}
	heard := BuildTeam(fresh.with("k-test", handed(false, "boss", at.Add(2*time.Second))))
	for i := 1; i < 20; i++ {
		mo = mo.Observe(heard, Sight{}, at.Add(time.Duration(i)*time.Second))
	}
	end := at.Add(20 * time.Second)
	if mo.Running(end) || len(mo.Lights(heard, end)) != 0 {
		t.Error("the same pass ran again, or its receiver's own record of it did")
	}
}

func TestAReplyGoesTheOtherWay(t *testing.T) {
	mo := WatchFrom("p1", lightNow).Observe(BuildTeam(lightFacts()), Sight{}, lightNow)
	at := lightNow.Add(time.Second)
	team := BuildTeam(lightFacts().with("k-lead", handed(false, "tester", at)))
	mo = mo.Observe(team, Sight{}, at)
	got := mo.Lights(team, at)
	if len(got) != 1 || got[0].Route[0] != "k-test" || got[0].Route[len(got[0].Route)-1] != "k-lead" {
		t.Errorf("the reply: %+v", got)
	}
}

func TestSeveralPassesAtOnceStartOneAfterAnother(t *testing.T) {
	mo := WatchFrom("p1", lightNow).Observe(BuildTeam(lightFacts()), Sight{}, lightNow)
	at := lightNow.Add(time.Second)
	f := lightFacts()
	for i, name := range []string{"tester", "auditor", "builder"} {
		f = f.with("k-lead", handed(true, name, at.Add(time.Duration(i)*time.Millisecond)))
	}
	team := BuildTeam(f)
	mo = mo.Observe(team, Sight{}, at)
	if n := len(mo.Lights(team, at)); n != 1 {
		t.Errorf("%d lights start at once, want 1", n)
	}
	var places []float64
	for _, l := range lightsOf(LightPass, mo.Lights(team, at.Add(2*runGap+time.Millisecond))) {
		places = append(places, l.At)
	}
	if len(places) != 3 || places[0] <= places[1] || places[1] <= places[2] {
		t.Errorf("lights at %v, want three apart", places)
	}
}

func TestANeedRunsToYouOncePerNewNeed(t *testing.T) {
	need := func(key, agent string) Need {
		return Need{Key: key, ProjectID: "p1", Name: agent, Line: "a question", When: lightNow, AgentKey: agent}
	}
	f := lightFacts()
	f.Needs = []Need{need("n1", "k-test")}
	mo := WatchFrom("p1", lightNow).Observe(BuildTeam(f), Sight{}, lightNow)
	if mo.Running(lightNow) {
		t.Fatal("a need from before the page opened runs")
	}
	at := lightNow.Add(time.Second)
	f.Needs = append(f.Needs, need("n2", "k-aud"))
	team := BuildTeam(f)
	mo = mo.Observe(team, Sight{}, at)
	got := mo.Lights(team, at.Add(100*time.Millisecond))
	if len(got) != 1 || got[0].Kind != LightNeed || got[0].Route[0] != "k-aud" || got[0].Route[1] != YouID {
		t.Fatalf("the need: %+v", got)
	}
	end := at.Add(needFor)
	if mo = mo.Observe(team, Sight{}, end); mo.Running(end) {
		t.Error("the same need ran twice")
	}
	f.Needs = f.Needs[:1]
	mo = mo.Observe(BuildTeam(f), Sight{}, end)
	f.Needs = append(f.Needs, need("n2", "k-aud"))
	if mo = mo.Observe(BuildTeam(f), Sight{}, end); !mo.Running(end) {
		t.Error("a need that came back does not run")
	}
}

func workFacts(b BlockID) TeamFacts {
	f := lightFacts()
	builder := f.Members[1].Agent
	f.Board.Flow = &FlowInfo{}
	f.Board.Blocks = []BlockItems{{Block: Block{ID: b}, Items: []Item{{ID: "i7", ProjectID: "p1", Block: b, Agents: []Agent{builder}, PR: &PR{Repo: "o/w", Number: 7, Title: "seven", ProjectID: "p1"}}}}}
	return f
}

func TestAPullRequestRunsOnlyWhenItReallyMoves(t *testing.T) {
	seen := func(at time.Time) Sight { return Sight{Work: true, WorkAt: at} }
	mo := WatchFrom("p1", lightNow).Observe(BuildTeam(workFacts(InReview)), seen(lightNow.Add(-time.Minute)), lightNow)
	at := lightNow.Add(time.Second)
	mo = mo.Observe(BuildTeam(workFacts(InReview)), seen(at), at)
	if mo.Running(at) {
		t.Fatal("the page's first read runs lights")
	}
	next := at.Add(time.Second)
	if mo.Observe(BuildTeam(lightFacts()), Sight{}, next).Running(next) {
		t.Error("a failed read runs lights")
	}
	team := BuildTeam(workFacts(YourWord))
	mo = mo.Observe(team, seen(next), next)
	got := mo.Lights(team, next)
	if len(got) != 1 || got[0].Kind != LightPass || got[0].Route[len(got[0].Route)-1] != StepID(YourWord) {
		t.Fatalf("the move: %+v", got)
	}
	end := next.Add(10 * time.Second)
	if mo.Observe(team, seen(end), end).Running(end) {
		t.Error("the move ran twice")
	}
}

func TestAnotherProjectStartsWithNothingRunning(t *testing.T) {
	mo := WatchFrom("p1", lightNow).Observe(BuildTeam(lightFacts()), Sight{}, lightNow)
	f := lightFacts().with("k-lead", handed(true, "tester", lightNow.Add(time.Second)))
	f.Board.Project.ID = "p2"
	at := lightNow.Add(2 * time.Second)
	if mo = mo.Observe(BuildTeam(f), Sight{}, at); mo.Running(at) || mo.Project() != "p2" {
		t.Error("the other project's older pass runs")
	}
}

func TestTheFadeGoesDownAndBackEvery1400ms(t *testing.T) {
	low, high := 1.0, 0.0
	for i := range 28 {
		at := time.Duration(i) * FadeEvery / 28
		v := Fade(at)
		low, high = min(low, v), max(high, v)
		if v != Fade(at+FadeEvery) {
			t.Errorf("at %d the next beat differs", i)
		}
	}
	if Fade(0) != 0 {
		t.Error("the first frame is already faded")
	}
	if low != 0 || high != 1 {
		t.Errorf("the fade goes %v to %v, want 0 to 1", low, high)
	}
}

func asking(f TeamFacts, from BlockID) TeamFacts {
	b := f.Board.Blocks[0]
	it := b.Items[0]
	it.Block, it.From = NeedsYou, from
	it.Agents = append([]Agent(nil), it.Agents...)
	it.Agents[0].State = StateNeedsYou
	f.Board.Blocks = []BlockItems{{Block: Block{ID: NeedsYou}, Items: []Item{it}}}
	return f.with(it.Agents[0].Key, func(m *TeamMember) { m.Agent.State = StateNeedsYou })
}

func TestAQuestionToYouNeverMovesThePullRequest(t *testing.T) {
	seen := func(at time.Time) Sight { return Sight{Work: true, WorkAt: at} }
	for _, block := range []BlockID{Working, Draft, Ready, InReview, InTest, InFix, InCheck, YourWord} {
		for _, linked := range []bool{false, true} {
			f := workFacts(block)
			if linked {
				f = f.with("k-lead", func(m *TeamMember) {
					m.Handoffs = []TeamHandoff{{Out: true, Other: "tester", Text: "please test #7", At: lightNow.Add(-time.Minute)}}
				})
			}
			mo := WatchFrom("p1", lightNow).Observe(BuildTeam(f), seen(lightNow), lightNow)
			at := lightNow
			for i, step := range []TeamFacts{f, asking(f, block), f, asking(f, block), f} {
				at = at.Add(10 * time.Second)
				team := BuildTeam(step)
				if mo = mo.Observe(team, seen(at), at); mo.Running(at) {
					t.Errorf("%s, linked %v, step %d: %+v", block, linked, i, mo.Lights(team, at))
				}
			}
		}
	}
}

func TestAPullRequestThatMovesDuringAQuestionRunsOnce(t *testing.T) {
	seen := func(at time.Time) Sight { return Sight{Work: true, WorkAt: at} }
	at := lightNow
	mo := WatchFrom("p1", at).Observe(BuildTeam(workFacts(InReview)), seen(at), at)
	at = at.Add(10 * time.Second)
	mo = mo.Observe(BuildTeam(workFacts(InReview)), seen(at), at)
	at = at.Add(10 * time.Second)
	team := BuildTeam(asking(workFacts(InCheck), InCheck))
	mo = mo.Observe(team, seen(at), at)
	got := lightsOf(LightPass, mo.Lights(team, at))
	if len(got) != 1 || got[0].Route[0] != StepID(InReview) || got[0].Route[len(got[0].Route)-1] != StepID(InCheck) {
		t.Fatalf("the move: %+v", got)
	}
	at = at.Add(10 * time.Second)
	if mo = mo.Observe(BuildTeam(workFacts(InCheck)), seen(at), at); mo.Running(at) {
		t.Error("the answer ran the same move again")
	}
}
