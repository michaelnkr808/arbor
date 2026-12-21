package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestAnOpenCodeSessionIdleAtAnEmptyBoxReadsIdleBeforeItsFirstAnswer(t *testing.T) {
	m, _, _, _ := newState(t)
	state, _ := OpenCodeScreen(ocNewSessionScreen)
	if state != CodexIdle {
		t.Fatalf("a new session idle at an empty box: %q", state)
	}
	if row := m.openCodeRow(ocPane(state)); row.State != "idle" || row.Rank != RankIdle || row.Warn {
		t.Errorf("row %q rank %d warn %v", row.State, row.Rank, row.Warn)
	}
	draft := strings.Replace(ocNewSessionScreen, "  ┃\n  ┃\n  ┃\n", "  ┃\n  ┃  fix the tests\n  ┃\n", 1)
	if state, _ := OpenCodeScreen(draft); state != CodexStarting {
		t.Errorf("a new session with a draft and no answer: %q", state)
	}
	if state, _ := OpenCodeScreen(ocIdleScreen + "  ▲ 1 error  devtools\n"); state != CodexStarting {
		t.Errorf("a row under the status row: %q", state)
	}
}

func TestAnOpenCodeScreenArborCannotReadSaysUnknownAndStaysQuiet(t *testing.T) {
	m, _, _, _ := newState(t)
	cut, err := os.ReadFile(filepath.Join("testdata", "opencode", "working2-44.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for name, screen := range map[string]string{"empty": "", "cut spinner": ocCutMarkScreen, "real cut spinner": string(cut), "unknown": "something else\n"} {
		state, _ := OpenCodeScreen(screen)
		if state != CodexStarting {
			t.Errorf("%s: %q", name, state)
			continue
		}
		row := m.openCodeRow(ocPane(state))
		if row.State != OpenCodeUnknown || row.State == OpenCodeRunning || row.Warn || row.NeedsYou() || listState(row) != ListUnknown || treeState(row) != "" {
			t.Errorf("%s: row %q warn %v list %q tree %q", name, row.State, row.Warn, listState(row), treeState(row))
		}
		if r, _ := tmuxdesk.OpenCodeReadiness(screen); r == tmuxdesk.Ready {
			t.Errorf("%s: a reply would be typed", name)
		}
		for _, steps := range [][]CodexState{{CodexWorking, state, state, state}, {CodexIdle, state, state}, {CodexNeedsYou, state, state}, {state, state}} {
			for _, evs := range ocEvents(m, steps...) {
				if len(evs) != 0 {
					t.Errorf("%s: %v fired %+v", name, steps, evs)
				}
			}
		}
	}
}

func TestOnlyOpenCodesWorkingMarkMakesItsRowSayWorking(t *testing.T) {
	m, _, _, _ := newState(t)
	files, _ := filepath.Glob(filepath.Join("testdata", "opencode", "*.txt"))
	more, _ := filepath.Glob(filepath.Join("testdata", "opencode-source", "*.txt"))
	for _, file := range append(files, more...) {
		b, _ := os.ReadFile(file)
		state, _ := OpenCodeScreen(string(b))
		row := m.openCodeRow(ocPane(state))
		if row.State == OpenCodeRunning {
			t.Errorf("%s: the row says running", file)
		}
		if working := row.State == string(CodexWorking); working != openCodeWorking(lastLines(nonBlankTail(string(b), codexTailLines), openCodeFooterRows)) {
			t.Errorf("%s: row %q", file, row.State)
		}
	}
}

func TestAnIdleScreenWhoseConversationShowsTheOffersWordsReadsIdle(t *testing.T) {
	constants := "\topenCodeOfferTitle     = \"Free limit reached\"\n\topenCodeOfferText      = \"You've used today's free messages.\"\n\topenCodeOfferKeep      = \"don't show again\"\n\topenCodeOfferDismiss   = \"dismiss\"\n\topenCodeOfferSubscribe = \"subscribe\"\n"
	diff := "+\topenCodeOfferTitle     = \"Free limit reached\"\n+\topenCodeOfferText      = \"You've used today's free messages.\"\n+\topenCodeOfferKeep      = \"don't show again\"\n+\topenCodeOfferDismiss   = \"dismiss\"\n+\topenCodeOfferSubscribe = \"subscribe\"\n"
	prose := "   Free limit reached: You've used today's free messages.\n   The choices are don't show again, dismiss and subscribe.\n"
	words := "   Free limit reached  esc\n\n   You've used today's free messages.\n   don't show again  dismiss  subscribe\n"
	for name, said := range map[string]string{"the constants": constants, "a diff of them": diff, "prose": prose, "the words, out of the offer's columns": words} {
		screen := strings.Replace(ocIdleScreen, "   The typo is on line 3; fixing it now.\n", said+"\n   Build · Big Pickle · 3.3s\n", 1)
		if state, _ := OpenCodeScreen(screen); state != CodexIdle {
			t.Errorf("%s: %q, want idle", name, state)
		}
	}
}
