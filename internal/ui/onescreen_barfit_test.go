package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// On a narrow list "none need you" is the first thing the bottom line gives up:
// the keys are worth more. A count that is not zero always stays.
func TestOneBarDropsNoneNeedYouBeforeKeys(t *testing.T) {
	b := OneBar{Ctx: HintAgentsSession, Shown: NewHint("Esc hides"), Width: 30}
	got := OneBarText(b)
	if strings.Contains(got, "none need you") || !strings.Contains(got, "Esc hides") || !strings.Contains(got, ": more") {
		t.Errorf("at 30 columns want the keys and ': more' without the zero count, got %q", got)
	}
	if ansi.StringWidth(got) > 30 {
		t.Errorf("the line is %d columns: %q", ansi.StringWidth(got), got)
	}
	b.Needs = 2
	if got := OneBarText(b); !strings.Contains(got, "2 need you") {
		t.Errorf("a count above zero must stay: %q", got)
	}
	b.Needs = 0
	b.Width = 100
	if got := OneBarText(b); !strings.Contains(got, "none need you") {
		t.Errorf("with room the zero count shows: %q", got)
	}
}

// OneBarText is the bottom line as plain text.
func OneBarText(b OneBar) string {
	needs, parts, tail, more := oneBarFit(b)
	segs := append(append(hintTexts(parts), hintTexts(tail)...), more.Text())
	if needs != "" {
		segs = append([]string{needs}, segs...)
	}
	return " " + strings.Join(segs, oneBarSep)
}
