package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

func wholeScene(t *testing.T, words string) (*Model, string) {
	t.Helper()
	m := flowTeamScene(t).m
	key := flowTeamBox(t, m, "bg-one").Key
	wholeSay(m, key, words)
	return m, key
}

func wholeSay(m *Model, key, words string) {
	in := m.agents.Inner()
	if in.Last == nil {
		in.Last, in.LastAt = map[string]string{}, map[string]time.Time{}
	}
	if in.LastAt == nil {
		in.LastAt = map[string]time.Time{}
	}
	delete(in.CatchUps, key)
	in.Last[key], in.LastAt[key] = words, m.oneNow().Add(-14*time.Minute)
}

func wholeSpace(m *Model) {
	send(m, tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
}

func wholeNumbered(n int) string {
	var lines []string
	for i := 1; i <= n; i++ {
		lines = append(lines, fmt.Sprintf("- step %03d of the plan", i))
	}
	return strings.Join(lines, "\n")
}

func TestSpaceShowsTheWholeLastMessageWithItsShape(t *testing.T) {
	words := "Here is what I did.\n\n- fixed the form\n- wrote a test\n\n```go\nfunc a() {\n    return\n}\n```\n\nThe very last words."
	for _, width := range []int{60, 80, 120, 200} {
		m, _ := wholeScene(t, words)
		send(m, tea.WindowSizeMsg{Width: width, Height: 34})
		wholeSpace(m)
		got := oneScreenText(m)
		for _, w := range []string{"▸ bg-one · ", "last message · 14m", "Here is what I did.", "- fixed the form", "- wrote a test", "func a() {", "    return", "The very last words.", "Space or Esc goes back", "Esc back"} {
			if !strings.Contains(got, w) {
				t.Errorf("width %d: no %q:\n%s", width, w, got)
			}
		}
		if strings.Contains(got, "needs you   ●") || strings.Contains(got, "rest is in the agent") {
			t.Errorf("width %d: the diagram or the cut note is there:\n%s", width, got)
		}
		for _, l := range strings.Split(m.View(), "\n") {
			if ansi.StringWidth(l) > width {
				t.Errorf("width %d: a line is %d wide: %q", width, ansi.StringWidth(l), ansi.Strip(l))
			}
		}
		lines := strings.Split(got, "\n")
		if bar := lines[len(lines)-1]; strings.Contains(bar, "Esc closes") || strings.Contains(bar, "Space back") || strings.Count(bar, "Esc") != 1 {
			t.Errorf("width %d: the bottom line is %q", width, bar)
		}
		wholeSpace(m)
		if got := oneScreenText(m); !strings.Contains(got, "needs you   ●") || m.pipe.box == "" || m.pipe.boxName != "bg-one" {
			t.Errorf("width %d: Space did not go back to the same box %q:\n%s", width, m.pipe.boxName, got)
		}
	}
}

func TestTheWholeMessageScrollsAndKeepsThePlaceWhenWordsArrive(t *testing.T) {
	m, key := wholeScene(t, wholeNumbered(60))
	wholeSpace(m)
	if s := oneScreenText(m); !strings.Contains(s, "step 001") || strings.Contains(s, "step 060") {
		t.Fatalf("not at the top:\n%s", s)
	}
	press(m, "G")
	if s := oneScreenText(m); !strings.Contains(s, "step 060") || strings.Contains(s, "step 001") {
		t.Fatalf("G:\n%s", s)
	}
	press(m, "g")
	for range 10 {
		press(m, "j")
		oneScreenText(m)
	}
	press(m, "k")
	first := func() string {
		s := oneScreenText(m)
		_, after, _ := strings.Cut(s, "step ")
		return after[:3]
	}
	at := first()
	if at != "010" {
		t.Fatalf("after j j k the first step is %s", at)
	}
	wholeSay(m, key, "A new first line.\nAnother.\n"+wholeNumbered(70))
	if got := first(); got != at {
		t.Errorf("new words moved the reader from %s to %s", at, got)
	}
	press(m, "g")
	if s := oneScreenText(m); !strings.Contains(s, "A new first line.") {
		t.Errorf("the new words are not there:\n%s", s)
	}
}

func TestAResizeKeepsTheReadersPlaceInTheText(t *testing.T) {
	var paragraphs []string
	for i := 1; i <= 12; i++ {
		paragraphs = append(paragraphs, fmt.Sprintf("Paragraph%02d ", i)+strings.Repeat("goes on about the work ", 8))
	}
	m, _ := wholeScene(t, strings.Join(paragraphs, "\n\n"))
	send(m, tea.WindowSizeMsg{Width: 120, Height: 20})
	wholeSpace(m)
	top := func() string {
		lines := strings.Split(oneScreenText(m), "\n")
		return strings.TrimSpace(strings.Trim(lines[5], "│ "))
	}
	oneScreenText(m)
	for range 40 {
		if strings.HasPrefix(top(), "Paragraph04") {
			break
		}
		press(m, "j")
	}
	at := top()
	if !strings.HasPrefix(at, "Paragraph04") {
		t.Fatalf("not at paragraph 4: %q", at)
	}
	send(m, tea.WindowSizeMsg{Width: 60, Height: 20})
	if got := top(); !strings.HasPrefix(got, "Paragraph04") {
		t.Errorf("narrower: %q", got)
	}
	send(m, tea.WindowSizeMsg{Width: 120, Height: 20})
	if got := top(); got != at {
		t.Errorf("wide again: %q, want %q", got, at)
	}
}

func TestAStoppedSpecialistKeepsItsPageAndLastMessage(t *testing.T) {
	m := flowTeamScene(t).m
	key := flowTeamBox(t, m, "arbor-live-one").Key
	wholeSay(m, key, "The last thing it said.")
	wholeSpace(m)
	oneScreenText(m)
	in := m.agents.Inner()
	in.Sessions = slices.DeleteFunc(slices.Clone(in.Sessions), func(s claudecode.Session) bool { return "claude:"+s.ID == key })
	got := oneScreenText(m)
	for _, w := range []string{"arbor-live-one is not running", "The last thing it said.", "not running"} {
		if !strings.Contains(got, w) {
			t.Errorf("no %q:\n%s", w, got)
		}
	}
	if strings.Contains(got, "not on the diagram") || strings.Contains(got, "↵ open agent") {
		t.Errorf("a stopped specialist:\n%s", got)
	}
}

func TestAFinishedWorkerNeverTurnsIntoASpecialistOfTheSameName(t *testing.T) {
	m := flowTeamScene(t).m
	wholeSay(m, flowTeamBox(t, m, "arbor-live-one").Key, "Words of the specialist.")
	in := m.agents.Inner()
	lead := in.Crews["ag000001"]
	lead.Workers = append([]crew.Worker(nil), lead.Workers...)
	lead.Workers[0].Description = "arbor-live-one"
	in.Crews["ag000001"] = lead
	team, _, _, _ := m.pipelineTeam()
	if n, ok := team.Node("worker:ag000001:w1"); !ok || n.Name != "arbor-live-one" {
		t.Fatalf("the worker is not named like the specialist: %+v", n)
	}
	m.pipe.box = "worker:ag000001:w1"
	oneScreenText(m)
	wholeSpace(m)
	oneScreenText(m)
	lead.Workers = lead.Workers[1:]
	in.Crews["ag000001"] = lead
	got := oneScreenText(m)
	if !strings.Contains(got, "arbor-live-one is not on the diagram any more") || strings.Contains(got, "Words of the specialist.") {
		t.Errorf("the specialist's words under the worker's page:\n%s", got)
	}
}

func TestAStoppedAgentsCutNoteDoesNotOfferEnter(t *testing.T) {
	m := flowTeamScene(t).m
	key := flowTeamBox(t, m, "arbor-live-one").Key
	wholeSay(m, key, strings.Repeat("word ", 399)+"wo …")
	wholeSpace(m)
	oneScreenText(m)
	in := m.agents.Inner()
	in.Sessions = slices.DeleteFunc(slices.Clone(in.Sessions), func(s claudecode.Session) bool { return "claude:"+s.ID == key })
	oneScreenText(m)
	press(m, "G")
	got := strings.Join(strings.Fields(strings.ReplaceAll(oneScreenText(m), "│", " ")), " ")
	if !strings.Contains(got, "The rest is in the agent, which is not running.") || strings.Contains(got, "Enter opens") {
		t.Errorf("a stopped agent's note:\n%s", got)
	}
}

func TestAKeptCutSaysTheRestIsInTheAgent(t *testing.T) {
	m, _ := wholeScene(t, strings.Repeat("word ", 399)+"wo …")
	if s := oneScreenText(m); !strings.Contains(s, "Space reads it all") {
		t.Errorf("no hint on the panel:\n%s", s)
	}
	wholeSpace(m)
	press(m, "G")
	if s := oneScreenText(m); !strings.Contains(s, "rest is in the agent: Enter opens it.") {
		t.Errorf("no note:\n%s", s)
	}
}

func TestAHandedMessagesPageSaysOnlyItsStartIsKept(t *testing.T) {
	m, key := wholeScene(t, "")
	in := m.agents.Inner()
	delete(in.Last, key)
	delete(in.LastAt, key)
	if in.CatchUps == nil {
		in.CatchUps = map[string]tokens.CatchUp{}
	}
	in.CatchUps[key] = tokens.CatchUp{Handoffs: []tokens.Handoff{{Other: "needy", Text: "Fix the footer first.", At: m.oneNow().Add(-time.Minute)}}}
	wholeSpace(m)
	got := strings.Join(strings.Fields(strings.ReplaceAll(oneScreenText(m), "│", " ")), " ")
	if !strings.Contains(got, "Fix the footer first.") || !strings.Contains(got, "its first line, at most 160 characters. Anything more is in the agent: Enter opens it.") {
		t.Errorf("a handed message:\n%s", got)
	}
}

func TestOtherKeysSayTheyDoNothingAndEscGoesBack(t *testing.T) {
	m, _ := wholeScene(t, "Short words.")
	if s := oneScreenText(m); strings.Contains(s, "Space reads it all") {
		t.Errorf("a hint though everything fits:\n%s", s)
	}
	wholeSpace(m)
	box := m.pipe.box
	press(m, "d")
	if !strings.Contains(m.notice, "Space or Esc goes back") || m.pipe.whole.id == "" {
		t.Errorf("d: notice %q", m.notice)
	}
	press(m, "esc")
	if m.pipe.whole.id != "" || m.pipe.box != box || m.one.overlay != ovPipeline {
		t.Errorf("esc: %+v box %q", m.pipe.whole, m.pipe.box)
	}
}

func TestEnterInTheWholeMessageOpensTheAgentAsOnTheDiagram(t *testing.T) {
	a, _ := wholeScene(t, "Words.")
	press(a, "enter")
	b, _ := wholeScene(t, "Words.")
	wholeSpace(b)
	press(b, "enter")
	if b.pipe.whole.id != "" || b.pipe.doneOpen || b.notice != a.notice || b.one.overlay != a.one.overlay {
		t.Errorf("open %q notice %q, want %q", b.pipe.whole.id, b.notice, a.notice)
	}
}

func TestAnAgentThatGoesAwayIsNeverShownAsAnother(t *testing.T) {
	m, key := wholeScene(t, "Words of the lead.")
	wholeSpace(m)
	m.pipe.whole.name = "gone-one"
	wholeSay(m, key, "Words of somebody else.")
	s := oneScreenText(m)
	if !strings.Contains(s, "gone-one is not on the diagram any more") || strings.Contains(s, "somebody else") {
		t.Errorf("another agent's words:\n%s", s)
	}
}

func TestAWorkersLongTaskReadsWhole(t *testing.T) {
	m := flowTeamScene(t).m
	in := m.agents.Inner()
	lead := in.Crews["ag000001"]
	lead.Workers = append([]crew.Worker(nil), lead.Workers...)
	lead.Workers[0].Description = strings.Repeat("do the next part of it ", 30) + "and finish with the footer"
	in.Crews["ag000001"] = lead
	m.pipe.box = "worker:ag000001:w1"
	if s := oneScreenText(m); !strings.Contains(s, "Space reads it all") {
		t.Errorf("no hint:\n%s", s)
	}
	wholeSpace(m)
	got := strings.Join(strings.Fields(strings.ReplaceAll(oneScreenText(m), "│", " ")), " ")
	if !strings.Contains(got, "asked to: do the next part") || !strings.Contains(got, "and finish with the footer") {
		t.Errorf("the task is not whole:\n%s", got)
	}
}

func TestSpaceOnYouAndOnAStepSaysWhy(t *testing.T) {
	m, _ := wholeScene(t, "Words.")
	for name, want := range map[string]string{"you": "you, not an agent", "review": "a step, not an agent"} {
		flowTeamBox(t, m, name)
		wholeSpace(m)
		if m.pipe.whole.id != "" || !strings.Contains(m.notice, want) {
			t.Errorf("%s: open %q notice %q", name, m.pipe.whole.id, m.notice)
		}
	}
}
