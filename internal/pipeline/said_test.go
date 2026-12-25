package pipeline

import (
	"strings"
	"testing"
	"time"
)

func TestSaidByTakesTheFreshestTrueLine(t *testing.T) {
	now := at(0)
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	full := TeamMember{Agent: Agent{State: StateNeedsYou}, Asks: "Keep the blue?", AsksAt: ago(time.Minute), Task: "Paint the door", Given: "Paint it well",
		Recap: TeamLine{"The door is painted.", ago(5 * time.Minute)}, Last: TeamLine{"Two coats are on.", ago(20 * time.Minute)}, Unread: "no reader",
		Handoffs: []TeamHandoff{{Text: "Paint #4", At: ago(time.Hour)}, {Text: "Paint #5", At: ago(time.Minute)}, {Out: true, Text: "Done #5", At: now}}}
	handed := full.Handoffs
	full.Handoffs = nil
	step := func(change func(*TeamMember)) TeamMember { change(&full); return full }
	for _, c := range []struct {
		name string
		m    TeamMember
		want Said
	}{
		{"it asks", step(func(*TeamMember) {}), Said{Kind: SaidAsks, Text: "Keep the blue?", At: ago(time.Minute)}},
		{"it works, with a question left over", step(func(m *TeamMember) { m.Agent.State = StateWorking }), Said{Kind: SaidWords, Text: "The door is painted.", At: ago(5 * time.Minute)}},
		{"words after the recap", step(func(m *TeamMember) { m.Last.At = ago(2 * time.Minute) }), Said{Kind: SaidWords, Text: "Two coats are on.", At: ago(2 * time.Minute)}},
		{"no recap", step(func(m *TeamMember) { m.Recap = TeamLine{} }), Said{Kind: SaidWords, Text: "Two coats are on.", At: ago(2 * time.Minute)}},
		{"no words", step(func(m *TeamMember) { m.Last = TeamLine{} }), Said{Kind: SaidTask, Text: "Paint the door"}},
		{"no title", step(func(m *TeamMember) { m.Task = "" }), Said{Kind: SaidTask, Text: "Paint it well"}},
		{"no task of its own", step(func(m *TeamMember) { m.Given, m.Handoffs = "", handed }), Said{Kind: SaidTask, Text: "Paint #5", At: ago(time.Minute)}},
		{"nothing handed to it", step(func(m *TeamMember) { m.Handoffs = m.Handoffs[2:] }), Said{Kind: SaidUnread, Text: "no reader"}},
		{"nothing at all", step(func(m *TeamMember) { m.Unread = " " }), Said{}},
	} {
		if got := SaidBy(c.m); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestAnAgentThatNeedsYouSaysTheNeedWhenItsOwnQuestionIsNotKnown(t *testing.T) {
	f := TeamFacts{Board: Board{Project: Project{ID: "p1"}}, Members: []TeamMember{
		{Agent: Agent{Key: "k1", ProjectID: "p1", Name: "one", State: StateNeedsYou}, Last: TeamLine{Text: "Old words."}},
		{Agent: Agent{Key: "k2", ProjectID: "p1", Name: "two", State: StateIdle}, Last: TeamLine{Text: "Old words."}},
	}, Needs: []Need{{ProjectID: "p1", AgentKey: "k1", Line: "May I push?", When: at(3)}, {ProjectID: "p1", AgentKey: "k2", Line: "stray", When: at(3)}}}
	team := BuildTeam(f)
	one, _ := team.Node("k1")
	two, _ := team.Node("k2")
	if one.Said != (Said{Kind: SaidAsks, Text: "May I push?", At: at(3)}) || two.Said.Text != "Old words." {
		t.Errorf("said %+v and %+v", one.Said, two.Said)
	}
}

func TestATaskHandedOverAfterTheLastWordsComesFirst(t *testing.T) {
	now := at(0)
	ago := func(m int) time.Time { return now.Add(-time.Duration(m) * time.Minute) }
	task := []TeamHandoff{{Other: "head", Text: "Test #518", At: ago(1)}, {Other: "head", Text: "Test #506", At: ago(30)}}
	asked := Said{Kind: SaidTask, Text: "Test #518", At: ago(1)}
	recap, last := TeamLine{Text: "#506 is clean", At: ago(9)}, TeamLine{Text: "CLEAN #506", At: ago(8)}
	for name, c := range map[string]struct {
		m    TeamMember
		want Said
	}{
		"after a recap":       {TeamMember{Recap: recap, Handoffs: task}, asked},
		"after words":         {TeamMember{Last: last, Handoffs: task}, asked},
		"after both":          {TeamMember{Recap: recap, Last: last, Handoffs: task}, asked},
		"it spoke since":      {TeamMember{Last: TeamLine{Text: "On #518.", At: now}, Recap: recap, Handoffs: task}, Said{Kind: SaidWords, Text: "On #518.", At: now}},
		"it asks":             {TeamMember{Agent: Agent{State: StateNeedsYou}, Asks: "Which?", Last: last, Handoffs: task}, Said{Kind: SaidAsks, Text: "Which?"}},
		"words with no time":  {TeamMember{Last: TeamLine{Text: "Hi."}, Handoffs: task}, Said{Kind: SaidWords, Text: "Hi."}},
		"its own message out": {TeamMember{Last: last, Handoffs: []TeamHandoff{{Out: true, Text: "Done", At: now}}}, Said{Kind: SaidWords, Text: last.Text, At: last.At}},
		"a lead hears back":   {TeamMember{Agent: Agent{Role: "lead"}, Last: last, Handoffs: []TeamHandoff{{Other: "tester", Text: "CLEAN #518", At: now}}}, Said{Kind: SaidTask, Text: "CLEAN #518", At: now, From: "tester"}},
	} {
		if got := SaidBy(c.m); got != c.want {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}

func pushedFacts(head string, work BranchWork) Facts {
	f := taskFacts()
	f.PRs = append(f.PRs, PR{Repo: "maker/lantern", Number: 44, Title: "pipeline summary", HeadRef: "pipeline-summary", ProjectID: "p1", Updated: at(60), Pull: pull(44, oid('a'), oid('e'))})
	for i := range f.Agents {
		if f.Agents[i].Key == "k7" {
			work.On = taskBranch
			f.Agents[i].Head, f.Agents[i].Work = head, &work
		}
	}
	return f
}

func itemsOn(f Facts, number int) (on []string, count int) {
	seen := map[string]bool{}
	for _, it := range BuildFlow(f)[0].Items() {
		if it.PR == nil || it.PR.Number != number || seen[it.ID] {
			continue
		}
		seen[it.ID] = true
		count++
		for _, a := range it.Agents {
			on = append(on, a.Key)
		}
	}
	return on, count
}

func noPRItem(f Facts, branch string) (Item, bool) {
	for _, it := range BuildFlow(f)[0].Items() {
		if it.PR == nil && it.Branch == branch {
			return it, true
		}
	}
	return Item{}, false
}

func TestAPullRequestPushedUnderAnotherNameIsItsMakers(t *testing.T) {
	made := []string{oid('a'), oid('e')}
	for name, c := range map[string]struct {
		head string
		work BranchWork
	}{
		"at the head":                   {oid('e'), BranchWork{Started: oid('0'), Made: made}},
		"a commit not pushed yet":       {oid('f'), BranchWork{Started: oid('0'), Made: append(made[:2:2], oid('f'))}},
		"pushed, GitHub read before it": {oid('9'), BranchWork{Started: oid('0'), Made: append(made[:2:2], oid('f'), oid('9'))}},
		"its log was cut at the front":  {oid('e'), BranchWork{Made: made[1:]}},
	} {
		f := pushedFacts(c.head, c.work)
		on, count := itemsOn(f, 44)
		if count != 1 || len(on) != 1 || on[0] != "k7" {
			t.Errorf("%s: #44 is drawn %d times, on %q", name, count, on)
		}
		if it, ok := noPRItem(f, taskBranch); ok {
			t.Errorf("%s: the worker still has work with no pull request: %+v", name, it)
		}
	}
}

func TestABranchThatOnlyStartsAtAPullRequestIsNotOnIt(t *testing.T) {
	f := pushedFacts(oid('e'), BranchWork{Started: oid('e')})
	if on, _ := itemsOn(f, 44); len(on) != 0 {
		t.Errorf("#44 is on %q", on)
	}
	if it, ok := noPRItem(f, taskBranch); !ok || !it.PRUnsure {
		t.Errorf("a new branch at a pull request's head: %+v, %v", it, ok)
	}
	f.Agents = append(f.Agents, Agent{Key: "k10", ProjectID: "p1", Name: "author", Role: "worker", State: StateWorking, Branch: "worktree-agent-author", Top: "/w/10", Head: oid('e'),
		Work: &BranchWork{On: "worktree-agent-author", Started: oid('0'), Made: []string{oid('a'), oid('e')}}})
	if on, count := itemsOn(f, 44); count != 1 || len(on) != 1 || on[0] != "k10" {
		t.Errorf("with its author here too, #44 is drawn %d times, on %q", count, on)
	}
}

func TestAMatchOnceSeenIsKept(t *testing.T) {
	f := pushedFacts(oid('f'), BranchWork{Started: oid('0'), Made: []string{oid('f')}})
	for i := range f.Agents {
		if f.Agents[i].Key == "k7" {
			f.Agents[i].Pushed = "pipeline-summary"
		}
	}
	if on, _ := itemsOn(f, 44); len(on) != 1 || on[0] != "k7" {
		t.Errorf("#44 is on %q", on)
	}
	f.PRs = f.PRs[:len(f.PRs)-1]
	if it, ok := noPRItem(f, taskBranch); !ok || !it.PRUnsure {
		t.Errorf("a pull request that left the list: %+v, %v", it, ok)
	}
	f.Merged = []MergedPR{{Repo: "maker/lantern", Number: 44, HeadRef: "pipeline-summary", ProjectID: "p1", MergedAt: f.Now}}
	var on []Agent
	for _, b := range BuildFlow(f)[0].Blocks {
		for _, it := range b.Items {
			if b.Block.ID == MergedToday && it.PR.Number == 44 {
				on = append(on, it.Agents...)
			}
		}
	}
	if _, left := noPRItem(f, taskBranch); left || len(on) != 1 || on[0].Key != "k7" {
		t.Errorf("merged, #44 is on %+v, still without one: %v", on, left)
	}
}

func TestTheBranchCheckedOutNowCountsBeforeTheRecordedOne(t *testing.T) {
	f := pushedFacts(oid('9'), BranchWork{})
	for i := range f.Agents {
		if f.Agents[i].Key == "k7" {
			f.Agents[i].Work.On = "pipeline-summary"
		}
	}
	if on, _ := itemsOn(f, 44); len(on) != 1 || on[0] != "k7" {
		t.Errorf("#44 is on %q", on)
	}
}

func TestNoPullRequestIsSaidOnlyWhenArborIsSure(t *testing.T) {
	other := BranchWork{Started: oid('0'), Made: []string{oid('9')}}
	for name, c := range map[string]struct {
		work   BranchWork
		change func(*Facts)
		unsure bool
	}{
		"its own work, not pushed": {other, func(*Facts) {}, false},
		"another repository":       {BranchWork{Started: oid('0'), Made: []string{oid('e')}}, func(f *Facts) { f.PRs[len(f.PRs)-1].Repo = "maker/other" }, false},
		"no record of the branch":  {BranchWork{Unread: true}, func(*Facts) {}, true},
		"no commits read yet":      {other, func(f *Facts) { f.PRs[len(f.PRs)-1].Pull = nil }, true},
		"its commit, another head": {BranchWork{Made: []string{oid('a')}}, func(*Facts) {}, true},
	} {
		f := pushedFacts(oid('9'), c.work)
		for i := range f.PRs {
			if f.PRs[i].Pull == nil {
				f.PRs[i].Pull = pull(f.PRs[i].Number, oid('b'))
			}
		}
		c.change(&f)
		if on, _ := itemsOn(f, 44); len(on) != 0 {
			t.Errorf("%s: #44 is on %q", name, on)
		}
		if it, ok := noPRItem(f, taskBranch); !ok || it.PRUnsure != c.unsure {
			t.Errorf("%s: unsure %v (found %v), want %v", name, it.PRUnsure, ok, c.unsure)
		}
	}
}

func TestAnUnsureBranchClaimsNothingAboutAPullRequest(t *testing.T) {
	for _, unsure := range []bool{false, true} {
		it := Item{ID: "x", Branch: "site", PRUnsure: unsure, Agents: []Agent{{Key: "k1"}, {Key: "k2"}}}
		for name, want := range map[string]string{"site": "no PR yet", "ann": "site · no PR"} {
			b := Board{Project: Project{ID: "p1"}, Blocks: []BlockItems{{Block: Block{ID: Working}, Items: []Item{it}}}}
			team := BuildTeam(TeamFacts{Board: b, Members: []TeamMember{{Agent: Agent{Key: "k1", ProjectID: "p1", Name: name}}}})
			got := ""
			for _, c := range team.Chips {
				got += c.Text
			}
			if unsure {
				want = map[string]string{"site": "", "ann": "site"}[name]
			}
			if got != want {
				t.Errorf("unsure %v, %s: %q, want %q", unsure, name, got, want)
			}
		}
	}
}

func TestAMessageNewerThanTheWordsIsAFactBesideThem(t *testing.T) {
	now := at(0)
	ago := func(m int) time.Time { return now.Add(-time.Duration(m) * time.Minute) }
	got := TeamLine{Text: "tester", At: ago(2)}
	for name, c := range map[string]struct {
		m    TeamMember
		want bool
	}{
		"older words":                     {TeamMember{Last: TeamLine{Text: "Hi.", At: ago(5)}}, true},
		"newer words":                     {TeamMember{Last: TeamLine{Text: "Hi.", At: ago(1)}}, false},
		"no time, seen before it":         {TeamMember{Last: TeamLine{Text: "Hi."}, LastSeen: ago(5)}, true},
		"no time, first seen after it":    {TeamMember{Last: TeamLine{Text: "Hi."}, LastSeen: ago(1)}, false},
		"no time, never seen":             {TeamMember{Last: TeamLine{Text: "Hi."}}, false},
		"no reader":                       {TeamMember{Unread: "no reader"}, true},
		"nothing said":                    {TeamMember{}, true},
		"its start task":                  {TeamMember{Given: "fix it"}, true},
		"the same message, with its text": {TeamMember{Handoffs: []TeamHandoff{{Text: "Test #9", At: ago(2).Add(-5 * time.Second)}}}, false},
		"it asks you":                     {TeamMember{Agent: Agent{State: StateNeedsYou}, Asks: "Which?"}, false},
	} {
		c.m.Got = got
		want := TeamLine{}
		if c.want {
			want = got
		}
		if g := GotBy(c.m); g != want {
			t.Errorf("%s: %+v, want %+v", name, g, want)
		}
	}
}

func TestNewerCommitsSendATiedPullRequestBackToReviewUnderAnyName(t *testing.T) {
	place := func(name, head string, behind bool) string {
		f := pushedFacts(head, BranchWork{Started: oid('0'), Made: []string{oid('a'), oid('e'), oid('f')}})
		pr := &f.PRs[len(f.PRs)-1]
		pr.HeadRef = name
		pr.Pull = pull(44, oid('a'), oid('e')).stamp(5, "Review", oid('e'), "clean").stamp(6, "Test", oid('e'), "clean").checks("SUCCESS").stamp(8, "Ready", oid('e'), "")
		if behind {
			f.Agents = append([]Agent{{Key: "k0", ProjectID: "p1", Name: "a reader", Role: "agent", State: StateWorking, Branch: name, Top: "/w/0", Head: oid('a')}}, f.Agents...)
		}
		var in []string
		for _, b := range BuildFlow(f)[0].Blocks {
			for _, it := range b.Items {
				if it.PR != nil && it.PR.Number == 44 {
					in = append(in, string(b.Block.ID))
				}
			}
		}
		return strings.Join(in, "+")
	}
	for _, name := range []string{taskBranch, "pipeline-summary"} {
		if got := place(name, oid('e'), false); got != string(YourWord) {
			t.Errorf("%s at the reviewed head: %q", name, got)
		}
		if got := place(name, oid('f'), false); got != "review+test" {
			t.Errorf("%s with a newer commit: %q", name, got)
		}
		if got := place(name, oid('f'), true); got != "review+test" {
			t.Errorf("%s with a newer commit and another agent behind: %q", name, got)
		}
	}
}
