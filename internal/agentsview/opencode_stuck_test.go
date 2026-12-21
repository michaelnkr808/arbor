package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The screens in testdata/opencode-source are built from OpenCode's own
// source, tag v2.4.6 of github.com/anomalyco/opencode, paths under
// packages/tui/src, on top of the prompt rows a real OpenCode 2.4.6 drew
// (testdata/opencode). A real OpenCode with no network and no message sent
// shows neither of them, so they are drawn by hand, at 120 and 44 columns.
//
// failed-*: an idle session whose first turn failed before any answer. The
// turn's footer "Build · Big Pickle · 0.4s" (routes/session/index.tsx
// AssistantFooter) stands under its error: "Error: <message>" in red
// (AssistantFooter's fallback and ExecutionError) or, on the free limit,
// FreeLimitNotice's two lines "You've used today's free messages. They reset
// at <time>." and "Upgrade to OpenCode Go → /connect · Switch model →
// /models". The failed prompt is back in the box after a limit (index.tsx
// session.step.failed, restorePrompt). The session is idle, so the status row
// shows the folder, and, with no answer, "shift+tab agents" in place of the
// usage (feature-plugins/prompt/footer.tsx).
//
// offer-*: the "Free limit reached" offer (component/dialog-go-upsell.tsx
// DialogGoUpsell) OpenCode opens by itself over such a screen, in its dialog
// (ui/dialog.tsx: 60 columns wide, a quarter of the height down): the title
// and "esc", "You've used today's free messages. Resets at <time>.", the
// line about OpenCode Go, its art with the link, then "don't show again",
// "dismiss" and "subscribe" in a row, or one under the other below 52
// columns. The art is drawn here as its logo only.
func stuckScreen(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "opencode-source", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestTheFreeLimitOfferReadsAsNeedingYou(t *testing.T) {
	m, _, _, _ := newState(t)
	for _, name := range []string{"offer-new-session-120.txt", "offer-new-session-44.txt", "offer-after-answer-120.txt"} {
		state, _ := OpenCodeScreen(stuckScreen(t, name))
		if state != CodexNeedsYou {
			t.Errorf("%s: %q, want %q", name, state, CodexNeedsYou)
		}
		row := m.openCodeRow(ocPane(state))
		if row.State != "needs you" || !row.Warn || row.Rank != RankNeedsYou || !row.NeedsYou() {
			t.Errorf("%s: row %q warn %v rank %d", name, row.State, row.Warn, row.Rank)
		}
	}
}

func TestAnIdleSessionAfterAFailedTurnReadsIdle(t *testing.T) {
	m, _, _, _ := newState(t)
	for _, name := range []string{"failed-free-limit-120.txt", "failed-free-limit-44.txt", "failed-error-120.txt", "failed-error-44.txt"} {
		state, _ := OpenCodeScreen(stuckScreen(t, name))
		if state != CodexIdle {
			t.Errorf("%s: %q, want %q", name, state, CodexIdle)
		}
		if row := m.openCodeRow(ocPane(state)); row.State != "idle" || row.Rank != RankIdle || row.Warn {
			t.Errorf("%s: row %q rank %d warn %v", name, row.State, row.Rank, row.Warn)
		}
	}
}

func TestAStuckOpenCodeScreenFiresWhatAPersonMustKnow(t *testing.T) {
	m, _, _, _ := newState(t)
	offer, _ := OpenCodeScreen(stuckScreen(t, "offer-new-session-120.txt"))
	failed, _ := OpenCodeScreen(stuckScreen(t, "failed-free-limit-120.txt"))
	got := ocEvents(m, CodexWorking, offer, offer)
	if len(got[0]) != 1 || got[0][0].Text != "oc needs you" || len(got[1]) != 0 {
		t.Errorf("working, then the offer: %+v", got)
	}
	got = ocEvents(m, CodexWorking, failed, failed)
	if len(got[0]) != 0 || len(got[1]) != 1 || got[1][0].Text != "oc finished" {
		t.Errorf("working, then idle after a failed turn: %+v", got)
	}
}

func TestStuckLookalikesStayAsBefore(t *testing.T) {
	offer := stuckScreen(t, "offer-new-session-120.txt")
	failed := stuckScreen(t, "failed-free-limit-120.txt")
	notice := "     You've used today's free messages. They reset at 5:00 PM."
	for name, c := range map[string]struct {
		screen string
		want   CodexState
	}{
		"the offer's words with no choices":  {strings.Replace(offer, "don't show again", "", 1), CodexStarting},
		"the offer's choices with no title":  {strings.Replace(offer, "Free limit reached", "", 1), CodexStarting},
		"a notice far above the prompt":      {strings.Replace(failed, "     Build · Big Pickle · 0.6s", "     Build · Big Pickle · 0.6s\n1\n2\n3\n4\n5\n6\n7\n8", 1), CodexStarting},
		"a notice with no turn footer":       {strings.Replace(failed, "     Build · Big Pickle · 0.6s", "", 1), CodexStarting},
		"a notice in the asked prompt":       {strings.Replace(failed, notice, "  ┃  You've used today's free messages.", 1), CodexStarting},
		"a failed turn while it works again": {strings.Replace(failed, "  /…/scratchpad/oclive/work:main", "   ⬝⬝■■⬝⬝⬝⬝ esc interrupt", 1), CodexWorking},
	} {
		if got, _ := OpenCodeScreen(c.screen); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// testdata/opencode-live holds what a real OpenCode 2.4.6 drew in an
// 80-column tmux pane after a reply failed: on the free limit (the notice
// above the turn's footer, the prompt back in its box), and on "Error:
// Upstream request failed: Model is unavailable." (the box empty, the cost
// "$0.00" on the status row in place of the usage). Each session sits idle,
// its folder on the status row. The folders are replaced by neutral ones.
func TestTheRealIdleScreensAfterAFailedPromptReadIdle(t *testing.T) {
	m, _, _, _ := newState(t)
	for _, name := range []string{"failed-free-limit-80.txt", "failed-free-limit-again-80.txt", "failed-unavailable-80.txt"} {
		b, err := os.ReadFile(filepath.Join("testdata", "opencode-live", name))
		if err != nil {
			t.Fatal(err)
		}
		state, _ := OpenCodeScreen(string(b))
		if state != CodexIdle {
			t.Errorf("%s: %q, want idle", name, state)
			continue
		}
		if row := m.openCodeRow(ocPane(state)); row.State != "idle" || row.Warn {
			t.Errorf("%s: row %q warn %v", name, row.State, row.Warn)
		}
	}
}
