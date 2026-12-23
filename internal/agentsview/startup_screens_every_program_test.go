package agentsview

import (
	"os"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func basicStartRow(t *testing.T, id string, state CodexState, asks string) Row {
	t.Helper()
	s, _, _, _ := newState(t)
	return s.basicRow(CodexPane{Name: "ag1", Runtime: programs.ByID(id).Runtime, State: state, Asks: asks})
}

func wantWaiting(t *testing.T, row Row) {
	t.Helper()
	if !row.NeedsYou() || !row.Warn || row.Rank != RankNeedsYou {
		t.Errorf("state %q warn %v rank %v", row.State, row.Warn, row.Rank)
	}
}

func TestClaudeCodeTrustAndCodeModeScreensWaitOnTheOwner(t *testing.T) {
	codeMode := "\n Turn on Code Mode?\n\n ❯ No, start without it\n   Yes, turn on Code Mode\n   Tell us how it goes with /feedback\n\n Enter to confirm · Esc to start without it\n"
	for name, c := range map[string]struct{ screen, state string }{
		"trust":     {trustScreen, trustRowState},
		"code mode": {codeMode, startupRowState},
	} {
		s, file := probeRig(t)
		if err := os.WriteFile(file, []byte(c.screen), 0o644); err != nil {
			t.Fatal(err)
		}
		s.agents.Started = map[string]StartedAgent{"ag1": {At: time.Now().Add(-10 * time.Second), Pane: "%7", PID: 4242, Program: tmuxdesk.ProgramClaude}}
		runProbe(t, s)
		var rows []Row
		for _, list := range s.unlistedRows() {
			rows = append(rows, list...)
		}
		if len(rows) != 1 || rows[0].State != c.state || rows[0].Rank != RankNeedsYou || !rows[0].Warn {
			t.Errorf("%s: %+v", name, rows)
		}
	}
}

func TestOpenCodeFirstRunScreenIsItsIdleHome(t *testing.T) {
	for _, name := range []string{"home-120", "home-nongit-120"} {
		b, err := os.ReadFile("testdata/opencode/" + name + ".txt")
		if err != nil {
			t.Fatal(err)
		}
		if state, _ := OpenCodeScreen(string(b)); state != CodexIdle {
			t.Errorf("%s: %q", name, state)
		}
	}
}

func TestGrokBuildTrustScreenWaitsOnTheOwner(t *testing.T) {
	screen := grokRealScreen(t, "trust-question")
	state, _ := GrokScreen(screen)
	wantWaiting(t, basicStartRow(t, programs.IDGrok, state, GrokAsks(screen)))
}

func TestAntigravityTrustScreenWaitsOnTheOwner(t *testing.T) {
	screen := realAgyScreen(t, "01-start.txt")
	state, _ := AntigravityScreen(screen)
	wantWaiting(t, basicStartRow(t, programs.IDAntigravity, state, AntigravityAsks(screen)))
}

func TestMuseCodeTrustScreenWaitsOnTheOwner(t *testing.T) {
	screen := museScreen(t, "trust-120")
	state, _ := MuseScreen(screen)
	wantWaiting(t, basicStartRow(t, programs.IDMuse, state, MuseAsks(screen)))
}
