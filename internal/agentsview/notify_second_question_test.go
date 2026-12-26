package agentsview

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
)

type askRig struct {
	t     *testing.T
	s     *State
	id    string
	began time.Time
	heard []common.AgentEvent
}

func newAskRig(t *testing.T, id string) *askRig {
	t.Helper()
	s, _, _, _ := newState(t)
	r := &askRig{t: t, s: s, id: id, began: time.Now().Add(-time.Hour)}
	s.onAgentEvents = append(s.onAgentEvents, func(events []common.AgentEvent) { r.heard = append(r.heard, events...) })
	return r
}

func (r *askRig) pane(screen, size string) CodexPane {
	k := programs.ByID(r.id)
	p := CodexPane{Name: "ag", PaneID: "%7", Runtime: k.Runtime, Created: r.began, Size: size}
	p.takeNote(k.Program, screenLook(k.Program)(screen))
	return p
}

func (r *askRig) take(p CodexPane) int {
	r.t.Helper()
	return r.poll(r.answer(p))
}

func (r *askRig) answer(p CodexPane) ClaudePollMsg {
	msg := ClaudePollMsg{At: time.Now(), Codex: CodexResult{Ok: true}, OpenCode: CodexResult{Ok: true}, Basic: CodexResult{Ok: true}}
	switch k := programs.ByID(r.id); {
	case k.IsCodex():
		msg.Codex.Panes = []CodexPane{p}
	case k.IsOpenCode():
		msg.OpenCode.Panes = []CodexPane{p}
	default:
		msg.Basic.Panes = []CodexPane{p}
	}
	return msg
}

func (r *askRig) poll(msg ClaudePollMsg) int {
	r.t.Helper()
	r.heard = nil
	r.s.handlePoll(msg)
	rings := 0
	for _, ev := range r.heard {
		if ev.Kind == common.EventNeedsYou {
			rings++
		}
	}
	return rings
}

func (r *askRig) rings(screens ...string) []int {
	r.t.Helper()
	r.take(r.pane(askWorking[r.id], "80x24"))
	var out []int
	last := ""
	for _, screen := range screens {
		switch screen {
		case askTmuxFailed:
			out = append(out, r.poll(ClaudePollMsg{At: time.Now()}))
		case askNotRead:
			p := r.pane(last, "80x24")
			p.Unread = true
			out = append(out, r.take(p))
		default:
			out, last = append(out, r.take(r.pane(screen, "80x24"))), screen
		}
	}
	return out
}

const (
	askTmuxFailed = "tmux could not be asked"
	askNotRead    = "the screen missed its turn"
)

func wantRings(t *testing.T, what string, got []int, want ...int) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: %v, want %v", what, got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("%s: rings by poll %v, want %v", what, got, want)
			return
		}
	}
}

func readAsk(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var askWorking = map[string]string{
	programs.IDCodex:       "• Working (3s • esc to interrupt)\n\n› Ask Codex to do anything\n",
	programs.IDOpenCode:    ocWorkingScreen,
	programs.IDGrok:        "",
	programs.IDAntigravity: "",
	programs.IDMuse:        "",
}

func codexAsk(command string) string {
	return "  Would you like to run the following command?\n\n  $ " + command + "\n\n› 1. Yes, proceed (y)\n  2. No (esc)\n\n  Press enter to confirm or esc to cancel\n"
}

func askScreen(t *testing.T, id string, rows ...string) string {
	t.Helper()
	indent := map[string]string{programs.IDCodex: "    ", programs.IDOpenCode: "┃  ", programs.IDAntigravity: "   ", programs.IDGrok: "  ┃  │ ", programs.IDMuse: "  "}[id]
	command := strings.Join(rows, "\n"+indent)
	switch id {
	case programs.IDCodex:
		return codexAsk(command)
	case programs.IDOpenCode:
		return strings.Replace(ocPermissionScreen, "go test ./...", command, 1)
	case programs.IDAntigravity:
		return strings.Replace(readAsk(t, "testdata/antigravity/04-perm-later.txt"), "   ls\n", "   "+command+"\n", 1)
	case programs.IDGrok:
		return strings.Replace(readAsk(t, "../tmuxdesk/testdata/grok/approval-command-captured-80x24.txt"), "  ┃  │ touch approval-test.txt", "  ┃  │ "+command, 1)
	case programs.IDMuse:
		return strings.Replace(readAsk(t, "../tmuxdesk/testdata/muse/trust-120.txt"), "/private/tmp/claude-501/s/904020542473/scratchpad/musehome/work2", command, 1)
	}
	t.Fatal(id)
	return ""
}

func asksOf(t *testing.T, id string) (first, wrapped, second string) {
	t.Helper()
	return askScreen(t, id, "go test ./internal/one ./internal/two"), askScreen(t, id, "go test ./internal/one", "./internal/two"), askScreen(t, id, "rm -r build")
}

var askPrograms = []string{programs.IDCodex, programs.IDOpenCode, programs.IDAntigravity, programs.IDGrok, programs.IDMuse}

func TestASecondQuestionRightBehindTheFirstAlertsAgain(t *testing.T) {
	for _, id := range askPrograms {
		first, wrapped, second := asksOf(t, id)
		for what, screen := range map[string]string{"first": first, "wrapped": wrapped, "second": second} {
			if p := newAskRig(t, id).pane(screen, ""); p.State != CodexNeedsYou || !p.Question.Read() {
				t.Fatalf("%s: the %s question is not read: %q %q\n%s", id, what, p.State, p.Question, screen)
			}
		}
		wantRings(t, id+", next to each other", newAskRig(t, id).rings(first, second, second), 1, 0, 1)
		wantRings(t, id+", each seen for a while", newAskRig(t, id).rings(first, first, second, second, second), 1, 0, 0, 1, 0)
		wantRings(t, id+", over a gap", newAskRig(t, id).rings(first, "", second, second), 1, 0, 0, 1)
		wantRings(t, id+", back to the first", newAskRig(t, id).rings(first, second, second, first, first), 1, 0, 1, 0, 1)
		third := askScreen(t, id, "git push")
		wantRings(t, id+", three in a row", newAskRig(t, id).rings(first, first, second, second, third, third), 1, 0, 0, 1, 0, 1)
		wantRings(t, id+", the second seen once", newAskRig(t, id).rings(first, second, first, first), 1, 0, 0, 0)
	}
}

func TestOneQuestionAlertsOnceHoweverItIsDrawn(t *testing.T) {
	for _, id := range askPrograms {
		first, wrapped, _ := asksOf(t, id)
		wantRings(t, id+", over many polls", newAskRig(t, id).rings(first, first, first, first, first), 1, 0, 0, 0, 0)
		wantRings(t, id+", at two widths", newAskRig(t, id).rings(first, wrapped, wrapped, first), 1, 0, 0, 0)
		wantRings(t, id+", across a gap", newAskRig(t, id).rings(first, "", first, "", "", "", wrapped), 1, 0, 0, 0, 0, 0, 0)
	}
}

func TestAQuestionThatIsNotReadWholeAlertsForNothingNew(t *testing.T) {
	for _, id := range askPrograms {
		first, _, second := asksOf(t, id)
		cut := strings.Replace(second, "rm -r build", "rm -r build…", 1)
		if p := newAskRig(t, id).pane(cut, ""); p.State != CodexNeedsYou || p.Question.Read() {
			t.Fatalf("%s: %q %q", id, p.State, p.Question)
		}
		wantRings(t, id+", the second is cut", newAskRig(t, id).rings(first, cut, cut), 1, 0, 0)
		wantRings(t, id+", the first is cut", newAskRig(t, id).rings(cut, first, first, second, second), 1, 0, 0, 0, 1)
		wantRings(t, id+", cut between two", newAskRig(t, id).rings(first, cut, second, second), 1, 0, 0, 1)
		wantRings(t, id+", the same one cut after a gap", newAskRig(t, id).rings(first, "", strings.Replace(first, "./internal/two", "./internal/two…", 1), first, first), 1, 0, 0, 0, 0)
	}
}

func TestAHalfDrawnQuestionIsNotANewOne(t *testing.T) {
	for _, id := range askPrograms {
		first, _, _ := asksOf(t, id)
		half := strings.Replace(first, "./internal/one ./internal/two", "./internal/one", 1)
		wantRings(t, id+", half a row once", newAskRig(t, id).rings(first, half, first, first), 1, 0, 0, 0)
		wantRings(t, id+", a longer command that stays", newAskRig(t, id).rings(half, first, first, first), 1, 0, 1, 0)
	}
	whole := readAsk(t, "../tmuxdesk/testdata/grok/approval-command-captured-80x24.txt")
	fewer := strings.Replace(whole, "  ┃  A permission rule asks before this action.\n", "", 1)
	if p := newAskRig(t, programs.IDGrok).pane(fewer, ""); !p.Question.Read() {
		t.Fatal("the shorter card is not read")
	}
	wantRings(t, "a missing row", newAskRig(t, programs.IDGrok).rings(whole, fewer, fewer, whole), 1, 0, 0, 0)
}

func TestTheCapturedGrokCardsAlertOncePerCommand(t *testing.T) {
	card := func(name string) string {
		return readAsk(t, "../tmuxdesk/testdata/grok/approval-"+name+".txt")
	}
	wantRings(t, "one command at every size", newAskRig(t, programs.IDGrok).rings(
		card("command-captured-80x24"), card("command-captured-100x30"), card("command-captured-130x42"), card("command-captured-45x24"), card("command-widened-captured-130x42"), card("command-captured-80x24")), 1, 0, 0, 0, 0, 0)
	wantRings(t, "typing a reason", newAskRig(t, programs.IDGrok).rings(card("command-composed-from-source"), card("feedback-typed-composed-from-source")), 1, 0)
	wantRings(t, "three cards", newAskRig(t, programs.IDGrok).rings(
		card("command-captured-130x42"), card("edit-captured-130x42"), card("edit-captured-130x42"), card("focus-scrollback-captured-130x42"), card("focus-scrollback-selected-captured-130x42"), card("focus-scrollback-captured-80x24")), 1, 0, 1, 0, 1, 0)
}

func TestANewQuestionAfterAResizeAlertsOnItsSecondRead(t *testing.T) {
	for _, id := range askPrograms {
		first, wrapped, second := asksOf(t, id)
		r := newAskRig(t, id)
		r.rings(first)
		got := []int{r.take(r.pane(wrapped, "40x24")), r.take(r.pane("", "40x24")), r.take(r.pane(second, "40x24")), r.take(r.pane(second, "40x24")), r.take(r.pane(second, "40x24"))}
		wantRings(t, id+", after a resize", got, 0, 0, 0, 1, 0)
	}
}

func TestAnOpenCodeAnswerOnItsWayIsNotANewQuestion(t *testing.T) {
	rejectLater := strings.Replace(ocRejectScreen, "use go vet instead", "use go vet instead, please", 1)
	next := strings.Replace(ocPermissionScreen, "go test ./...", "rm -r build", 1)
	wantRings(t, "rejecting", newAskRig(t, programs.IDOpenCode).rings(ocPermissionScreen, ocRejectScreen, rejectLater, ocPermissionScreen, next, next), 1, 0, 0, 0, 0, 1)
	typed := strings.Replace(ocFormScreen, "Which database", "Whichever database", 1)
	wantRings(t, "a form", newAskRig(t, programs.IDOpenCode).rings(ocPermissionScreen, ocFormScreen, typed, next, next), 1, 0, 1, 0, 1)
}

func TestTheSameCommandAskedAgainAfterWorkAlertsAgain(t *testing.T) {
	ask := codexAsk("go test ./...")
	wantRings(t, "codex", newAskRig(t, programs.IDCodex).rings(ask, askWorking[programs.IDCodex], ask), 1, 0, 1)
	wantRings(t, "opencode", newAskRig(t, programs.IDOpenCode).rings(ocPermissionScreen, ocWorkingScreen, ocPermissionScreen), 1, 0, 1)
}

func TestALaterQuestionIsComparedWithTheLongestVersionSeen(t *testing.T) {
	for _, id := range askPrograms {
		a, ab, ac := askScreen(t, id, "cd web"), askScreen(t, id, "cd web", "npm run build"), askScreen(t, id, "cd web", "rm -r dist")
		wantRings(t, id+", A AB AC", newAskRig(t, id).rings(a, ab, ab, ac, ac, ac), 1, 0, 0, 0, 1, 0)
		wantRings(t, id+", AB AC", newAskRig(t, id).rings(ab, ac, ac), 1, 0, 1)
		wantRings(t, id+", AB A AB AC", newAskRig(t, id).rings(ab, a, a, ab, ab, ac, ac), 1, 0, 0, 0, 0, 0, 1)
	}
}

func TestOneBadReadNeverAlerts(t *testing.T) {
	for _, id := range askPrograms {
		whole, half := askScreen(t, id, "go test ./one ./two"), askScreen(t, id, "go test ./one")
		wantRings(t, id+", half drawn, then tmux fails", newAskRig(t, id).rings(whole, half, askTmuxFailed, whole, whole), 1, 0, 0, 0, 0)
		wantRings(t, id+", half drawn, then not read", newAskRig(t, id).rings(whole, half, askNotRead, whole, whole), 1, 0, 0, 0, 0)
		first, second := askScreen(t, id, "cd web", "npm run build"), askScreen(t, id, "cd api", "rm -r dist")
		mixed, both := askScreen(t, id, "cd api", "npm run build"), askScreen(t, id, "cd web", "npm run build", "cd api", "rm -r dist")
		for what, frame := range map[string]string{"mixed": mixed, "both": both} {
			wantRings(t, id+", "+what+", then the second", newAskRig(t, id).rings(first, frame, second, second, second), 1, 0, 0, 1, 0)
			wantRings(t, id+", "+what+", then the first", newAskRig(t, id).rings(first, frame, first, first), 1, 0, 0, 0)
		}
	}
}

func TestAPollThatDidNotReadThePaneNeitherConfirmsNorClears(t *testing.T) {
	for _, id := range askPrograms {
		short, long := askScreen(t, id, "go test ./one"), askScreen(t, id, "go test ./one ./two")
		for what, missed := range map[string]string{"not read": askNotRead, "tmux failed": askTmuxFailed} {
			wantRings(t, id+", longer, "+what, newAskRig(t, id).rings(short, missed, long, missed, missed, long, missed, long), 1, 0, 0, 0, 0, 1, 0, 0)
			wantRings(t, id+", shorter, "+what, newAskRig(t, id).rings(long, missed, short, missed, short, missed, short), 1, 0, 0, 0, 1, 0, 0)
		}
	}
}
