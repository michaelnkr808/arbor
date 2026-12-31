package agentsview

import (
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestAHeldMessageNamesWhatIsOverOpenCodesInputLine(t *testing.T) {
	r := openCodeHeldRig(t)
	r.setScreens(t, "_7", openCodeScreen(t, "working2-120"))
	cmd, _ := r.key("r")
	r.run(t, cmd)
	r.typeText("look at the tests")
	cmd, _ = r.key("enter")
	r.runHeld(t, cmd)
	r.s.agents.OpenCodePanes[0].State = CodexIdle
	for screen, why := range map[string]string{
		"palette-120":    tmuxdesk.OpenCodeDialogWhy,
		"home-empty-30":  tmuxdesk.OpenCodeNarrowWhy,
		"shell-mode-120": tmuxdesk.OpenCodeShellWhy,
	} {
		data, err := os.ReadFile("../tmuxdesk/testdata/opencode/" + screen + ".ansi")
		if err != nil {
			t.Fatal(err)
		}
		r.s.agents.Answer.Held.tried = map[string]time.Time{}
		r.setScreens(t, "_7", string(regexp.MustCompile("\x1b\\[[0-9;:]*m").ReplaceAll(data, nil)))
		res := r.tick(t)
		if want := "waiting: ag is not at its input line (" + why + ")"; len(res) == 0 || res[len(res)-1].wait != want {
			t.Errorf("%s: %+v, want %q", screen, res, want)
		}
	}
	if len(r.typed()) != 0 {
		t.Errorf("typed %q", r.typed())
	}
}
