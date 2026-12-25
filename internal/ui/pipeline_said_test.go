package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/pipeline"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func saidView(change func(*pipeline.TeamMember)) TeamView {
	f := teamBusyFacts(teamNow)
	for i := range f.Members {
		if f.Members[i].Agent.Key == "k-tester" {
			change(&f.Members[i])
		}
	}
	return TeamView{Team: pipeline.BuildTeam(f), Selected: "k-tester", Now: teamNow, Status: teamStatus(teamNow)}
}

func saidPanel(v TeamView, w, h int) []string {
	lines := stripAll(RenderTeam(v, w, h))
	for i, l := range lines {
		if strings.HasPrefix(l, " ▸ ") {
			var out []string
			for _, l := range lines[i:] {
				if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "◆ needs you   ●") {
					out = append(out, l)
				}
			}
			return out
		}
	}
	return nil
}

func TestThePanelSaysWhoAndWhatAndNothingElse(t *testing.T) {
	const words = "Testing the fix for agents you started by hand (#506). Starting and restarting work on all six programs. Now trying a lost permission limit."
	for _, k := range programs.All() {
		v := saidView(func(m *pipeline.TeamMember) {
			m.Agent.Program, m.Agent.Model, m.Since = k.ID, "opus", teamNow.Add(-55*time.Minute)
			m.Last = pipeline.TeamLine{Text: words, At: teamNow.Add(-time.Minute)}
		})
		for _, sz := range [][2]int{{170, 50}, {80, 24}} {
			got := saidPanel(v, sz[0], sz[1])
			if len(got) < 2 || got[0] != "▸ tester · "+k.Name+" opus · working 55m" || strings.Join(got[1:], " ") != words {
				t.Errorf("%s at %v: %q", k.Name, sz, got)
			}
		}
	}
}

func TestThePanelKeepsWholeSentencesWhenItCannotHoldAll(t *testing.T) {
	long := "First I read the form. "
	for i := 0; i < 40; i++ {
		long += "Then I looked at one more page of it. "
	}
	v := saidView(func(m *pipeline.TeamMember) {
		m.Handoffs = nil
		m.Last = pipeline.TeamLine{Text: long, At: teamNow.Add(-25 * time.Minute)}
	})
	got := saidPanel(v, 120, 40)
	text := strings.Join(got[1:], " ")
	if len(got) != 6 || !strings.HasPrefix(text, "First I read the form.") || !strings.HasSuffix(text, "page of it. (25m ago)") {
		t.Errorf("%d lines: %q", len(got), text)
	}
	v = saidView(func(m *pipeline.TeamMember) {
		m.Handoffs = nil
		m.Last = pipeline.TeamLine{Text: strings.Repeat("word ", 400), At: teamNow.Add(-25 * time.Minute)}
	})
	got = saidPanel(v, 120, 40)
	if text = strings.Join(got[1:], " "); len(got) != 6 || !strings.HasSuffix(text, "word… (25m ago)") {
		t.Errorf("one endless sentence, %d lines: %q", len(got), text)
	}
}

func TestThePanelCleansItsWords(t *testing.T) {
	esc, bidi := string(rune(27)), string(rune(0x202E))
	text := "## Where it stands\n\nThe **form** saves" + esc + "]52;c;aGk=" + string(rune(7)) + " now" + bidi + ".\n\n- `go test` passes\n- one page left\n\n```go\nfunc secret() {}\n```\n| a | b |\n|---|---|\nNext is the footer"
	v := saidView(func(m *pipeline.TeamMember) { m.Last = pipeline.TeamLine{Text: text, At: teamNow} })
	raw := strings.Join(RenderTeam(v, 170, 50), "\n")
	if strings.Contains(raw, "]52;c;aGk="+string(rune(7))) || strings.Contains(raw, bidi) {
		t.Error("a control sequence reached the screen")
	}
	got := strings.Join(saidPanel(v, 170, 50)[1:], " ")
	if got != "Where it stands. The form saves]52;c;aGk= now. go test passes. one page left. Next is the footer" {
		t.Errorf("%q", got)
	}
}

func TestThePanelSaysWhatItWasAskedAndNeverStaysEmpty(t *testing.T) {
	bare := func(m *pipeline.TeamMember) { m.Handoffs, m.Line = nil, "" }
	for name, c := range map[string]struct {
		change func(*pipeline.TeamMember)
		want   string
	}{
		"a task":    {func(m *pipeline.TeamMember) { bare(m); m.Given = "fix the flaky test" }, "asked to: fix the flaky test"},
		"nothing":   {bare, "hasn't said anything yet"},
		"no reader": {func(m *pipeline.TeamMember) { bare(m); m.Unread = "Arbor hasn't built it" }, "Arbor hasn't built it"},
		"nine minutes": {func(m *pipeline.TeamMember) {
			m.Last = pipeline.TeamLine{Text: "Hi.", At: teamNow.Add(-9 * time.Minute)}
		}, "Hi."},
		"ten minutes": {func(m *pipeline.TeamMember) {
			m.Last = pipeline.TeamLine{Text: "Hi.", At: teamNow.Add(-10 * time.Minute)}
		}, "Hi. (10m ago)"},
		"time unknown":   {func(m *pipeline.TeamMember) { m.Last = pipeline.TeamLine{Text: "Hi."} }, "Hi. (age not recorded)"},
		"only a listing": {func(m *pipeline.TeamMember) { m.Last = pipeline.TeamLine{Text: "```\nls\n```"} }, "its last message is only code or a table (age not recorded)"},
	} {
		if got := saidPanel(saidView(c.change), 120, 40); len(got) != 2 || got[1] != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	v := saidView(func(*pipeline.TeamMember) {})
	v.Selected = "k-web"
	if got := saidPanel(v, 120, 40); got[0] != "▸ arbor-web-designer · asks you 6m" || got[1] != "Keep the amber accent on the site, or match the kitty theme?" {
		t.Errorf("an agent that asks: %q", got)
	}
}

func TestAShortFirstSentenceDoesNotLeaveThePanelEmpty(t *testing.T) {
	v := saidView(func(m *pipeline.TeamMember) {
		m.Handoffs = nil
		m.Last = pipeline.TeamLine{Text: "Done. " + strings.Repeat("word ", 400), At: teamNow}
	})
	got := saidPanel(v, 120, 40)
	if text := strings.Join(got[1:], " "); len(got) != 6 || !strings.HasPrefix(text, "Done. word") || !strings.HasSuffix(text, "word…") {
		t.Errorf("%d lines: %q", len(got), text)
	}
}

func TestThePanelNamesWhoWrote(t *testing.T) {
	for _, c := range []struct {
		said pipeline.Said
		want string
	}{
		{pipeline.Said{Kind: pipeline.SaidTask, Text: "CLEAN #518", From: "tester"}, "tester wrote: CLEAN #518"},
		{pipeline.Said{Kind: pipeline.SaidWords, Text: "| a | b |\n|---|---|"}, "its last message is only code or a table"},
	} {
		if got := teamSaid(pipeline.TeamNode{Running: true, Said: c.said}); got != c.want {
			t.Errorf("%q, want %q", got, c.want)
		}
	}
}

func TestThePanelNeverMovesTheDiagram(t *testing.T) {
	for _, sz := range glideSizes {
		var first []string
		for _, sel := range []string{"k-tester", "k-web", "k-dark", pipeline.YouID, pipeline.StepID(pipeline.MergedToday)} {
			v := saidView(func(m *pipeline.TeamMember) { m.Last.Text = strings.Repeat("A sentence of its own. ", 30) })
			v.Selected = sel
			at := 0
			lines := stripAll(RenderTeam(v, sz[0], sz[1]))
			for i, l := range lines {
				if strings.HasPrefix(l, " ▸ ") {
					at = i
				}
				if ansi.StringWidth(l) > sz[0] {
					t.Errorf("%v %q: line %d is too wide", sz, sel, i)
				}
			}
			if first == nil {
				first = lines[:at]
			} else if len(first) != at {
				t.Errorf("%v: the panel starts on line %d with %q selected, on %d before", sz, at, sel, len(first))
			}
		}
	}
}

func TestAStepAndYouListTheirItems(t *testing.T) {
	v := saidView(func(*pipeline.TeamMember) {})
	v.Selected = pipeline.StepID(pipeline.MergedToday)
	if got := saidPanel(v, 120, 40); len(got) != 2 || got[0] != "▸ merged  step · 1 piece of work" || !strings.Contains(got[1], "#389") {
		t.Errorf("merged: %q", got)
	}
	v.Selected = pipeline.YouID
	if got := saidPanel(v, 120, 40); len(got) != 2 || got[0] != "▸ you  1 question waiting" || got[1] != "◆ arbor-web-designer: Keep the amber accent, or match kitty? · 6m" {
		t.Errorf("you: %q", got)
	}
}

func TestThePanelSaysAMessageCameAboveTheOldWords(t *testing.T) {
	v := saidView(func(m *pipeline.TeamMember) {
		m.Handoffs = nil
		m.Last = pipeline.TeamLine{Text: strings.Repeat("One more old sentence here. ", 60), At: teamNow.Add(-5 * time.Minute)}
		m.Got = pipeline.TeamLine{Text: "tester", At: teamNow.Add(-2 * time.Minute)}
	})
	got := saidPanel(v, 120, 40)
	if len(got) != 6 || got[1] != "got a message from tester 2m ago" || !strings.HasPrefix(got[2], "One more old") || !strings.HasSuffix(got[5], "(5m ago)") {
		t.Errorf("%q", got)
	}
	for room := 1; room <= teamSaidLines; room++ {
		if lines := teamPanel(v, 120, room); len(lines) != room+1 || !strings.Contains(ansi.Strip(lines[1]), "got a message from tester 2m ago") {
			t.Errorf("room %d: %q", room, stripAll(lines))
		}
	}
}
