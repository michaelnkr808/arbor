package tmuxdesk

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
)

// codexLarge is Codex's box as its own snapshots draw it (codex-rs/tui
// src/bottom_pane/snapshots, "large" and "multiple_pastes").
func codexLarge(box string) string {
	return "\n› " + box + "\n\n  100% context left\n"
}

func codexStandIn(n int) string { return "[Pasted Content " + strconv.Itoa(n) + " chars]" }

const codexIdleLarge = "\n› Ask Codex to do anything\n\n  100% context left\n"

func codexSend(t *testing.T, text string, screens ...string) (enter bool, pastes int, err error) {
	t.Helper()
	d, log := answerDesk(t, screens...)
	t.Setenv("FAKE_TMUX_PANEINFO", "ag\tcodex\t100\tcodex")
	_, err = d.ReplyMessage(context.Background(), Target{PaneID: "%7", Session: "ag"}, ProgramCodex, text)
	calls := typed(t, log)
	for _, c := range calls {
		if c[len(c)-1] == "Enter" {
			enter = true
		}
	}
	return enter, len(calls), err
}

func TestALongReplyToCodexIsSentWhenItsStandInShowsItsOwnLength(t *testing.T) {
	for name, text := range map[string]string{
		"1,001":           strings.Repeat("a", 1001),
		"2,000":           strings.Repeat("a", 2000),
		"accented":        strings.Repeat("é", 1500),
		"lines made one":  strings.Repeat("a", 700) + "\n" + strings.Repeat("b", 700),
		"a tab is spaces": strings.Repeat("a", 1000) + "\tb",
	} {
		t.Run(name, func(t *testing.T) {
			n := MessageSize(ProgramCodex, text)
			enter, _, err := codexSend(t, text, codexIdleLarge, codexLarge(codexStandIn(n)))
			if err != nil || !enter {
				t.Errorf("%d characters: Enter %v, err %v", n, enter, err)
			}
		})
	}
	if enter, _, err := codexSend(t, strings.Repeat("a", 1500), codexIdleLarge, "› [Pasted Content\n  1500 chars]\n\n  100% left\n"); err != nil || !enter {
		t.Errorf("narrow: Enter %v, err %v", enter, err)
	}
	if enter, _, err := codexSend(t, strings.Repeat("a", 1000), codexIdleLarge, codexLarge(strings.Repeat("a", 90))); err != nil || !enter {
		t.Errorf("1,000 characters are shown as typed: Enter %v, err %v", enter, err)
	}
}

func TestAStandInThatIsNotJustThisPasteGetsNoEnter(t *testing.T) {
	text := strings.Repeat("a", 1500)
	for name, box := range map[string]string{
		"another length":        codexStandIn(1501),
		"two pastes":            codexStandIn(1003) + codexStandIn(1500),
		"two of one length":     codexStandIn(1500) + codexStandIn(1500) + " #2",
		"a numbered one":        codexStandIn(1500) + " #2",
		"text before":           "a draft " + codexStandIn(1500),
		"text after":            codexStandIn(1500) + " a draft",
		"another program's one": "[Pasted text #1 +3 lines]" + codexStandIn(1501),
	} {
		t.Run(name, func(t *testing.T) {
			enter, _, err := codexSend(t, text, codexIdleLarge, codexLarge(box))
			if enter || !errors.Is(err, ErrLeftInBox) {
				t.Errorf("Enter %v, err %v", enter, err)
			}
		})
	}
	looksLike := codexStandIn(1501) + strings.Repeat("a", 1000)
	if enter, _, err := codexSend(t, looksLike, codexIdleLarge, codexLarge(codexStandIn(1501))); enter || !errors.Is(err, ErrLeftInBox) {
		t.Errorf("a text that starts like a stand-in: Enter %v, err %v", enter, err)
	}
}

func TestNothingIsPastedIntoACodexBoxThatHoldsSomething(t *testing.T) {
	for name, c := range map[string]struct {
		before string
		want   error
	}{
		"a paste":    {codexLarge(codexStandIn(1500)), ErrBoxHoldsPaste},
		"typed text": {"\n\x1b[1m›\x1b[0m half a thought\n\n  100% left\n", ErrBoxNotEmpty},
	} {
		for _, text := range []string{"short", strings.Repeat("a", 1500)} {
			enter, calls, err := codexSend(t, text, c.before, codexLarge(codexStandIn(1500)))
			if enter || calls != 0 || !errors.Is(err, c.want) {
				t.Errorf("%s, %d characters: Enter %v, typed %d, err %v", name, len(text), enter, calls, err)
			}
		}
	}
}
