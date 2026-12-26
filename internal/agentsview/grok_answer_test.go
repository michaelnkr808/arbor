package agentsview

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/ui"
)

const grokCard = "approval-command-captured-130x42"

func grokAnswerRig(t *testing.T, name string) (*answerRig, string) {
	t.Helper()
	r, _ := heldRig(t)
	codexRun(t, r, 777)
	t.Setenv("FAKE_TMUX_PANEINFO", "ag\tgrok\t100\tgrok")
	a := &r.s.agents
	a.Sessions, a.TmuxNames, a.TmuxPanes = nil, map[string]string{}, map[string]string{}
	a.BasicPanes = []CodexPane{{Name: "ag", Runtime: "grok", State: CodexNeedsYou, PaneID: "%7", Path: "/w", Created: time.Now()}}
	a.OtherOpen = true
	r.s.PointAgentsAt(programs.ByID(programs.IDGrok).RowKey("ag"))
	if row := r.cursor(t); !rowKind(row).IsGrok() {
		t.Fatalf("cursor row %+v", row)
	}
	screen := grokRealScreen(t, name)
	r.grokShows(t, screen)
	return r, screen
}

func (r *answerRig) grokShows(t *testing.T, screen string) {
	t.Helper()
	r.setScreens(t, "_7", screen)
	r.s.agents.Preview = ScreenPreview{Name: "ag", Pane: "%7", Text: "x", Prompt: grokPromptIn(screen), Question: tmuxdesk.GrokAsked(screen)}
	r.s.agents.BasicPanes[0].Question = tmuxdesk.GrokAsked(screen)
}

func grokPromptIn(screen string) tmuxdesk.Prompt {
	p := tmuxdesk.ParsePromptFor(programs.ByID(programs.IDGrok).Program, screen)
	p.PaneID = "%7"
	return p
}

func TestAThenADigitAnswersAGrokApproval(t *testing.T) {
	r, _ := grokAnswerRig(t, grokCard)
	pane := r.s.agentsDetail(130, 50)
	for _, want := range []string{"touch approval-test.txt", "1  Always allow: touch approval-test.txt", "3  Yes, proceed", "4  No, reject", "5  Never allow", "A then 1 or 3-5"} {
		if !strings.Contains(pane, want) {
			t.Errorf("right pane lacks %q:\n%s", want, pane)
		}
	}
	if strings.Contains(pane, "always-approve") {
		t.Errorf("a row with no number is offered:\n%s", pane)
	}
	if cmd, _ := r.key("3"); cmd != nil || len(r.typed()) != 0 {
		t.Fatalf("a digit without A: %q", r.typed())
	}
	r.key("A")
	if want := "Press 1 or 3-5 to answer, Esc to cancel"; r.h.notice != want {
		t.Errorf("notice %q, want %q", r.h.notice, want)
	}
	cmd, _ := r.key("3")
	r.run(t, cmd)
	if got := r.typed(); len(got) != 1 || got[0] != "send-keys -t %7 -l -- 3" {
		t.Errorf("typed %q", got)
	}
	if len(r.h.logs) != 1 || r.h.logs[0] != "answered ag: 3 Yes, proceed" {
		t.Errorf("log %q", r.h.logs)
	}
	if r.s.agents.Preview.Prompt.Answerable() {
		t.Error("the answered card is still listed")
	}
}

func TestADigitWithNoRowOnAGrokCardTypesNothing(t *testing.T) {
	for _, digit := range []string{"2", "6", "9"} {
		r, _ := grokAnswerRig(t, grokCard)
		if cmd, _ := r.choose(digit); cmd != nil || len(r.typed()) != 0 {
			t.Errorf("%s: typed %q", digit, r.typed())
		}
	}
}

func TestAGrokCardThatChangedAfterAGetsNoDigit(t *testing.T) {
	for _, now := range []func(string) string{
		func(s string) string {
			return strings.Replace(s, "│ touch approval-test.txt", "│ touch approval-test.txt && rm -r proj", 1)
		},
		func(string) string { return grokRealScreen(t, "turn-finished") },
		func(string) string { return grokRealScreen(t, "trust-question") },
		func(string) string { return grokRealScreen(t, "approval-focus-scrollback-captured-130x42") },
	} {
		r, screen := grokAnswerRig(t, grokCard)
		changed := now(screen)
		if changed == screen {
			t.Fatal("nothing changed")
		}
		r.key("A")
		r.setScreens(t, "_7", changed)
		cmd, _ := r.key("3")
		r.run(t, cmd)
		if len(r.typed()) != 0 || len(r.h.logs) != 0 {
			t.Errorf("typed %q, log %q", r.typed(), r.h.logs)
		}
	}
}

func TestAOnAGrokCardArborCannotAnswerSaysWhy(t *testing.T) {
	trust := programs.ByID(programs.IDGrok).Lacks(programs.TrustQuestion)
	for name, why := range map[string]string{
		"approval-command-captured-45x24":              tmuxdesk.RefusalGrokCut,
		"approval-edit-captured-80x24":                 tmuxdesk.RefusalGrokCut,
		"approval-focus-scrollback-captured-130x42":    tmuxdesk.RefusalGrokKeys,
		"approval-feedback-typed-composed-from-source": tmuxdesk.RefusalGrokKeys,
		"trust-question":                               trust,
	} {
		r, _ := grokAnswerRig(t, name)
		if pane := strings.Join(strings.Fields(r.s.agentsDetail(200, 50)), " "); !strings.Contains(pane, why) || strings.Contains(pane, "Codex") {
			t.Errorf("%s: right pane lacks %q:\n%s", name, why, pane)
		}
		if cmd, _ := r.key("A"); cmd != nil {
			r.run(t, cmd)
		}
		if r.h.notice != why || r.s.agents.Answer.Mode.On {
			t.Errorf("%s: notice %q, want %q", name, r.h.notice, why)
		}
		r.key("1")
		if len(r.typed()) != 0 {
			t.Errorf("%s: typed %q", name, r.typed())
		}
	}
}

func TestOnlyAGrokRowIsAnsweredWithAGrokCard(t *testing.T) {
	grokPrompt := grokPromptIn(grokRealScreen(t, grokCard))
	claudePrompt := tmuxdesk.ParsePrompt(permScreen)
	for _, k := range programs.All() {
		if got := promptOfProgram(grokPrompt, k); got != k.IsGrok() {
			t.Errorf("%s takes a Grok Build card: %v", k.Name, got)
		}
		if got := promptOfProgram(claudePrompt, k); got == k.IsGrok() {
			t.Errorf("%s takes a Claude Code prompt: %v", k.Name, got)
		}
	}
	r := newAnswerRig(t, grokRealScreen(t, grokCard))
	r.seePrompt(grokRealScreen(t, grokCard))
	if cmd, _ := r.choose("3"); cmd != nil {
		r.run(t, cmd)
	}
	if len(r.typed()) != 0 {
		t.Errorf("a Claude Code row typed %q", r.typed())
	}
	r, _ = grokAnswerRig(t, grokCard)
	r.setScreens(t, "_7", permScreen)
	r.seePrompt(permScreen)
	if cmd, _ := r.choose("1"); cmd != nil {
		r.run(t, cmd)
	}
	if len(r.typed()) != 0 {
		t.Errorf("a Grok Build row typed %q", r.typed())
	}
}

func TestAReplyIntoAGrokCardIsStillRefused(t *testing.T) {
	r, _ := grokAnswerRig(t, grokCard)
	if cmd, _ := r.key("r"); cmd != nil {
		r.run(t, cmd)
	}
	if r.s.ReplyOpen() || len(r.typed()) != 0 {
		t.Errorf("reply open %v, typed %q, notice %q", r.s.ReplyOpen(), r.typed(), r.h.notice)
	}
}

func TestAGrokAnswerIsNeverOfferedToTheOthers(t *testing.T) {
	if programs.ByID(programs.IDGrok).Has(programs.AnswerAll) {
		t.Error("Grok Build has the answer for every agent")
	}
	if offerable(grokPromptIn(grokRealScreen(t, grokCard))) {
		t.Error("a Grok Build card is offered to the others")
	}
}

func TestWhichGrokQuestionsTakeADigit(t *testing.T) {
	for name, want := range map[string]bool{grokCard: true, "approval-edit-captured-130x42": true, "approval-command-captured-45x24": false, "trust-question": false} {
		r, screen := grokAnswerRig(t, name)
		row := r.cursor(t)
		row.Asks = GrokAsks(screen)
		if got := r.s.AnswersWithDigit(row); got != want {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
}

func TestTheGrokCommandIsTheLastThingAShortPanelDrops(t *testing.T) {
	for name, subject := range map[string][]string{
		grokCard:                        {"touch approval-test.txt", "A permission rule asks before this action.", "← widen scope · e edit pattern"},
		"approval-edit-captured-130x42": {"Allow Edit to /p/work/proj/notes.txt?"},
	} {
		r, _ := grokAnswerRig(t, name)
		r.key("A")
		full := r.s.WaitingPrompt(120, 40)
		options := 2 + len(r.s.agents.Preview.Prompt.Options)
		for height := len(full); height > 0; height-- {
			shown := r.s.WaitingPrompt(120, height)
			has := strings.Contains(strings.Join(shown, "\n"), strings.Join(subject, "\n")+"\n\n")
			if has != (height >= options+1+len(subject)) || len(shown) > height {
				t.Errorf("%s: height %d:\n%s", name, height, strings.Join(shown, "\n"))
			}
			if !has && (len(shown) != 1 || shown[0] != tooShortForSubject) {
				t.Errorf("%s: height %d does not say why: %q", name, height, shown)
			}
		}
	}
}

func TestAGrokCommandRowWithNoBarIsNeverFolded(t *testing.T) {
	r, screen := grokAnswerRig(t, grokCard)
	r.grokShows(t, strings.Replace(screen, "│ touch approval-test.txt", "│ make build test lint docs\n  ┃    && rm -rf src", 1))
	for height := 20; height > 0; height-- {
		r.key("A")
		shown := strings.Join(r.s.WaitingPrompt(98, height), "\n")
		if strings.Contains(shown, "make build") != strings.Contains(shown, "rm -rf src") {
			t.Errorf("height %d folds the command:\n%s", height, shown)
		}
		if strings.Contains(shown, "rm -rf src") {
			r.key("esc")
			continue
		}
		if cmd, _ := r.key("3"); cmd != nil || len(r.typed()) != 0 {
			t.Errorf("height %d: typed %q", height, r.typed())
		}
	}
}

func TestADigitIsRefusedWhileTheGrokCommandHasNoRoom(t *testing.T) {
	r, _ := grokAnswerRig(t, grokCard)
	r.key("A")
	r.s.WaitingPrompt(120, 6)
	if cmd, _ := r.key("3"); cmd != nil || len(r.typed()) != 0 || r.h.notice != tooShortForSubject {
		t.Fatalf("typed %q, notice %q", r.typed(), r.h.notice)
	}
	r.key("A")
	r.s.WaitingPrompt(120, 20)
	cmd, _ := r.key("3")
	r.run(t, cmd)
	if got := r.typed(); len(got) != 1 || got[0] != "send-keys -t %7 -l -- 3" {
		t.Errorf("typed %q", got)
	}
}

func TestTheShortPreviewKeepsTheGrokCommandLongest(t *testing.T) {
	r, _ := grokAnswerRig(t, grokCard)
	seen := false
	for height := 4; height <= 40; height++ {
		pane := r.s.agentsDetail(130, height)
		has := strings.Contains(pane, "touch approval-test.txt\nA permission rule asks before this action.\n← widen scope · e edit pattern\n\nOptions")
		if seen && !has || strings.Contains(pane, "A permission rule") && !has || !has && height > 8 && !strings.Contains(pane, "what it asks about is hidden") {
			t.Errorf("height %d:\n%s", height, pane)
		}
		seen = seen || has
	}
	if !seen {
		t.Error("the command is never shown")
	}
}

func TestAShortPreviewOfTheOtherProgramsIsAsItWas(t *testing.T) {
	d := ui.ClaudeDetail{Name: "ag", Project: "p", State: "needs you", Slim: true, AnswerOptions: 3,
		Answer: []string{"one", "two", "three", "", "Options (A answers):", "  1  Yes", "  2  No"}}
	for height, want := range map[int]string{11: "one", 10: "two", 9: "three", 8: "Options", 7: "Options"} {
		lines := strings.Split(ui.RenderClaudeDetail(d, 60, height), "\n")
		i := slices.IndexFunc(lines[1:], func(l string) bool { return l != "" })
		if !strings.HasPrefix(lines[i+1], want) {
			t.Errorf("height %d starts with %q, want %q", height, lines[i+1], want)
		}
	}
}
