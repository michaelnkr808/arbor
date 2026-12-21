package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/pipeline"
)

var teamNow = time.Date(2026, 12, 16, 23, 50, 0, 0, time.UTC)

func teamPR(n int, title, head string) *pipeline.PR {
	return &pipeline.PR{Repo: "o/arbor", Number: n, Title: title, URL: fmt.Sprintf("https://github.com/o/arbor/pull/%d", n), HeadRef: head, ProjectID: "p1"}
}

func teamAgent(key, name, role string, st pipeline.AgentState) pipeline.Agent {
	return pipeline.Agent{Key: key, ProjectID: "p1", Name: name, Role: role, State: st}
}

func teamBusyFacts(now time.Time) pipeline.TeamFacts {
	lead := teamAgent("k-lead", "arbor-head-2", "lead", pipeline.StateWorking)
	picker := teamAgent("k-picker", "picker-grok-models", "worker", pipeline.StateIdle)
	picker.LeadKey = "k-lead"
	tester := teamAgent("k-tester", "tester", "agent", pipeline.StateWorking)
	auditor := teamAgent("k-auditor", "arbor-auditor", "agent", pipeline.StateIdle)
	web := teamAgent("k-web", "arbor-web-designer", "agent", pipeline.StateNeedsYou)
	dark := teamAgent("k-dark", "site-dark-mode", "worker", pipeline.StateWorking)
	dark.LeadKey = "k-web"
	pr390 := teamPR(390, "Picker shows Grok models", "picker-grok-models")
	pr389 := teamPR(389, "Pipeline legend colours", "legend")
	pr389.Pull = &pipeline.GHPull{Number: 389, MergedAt: now.Add(-40 * time.Minute)}
	b := pipeline.Board{Project: pipeline.Project{ID: "p1", Name: "arbor", Lead: "arbor-head-2"}, Flow: &pipeline.FlowInfo{Header: "GitHub read 1m ago"}}
	b.Blocks = []pipeline.BlockItems{
		{Block: pipeline.Block{ID: pipeline.Working}, Items: []pipeline.Item{{ID: "i-dark", ProjectID: "p1", Branch: "site-dark-mode", Agents: []pipeline.Agent{dark}, Block: pipeline.Working}}},
		{Block: pipeline.Block{ID: pipeline.InReview}, Items: []pipeline.Item{{ID: "i-390", ProjectID: "p1", PR: pr390, Agents: []pipeline.Agent{picker}, Block: pipeline.InReview}}},
		{Block: pipeline.Block{ID: pipeline.InTest}, Items: []pipeline.Item{{ID: "i-390", ProjectID: "p1", PR: pr390, Agents: []pipeline.Agent{picker}, Block: pipeline.InTest}}},
		{Block: pipeline.Block{ID: pipeline.MergedToday, NoSelect: true}, Items: []pipeline.Item{{ID: "i-389", ProjectID: "p1", PR: pr389, Block: pipeline.MergedToday}}},
	}
	members := []pipeline.TeamMember{
		{Agent: lead, Since: now.Add(-4 * time.Minute), Line: "planning the Pipeline redesign; sent #390 to the tester",
			Handoffs: []pipeline.TeamHandoff{
				{Out: true, Other: "tester", OtherKey: "k-tester", Text: "Test #390 at 9f3c2ab", At: now.Add(-14 * time.Minute)},
				{Out: false, Other: "arbor-auditor", OtherKey: "k-auditor", Text: "CLEAN #389", At: now.Add(-58 * time.Minute)},
				{Out: true, Other: "arbor-web-designer", OtherKey: "k-web", Text: "Dark mode, landing page", At: now.Add(-time.Hour)},
			}},
		{Agent: picker, Since: now.Add(-20 * time.Minute), Task: "Picker shows Grok models"},
		{Agent: tester, Specialist: true, Since: now.Add(-14 * time.Minute), Line: "Test #390 at 9f3c2ab: hands-on run of the picker",
			Handoffs: []pipeline.TeamHandoff{{Out: false, Other: "arbor-head-2", OtherKey: "k-lead", Text: "Test #390 at 9f3c2ab", At: now.Add(-14 * time.Minute)}}},
		{Agent: auditor, Specialist: true, Since: now.Add(-58 * time.Minute), Line: "CLEAN audit of #389, no findings"},
		{Agent: web, Specialist: true, Since: now.Add(-6 * time.Minute), Asks: "Keep the amber accent on the site, or match the kitty theme?", AsksAt: now.Add(-6 * time.Minute)},
		{Agent: dark, Since: now.Add(-12 * time.Minute), Task: "Landing page dark mode"},
	}
	return pipeline.TeamFacts{Board: b, Members: members, Specialists: []string{"arbor-auditor", "tester", "arbor-web-designer"},
		Needs:  []pipeline.Need{{Key: "agent:k-web", ProjectID: "p1", Name: "arbor-web-designer", Line: "Keep the amber accent, or match kitty?", When: now.Add(-6 * time.Minute), AgentKey: "k-web"}},
		Looked: now.Add(-time.Hour), Now: now}
}

func teamStatus(now time.Time) pipeline.Status {
	return pipeline.Status{Now: now, Since: now.Add(-time.Hour), Done: []pipeline.DoneItem{
		{Kind: pipeline.DoneMerged, ProjectID: "p1", Text: "#389 Pipeline legend colours merged", At: now.Add(-40 * time.Minute)},
		{Kind: pipeline.DoneReport, ProjectID: "p1", Text: "shell-test-echo DONE", At: now.Add(-19 * time.Minute)},
	}}
}

func teamRender(t *testing.T, f pipeline.TeamFacts, sel string, w, h int) []string {
	t.Helper()
	team := pipeline.BuildTeam(f)
	lines := RenderTeam(TeamView{Team: team, Selected: sel, Now: f.Now, Status: teamStatus(f.Now), Keys: "↵ open  r reply"}, w, h)
	if len(lines) != h {
		t.Fatalf("%dx%d: %d lines", w, h, len(lines))
	}
	for i, l := range lines {
		if lw := ansi.StringWidth(l); lw != w {
			t.Fatalf("%dx%d: line %d is %d wide: %q", w, h, i, lw, ansi.Strip(l))
		}
	}
	return lines
}

func teamHas(t *testing.T, what string, lines []string, want ...string) {
	t.Helper()
	s := strings.Join(stripAll(lines), "\n")
	for _, w := range want {
		if !strings.Contains(s, w) {
			t.Errorf("%s: no %q in\n%s", what, w, s)
		}
	}
}

func teamLineWith(lines []string, part string) string {
	for _, l := range stripAll(lines) {
		if strings.Contains(l, part) {
			return l
		}
	}
	return ""
}

func TestTeamBusyProjectAtFullSize(t *testing.T) {
	lines := teamRender(t, teamBusyFacts(teamNow), "k-tester", 170, 50)
	teamHas(t, "170x50", lines,
		"◆ you", "arbor-head-2", "picker-grok-mode", "arbor-auditor", "─ ● tester", "arbor-web-design", "site-dark-mode",
		"review", "check", "your word", "merged", "✓ #389",
		"◆ 1 needs you", "● 3 working", "○ 2 idle", "GitHub read 1m ago",
		"asks · 6m: Keep the amber accent", "Test #390 a", "no PR yet",
		"DONE SINCE YOU LOOKED (22:50, 1h ago)", "d lists all", "shell-test-echo DONE",
		"▸ tester  specialist · working · #390 ≈", "in   arbor-head-2 ──▶ tester   Test #390 at 9f3c2ab · 14m")
	if l := teamLineWith(lines, "─ ◆ you"); !strings.HasPrefix(strings.TrimLeft(l, " "), "╭─ ◆ you") {
		t.Errorf("you is not the first box on its row: %q", l)
	}
}

func TestTeamChipsRideTheEdgeTheyTravel(t *testing.T) {
	team := pipeline.BuildTeam(teamBusyFacts(teamNow))
	chips := map[string]pipeline.TeamChip{}
	for _, c := range team.Chips {
		chips[c.Text] = c
	}
	review, ok := chips["#390 review"]
	if !ok || review.From != "k-picker" || review.To != pipeline.StepID(pipeline.InReview) {
		t.Errorf("the review chip: %+v (%v)", review, ok)
	}
	test, ok := chips["#390 in test"]
	if !ok || test.From != "k-picker" || test.To != "k-tester" || !test.Guess {
		t.Errorf("the test chip does not ride to the tester: %+v (%v)", test, ok)
	}
	dark, ok := chips["no PR yet"]
	if !ok || dark.From != "k-dark" || !dark.Pending {
		t.Errorf("the dark mode chip: %+v (%v)", dark, ok)
	}
	for _, c := range team.Chips {
		if c.ItemID == "i-389" {
			t.Errorf("merged work rides an arrow: %+v", c)
		}
	}
	merged, _ := team.Node(pipeline.StepID(pipeline.MergedToday))
	if len(merged.Items) != 1 || merged.Items[0].ID != "i-389" {
		t.Errorf("the merged step holds %+v", merged.Items)
	}
	lines := teamRender(t, teamBusyFacts(teamNow), "", 170, 50)
	row := teamLineWith(lines, "│ Picker shows Grok")
	box, chip := strings.Index(row, "│ Picker shows Grok"), strings.Index(row, "#390 review")
	if chip < 0 || chip < box {
		t.Errorf("the review chip is not right of the picker box: %q", row)
	}
	row = teamLineWith(lines, "│ Test #390 at")
	if strings.Index(row, "◀═ #390 in test ≈") < strings.Index(row, "│ Test #390 at") {
		t.Errorf("the test chip does not arrive on the tester's right edge: %q", row)
	}
	row = teamLineWith(lines, "│ Landing page dark")
	if !strings.Contains(row, "┄┄ no PR yet") {
		t.Errorf("work with no pull request is not a dashed chip: %q", row)
	}
}

func TestTeamArrowsAndBoxesFollowTheFacts(t *testing.T) {
	f := teamBusyFacts(teamNow)
	f.Specialists = append(f.Specialists, "sleepy")
	team := pipeline.BuildTeam(f)
	sleepy, ok := team.Node("\x00spec:sleepy")
	if !ok || sleepy.Tone != pipeline.ToneOff || sleepy.Kind != pipeline.NodeSpecialist || sleepy.Key != "" || sleepy.Running {
		t.Errorf("a specialist that is not running: %+v (%v)", sleepy, ok)
	}
	tester, _ := team.Node("k-tester")
	if tester.Linked != 390 {
		t.Errorf("the tester links to #%d, want #390 from its newest message", tester.Linked)
	}
	if dark, _ := team.Node("k-dark"); dark.Owner != "k-web" || dark.Kind != pipeline.NodeWorker {
		t.Errorf("the specialist's worker hangs under %q as %v", dark.Owner, dark.Kind)
	}
	ends := team.Arrows("k-lead")
	want := map[string]bool{pipeline.YouID: true, "k-picker": true, "k-tester": true, "k-auditor": true, "k-web": true, "\x00spec:sleepy": true}
	for _, e := range ends {
		delete(want, e)
	}
	if len(want) > 0 {
		t.Errorf("the lead's arrows %q miss %v", ends, want)
	}
	asks := 0
	for _, e := range team.Edges {
		if e.Kind == pipeline.EdgeAsk && e.To == pipeline.YouID {
			asks++
			if e.From != "k-web" || !strings.Contains(e.Label, "amber") {
				t.Errorf("a question to you from %q: %q", e.From, e.Label)
			}
		}
		if e.Kind == pipeline.EdgeYou && e.Label != "" {
			t.Errorf("the arrow from you to the lead says %q", e.Label)
		}
	}
	if asks != 1 {
		t.Errorf("%d questions to you, want 1", asks)
	}
	if team.Needs != 1 || team.Working != 3 || team.Idle != 2 {
		t.Errorf("counts: needs %d working %d idle %d", team.Needs, team.Working, team.Idle)
	}
}

func TestTeamQuietProject(t *testing.T) {
	lead := teamAgent("k-lead", "arbor-head-2", "lead", pipeline.StateIdle)
	f := pipeline.TeamFacts{
		Board:   pipeline.Board{Project: pipeline.Project{ID: "p1", Name: "arbor", Lead: "arbor-head-2"}},
		Members: []pipeline.TeamMember{{Agent: lead, Since: teamNow.Add(-3 * time.Hour)}},
		Now:     teamNow,
	}
	for _, sz := range [][2]int{{170, 50}, {120, 34}, {80, 24}} {
		lines := RenderTeam(TeamView{Team: pipeline.BuildTeam(f), Selected: "k-lead", Now: teamNow, Status: pipeline.Status{Now: teamNow}}, sz[0], sz[1])
		teamHas(t, fmt.Sprint(sz), lines, "nothing waits on you", "arbor-head-2", "nothing yet")
		if s := strings.Join(stripAll(lines), "\n"); strings.Contains(s, "asks") || strings.Contains(s, "#") {
			t.Errorf("%v: a quiet project draws a question or work:\n%s", sz, s)
		}
	}
}

func TestTeamNarrowWindowListsTheDiagram(t *testing.T) {
	lines := teamRender(t, teamBusyFacts(teamNow), "k-tester", 80, 24)
	teamHas(t, "80x24", lines,
		"◆ you ◀── asks · 6m ── ◆ arbor-web-designer", "● arbor-head-2", "picker-grok-models ══ #390 review",
		"tester  ◀══ #390 in test ≈", "site-dark-mode ┄┄ no PR yet", "review ══ check ══ your word ══▶ merged #389",
		"✓ DONE SINCE YOU LOOKED", "▸ tester")
	if l := teamLineWith(lines, "● tester"); !strings.HasPrefix(l, "▎") {
		t.Errorf("the selected box is not marked: %q", l)
	}
}

func TestTeamDonePanel(t *testing.T) {
	f := teamBusyFacts(teamNow)
	wide := teamRender(t, f, "", 170, 50)
	head := teamLineWith(wide, "DONE SINCE YOU LOOKED")
	if !strings.HasPrefix(strings.TrimLeft(head, " "), "╭─ DONE SINCE YOU LOOKED") || !strings.HasSuffix(strings.TrimRight(head, " "), "d lists all ─╮") {
		t.Errorf("the done panel's top: %q", head)
	}
	if row := teamLineWith(wide, "#389 Pipeline legend colours merged"); !strings.Contains(row, "shell-test-echo DONE") {
		t.Errorf("the done items do not share a row: %q", row)
	}
	narrow := teamRender(t, f, "", 80, 24)
	if l := teamLineWith(narrow, "✓ DONE SINCE"); !strings.HasSuffix(strings.TrimRight(l, " "), " d") {
		t.Errorf("the narrow done line does not offer d: %q", l)
	}
	lines := RenderTeam(TeamView{Team: pipeline.BuildTeam(f), Now: teamNow, Status: pipeline.Status{Now: teamNow}}, 170, 50)
	teamHas(t, "nothing done", lines, "DONE TODAY", "nothing yet")
}

func teamCrowd(specialists, workers int) pipeline.TeamFacts {
	lead := teamAgent("k-lead", "arbor-head-2", "lead", pipeline.StateWorking)
	f := pipeline.TeamFacts{Board: pipeline.Board{Project: pipeline.Project{ID: "p1", Name: "arbor", Lead: "arbor-head-2"}, Flow: &pipeline.FlowInfo{}}, Now: teamNow}
	f.Members = append(f.Members, pipeline.TeamMember{Agent: lead, Since: teamNow.Add(-time.Minute), Line: "a long line about what the lead is doing right now"})
	var review []pipeline.Item
	owners := []string{"k-lead"}
	for s := 0; s < specialists; s++ {
		name := fmt.Sprintf("specialist-number-%d", s)
		key := "k-s" + fmt.Sprint(s)
		st := []pipeline.AgentState{pipeline.StateWorking, pipeline.StateIdle, pipeline.StateNeedsYou}[s%3]
		f.Specialists = append(f.Specialists, name)
		m := pipeline.TeamMember{Agent: teamAgent(key, name, "agent", st), Specialist: true, Since: teamNow.Add(-time.Duration(s+1) * time.Minute), Line: "Test #" + fmt.Sprint(400+s) + " please"}
		if st == pipeline.StateNeedsYou {
			m.Asks, m.AsksAt = "a question from "+name, teamNow.Add(-time.Minute)
			f.Needs = append(f.Needs, pipeline.Need{Key: "agent:" + key, ProjectID: "p1", Name: name, Line: m.Asks, When: m.AsksAt, AgentKey: key})
		}
		f.Members = append(f.Members, m)
		owners = append(owners, key)
	}
	for _, owner := range owners {
		for w := 0; w < workers; w++ {
			key := fmt.Sprintf("%s-w%d", owner, w)
			a := teamAgent(key, fmt.Sprintf("worker-%s-%d-with-a-long-name", owner, w), "worker", pipeline.StateWorking)
			a.LeadKey = owner
			f.Members = append(f.Members, pipeline.TeamMember{Agent: a, Since: teamNow.Add(-time.Minute), Task: "task " + key})
			n := 400 + len(review)
			review = append(review, pipeline.Item{ID: "i-" + key, ProjectID: "p1", PR: teamPR(n, "work "+key, key), Agents: []pipeline.Agent{a}, Block: pipeline.InReview})
		}
	}
	f.Board.Blocks = []pipeline.BlockItems{{Block: pipeline.Block{ID: pipeline.InReview}, Items: review}}
	return f
}

func TestTeamFitsEveryCrowdAndSize(t *testing.T) {
	sizes := [][2]int{{170, 50}, {140, 40}, {120, 34}, {100, 30}, {80, 24}, {60, 18}, {40, 12}}
	for specialists := 0; specialists <= 6; specialists++ {
		for workers := 0; workers <= 3; workers++ {
			f := teamCrowd(specialists, workers)
			team := pipeline.BuildTeam(f)
			for _, sel := range []string{"", "k-lead", team.Nodes[len(team.Nodes)-1].ID} {
				for _, sz := range sizes {
					lines := teamRender(t, f, sel, sz[0], sz[1])
					if sel == "" || sz[1] < 20 {
						continue
					}
					n, _ := team.Node(sel)
					if !strings.Contains(strings.Join(stripAll(lines), "\n"), "▸ "+fitText(n.Name, 20)[:min(len(n.Name), 12)]) {
						t.Errorf("%d specialists, %d workers each, %v: the selected %s has no detail line", specialists, workers, sz, n.Name)
					}
				}
			}
		}
	}
}

func TestTeamPictureHoldsTheWholeDiagram(t *testing.T) {
	f := teamCrowd(6, 3)
	lines := TeamPicture(TeamView{Team: pipeline.BuildTeam(f), Now: teamNow, Status: pipeline.Status{Now: teamNow}}, 170)
	s := strings.Join(lines, "\n")
	for _, w := range []string{"specialist-number-5", "worker-k-s5-2-", "#420 review"} {
		if !strings.Contains(s, w) {
			t.Errorf("the picture has no %q:\n%s", w, s)
		}
	}
	for i, l := range lines {
		if ansi.StringWidth(l) > 170 || strings.Contains(l, "\x1b") {
			t.Errorf("line %d is not plain or too wide: %q", i, l)
		}
	}
}

func TestTeamWorkNobodyIsOnSitsInItsStep(t *testing.T) {
	f := teamBusyFacts(teamNow)
	loop := teamPR(41, "made-up loop", "made-up-loop")
	draft := teamPR(42, "half done", "half-done")
	draft.Draft = true
	f.Board.Blocks = append(f.Board.Blocks,
		pipeline.BlockItems{Block: pipeline.Block{ID: pipeline.InFix}, Items: []pipeline.Item{{ID: "i-41", ProjectID: "p1", PR: loop, Block: pipeline.InFix}}},
		pipeline.BlockItems{Block: pipeline.Block{ID: pipeline.Working}, Items: []pipeline.Item{{ID: "i-42", ProjectID: "p1", PR: draft, Block: pipeline.Working}}})
	team := pipeline.BuildTeam(f)
	review, _ := team.Node(pipeline.StepID(pipeline.InReview))
	var ids []string
	for _, it := range review.Items {
		ids = append(ids, it.ID)
	}
	if strings.Join(ids, " ") != "i-41 i-390 i-42" {
		t.Errorf("the review step holds %q", ids)
	}
	for _, c := range team.Chips {
		if c.ItemID == "i-41" || c.ItemID == "i-42" {
			t.Errorf("work nobody is on rides an arrow: %+v", c)
		}
	}
	teamHas(t, "170x50", teamRender(t, f, "", 170, 50), "✗ #41 made-up", "┄ #42 half")
	teamHas(t, "80x24", teamRender(t, f, "", 80, 24), "review ✗ #41 ┄ #42")
}
