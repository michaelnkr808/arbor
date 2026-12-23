package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestALongerStateWordNeverCostsAMarkOrTheState(t *testing.T) {
	words := []struct {
		short, long string
		class       OneClass
		edit        func(*OneRow)
	}{
		{"work", "quiet 23m", OneWorking, func(r *OneRow) { r.Warn, r.KeepState = true, true }},
		{"work", "quiet 1h05m", OneWorking, func(r *OneRow) { r.Warn, r.KeepState = true, true }},
		{"idle", "asked?", OneIdle, func(r *OneRow) { r.KeepState = true }},
		{"done", "ended", OneIdle, func(r *OneRow) { r.Ended = true }},
	}
	names := []string{"fix", "arbor-experiment", "a-name-much-too-long-for-any-narrow-list-to-hold"}
	lists := map[int]int{60: 28, 80: 28, 120: 40}
	for _, k := range programs.All() {
		badge := ProgramBadge{ID: k.ID, Mark: k.Mark, Letter: k.Letter, Name: k.Name, Nick: "opus"}
		for window, width := range lists {
			for depth := 0; depth <= 3; depth++ {
				for _, lead := range []bool{false, true} {
					for _, name := range names {
						for _, w := range words {
							row := OneRow{Kind: OneAgent, Letter: "F", Name: name, Depth: depth, Lead: lead, Held: true, OldMCP: depth == 1, Context: "237k", Program: badge, Class: w.class, State: w.short}
							before := ansi.Strip(renderOneRow(row, width))
							row.State = w.long
							w.edit(&row)
							after := ansi.Strip(renderOneRow(row, width))
							where := []any{k.Name, window, depth, lead, name, w.long}
							for _, mark := range []string{LeadMark, HeldMark, OldMCPMark, badge.Sign()} {
								if strings.Contains(before, mark) && !strings.Contains(after, mark) {
									t.Errorf("%v: %s is gone:\n%q\n%q", where, mark, before, after)
								}
							}
							first, _, _ := strings.Cut(w.long, " ")
							if !strings.Contains(after, first) {
								t.Errorf("%v: the state is gone: %q", where, after)
							}
							if ansi.StringWidth(after) != width {
								t.Errorf("%v: %d columns: %q", where, ansi.StringWidth(after), after)
							}
							if !strings.Contains(after, name) && (strings.Contains(after, "237k") || strings.Contains(after, "opus")) {
								t.Errorf("%v: the name gave way before the size or the model: %q", where, after)
							}
							if first != w.long && !strings.Contains(after, w.long) && strings.Contains(after, name+strings.Repeat(" ", len(w.long))) {
								t.Errorf("%v: the time went while it still fit: %q", where, after)
							}
						}
					}
				}
			}
		}
	}
}

func TestQuietKeepsItsTimeWhereThereIsRoomAndDropsItBeforeAMark(t *testing.T) {
	row := OneRow{Kind: OneAgent, Letter: "F", Name: "arbor-experiment", State: "quiet 1h05m", Class: OneWorking, Warn: true, KeepState: true, Held: true, Program: ProgramBadge{Mark: "⬡"}}
	if wide := ansi.Strip(renderOneRow(row, 40)); !strings.Contains(wide, "quiet 1h05m") {
		t.Errorf("wide: %q", wide)
	}
	row.Depth = 1
	narrow := ansi.Strip(renderOneRow(row, 28))
	for _, want := range []string{"quiet", HeldMark, "⬡"} {
		if !strings.Contains(narrow, want) {
			t.Errorf("narrow lacks %s: %q", want, narrow)
		}
	}
	if strings.Contains(narrow, "1h05m") {
		t.Errorf("the time stayed while the name was cut below six columns: %q", narrow)
	}
}
