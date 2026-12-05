package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// The hand-out order of the labels: fourteen single letters (every label key
// but O and I, in LabelKeys order), then O and each of the sixteen, then I and
// each: 46, none twice.
func TestLabelOrder(t *testing.T) {
	order := LabelOrder()
	if len(order) != 46 {
		t.Fatalf("%d labels, want 46", len(order))
	}
	var singles []string
	for _, k := range LabelKeys {
		if k != "O" && k != "I" {
			singles = append(singles, k)
		}
	}
	if strings.Join(order[:14], "") != strings.Join(singles, "") {
		t.Errorf("single labels %q, want %q", order[:14], singles)
	}
	for i, k := range LabelKeys {
		if order[14+i] != "O"+k || order[30+i] != "I"+k {
			t.Errorf("label %d and %d are %q and %q, want O%s and I%s", 14+i, 30+i, order[14+i], order[30+i], k, k)
		}
	}
	seen := map[string]bool{}
	for _, l := range order {
		if seen[l] {
			t.Errorf("%q twice", l)
		}
		seen[l] = true
		if !IsLabel(l) {
			t.Errorf("IsLabel(%q) is false", l)
		}
	}
	for _, s := range []string{"O", "I", "", "A", "OA", "FF", "OFF"} {
		if IsLabel(s) {
			t.Errorf("IsLabel(%q) is true", s)
		}
	}
	if !IsLabelPrefix("O") || !IsLabelPrefix("I") || IsLabelPrefix("F") {
		t.Error("the prefixes are O and I only")
	}
	if !IsLabelKey("O") || !IsLabelKey("I") {
		t.Error("O and I are still label keys (the first of two)")
	}
}

// nameColumn is where a row's name starts in a drawn list line.
func nameColumn(line, name string) int {
	plain := ansi.Strip(line)
	i := strings.Index(plain, name)
	if i < 0 {
		return -1
	}
	return ansi.StringWidth(plain[:i])
}

// The letter column is one wide while every label is one letter (so the list
// draws as it always did), and two wide once one is two letters, with the
// names still in one column. The lines under the rows move with them.
func TestTheLetterColumnIsAsWideAsTheWidestLabel(t *testing.T) {
	singles := []OneRow{
		{Kind: OneAgent, Letter: "F", Name: "alpha", State: "work", Class: OneWorking, Catch: "a recap"},
		{Kind: OneAgent, Letter: "", Name: "beta", State: "idle"},
		{Kind: OneAgent, Letter: "J", Name: "gamma", State: "idle", Selected: true, Under: "said this"},
	}
	one := RenderOneList(OneList{Rows: singles, Width: 40, Height: 8})
	for i, name := range []string{"alpha", "beta", "gamma"} {
		line := ""
		for _, l := range one {
			if strings.Contains(ansi.Strip(l), name) {
				line = l
				break
			}
		}
		if got := nameColumn(line, name); got != 5 {
			t.Errorf("single labels: %s starts at column %d, want 5 (row %d: %q)", name, got, i, ansi.Strip(line))
		}
		// the same row drawn alone, as it always was
		if alone := renderOneRow(singles[i], 40); ansi.Strip(alone) != ansi.Strip(line) {
			t.Errorf("single labels changed the drawing of %s:\n%q\n%q", name, ansi.Strip(alone), ansi.Strip(line))
		}
	}

	two := append([]OneRow{}, singles...)
	two = append(two, OneRow{Kind: OneAgent, Letter: "OF", Name: "delta", State: "asks", Class: OneNeedsYou})
	lines := RenderOneList(OneList{Rows: two, Width: 40, Height: 8})
	text := strings.Join(func() []string {
		var out []string
		for _, l := range lines {
			out = append(out, ansi.Strip(l))
		}
		return out
	}(), "\n")
	for _, name := range []string{"alpha", "beta", "gamma", "delta"} {
		at := -1
		for _, l := range lines {
			if strings.Contains(ansi.Strip(l), name) && !strings.Contains(ansi.Strip(l), "“") {
				at = nameColumn(l, name)
				break
			}
		}
		if at != 6 {
			t.Errorf("with a two-letter label, %s starts at column %d, want 6:\n%s", name, at, text)
		}
	}
	if !strings.Contains(text, " OF ◐ delta") || !strings.Contains(text, " F  ● alpha") {
		t.Errorf("the labels are not drawn in a two-wide column:\n%s", text)
	}
	// The catch-up line and the selected row's line move one column too.
	if nameColumn(lines[1], "a recap") != 6 {
		t.Errorf("the catch-up line is at %d, want 6:\n%s", nameColumn(lines[1], "a recap"), text)
	}
	for _, l := range lines {
		if strings.Contains(l, "said this") && nameColumn(l, "“said this") != 6 {
			t.Errorf("the line under the selected row is at %d, want 6:\n%s", nameColumn(l, "“said this"), text)
		}
	}
	for _, l := range lines {
		if w := ansi.StringWidth(l); w != 40 {
			t.Errorf("a line is %d wide, want 40: %q", w, ansi.Strip(l))
		}
	}
}

// The preview's hint names a two-letter label like a single one.
func TestPreviewHintNamesTwoLetterLabels(t *testing.T) {
	if got := PreviewHint(HintAgentsSession, "OF"); got != "OF shows it" {
		t.Errorf("PreviewHint OF = %q", got)
	}
	if got := PreviewHint(HintAgentsSession, "F"); got != "F shows it" {
		t.Errorf("PreviewHint F = %q", got)
	}
	if got := PreviewHint(HintAgentsSession, "O"); strings.HasPrefix(got, "O ") {
		t.Errorf("O alone is no label, but the hint says %q", got)
	}
}
