package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestASkippingRowDrawsTheTagAfterTheNameForEveryProgram(t *testing.T) {
	SetProgramLetters(false)
	for _, k := range programs.All() {
		for _, selected := range []bool{false, true} {
			r := markedRow("encoder-sweep", "idle", badgeOf(k.ID, "opus"))
			r.Selected, r.Context = selected, "237k"
			if got := plainRow(r, 60); strings.Contains(got, "skip") {
				t.Errorf("%s without skip: %q", k.Name, got)
			}
			r.Tag = "skip"
			for _, width := range []int{60, 40, 30, 24, 20} {
				got := plainRow(r, width)
				if !strings.Contains(got, " skip") || !strings.HasSuffix(got, " idle") {
					t.Errorf("%s width %d selected %v: %q", k.Name, width, selected, got)
				}
				if w := ansi.StringWidth(ansi.Strip(renderOneRow(r, width))); w != width {
					t.Errorf("%s width %d: the row is %d wide", k.Name, width, w)
				}
			}
			if got := plainRow(r, 60); !strings.Contains(got, "encoder-sweep skip "+r.Program.Sign()) {
				t.Errorf("%s: the tag is not right after the name: %q", k.Name, got)
			}
		}
	}
}

func TestANarrowSkippingRowKeepsStateThenTag(t *testing.T) {
	SetProgramLetters(false)
	quiet := markedRow("encoder-sweep", "quiet 12m", badgeOf(programs.IDCodex, "codex"))
	quiet.Warn, quiet.KeepState, quiet.Tag, quiet.Depth = true, true, "skip", 2
	asked := markedRow("encoder-sweep", "asked?", badgeOf(programs.IDClaudeCode, "opus"))
	asked.KeepState, asked.Tag, asked.Lead, asked.Held = true, "skip", true, true
	for _, c := range []struct {
		row   OneRow
		state string
	}{{quiet, " quiet"}, {asked, " asked?"}} {
		for width := OneMinListWidth; width >= 24; width-- {
			got := plainRow(c.row, width)
			if !strings.Contains(got, " skip") || !strings.Contains(got, c.state) {
				t.Errorf("width %d: %q", width, got)
			}
		}
	}
	pinned := markedRow("encoder-sweep", "asks", badgeOf(programs.IDGrok, ""))
	pinned.Where, pinned.Tag = "a-long-project", "skip"
	if got := plainRow(pinned, 22); !strings.Contains(got, " skip") {
		t.Errorf("pinned: %q", got)
	}
}

func TestANestedSkippingRowNeverClipsItsState(t *testing.T) {
	SetProgramLetters(false)
	for _, k := range programs.All() {
		for _, state := range []string{"idle", "asked?", "working"} {
			for _, keep := range []bool{false, true} {
				for _, fold := range []string{"", "▸"} {
					for depth := 0; depth <= 8; depth++ {
						for width := 20; width <= 40; width++ {
							r := markedRow("encoder-sweep", state, badgeOf(k.ID, "opus"))
							r.KeepState, r.Fold, r.Depth, r.Letter = keep, fold, depth, "OF"
							plain := plainRow(r, width)
							r.Tag = "skip"
							got := plainRow(r, width)
							if !strings.Contains(got, " skip") && got != plain {
								t.Errorf("%s depth %d width %d: without room for the tag %q, want %q", k.Name, depth, width, got, plain)
							}
							if strings.HasSuffix(plain, " "+state) && !strings.HasSuffix(got, " "+state) {
								t.Errorf("%s depth %d width %d: %q lost its state, was %q", k.Name, depth, width, got, plain)
							}
						}
					}
				}
			}
		}
	}
}

func TestTheSkipTagIsTheRedOfThePicker(t *testing.T) {
	was := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(was) })
	for _, selected := range []bool{false, true} {
		r := markedRow("planner", "idle", ProgramBadge{})
		r.Tag, r.Selected = "skip", selected
		bg, _ := rowLook(selected)
		want := lipgloss.NewStyle().Foreground(ThemeKilled).Background(bg).Render("skip")
		if got := renderOneRow(r, 40); !strings.Contains(got, want) {
			t.Errorf("selected %v: %q", selected, got)
		}
	}
}
