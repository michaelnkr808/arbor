package tmuxdesk

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

var grokMargins = []int{0, 1, 4}

func grokShifted(t *testing.T, screen string, margin int) string {
	t.Helper()
	lines := strings.Split(screen, "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		if rest, ok := strings.CutPrefix(l, "  "); ok {
			lines[i] = strings.Repeat(" ", margin) + rest
			continue
		}
		rest, ok := strings.CutPrefix(l, " ")
		if !ok {
			t.Fatalf("a row with no default margin: %q", l)
		}
		lines[i] = strings.Repeat(" ", max(0, margin-1)) + rest
	}
	return strings.Join(lines, "\n")
}

func grokCardOf(t *testing.T, screen, margin string) string {
	t.Helper()
	var card []string
	for _, l := range strings.Split(screen, "\n") {
		if strings.HasPrefix(l, margin+grokCardBar) {
			card = append(card, l)
		}
	}
	if len(card) == 0 {
		t.Fatal("no card")
	}
	return strings.Join(card, "\n") + "\n"
}

func TestShiftedCopiesOfTheCapturedGrokCardsReadAsTheCapturesDo(t *testing.T) {
	for _, name := range grokCapturedCards {
		captured := grokScreen(t, name)
		want, _ := readGrokApproval(grokLines(captured))
		for _, margin := range grokMargins {
			t.Run(fmt.Sprintf("%s shifted to margin %d", name, margin), func(t *testing.T) {
				screen := grokShifted(t, captured, margin)
				got, ok := readGrokApproval(grokLines(screen))
				if !ok || !slices.Equal(got.about, want.about) || !slices.Equal(got.choices, want.choices) {
					t.Errorf("read %v: %q, want %q", ok, got, want)
				}
				if GrokAsked(screen) != GrokAsked(captured) || GrokAsking(screen) != GrokAsking(captured) {
					t.Errorf("asks %q, %q", GrokAsking(screen), GrokAsked(screen))
				}
				if r, _ := GrokReadiness(screen); r != NotReadyAsking || GrokHoldsBack(screen) != HeldByQuestion {
					t.Errorf("readiness %v, holds back %q", r, GrokHoldsBack(screen))
				}
			})
		}
	}
}

func TestShiftedCopiesOfAGrokCardQuotedInAnAnswerDoNotCount(t *testing.T) {
	for _, name := range grokCapturedCards {
		for _, margin := range append([]int{2}, grokMargins...) {
			t.Run(fmt.Sprintf("%s shifted to margin %d", name, margin), func(t *testing.T) {
				at := strings.Repeat(" ", margin)
				screen := grokShifted(t, grokScreen(t, name), margin)
				quoted := strings.ReplaceAll(screen, "\n"+at+grokCardBar, "\n"+at+"   "+grokCardBar)
				if quoted == screen {
					t.Fatal("nothing changed")
				}
				idle := grokShifted(t, grokScreen(t, "idle-empty"), margin)
				box := strings.LastIndex(idle, at+"╭")
				for what, s := range map[string]string{
					"with no box under it":     quoted,
					"above the box":            idle[:box] + grokCardOf(t, quoted, at+"   ") + idle[box:],
					"above the box, unquoted":  idle[:box] + grokCardOf(t, screen, at) + idle[box:],
					"last, with no footer row": quoted + "\n" + at + "   Done.\n",
				} {
					if got := GrokNotIdle(s); got == GrokAsksWhy {
						t.Errorf("%s: read as an approval prompt", what)
					}
				}
			})
		}
	}
}

func TestAGrokCardWithComposedStatusLineRowsAboveItsFooterAsks(t *testing.T) {
	for _, name := range grokCapturedCards {
		captured := grokScreen(t, name)
		at := strings.LastIndex(captured, "\n") + 1
		for rows := 1; rows <= 6; rows++ {
			status := strings.Repeat("  proj │ Grok 4.7 │ 12% ctx\n", rows)
			screen := captured[:at] + status + captured[at:]
			if got := GrokNotIdle(screen) == GrokAsksWhy; got != (rows <= 5) {
				t.Errorf("%s: %d rows: asks %v", name, rows, got)
			}
			if rows <= 5 && GrokAsked(screen) != GrokAsked(captured) {
				t.Errorf("%s: %d rows: %q", name, rows, GrokAsked(screen))
			}
			if r, _ := GrokReadiness(screen); r == Ready {
				t.Errorf("%s: %d rows: a message would be typed", name, rows)
			}
		}
	}
	idle := grokScreen(t, "idle-empty")
	box, foot := strings.LastIndex(idle, "  ╭"), strings.LastIndex(strings.TrimRight(idle, "\n"), "\n")+1
	card := grokCardOf(t, grokScreen(t, "approval-command-captured-80x24"), "  ")
	for rows := 1; rows <= 5; rows++ {
		screen := idle[:box] + card + idle[box:foot] + strings.Repeat("  proj │ Grok 4.7\n", rows) + idle[foot:]
		if GrokNotIdle(screen) == GrokAsksWhy {
			t.Errorf("%d status rows under a box: the card above it counts", rows)
		}
	}
}

func TestAWrappedGrokChoiceIsJoinedAtAnotherComposedPadding(t *testing.T) {
	captured := grokScreen(t, "approval-command-captured-45x24")
	want, _ := readGrokApproval(grokLines(captured))
	got, ok := readGrokApproval(grokLines(strings.ReplaceAll(captured, "  ┃  ", "  ┃ ")))
	if !ok || !slices.Equal(got.choices, want.choices) {
		t.Errorf("read %v: %q", ok, got.choices)
	}
}
