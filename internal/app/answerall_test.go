package app

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
)

// Answering them all from the list (answerall.go, agentsview/answer_all.go):
// the offer after a numbered answer, its panel, its keys, the key-burst
// guard and the "next agent" setting.

// allChoiceScreen is Claude Code's plugin question (tmuxdesk testdata
// claude-plugin-choice.txt), wholly on screen; the fake tmux shows it in
// every pane, so both agents of the preview desk show the same question.
const allChoiceScreen = `⏺ Done.

────────────────────────────────────────────
 ☐ Plugins
│ Turn on the plugin notes@example-plugins?
│ It was installed while this session was open.
❯ 1. Not now
  2. Turn it on
────────────────
  3. Chat about this
Enter to select · ↑/↓ to navigate · Esc to cancel
`

// newAllEnv is the preview desk with both tmux agents waiting on the same
// question, the cursor on arbor-live-one, and "After an answer, go to the
// next agent that needs you" on.
func newAllEnv(t *testing.T) *previewEnv {
	t.Helper()
	e := newPreviewEnv(t)
	e.answerable(t)
	e.setScreen(allChoiceScreen)
	e.listing(
		interactive("i0000001", "x", e.a.Path, 500, "blocked", "waiting"),
		interactive("i0000002", "y", e.a.Path, 700, "blocked", "waiting"),
	)
	e.pollAndSettle(t)
	oneOnAt(e.m, 160, 40)
	e.m.keys.Settings.NextAfterAnswer = true
	e.pick(t, "arbor-live-one")
	return e
}

// answerOne is A and 1 on the cursor's agent, with every result delivered.
func (e *previewEnv) answerOne(t *testing.T) {
	t.Helper()
	e.key("A")
	e.m.View()
	_, cmd := e.m.Update(keyMsg("1"))
	e.m.View()
	drain(e.m, cmd)
	e.m.View()
}

// sentTo is the typing calls into one pane.
func (e *previewEnv) sentTo(t *testing.T, pane string) []string {
	t.Helper()
	var out []string
	for _, c := range e.sent(t) {
		if strings.Contains(c, "-t "+pane+" ") {
			out = append(out, c)
		}
	}
	return out
}

// The offer comes up in the panel after the answer; the cursor stays on the
// answered agent until it is settled, and n settles it: nothing more is
// typed, and only then does the setting move the cursor on.
func TestAnswerAllOfferComesBeforeTheNextAgent(t *testing.T) {
	e := newAllEnv(t)
	e.answerOne(t)
	if got := e.sentTo(t, "%400"); len(got) != 1 {
		t.Fatalf("the first answer: typed %q; notice %q", got, e.m.notice)
	}
	if !e.m.agents.AnswerAllOn() {
		t.Fatalf("no offer; notice %q", e.m.notice)
	}
	if want := "1 more agent shows this same question. Answer it 1 (Not now) too? y/n"; e.m.notice != want {
		t.Errorf("notice %q, want %q", e.m.notice, want)
	}
	s := screenOf(e.m)
	for _, want := range []string{"answer all", "y answers them all", "arbor-live-two"} {
		if !strings.Contains(s, want) {
			t.Errorf("the panel lacks %q:\n%s", want, s)
		}
	}
	if got := cursorName(t, e.m); got != "arbor-live-one" {
		t.Errorf("the cursor moved to %s before the offer was settled", got)
	}
	_, cmd := e.m.Update(keyMsg("n"))
	drain(e.m, cmd)
	if e.m.agents.AnswerAllOn() || len(e.sentTo(t, "%600")) != 0 {
		t.Errorf("n: offer %v, typed %q", e.m.agents.AnswerAllOn(), e.sentTo(t, "%600"))
	}
	if got := cursorName(t, e.m); got != "arbor-live-two" {
		t.Errorf("after the offer was settled the cursor is on %s; notice %q", got, e.m.notice)
	}
	if !strings.Contains(e.m.notice, "Not answered") {
		t.Errorf("notice %q", e.m.notice)
	}
}

// y sends the same digit to the other agent through the checked path.
func TestAnswerAllYAnswersTheOthers(t *testing.T) {
	e := newAllEnv(t)
	e.answerOne(t)
	if !e.m.agents.AnswerAllOn() {
		t.Fatalf("no offer; notice %q", e.m.notice)
	}
	t.Setenv("FAKE_TMUX_PANEINFO", "arbor-live-two\tclaude\t600\tclaude") // the checks now ask about arbor-live-two
	_, cmd := e.m.Update(keyMsg("y"))
	drain(e.m, cmd)
	if got := e.sentTo(t, "%600"); len(got) != 1 || !strings.HasSuffix(got[0], "-t %600 -l -- 1") {
		t.Errorf("typed into arbor-live-two: %q; notice %q", got, e.m.notice)
	}
	if e.m.notice != "Answered 1 of 1 (arbor-live-two): 1 Not now" { // the run's closing line alone, though the cursor moved on (NextAfterAnswer)
		t.Errorf("notice %q", e.m.notice)
	}
}

// A burst of keys can't confirm the offer: the read is refused whole, like
// any other y in a burst, and nothing is typed.
func TestAnswerAllBurstNeverConfirms(t *testing.T) {
	for _, burst := range []string{"yy", "jy", "y1"} {
		e := newAllEnv(t)
		e.answerOne(t)
		if !e.m.agents.AnswerAllOn() {
			t.Fatalf("no offer; notice %q", e.m.notice)
		}
		_, cmd := e.m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(burst)})
		drain(e.m, cmd)
		if got := e.sentTo(t, "%600"); len(got) != 0 {
			t.Errorf("burst %q typed %q", burst, got)
		}
		if !e.m.agents.AnswerAllOn() || !strings.Contains(e.m.notice, "arrived at once and none was taken") {
			t.Errorf("burst %q: offer %v, notice %q", burst, e.m.agents.AnswerAllOn(), e.m.notice)
		}
	}
}

// The offer never waits under something else: a panel that opens drops it,
// so a y meant for that panel can't answer the agents.
func TestAnswerAllDroppedWhenSomethingElseOpens(t *testing.T) {
	e := newAllEnv(t)
	e.answerOne(t)
	if !e.m.agents.AnswerAllOn() {
		t.Fatalf("no offer; notice %q", e.m.notice)
	}
	e.m.openOverlay(ovUsage)
	e.m.Update(tea.WindowSizeMsg{Width: 160, Height: 40})
	if e.m.agents.AnswerAllOn() || !strings.Contains(e.m.notice, "dropped") {
		t.Errorf("offer %v under a panel; notice %q", e.m.agents.AnswerAllOn(), e.m.notice)
	}
}

// After y, the "go to the next agent" move skips every agent the run
// answered, not only the one answered by hand: the poll may still list them
// as waiting.
func TestAnswerAllNextAgentSkipsEveryoneAnswered(t *testing.T) {
	s := newAgentScene(t, 6, 120, 30) // agent-02 and agent-05 need you
	m := s.m
	settingsOn(t, m, true)
	m.agents.SetCursorKey(keyOfName(t, m, "agent-02"))
	m.View()
	m.Update(agentsview.AnswerAllSettledMsg{Name: "agent-02", Also: []string{"agent-05"}})
	if got := cursorName(t, m); got != "agent-02" || !strings.Contains(m.notice, "Nothing else is waiting") {
		t.Errorf("after answering both the cursor is on %s; notice %q", got, m.notice)
	}
	// Without the run's answers the move goes on to agent-05, as before.
	m.agents.SetCursorKey(keyOfName(t, m, "agent-02"))
	m.View()
	m.Update(agentsview.AnswerAllSettledMsg{Name: "agent-02"})
	if got := cursorName(t, m); got != "agent-05" {
		t.Errorf("the cursor is on %s, want agent-05; notice %q", got, m.notice)
	}
}

// A single y typed the instant the offer comes up by itself is held (it was
// meant for the screen before); pressed again once the offer has been on
// screen a moment, it answers.
func TestAnswerAllYTheInstantItAppearsIsHeld(t *testing.T) {
	e := newAllEnv(t)
	now := time.Now()
	e.m.one.now = func() time.Time { return now } // no time passes between the draw and the key
	e.answerOne(t)
	if !e.m.agents.AnswerAllOn() {
		t.Fatalf("no offer; notice %q", e.m.notice)
	}
	_, cmd := e.m.Update(keyMsg("y"))
	drain(e.m, cmd)
	if got := e.sentTo(t, "%600"); len(got) != 0 || !e.m.agents.AnswerAllOn() || e.m.notice != oneHoldNotice {
		t.Fatalf("the instant y: typed %q, offer %v, notice %q", got, e.m.agents.AnswerAllOn(), e.m.notice)
	}
	now = now.Add(time.Second)
	t.Setenv("FAKE_TMUX_PANEINFO", "arbor-live-two\tclaude\t600\tclaude")
	_, cmd = e.m.Update(keyMsg("y"))
	drain(e.m, cmd)
	if got := e.sentTo(t, "%600"); len(got) != 1 {
		t.Errorf("y a moment later: typed %q; notice %q", got, e.m.notice)
	}
}

// In a window too short for the list, Shift+Down scrolls it and keeps the
// offer, y is refused until every line has been on screen, and then counts.
func TestAnswerAllScrollsTheListBeforeY(t *testing.T) {
	e := newAllEnv(t)
	e.m.Update(tea.WindowSizeMsg{Width: 160, Height: 13})
	e.m.View()
	e.answerOne(t)
	if !e.m.agents.AnswerAllOn() {
		t.Fatalf("no offer; notice %q", e.m.notice)
	}
	if s := screenOf(e.m); !strings.Contains(s, "below") || strings.Contains(s, "arbor-live-two (") {
		t.Fatalf("the short window shows the whole list:\n%s", s)
	}
	t.Setenv("FAKE_TMUX_PANEINFO", "arbor-live-two\tclaude\t600\tclaude")
	_, cmd := e.m.Update(keyMsg("y"))
	drain(e.m, cmd)
	if got := e.sentTo(t, "%600"); len(got) != 0 || !e.m.agents.AnswerAllOn() || !strings.Contains(e.m.notice, "Scroll to see all 1 agent first") {
		t.Fatalf("y before the list was seen: typed %q, offer %v, notice %q", got, e.m.agents.AnswerAllOn(), e.m.notice)
	}
	for i := 0; i < 10 && !strings.Contains(screenOf(e.m), "arbor-live-two ("); i++ {
		e.m.Update(tea.KeyMsg{Type: tea.KeyShiftDown})
		e.m.View()
		if !e.m.agents.AnswerAllOn() {
			t.Fatalf("Shift+Down dropped the offer; notice %q", e.m.notice)
		}
	}
	if s := screenOf(e.m); !strings.Contains(s, "arbor-live-two (") {
		t.Fatalf("scrolled to the end:\n%s", s)
	}
	_, cmd = e.m.Update(keyMsg("y"))
	drain(e.m, cmd)
	if got := e.sentTo(t, "%600"); len(got) != 1 {
		t.Errorf("y after the whole list was seen: typed %q; notice %q", got, e.m.notice)
	}
}
