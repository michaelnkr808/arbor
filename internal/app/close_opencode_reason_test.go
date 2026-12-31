package app

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func openCodeSendRefusal(t *testing.T, screen string, colours bool) error {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "tmuxdesk", "testdata", "opencode", screen+".ansi"))
	if err != nil {
		t.Fatal(err)
	}
	if !colours {
		data = regexp.MustCompile("\x1b\\[[0-9;:]*m").ReplaceAll(data, nil)
	}
	d, log := autopilotDesk(t, string(data))
	err = newAutopilotSender(d).SendOpenCode(context.Background(), autopilot.Target{Name: "oc", Session: "lead", Pane: "%7"}, "wrap up")
	if typed := autopilotTyped(t, log); err == nil || len(typed) != 0 {
		t.Fatalf("%s: err %v, typed %q", screen, err, typed)
	}
	return err
}

func TestCloseSaysWhyItCantTellOpenCodesHintFromADraft(t *testing.T) {
	for _, c := range []struct {
		name, screen string
		colours      bool
		says, one    string
		left         string
	}{
		{"no colours", "home-empty-120", false, tmuxdesk.OpenCodeHintWhy,
			"Not closed: NAME: " + tmuxdesk.OpenCodeHintWhy + " " + tmuxdesk.OnlyDEnds, tmuxdesk.OpenCodeHintWhy + " " + tmuxdesk.OnlyDEnds},
		{"half a key", "leader-key-120", true, tmuxdesk.OpenCodeHalfKeyWhy,
			"Not closed: Arbor typed nothing into NAME (" + tmuxdesk.OpenCodeHalfKeyWhy + "); finish or cancel that key, then :close NAME again; if it says the same again, d ends it",
			tmuxdesk.OpenCodeHalfKeyWhy + "; finish or cancel that key, then :close NAME again; if it says the same again, d ends it"},
		{"a narrow pane", "home-empty-30", true, tmuxdesk.OpenCodeNarrowWhy,
			"Not closed: Arbor typed nothing into NAME (" + tmuxdesk.OpenCodeNarrowWhy + "); try again when it is idle with an empty box in a wider pane",
			tmuxdesk.OpenCodeNarrowWhy + "; once that is settled, :close NAME"},
		{"shell mode", "shell-mode-120", true, tmuxdesk.OpenCodeShellWhy,
			"Not closed: Arbor typed nothing into NAME (" + tmuxdesk.OpenCodeShellWhy + "); try again when it is idle with an empty box",
			"OpenCode is in its shell mode; press Esc in it to leave it, then :close NAME"},
		{"a dialog", "palette-120", true, tmuxdesk.OpenCodeDialogWhy,
			"Not closed: Arbor typed nothing into NAME (" + tmuxdesk.OpenCodeDialogWhy + "); try again when it is idle with an empty box",
			tmuxdesk.OpenCodeDialogWhy + "; once that is settled, :close NAME"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var err error
			t.Run("the send", func(t *testing.T) { err = openCodeSendRefusal(t, c.screen, c.colours) })
			if err == nil || err.Error() != c.says {
				t.Fatalf("the send says %v", err)
			}
			one := turnCloseOf(t, programs.IDOpenCode, "specialist")
			one.show(t, one.idle)
			one.send.fail = err
			selectAgent(t, one.m, one.name)
			colon(one.m, "close")
			closeStep(one.m, pressCmd(one.m, "y"))
			if got, want := one.m.notice, strings.ReplaceAll(c.one, "NAME", one.name); got != want {
				t.Errorf(":close says %q, want %q", got, want)
			}
			all := turnCloseOf(t, programs.IDOpenCode, "specialist")
			all.show(t, all.idle)
			all.send.fail = err
			all.plan(t)
			closeStep(all.m, pressCmd(all.m, "y"))
			left := strings.Join(closeLeftEach(all.m.home.closeSaid.left), " ")
			if want := all.name + ": " + strings.ReplaceAll(c.left, "NAME", all.name); left != want || !strings.Contains(closeLogText(all.m), c.says) {
				t.Errorf(":close PROJECT leaves %q, the log says\n%s", left, closeLogText(all.m))
			}
		})
	}
}
