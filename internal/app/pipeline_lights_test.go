package app

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/pipeline"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func colourTerminal(t *testing.T) {
	t.Helper()
	was := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(was) })
}

func lightPage(t *testing.T) *keyScene {
	t.Helper()
	colourTerminal(t)
	sc := pipeScene(t)
	sc.m.Update(struct{}{})
	sc.m.View()
	return sc
}

func lightTick(m *Model) bool {
	_, cmd := m.Update(lightTickMsg{gen: m.pipe.lights.gen})
	m.View()
	return cmd != nil
}

func TestTheClockRunsWhileThePageShowsWorkAndStopsWhenItCloses(t *testing.T) {
	sc := lightPage(t)
	m := sc.m
	if !m.pipe.lights.ticking || !m.pipe.lights.busy || !lightTick(m) || !m.pipe.lights.lit {
		t.Fatalf("no clock with agents working: %+v", m.pipe.lights)
	}
	press(m, "esc")
	m.View()
	if m.one.overlay == ovPipeline {
		t.Fatal("the page is still open")
	}
	if m.pipe.lights.busy || m.pipe.lights.motion.Project() != "" {
		t.Errorf("the page's lights outlive it: %+v", m.pipe.lights)
	}
}

func TestAnOldTickNeverStartsASecondClock(t *testing.T) {
	m := lightPage(t).m
	gen := m.pipe.lights.gen
	draws := m.frameDraws
	if _, cmd := m.Update(lightTickMsg{gen: gen - 1}); cmd != nil {
		t.Error("an old tick goes on")
	}
	m.View()
	if m.frameDraws != draws || m.pipe.lights.gen != gen {
		t.Error("an old tick drew a frame or moved the clock on")
	}
}

func TestNoClockWithTheSettingOffAndThePageIsStill(t *testing.T) {
	m := lightPage(t).m
	if !m.saveSetting("Moving lights", func(s *keys.Settings) { s.StillLights = true }) {
		t.Fatal(m.notice)
	}
	m.notice = ""
	m.Update(struct{}{})
	if lightTick(m) || m.pipe.lights.ticking {
		t.Error("the clock goes on with the setting off")
	}
	still := m.pipelineText(120, 30)
	m.pipe.lights = lightsState{}
	if m.pipelineText(120, 30) != still {
		t.Error("the page is not the still page")
	}
	m.Update(struct{}{})
	if m.pipe.lights.ticking {
		t.Error("the clock started with the setting off")
	}
}

func TestNoClockWhileTheOwnerTypesOrAnswersOrReadsHelp(t *testing.T) {
	for _, key := range []string{":", "?", "d"} {
		m := lightPage(t).m
		pipeSelect(t, m, "#7")
		feed(m, pressCmd(m, key))
		m.View()
		if _, want := m.lightsWant(); want {
			t.Errorf("%s: the clock runs over it", key)
		}
		if lightTick(m) {
			t.Errorf("%s: the next tick goes on", key)
		}
	}
}

func TestNoClockInAWindowNobodyLooksAt(t *testing.T) {
	m := lightPage(t).m
	m.pipe.lights.pane = "%9"
	m.Update(lightLookMsg{ok: true})
	if !m.pipe.lights.hidden || lightTick(m) || m.pipe.lights.ticking {
		t.Fatal("the clock runs in a hidden window")
	}
	draws := m.frameDraws
	m.Update(lightLookMsg{ok: true})
	m.View()
	if m.frameDraws != draws {
		t.Error("looking again drew a frame")
	}
	m.Update(lightLookMsg{ok: true, look: logoLook{viewers: []logoClient{{id: "1"}}}})
	if m.pipe.lights.hidden || !m.pipe.lights.ticking {
		t.Error("the clock did not start again when the window was shown")
	}
	m.Update(lightLookMsg{ok: true, look: logoLook{hidden: true, viewers: []logoClient{{id: "1"}}}})
	if !m.pipe.lights.hidden {
		t.Error("a pane behind a zoomed one counts as shown")
	}
	m.Update(lightLookMsg{})
	if m.pipe.lights.hidden {
		t.Error("a look that failed hides the lights")
	}
}

func TestTheListsHeadingFadesOnlyWhileSomethingNeedsYou(t *testing.T) {
	colourTerminal(t)
	sc := oneSceneKeys(t, 120, 34)
	m := sc.m
	m.Update(struct{}{})
	m.View()
	if m.oneNeedsCount() == 0 || !m.pipe.lights.ticking {
		t.Fatalf("no clock with %d waiting", m.oneNeedsCount())
	}
	m.View()
	seen := map[string]bool{}
	for range 8 {
		lightTick(m)
		m.pipe.lights.at = m.pipe.lights.at.Add(180 * time.Millisecond)
		m.frameFresh, m.frameReuse = false, false
		for _, l := range strings.Split(m.View(), "\n") {
			if strings.Contains(l, "needs you · ") {
				seen[l] = true
			}
		}
	}
	if len(seen) < 2 {
		t.Errorf("the heading was drawn %d ways", len(seen))
	}
	sc.listing(interactive("i0000001", "one", sc.a.Path, 500, "working", "busy"))
	sc.poll(t)
	m.View()
	for range 3 {
		lightTick(m)
	}
	if n := m.oneNeedsCount(); n != 0 || m.pipe.lights.ticking {
		t.Errorf("the clock runs with %d waiting: %+v", n, m.pipe.lights)
	}
}

func TestAPlainTerminalsHeadingStaysStill(t *testing.T) {
	was := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.Ascii)
	t.Cleanup(func() { lipgloss.SetColorProfile(was) })
	m := oneSceneKeys(t, 120, 34).m
	m.Update(struct{}{})
	if m.pipe.lights.ticking {
		t.Error("a clock that nothing on screen can show")
	}
}

func TestPipelineSaysWhenTheShownProjectIsGone(t *testing.T) {
	sc := pipeOnSecondProject(t)
	m := sc.m
	if err := sc.ws.RemoveProject(sc.b.ID); err != nil {
		t.Fatal(err)
	}
	pipeAgentLeavesSecondProject(t, sc)
	m.Update(struct{}{})
	m.View()
	pipeWantShown(t, m, sc.a.ID, 1)
	want := "That project is no longer on the page: " + sc.a.Name + " is shown now"
	if m.notice != want {
		t.Errorf("notice %q, want %q", m.notice, want)
	}
	m.notice = ""
	m.Update(struct{}{})
	m.View()
	if strings.Contains(m.notice, "no longer on the page") {
		t.Error("it says so twice")
	}
}

func TestNoClockOverTheReplyBox(t *testing.T) {
	colourTerminal(t)
	e := newInboxPreviewEnv(t, treeIdleScreen)
	m := e.m
	command(m, "pipeline")
	m.View()
	diaChoose(t, m, "arbor-live-one")
	feed(m, m.agentsAfterKey())
	m.pipe.lights.busy, m.pipe.lights.needs, m.pipe.lights.fresh = true, true, true
	if _, want := m.lightsWant(); !want {
		t.Fatal("no clock before the reply")
	}
	diaKey(m, "r")
	m.View()
	if !m.agents.ReplyOpen() {
		t.Fatalf("no reply box (notice %q)", m.notice)
	}
	m.pipe.lights.busy, m.pipe.lights.needs, m.pipe.lights.fresh = true, true, true
	if _, want := m.lightsWant(); want {
		t.Error("the clock runs over the reply box")
	}
	if lightTick(m) {
		t.Error("the next tick goes on")
	}
}

func TestALightFrameDrawsThePageAsAFullFrameDoes(t *testing.T) {
	m := lightPage(t).m
	now := m.oneNow()
	m.one.now = func() time.Time { return now }
	m.Update(struct{}{})
	m.View()
	for range 5 {
		now = now.Add(driftEvery)
		if !lightTick(m) {
			t.Fatal("the clock stopped")
		}
		quick := m.frame
		m.frameFresh, m.frameReuse = false, false
		if full := m.View(); full != quick {
			t.Fatal("a light's frame differs from a full one")
		}
	}
}

func passScene(t *testing.T) (*Model, func()) {
	t.Helper()
	colourTerminal(t)
	sc := diaScene(t, "pipeline")
	m := sc.m
	in := m.agents.Inner()
	p := in.Projects[sc.a.ID]
	p.Lead, p.Specialists = "arbor-live-one", []string{"bg-one", "needy"}
	in.Projects[sc.a.ID] = p
	m.pipe.project = sc.a.ID
	now := m.oneNow().Add(30 * time.Second)
	m.one.now = func() time.Time { return now }
	in.Now = m.one.now
	in.CatchUps["claude:i0000001"] = tokens.CatchUp{Handoffs: []tokens.Handoff{{ID: "h1", Out: true, Other: "bg-one", Text: "please test #9", At: now.Add(-4 * time.Minute)}}}
	return m, func() {
		in.Answer.Held.Passes = map[string][]workspace.Delivered{sc.a.ID: {
			{ID: "d1", From: "bg-one", To: "arbor-live-one", At: now.Add(-3 * time.Minute)},
			{ID: "d2", From: "arbor-live-one", To: "bg-one", At: now.Add(-2 * time.Minute)},
			{ID: "d3", From: "arbor-live-one", To: "needy", At: now.Add(-time.Minute)},
		}}
	}
}

func TestAPassWithoutWordsNeverReplacesWhatAHandoffSaid(t *testing.T) {
	m, send := passScene(t)
	before, _, _, _ := m.pipelineTeam()
	send()
	after, _, _, _ := m.pipelineTeam()
	linked := func(tm pipeline.Team) int {
		for _, n := range tm.Nodes {
			if n.Name == "bg-one" {
				return n.Linked
			}
		}
		return -1
	}
	if linked(before) != 9 || linked(after) != 9 {
		t.Errorf("the tester's link: %d, then %d after the pass", linked(before), linked(after))
	}
	if len(before.Steps()) != len(after.Steps()) || len(before.Chips) != len(after.Chips) {
		t.Errorf("steps %d to %d, chips %d to %d", len(before.Steps()), len(after.Steps()), len(before.Chips), len(after.Chips))
	}
	for i, e := range before.Edges {
		if got := after.Edges[i]; e.Label != "" && got != e {
			t.Errorf("the pipe that had words: %+v, now %+v", e, got)
		}
	}
	quiet := false
	for _, e := range after.Edges {
		quiet = quiet || e.Kind == pipeline.EdgeTalk && e.Label == "" && e.Talked()
	}
	if !quiet {
		t.Error("the pass between two others gives its pipe no time")
	}
}

func TestWithTheLightsOffPassesChangeNothingOnThePage(t *testing.T) {
	m, send := passScene(t)
	if !m.saveSetting("Moving lights", func(s *keys.Settings) { s.StillLights = true }) {
		t.Fatal(m.notice)
	}
	m.notice = ""
	m.Update(struct{}{})
	sizes := [][2]int{{170, 50}, {150, 40}, {120, 30}, {80, 24}, {60, 20}}
	pages := func() []string {
		var out []string
		team, _, _, _ := m.pipelineTeam()
		for _, n := range team.Nodes {
			m.pipe.box, m.pipe.boxAt, m.pipe.boxName = n.ID, team.Index(n.ID), n.Name
			for _, sz := range sizes {
				out = append(out, n.Name+"\n"+m.pipelineText(sz[0], sz[1]))
			}
		}
		return out
	}
	main := pages()
	send()
	got := pages()
	if len(got) != len(main) {
		t.Fatalf("%d pages, then %d", len(main), len(got))
	}
	for i := range got {
		if got[i] != main[i] {
			a, b := strings.Split(got[i], "\n"), strings.Split(main[i], "\n")
			for j := range min(len(a), len(b)) {
				if a[j] != b[j] {
					t.Errorf("page %d, line %d with passes:\n%q\nwithout:\n%q", i, j, a[j], b[j])
				}
			}
		}
	}
}
