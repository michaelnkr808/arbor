package agentsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestROnAnOpenCodeCaptureOfUnmeasuredWidthDoesNotSayNarrow(t *testing.T) {
	r := openCodeHeldRig(t)
	r.s.agents.OpenCodePanes[0].State = CodexIdle
	r.setScreens(t, "_7", openCodeScreen(t, "idle-120"))
	cmd, _ := r.key("r")
	r.run(t, cmd)
	r.typeText("look at the tests")
	cmd, _ = r.key("enter")
	r.run(t, cmd)
	if !strings.Contains(r.h.notice, "cursor") || strings.Contains(r.h.notice, tmuxdesk.OpenCodeTooNarrow) {
		t.Errorf("notice %q", r.h.notice)
	}
	if len(r.typed()) != 0 {
		t.Errorf("typed %q", r.typed())
	}
}
