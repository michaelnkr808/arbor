package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func searchSample() SearchView {
	return SearchView{
		Query:  "lantern design",
		Status: "Looking… back to 3 days ago · 3 places so far",
		Rows: []SearchRow{
			{Project: "garden", Agent: "planner", When: "4 minutes ago", Who: "you", Text: "why did we pick the lantern design last week?", Marks: []SearchMark{{20, 27}, {28, 34}}},
			{Project: "garden", Agent: "builder", When: "2 hours ago", Who: "the agent", Text: "…we picked the lantern design because it draws fast and the old one flickered on narrow windows, which the owner disliked", Marks: []SearchMark{{14, 21}, {22, 28}}},
			{Project: "kiln", Agent: "lead", When: "3 days ago", Who: "another agent", Text: "lantern design notes are in the brief", Marks: []SearchMark{{0, 7}, {8, 14}}},
		},
		Selected: 1,
	}
}

func searchScreen(v SearchView, w, h int) string {
	text := strings.Join(RenderSearch(v, w-2, h-4), "\n")
	return ansi.Strip(RenderPage("Search", "", text, w, h-1)) + "\n" + ansi.Truncate(" Esc closes  ↵ agent  j k move  / words", w, "")
}

func TestSearchPageGolden(t *testing.T) {
	for _, size := range []struct {
		name string
		w, h int
	}{{"60x16", 60, 16}, {"120x20", 120, 20}} {
		screen := searchScreen(searchSample(), size.w, size.h)
		golden := filepath.Join("testdata", "search_page_"+size.name+".txt")
		if os.Getenv("SEARCH_GOLDEN") != "" {
			if err := os.WriteFile(golden, []byte(screen+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		want, err := os.ReadFile(golden)
		if err != nil {
			t.Fatal(err)
		}
		if screen+"\n" != string(want) {
			t.Errorf("%s differs from %s:\n%s", size.name, golden, screen)
		}
		for i, l := range strings.Split(screen, "\n") {
			if ansi.StringWidth(l) > size.w {
				t.Errorf("%s line %d is %d wide", size.name, i, ansi.StringWidth(l))
			}
		}
	}
}

func TestSearchPageTypingAndEmpty(t *testing.T) {
	v := SearchView{Query: "lantern", Typing: true, Status: "Type a word or a few", Selected: -1}
	got := ansi.Strip(strings.Join(RenderSearch(v, 40, 6), "\n"))
	if !strings.Contains(got, "› lantern█") || !strings.Contains(got, "Type a word") {
		t.Errorf("typing:\n%s", got)
	}
	v.Query = strings.Repeat("long words ", 10)
	for _, l := range RenderSearch(v, 30, 6) {
		if ansi.StringWidth(l) != 30 {
			t.Errorf("a line %d wide, want 30: %q", ansi.StringWidth(l), ansi.Strip(l))
		}
	}
	if first := ansi.Strip(RenderSearch(v, 30, 6)[0]); !strings.HasPrefix(first, " › …") || !strings.HasSuffix(strings.TrimRight(first, " "), "█") {
		t.Errorf("long words keep the end in sight: %q", first)
	}
}

func TestSearchPageMakesTranscriptTextSafe(t *testing.T) {
	esc := string(rune(0x1b))
	bidi := string(rune(0x202e))
	v := SearchView{Rows: []SearchRow{{Project: "p" + esc + "[2J", Agent: "a" + bidi, When: "now", Who: "you",
		Text: "x " + esc + "]52;c;AAAA" + string(rune(7)) + " lantern", Marks: []SearchMark{{18, 25}}}}, Selected: 0}
	for _, l := range RenderSearch(v, 80, 8) {
		s := ansi.Strip(l)
		if strings.ContainsAny(s, esc+bidi+string(rune(7))) {
			t.Errorf("unsafe character drawn: %q", s)
		}
	}
	text := ansi.Strip(strings.Join(RenderSearch(v, 80, 8), "\n"))
	if !strings.Contains(text, "]52;c;AAAA  lantern") {
		t.Errorf("the marks moved:\n%s", text)
	}
}

func TestSearchPageKeepsTheSelectedRowInSight(t *testing.T) {
	v := searchSample()
	for i := 0; i < 20; i++ {
		v.Rows = append(v.Rows, SearchRow{Project: "p", Agent: "a" + strings.Repeat("x", i%3), When: "now", Who: "you", Text: "row"})
	}
	v.Selected = 22
	got := ansi.Strip(strings.Join(RenderSearch(v, 50, 10), "\n"))
	if !strings.Contains(got, "▎ p · ax  now") {
		t.Errorf("the selected row is not drawn:\n%s", got)
	}
}
