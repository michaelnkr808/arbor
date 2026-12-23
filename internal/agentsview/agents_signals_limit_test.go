package agentsview

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tokens"
)

const openCodeNotice = "    ┃\n    ┃  OpenCode Go 5 hour usage limit\n    ┃  reached\n    ┃  Switch to a free model with /models to continue.\n    ┃"

func openCodeLimitScreen(t *testing.T, box string) string {
	t.Helper()
	screen := stuckScreen(t, "failed-error-44.txt")
	return strings.Replace(screen, "     Error: Unable to connect. Is the\n     computer able to access the url?", box, 1)
}

func TestAnOpenCodeTurnStoppedByAPaidLimitIsAFailedTurn(t *testing.T) {
	for _, box := range []string{
		openCodeNotice,
		"    ┃\n    ┃  Acme is out of credits\n    ┃  Paid models are paused until an admin adds\n    ┃  credits in OpenCode Console.\n    ┃",
	} {
		screen := openCodeLimitScreen(t, box)
		if state, _ := OpenCodeScreen(screen); state != CodexIdle || !screenFailed("opencode", state, screen) {
			t.Errorf("%q: %q", box, state)
		}
	}
	for name, box := range map[string]string{
		"the words in an answer":  "     ┃  Usage limit reached",
		"the words in a prompt":   "  ┃  Usage limit reached",
		"a box without the words": "    ┃  Shell output",
		"the words with no box":   "     Usage limit reached",
	} {
		if screen := openCodeLimitScreen(t, box); screenFailed("opencode", CodexIdle, screen) {
			t.Errorf("%s reads as failed", name)
		}
	}
}

func TestAnOpenCodeTurnThatFailsBeforeTheModelIsAFailedTurn(t *testing.T) {
	screen := strings.Replace(stuckScreen(t, "failed-error-44.txt"), "     Build · Big Pickle · 0.4s", "", 1)
	state, _ := OpenCodeScreen(screen)
	if state != CodexIdle || !screenFailed("opencode", state, screen) {
		t.Errorf("%q", state)
	}
	answer := strings.Replace(screen, "     Error:", "     I looked.\n\n     Error:", 1)
	if screenFailed("opencode", CodexIdle, answer) {
		t.Error("an error line after other text reads as failed")
	}
}

func TestOpenCodesIdleRecordSaysWhetherTheTurnFailed(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is needed to build the database")
	}
	dir := t.TempDir()
	if out, err := exec.Command(python, "-I", "../tokens/testdata/make_failed.py", dir).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	panes := []CodexPane{{Name: "early", State: CodexIdle, Failed: true}, {Name: "stopped", State: CodexIdle, Failed: true}}
	markOpenCodeFailed(&tokens.Cache{}, filepath.Join(dir, "opencode_failed.db"), panes, map[string]string{"early": "ses_empty", "stopped": "ses_gone"}, nil)
	if !panes[0].Failed || panes[1].Failed {
		t.Errorf("early %v, stopped %v", panes[0].Failed, panes[1].Failed)
	}
}
