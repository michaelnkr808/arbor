package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// The list's line keeps "~ home" even when narrow: the keys go first, then
// "? keys".
func TestOneBarKeepsHomeWhenNarrow(t *testing.T) {
	for _, w := range []int{30, 40, 60, 80, 120} {
		b := OneBar{Ctx: HintAgentsSession, Shown: NewHint("Esc hides"), Width: w}
		got := OneBarText(b)
		if !strings.Contains(got, "~ home") || !strings.HasSuffix(got, ": more") {
			t.Errorf("at %d columns the line has no '~ home ... : more': %q", w, got)
		}
		if ansi.StringWidth(got) > w {
			t.Errorf("at %d columns the line is %d wide: %q", w, ansi.StringWidth(got), got)
		}
		if w >= 60 && !strings.Contains(got, "? keys") {
			t.Errorf("at %d columns there is room for '? keys': %q", w, got)
		}
	}
	// A panel's own line (Parts) has no tail.
	b := OneBar{Parts: Hints("Esc closes", "↵ open"), Width: 120}
	if got := OneBarText(b); strings.Contains(got, "~ home") {
		t.Errorf("a panel's line names Home: %q", got)
	}
}

// On a project heading at 80 columns "c start" stays, and so does w with
// both its meanings: the keys at the end go first, c and w last of them.
func TestOneBarKeepsCOnAHeading(t *testing.T) {
	b := OneBar{Ctx: HintAgentsHead, Width: 80, Needs: 1}
	got := OneBarText(b)
	if !strings.Contains(got, "c start") || !strings.Contains(got, "w (un)pause, :close/restart") || !strings.Contains(got, "? keys   ~ home   : more") || ansi.StringWidth(got) > 80 {
		t.Errorf("at 80 columns on a heading: %q", got)
	}
	keys := []Hint{NewHint("↵ open"), NewHint("e edit"), NewHint("c start"), NewHint("space fold")}
	if got := hintTexts(oneBarKeep(keys, 2)); strings.Join(got, "|") != "↵ open|c start" {
		t.Errorf("keep 2: %q", got)
	}
	if got := hintTexts(oneBarKeep(keys, 1)); strings.Join(got, "|") != "c start" {
		t.Errorf("keep 1: %q", got)
	}
}

func TestGuideSpansReadMarkdownCode(t *testing.T) {
	line := "Press `c`, then `Enter`; the backtick `` ` `` flips, and [the docs](reference/x.md) say more about `:project add <path>`."
	var codes []string
	var text string
	for _, s := range guideSpans(line) {
		if s.code {
			codes = append(codes, s.text)
		} else {
			text += s.text
		}
	}
	want := []string{"c", "Enter", "`", ":project add <path>"}
	if strings.Join(codes, "|") != strings.Join(want, "|") {
		t.Errorf("code spans %q, want %q", codes, want)
	}
	if strings.Contains(text, "](") || !strings.Contains(text, "the docs say more") {
		t.Errorf("the link was not turned into its text: %q", text)
	}
}

func TestGuideLinesWrapAndKeepEveryWord(t *testing.T) {
	md := "# Title\n\n## First\n\nOne two three four five six seven eight nine ten eleven twelve.\n\n- a bullet that is long enough to wrap onto a second line here\n1. a step\n\n## Second\n\nEnd."
	for _, w := range []int{24, 40, 80} {
		lines := GuideLines(md, w)
		var all []string
		sections := 0
		for _, l := range lines {
			if ansi.StringWidth(l.Text) != w {
				t.Errorf("width %d: a line is %d wide: %q", w, ansi.StringWidth(l.Text), ansi.Strip(l.Text))
			}
			all = append(all, ansi.Strip(l.Text))
			if l.Section != "" {
				sections++
			}
		}
		joined := strings.Join(strings.Fields(strings.Join(all, " ")), " ")
		for _, want := range []string{"Title", "First", "twelve.", "• a bullet", "second line here", "1. a step", "Second", "End."} {
			if !strings.Contains(joined, want) {
				t.Errorf("width %d: %q is missing from %q", w, want, joined)
			}
		}
		if sections != 2 {
			t.Errorf("width %d: %d sections, want 2", w, sections)
		}
	}
}

func TestRenderHomeKeepsTheSelectedPlaceInSight(t *testing.T) {
	v := HomeView{Needs: "nothing needs you"}
	for _, n := range []string{"One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight"} {
		v.Places = append(v.Places, HomePlace{Name: n, Key: ":" + strings.ToLower(n), Does: "a place"})
	}
	for cur := range v.Places {
		v.Cursor = cur
		rows := RenderHomePage(v, 40, 8)
		if len(rows) != 8 {
			t.Fatalf("%d rows, want 8", len(rows))
		}
		screen := ansi.Strip(strings.Join(rows, "\n"))
		if !strings.Contains(screen, strings.ToLower(v.Places[cur].Name)) {
			t.Errorf("cursor %d: %q is not on screen:\n%s", cur, v.Places[cur].Name, screen)
		}
	}
}

// The logo loses its mark first, then shrinks, then is the plain word; every
// size is as wide as the width it was given and no wider.
func TestLogoFallbacks(t *testing.T) {
	for _, c := range []struct {
		width int
		want  LogoSize
	}{{100, LogoBig}, {logoBigWidth(), LogoBig}, {logoBigWidth() - 1, LogoNoMark}, {logoNoMarkWidth() - 1, LogoSmall}, {logoSmallWidth() - 1, LogoPlain}} {
		if got := LogoFits(c.width, LogoBig); got != c.want {
			t.Errorf("width %d: logo size %v, want %v", c.width, got, c.want)
		}
		for _, row := range RenderLogo(LogoFits(c.width, LogoBig), 0, c.width) {
			if w := ansi.StringWidth(row); w != c.width {
				t.Errorf("width %d: a logo row is %d wide", c.width, w)
			}
		}
	}
	if rows := RenderLogo(LogoBig, 0, 100); len(rows) != LogoRows(LogoBig) || !strings.Contains(ansi.Strip(rows[1]), "██") {
		t.Errorf("the big logo has %d rows: %q", len(rows), ansi.Strip(strings.Join(rows, "\n")))
	}
}

// A tall window gets a top margin; a short one starts at the top.
func TestHomeCentresVerticallyOnlyWhenThereIsRoom(t *testing.T) {
	v := HomeView{Needs: "nothing needs you", Foot: []string{"keys"}}
	for _, n := range []string{"agents", "inbox", "projects", "guide", "settings", "keys", "usage"} {
		v.Places = append(v.Places, HomePlace{Name: n, Does: "x"})
	}
	tall := RenderHomePage(v, 160, 45)
	if len(tall) != 45 || strings.TrimSpace(ansi.Strip(tall[0])) != "" || strings.TrimSpace(ansi.Strip(tall[8])) == "" {
		t.Errorf("a tall window should start with a margin:\n%s", ansi.Strip(strings.Join(tall[:12], "\n")))
	}
	short := RenderHomePage(v, 80, 17)
	if strings.TrimSpace(ansi.Strip(short[0])) == "" {
		t.Errorf("a short window should start at the top:\n%s", ansi.Strip(strings.Join(short, "\n")))
	}
}

// The ">" and the tree are the accent, and the selected bar is the accent mixed
// into the background, so it reads on a dark and on a light background.
func TestHomeFollowsTheAccentAndItsBarReadsOnDarkAndLight(t *testing.T) {
	t.Cleanup(func() { SetAccent(""); ApplyTheme(ArborPalette) })
	for _, bg := range []string{"#141519", "#fdf6e3"} {
		p := ArborPalette
		p.BG = lipgloss.Color(bg)
		ApplyTheme(p)
		for _, acc := range []string{"", "#4a8fe0", "#d6628f"} {
			SetAccent(acc)
			if homeAccent() != ThemeAccent || (acc != "" && string(ThemeAccent) != acc) {
				t.Fatalf("accent %q on %s: the mark is %v, the theme's accent %v", acc, bg, homeAccent(), ThemeAccent)
			}
			a, _ := parseHex(string(ThemeAccent))
			b, _ := parseHex(bg)
			bar, _ := parseHex(string(homeSelectedBG()))
			if bar == b || contrast(bar, a) < 1.2 {
				t.Errorf("accent %q on %s: bar %v is the background or does not set off the accent %v", acc, bg, bar, a)
			}
			if txt, _ := parseHex(string(ThemeText)); contrast(txt, bar) < 4.5 && bg == "#141519" {
				t.Errorf("accent %q on %s: the name is hard to read on the bar %v", acc, bg, bar)
			}
		}
	}
}
