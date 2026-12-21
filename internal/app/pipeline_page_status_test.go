package app

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/pipeline"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type pageClock struct{ t time.Time }

func (c *pageClock) now() time.Time { return c.t }

func pageClockScene(t *testing.T, w, h int) (*keyScene, *pageClock) {
	t.Helper()
	sc := oneSceneKeys(t, w, h)
	clock := &pageClock{t: time.Date(2026, 12, 16, 15, 0, 0, 0, time.Local)}
	sc.m.one.now = clock.now
	return sc, clock
}

func pageOpen(t *testing.T, m *Model) {
	t.Helper()
	m.pipe.reading = false
	feed(m, command(m, "pipeline"))
	m.View()
	if m.one.overlay != ovPipeline {
		t.Fatalf("the page did not open (notice %q)", m.notice)
	}
}

func pageLooked(t *testing.T, m *Model, id string) (time.Time, bool) {
	t.Helper()
	got, err := workspace.Open(m.ws.Home()).ReadLooked()
	if err != nil {
		t.Fatalf("read looked.json: %v", err)
	}
	at, ok := got[id]
	return at, ok
}

func pageDone(m *Model) string {
	var out []string
	for _, d := range m.pipelineStatus().Done {
		out = append(out, d.Text)
	}
	return strings.Join(out, ",")
}

func pageHistory(t *testing.T, m *Model, recs ...workspace.HistoryRecord) {
	t.Helper()
	for _, r := range recs {
		if err := m.ws.AppendHistory(r); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPipelinePageStampsTheLookOnlyAfterThreeSecondsOnScreen(t *testing.T) {
	sc, clock := pageClockScene(t, 120, 34)
	m := sc.m
	pageOpen(t, m)
	clock.t = clock.t.Add(2 * time.Second)
	press(m, "esc")
	if at, ok := pageLooked(t, m, sc.a.ID); ok {
		t.Fatalf("a page that only flashed by was stamped at %v", at)
	}
	pageOpen(t, m)
	press(m, "j")
	press(m, "tab")
	clock.t = clock.t.Add(5 * time.Second)
	press(m, "esc")
	if at, ok := pageLooked(t, m, sc.a.ID); !ok || !at.Equal(clock.t) {
		t.Fatalf("leaving after 5 seconds stamped %v (%v), want %v", at, ok, clock.t)
	}
	info, err := os.Stat(filepath.Join(m.ws.Home(), workspace.LookedFile))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("looked.json: %v %v", info, err)
	}
}

func TestPipelinePageDotStampsNow(t *testing.T) {
	sc, clock := pageClockScene(t, 120, 34)
	m := sc.m
	pageOpen(t, m)
	if s := oneScreenText(m); !strings.Contains(s, "DONE TODAY") {
		t.Fatalf("no stamp yet, but the header is not DONE TODAY:\n%s", s)
	}
	press(m, ".")
	if at, ok := pageLooked(t, m, sc.a.ID); !ok || !at.Equal(clock.t) {
		t.Fatalf(". stamped %v (%v), want %v", at, ok, clock.t)
	}
	if s := oneScreenText(m); !strings.Contains(s, "DONE SINCE YOU LOOKED (15:00, just now)") {
		t.Errorf("after . the header does not count from now over the diagram:\n%s", s)
	}
	if m.one.overlay != ovPipeline {
		t.Error(". closed the page")
	}
}

func TestPipelinePageShowsWhatWasDoneSinceALookDaysAgo(t *testing.T) {
	sc, clock := pageClockScene(t, 120, 34)
	m := sc.m
	now := clock.t
	looked := now.Add(-50 * time.Hour)
	if err := workspace.Open(m.ws.Home()).StampLooked([]string{sc.a.ID, sc.b.ID}, looked); err != nil {
		t.Fatal(err)
	}
	pageHistory(t, m,
		workspace.HistoryRecord{Name: "before-look", ProjectID: sc.a.ID, Ended: looked.Add(-time.Hour), HowItEnded: workspace.EndedFinished},
		workspace.HistoryRecord{Name: "day-before", ProjectID: sc.a.ID, Ended: now.Add(-40 * time.Hour), HowItEnded: workspace.EndedFinished},
		workspace.HistoryRecord{Name: "today-run", ProjectID: sc.a.ID, Ended: now.Add(-time.Hour), HowItEnded: workspace.EndedFinished},
	)
	pageOpen(t, m)
	got := pageDone(m)
	if !strings.Contains(got, "today-run finished") || !strings.Contains(got, "day-before finished") || strings.Contains(got, "before-look") {
		t.Errorf("DONE: %s", got)
	}
	s := oneScreenText(m)
	if !strings.Contains(s, "DONE SINCE YOU LOOKED ("+looked.Format("Mon 15:04")+", 2d ago)") || !strings.Contains(s, "2 ended") {
		t.Errorf("the header does not name the look and its count:\n%s", s)
	}
	if from := m.pipelineLookedFrom(); !from.Equal(looked) {
		t.Errorf("the merged search starts at %v, want the look %v", from, looked)
	}
}

func TestPipelinePageWithAMissingOrDamagedLookedFileShowsToday(t *testing.T) {
	sc, clock := pageClockScene(t, 120, 34)
	m := sc.m
	path := filepath.Join(m.ws.Home(), workspace.LookedFile)
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	pageOpen(t, m)
	if s := oneScreenText(m); !strings.Contains(s, "DONE TODAY") || strings.Contains(s, "SINCE YOU LOOKED") {
		t.Fatalf("a damaged looked.json did not fall back to today:\n%s", s)
	}
	clock.t = clock.t.Add(10 * time.Second)
	press(m, "esc")
	if at, ok := pageLooked(t, m, sc.a.ID); !ok || !at.Equal(clock.t) {
		t.Errorf("leaving did not replace the damaged file: %v %v", at, ok)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	pageOpen(t, m)
	if s := oneScreenText(m); !strings.Contains(s, "DONE TODAY") {
		t.Errorf("a missing looked.json did not fall back to today:\n%s", s)
	}
}

func TestPipelinePageReadsPastDaysOnceAndOnlyTheLastDays(t *testing.T) {
	sc, clock := pageClockScene(t, 120, 34)
	m := sc.m
	now := clock.t
	if err := m.ws.StampLooked([]string{sc.a.ID, sc.b.ID}, now.Add(-20*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	pageHistory(t, m,
		workspace.HistoryRecord{Name: "too-old", ProjectID: sc.a.ID, Ended: now.Add(-16 * 24 * time.Hour), HowItEnded: workspace.EndedFinished},
		workspace.HistoryRecord{Name: "past-run", ProjectID: sc.a.ID, Ended: now.Add(-3 * 24 * time.Hour), HowItEnded: workspace.EndedFinished},
	)
	pageOpen(t, m)
	if got := pageDone(m); !strings.Contains(got, "past-run") || strings.Contains(got, "too-old") {
		t.Fatalf("done %q", got)
	}
	if !m.pipelineCountFrom().Equal(pipeline.OldestCounted(now)) {
		t.Errorf("the merged search starts at %v, want the cap %v", m.pipelineCountFrom(), pipeline.OldestCounted(now))
	}
	if s := oneScreenText(m); !strings.Contains(s, "counting only the last 14 days") {
		t.Errorf("the header does not say the look is past the cap:\n%s", s)
	}
	pageHistory(t, m,
		workspace.HistoryRecord{Name: "added-later", ProjectID: sc.a.ID, Ended: now.Add(-3*24*time.Hour + time.Minute), HowItEnded: workspace.EndedFinished},
		workspace.HistoryRecord{Name: "today-later", ProjectID: sc.a.ID, Ended: now.Add(-time.Minute), HowItEnded: workspace.EndedFinished},
	)
	m.pipe.reading = false
	feed(m, m.pipelineRead())
	got := pageDone(m)
	if strings.Contains(got, "added-later") {
		t.Errorf("a past day's file was read again on a refresh: %q", got)
	}
	if !strings.Contains(got, "today-later") || !strings.Contains(got, "past-run") {
		t.Errorf("today's file was not read again, or the past day was lost: %q", got)
	}
}

func TestPipelinePageHelpSaysDoneSinceYouLookedAndTheAgents(t *testing.T) {
	found := false
	for _, c := range paletteCmds {
		if c.name != "pipeline" {
			continue
		}
		found = true
		for _, want := range []string{"done since you looked", "Tab picks an agent", "the list's keys act on it"} {
			if !strings.Contains(c.help, want) {
				t.Errorf("the :pipeline help says %q, with no %q", c.help, want)
			}
		}
	}
	if !found {
		t.Error("no :pipeline in the palette")
	}
}

var pageDiagram = regexp.MustCompile("[◆◇] you")

func TestPipelinePageAt80x24ShowsTheDoneCountAndDListsAllAndScrolls(t *testing.T) {
	sc, clock := pageClockScene(t, 80, 24)
	m := sc.m
	now := clock.t
	if err := m.ws.StampLooked([]string{sc.a.ID, sc.b.ID}, now.Add(-50*time.Hour)); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 40; i++ {
		pageHistory(t, m, workspace.HistoryRecord{Name: "run-" + string(rune('a'+i%26)) + string(rune('a'+i/26)), ProjectID: sc.a.ID, Ended: now.Add(-time.Duration(i+1) * time.Minute), HowItEnded: workspace.EndedFinished})
	}
	pageOpen(t, m)
	s := oneScreenText(m)
	if !strings.Contains(s, "· 40 ended") || !strings.Contains(s, " d") || !pageDiagram.MatchString(s) {
		t.Fatalf("80x24 does not show the count, d, and the diagram:\n%s", s)
	}
	if b := bottomLine(m); !strings.Contains(b, "↵ open agent") {
		t.Errorf("the bottom line: %q", b)
	}
	press(m, "d")
	s = oneScreenText(m)
	if !strings.Contains(s, "run-aa finished") || pageDiagram.MatchString(s) {
		t.Fatalf("d did not list DONE in place of the diagram:\n%s", s)
	}
	for i := 0; i < 60; i++ {
		press(m, "j")
	}
	if s := oneScreenText(m); !strings.Contains(s, "run-nb finished") {
		t.Errorf("j did not reach the last item:\n%s", s)
	}
	press(m, "esc")
	if m.one.overlay != ovPipeline || m.pipe.doneOpen || !pageDiagram.MatchString(oneScreenText(m)) {
		t.Errorf("Esc did not go back to the diagram: overlay %q", m.one.overlay.name())
	}
}

func TestPipelinePageDoneLeavesOutAPausedAgentAndSaysAVanishPlainly(t *testing.T) {
	sc := diaScene(t, "pipeline")
	m := sc.m
	now := m.oneNow()
	for _, name := range []string{"needy", "gone-one"} {
		pageHistory(t, m, workspace.HistoryRecord{Name: name, ProjectID: sc.a.ID, Ended: now, HowItEnded: workspace.EndedVanished})
	}
	m.pipe.reading = false
	feed(m, m.pipelineRead())
	all := pageDone(m)
	if strings.Contains(all, "needy") || strings.Contains(all, "vanished") || !strings.Contains(all, "gone-one stopped running") {
		t.Errorf("DONE: %s", all)
	}
}

func TestPipelinePageCountsNeedsAsTheInboxDoes(t *testing.T) {
	sc := oneSceneKeys(t, 120, 34)
	m := sc.m
	lead := m.agents.Inner().Crews["ag000001"]
	lead.Workers = append([]crew.Worker(nil), lead.Workers...)
	lead.Workers[1].Report = crew.Report{Status: crew.ReportBlocked, Question: "May I drop the legacy column?", ID: "b1", At: m.oneNow().Add(-7 * time.Minute)}
	m.agents.Inner().Crews["ag000001"] = lead
	feed(m, command(m, "status"))
	m.View()
	n := len(m.inboxNeeds())
	st := m.pipelineStatus()
	if n < 2 || len(st.Needs) != n || st.Asks != n {
		t.Errorf("inbox %d, NEEDS YOU %d, DOING NOW asks %d", n, len(st.Needs), st.Asks)
	}
	boards, _ := m.pipelineBoards()
	on := 0
	for _, b := range boards {
		for _, it := range b.Items() {
			if it.Block == pipeline.NeedsYou {
				on++
			}
		}
	}
	if on != n {
		t.Errorf("the diagrams hold %d in needs you, the inbox %d", on, n)
	}
	s := oneScreenText(m)
	if !regexp.MustCompile("◆ " + string(rune('0'+n)) + " (needs you|asks)").MatchString(s) {
		t.Errorf("the header does not count the needs:\n%s", s)
	}
}

func TestPipelinePageRThatDidNothingHoldsWhatIsTypedBehindIt(t *testing.T) {
	sc := diaScene(t, "pipeline")
	m := sc.m
	m.letterHold = true
	pipeSelect(t, m, "#9")
	m.View()
	sel := m.pipe.box
	cursor, _ := m.agents.CursorRow()
	tmux := len(sc.tmuxCalls(t))
	pressCmd(m, "r")
	for _, k := range strings.Split("keep working", "") {
		pressCmd(m, k)
	}
	row, _ := m.agents.CursorRow()
	if m.pipe.box != sel || row.Key != cursor.Key {
		t.Errorf("the typed text moved the selection to %q (list cursor %q)", m.pipe.box, row.Key)
	}
	if m.one.overlay != ovPipeline || m.listQuestionOpen() || m.agents.ReplyOpen() || len(sc.tmuxCalls(t)) != tmux {
		t.Errorf("the typed text acted: overlay %q, question %v, notice %q", m.one.overlay.name(), m.listQuestionOpen(), m.notice)
	}
}
