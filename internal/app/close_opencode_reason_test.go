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
		says         string
		again        bool
	}{
		{"no colours", "home-empty-120", false, "OpenCode draws its hint like typed text, so Arbor can't tell a draft " + tmuxdesk.OnlyDEnds, false},
		{"half a key", "leader-key-120", true, "OpenCode waits for a second key, or draws its hint like typed text " + tmuxdesk.OnlyDEnds, false},
		{"a narrow pane", "home-empty-30", true, tmuxdesk.OpenCodeTooNarrow, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			var err error
			t.Run("the send", func(t *testing.T) { err = openCodeSendRefusal(t, c.screen, c.colours) })
			if err == nil || !strings.Contains(err.Error(), c.says) {
				t.Fatalf("the send says %v", err)
			}
			one := turnCloseOf(t, programs.IDOpenCode, "specialist")
			one.show(t, one.idle)
			one.send.fail = err
			selectAgent(t, one.m, one.name)
			colon(one.m, "close")
			closeStep(one.m, pressCmd(one.m, "y"))
			if got := one.m.notice; !strings.HasPrefix(got, "Not closed: ") || !strings.Contains(got, c.says) ||
				strings.Contains(got, "try again") != c.again || c.again && !strings.HasSuffix(got, "in a wider pane") {
				t.Errorf(":close says %q", got)
			}
			all := turnCloseOf(t, programs.IDOpenCode, "specialist")
			all.show(t, all.idle)
			all.send.fail = err
			all.plan(t)
			closeStep(all.m, pressCmd(all.m, "y"))
			left := strings.Join(closeLeftEach(all.m.home.closeSaid.left), " ")
			if !strings.Contains(left, c.says) || strings.Contains(left, ":close") != c.again || !strings.Contains(closeLogText(all.m), c.says) {
				t.Errorf(":close PROJECT leaves %q, the log says\n%s", left, closeLogText(all.m))
			}
		})
	}
}
