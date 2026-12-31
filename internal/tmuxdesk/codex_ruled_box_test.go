package tmuxdesk

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func codexRuled(box string, width int) string {
	rule := strings.Repeat("─", width) + "\n"
	return "• Done.\n\n" + rule + "› " + box + "\n" + rule +
		"  GPT-6 Luna low · ~/proj\n                                         ⚠ 2 warnings · f2 to view\n"
}

func ruledSend(t *testing.T, way, text, box string, width int) (enters int, err error) {
	t.Helper()
	d, log := codexDesk(t, codexRuled("\x1b[2mAsk Codex to do anything\x1b[0m", width))
	t.Setenv("FAKE_TMUX_SHOWS_PASTE", "")
	ctx := WithBeforePaste(context.Background(), func() error {
		return os.WriteFile(os.Getenv("FAKE_TMUX_CAPTURE"), []byte(codexRuled(box, width)), 0o644)
	})
	target := Target{PaneID: "%7", Session: "cx"}
	switch way {
	case "right after the start":
		err = d.SendFirstMessage(ctx, "cx", text, time.Second)
	case "held":
		err = d.TypeFirstMessage(ctx, target, text)
	case "a reply":
		_, err = d.ReplyMessage(ctx, target, ProgramCodex, text)
	}
	for _, c := range calls(t, log) {
		if c[0] == "send-keys" && c[len(c)-1] == "Enter" {
			enters++
		}
	}
	return enters, err
}

func TestALongTextInCodexsRuledBoxIsSent(t *testing.T) {
	for way, lengths := range map[string][]int{
		"right after the start": {1001, 2019, 6880},
		"held":                  {1001, 2019, 6880},
		"a reply":               {1001, 2000},
	} {
		for _, n := range lengths {
			for _, width := range []int{40, 80, 200} {
				t.Run(fmt.Sprintf("%s, %d, %d wide", way, n, width), func(t *testing.T) {
					if enters, err := ruledSend(t, way, strings.Repeat("a", n), codexStandIn(n), width); err != nil || enters != 1 {
						t.Errorf("%d Enters, err %v", enters, err)
					}
				})
			}
		}
	}
}

func TestATextThatIsNotAloneInCodexsRuledBoxGetsNoEnter(t *testing.T) {
	for _, way := range []string{"right after the start", "held", "a reply"} {
		for name, box := range map[string]string{
			"nothing":         "",
			"another length":  codexStandIn(1501),
			"text after":      codexStandIn(1500) + " a draft",
			"text below":      codexStandIn(1500) + "\n  a draft",
			"a rule of yours": codexStandIn(1500) + "\n  " + strings.Repeat("─", 20) + "\n  a draft",
		} {
			t.Run(way+", "+name, func(t *testing.T) {
				if enters, err := ruledSend(t, way, strings.Repeat("a", 1500), box, 80); enters != 0 || !errors.Is(err, ErrPasteTried) {
					t.Errorf("%d Enters, err %v", enters, err)
				}
			})
		}
	}
}

func TestCodexAtItsRuledBoxIsAtRest(t *testing.T) {
	k := programs.ByID(programs.IDCodex)
	for name, c := range map[string]struct {
		screen string
		want   NotReady
	}{
		"empty":   {codexRuled("Ask Codex to do anything", 80), Ready},
		"working": {strings.Replace(codexRuled("Ask Codex to do anything", 80), "• Done.", "• Working (12s • esc to interrupt)", 1), NotReadyWorking},
	} {
		if got, why := ReplyReadiness(c.screen, k.Program); got != c.want {
			t.Errorf("%s: %v, %q", name, got, why)
		}
	}
}
