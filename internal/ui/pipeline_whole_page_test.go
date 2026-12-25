package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/pipeline"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func wholePage(v TeamView, width int) string {
	n, _ := v.Team.Node(v.Selected)
	body, _ := PipelineWholeBody(teamNow, n, "", false, width)
	return ansi.Strip(strings.Join(RenderPipelineWhole(PipelineWholeHead(teamNow, n, width), body, 0, width, 200), "\n"))
}

func TestEveryProgramReadsWholeAtEveryWidth(t *testing.T) {
	words := strings.Repeat("A sentence about the work that goes on. ", 30) + "\n\nThe very last words."
	for _, k := range programs.All() {
		lacks := k.Lacks(programs.LastMessage)
		v := saidView(func(m *pipeline.TeamMember) {
			m.Agent.Program, m.Agent.Model = k.ID, "opus"
			m.Task, m.Given, m.Recap, m.Last, m.Handoffs, m.Unread = "", "", pipeline.TeamLine{}, pipeline.TeamLine{}, nil, ""
			if lacks != "" {
				m.Unread = lacks
				return
			}
			m.Last = pipeline.TeamLine{Text: words, At: teamNow.Add(-time.Minute)}
		})
		for _, width := range []int{60, 80, 120, 200} {
			page := wholePage(v, width)
			flat := strings.Join(strings.Fields(page), " ")
			want := "The very last words."
			if lacks != "" {
				want = lacks
			}
			if !strings.Contains(flat, want) || !strings.Contains(flat, "▸ tester · "+k.Name) {
				t.Errorf("%s at %d:\n%s", k.Name, width, page)
			}
			panel := strings.Join(saidPanel(v, width, 40), "\n")
			if got := strings.Contains(panel, TeamReadHint); got != (lacks == "") {
				t.Errorf("%s at %d: hint %v:\n%s", k.Name, width, got, panel)
			}
			if lines := saidPanel(v, width, 40); len(lines) > teamSaidLines+2 {
				t.Errorf("%s at %d: the panel grew: %q", k.Name, width, lines)
			}
		}
	}
}

func TestTheHintNeverCoversTheWords(t *testing.T) {
	v := saidView(func(m *pipeline.TeamMember) {
		m.Task, m.Recap, m.Handoffs = "", pipeline.TeamLine{}, nil
		m.Last = pipeline.TeamLine{Text: strings.Repeat("many words here ", 200), At: teamNow}
	})
	for _, width := range []int{30, 45, 60} {
		for _, l := range saidPanel(v, width, 40) {
			if strings.Contains(l, TeamReadHint) && !strings.HasSuffix(l, TeamReadHint) {
				t.Errorf("at %d: %q", width, l)
			}
		}
		if got := strings.Join(saidPanel(v, width, 40), "\n"); !strings.Contains(got, TeamReadHint) || !strings.Contains(got, "…") {
			t.Errorf("at %d:\n%s", width, got)
		}
	}
}

func TestTheKeptCutIsToldFromAMessageThatEndsInDots(t *testing.T) {
	long := strings.Repeat("a", 2000) + " …"
	for _, c := range []struct {
		said pipeline.Said
		want bool
	}{
		{pipeline.Said{Kind: pipeline.SaidWords, Text: long}, true},
		{pipeline.Said{Kind: pipeline.SaidWords, Text: "Working on it…"}, false},
		{pipeline.Said{Kind: pipeline.SaidTask, Text: strings.Repeat("a", 300) + "…"}, false},
	} {
		if got := PipelineWholeNote(c.said, "") == PipelineWholeRest; got != c.want {
			t.Errorf("%.20q: %v", c.said.Text, got)
		}
	}
}

func TestAHandedMessageAlwaysSaysOnlyItsStartIsKept(t *testing.T) {
	for _, s := range []pipeline.Said{
		{Kind: pipeline.SaidTask, Text: "Fix the footer.", From: "lead"},
		{Kind: pipeline.SaidTask, Text: "Fix the footer.", At: teamNow},
		{Kind: pipeline.SaidTask, Text: strings.Repeat("a", 160) + "…", At: teamNow},
	} {
		if got := PipelineWholeNote(s, ""); got != PipelineWholeHanded {
			t.Errorf("%.20q: %q", s.Text, got)
		}
	}
	for _, s := range []pipeline.Said{
		{Kind: pipeline.SaidTask, Text: "Fix the footer."},
		{Kind: pipeline.SaidWords, Text: "Done.", At: teamNow},
	} {
		if got := PipelineWholeNote(s, ""); got != "" {
			t.Errorf("%.20q: %q", s.Text, got)
		}
	}
}

func TestNoHintWhenThePanelAlreadyHasEveryWordKept(t *testing.T) {
	kept := strings.Repeat("ten chars ", 39) + "end …"
	for name, change := range map[string]func(*pipeline.TeamMember){
		"a recap Arbor cut": func(m *pipeline.TeamMember) {
			m.Recap = pipeline.TeamLine{Text: kept, At: teamNow}
		},
		"words that end in dots": func(m *pipeline.TeamMember) {
			m.Last = pipeline.TeamLine{Text: kept, At: teamNow}
		},
	} {
		v := saidView(func(m *pipeline.TeamMember) {
			m.Task, m.Given, m.Recap, m.Last, m.Handoffs = "", "", pipeline.TeamLine{}, pipeline.TeamLine{}, nil
			change(m)
		})
		for _, width := range []int{120, 200} {
			if panel := strings.Join(saidPanel(v, width, 40), "\n"); !strings.Contains(panel, "end …") || strings.Contains(panel, TeamReadHint) {
				t.Errorf("%s at %d:\n%s", name, width, panel)
			}
		}
	}
}
