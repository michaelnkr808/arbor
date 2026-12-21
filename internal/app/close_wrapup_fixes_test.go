package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// An earlier paste of Arbor's still in the agent's box (the stale-brief
// nudge, say): the checked path types nothing, and :close says it typed
// nothing, for /close in main's words and for the wrap-up alike. Only a
// wrap-up whose own paste stayed in the box is said to be left there.
func TestCloseIntoABoxHeldByAnEarlierPasteTypesNothing(t *testing.T) {
	for _, own := range []bool{true, false} {
		for _, c := range []struct {
			err  error
			left bool
		}{{errBoxHeld, false}, {errPasteLeft, !own}} {
			r := newCloseEnv(t)
			was := closeCommandFound
			closeCommandFound = func(string, string) bool { return own }
			r.send.fail = c.err
			selectAgent(t, r.m, "spec")
			colon(r.m, "close")
			closeStep(r.m, pressCmd(r.m, "y"))
			closeCommandFound = was
			notice := r.m.notice
			typedNothing := "Not closed: Arbor typed nothing into spec (" + common.CleanLine(c.err.Error(), 120) + "); try again when it is idle with an empty box"
			switch {
			case r.m.closing.phase != closeNone:
				t.Errorf("own %v, %v: phase %v", own, c.err == errBoxHeld, r.m.closing.phase)
			case c.left && !strings.HasPrefix(notice, "Not closed: Arbor's wrap-up was left in spec's input box without Enter"):
				t.Errorf("own %v: a wrap-up left in the box: %q", own, notice)
			case !c.left && notice != typedNothing:
				t.Errorf("own %v, held %v: notice %q, want %q", own, c.err == errBoxHeld, notice, typedNothing)
			}
			if log := closeLogText(r.m); !c.left && strings.Contains(log, "was left in its box") {
				t.Errorf("own %v: the log says it was left: %s", own, log)
			}
			if r.m.ws.ClosingAgent("spec", "", time.Now()) {
				t.Error("the claim was kept")
			}
		}
	}
}

// The checked path's look before typing gives errBoxHeld for a box that
// holds an earlier paste of Arbor's; it is still errPasteLeft for the nudge.
func TestTheSenderSaysTheBoxWasHeldBeforeTyping(t *testing.T) {
	text := "[Autopilot, typed by Arbor] keep going"
	d, _ := autopilotDesk(t, claudeEmpty, claudeEmpty, claudeTyped(text), claudeTyped(text))
	t.Setenv("FAKE_TMUX_FAIL_PASTE", "1")
	s := newAutopilotSender(d)
	if err := s.Send(context.Background(), autopilotTestTarget, text); !errors.Is(err, autopilot.ErrMaybeSent) || errors.Is(err, errBoxHeld) {
		t.Fatalf("the paste: %v", err)
	}
	err := s.Send(context.Background(), autopilotTestTarget, text)
	if !errors.Is(err, errBoxHeld) || !errors.Is(err, errPasteLeft) || err.Error() != errPasteLeft.Error() {
		t.Errorf("the next send: %v, want errBoxHeld (still errPasteLeft, in its words)", err)
	}
}

// A brief path so long that the lead's wrap-up passes one paste: refused at
// once, with nothing typed; an agent whose wrap-up fits is asked as usual.
func TestCloseRefusesAWrapUpTooLongForOnePaste(t *testing.T) {
	noCloseCommand(t)
	r := newCloseEnv(t)
	was := closeWrapUpMax
	closeWrapUpMax = utf8.RuneCountInString(closeWrapUp(false, ""))
	t.Cleanup(func() { closeWrapUpMax = was })
	if utf8.RuneCountInString(closeWrapUp(true, r.brief)) <= closeWrapUpMax {
		t.Fatal("the lead's wrap-up is not the longer one")
	}
	before := len(r.send.all())
	selectAgent(t, r.m, "boss")
	colon(r.m, "close")
	if r.m.closing.phase != closeNone || !strings.HasPrefix(r.m.notice, "Not closed: boss: Arbor's wrap-up for it would be longer than one paste may be") {
		t.Errorf("phase %v notice %q", r.m.closing.phase, r.m.notice)
	}
	if sent := r.send.all(); len(sent) != before {
		t.Errorf("typed %v", sent[before:])
	}
	if r.m.ws.ClosingAgent("boss", "", time.Now()) {
		t.Error("a claim was written")
	}
	selectAgent(t, r.m, "solo")
	colon(r.m, "close")
	if r.m.closing.phase != closeConfirm {
		t.Errorf("solo's wrap-up fits, but: %q", r.m.notice)
	}
	if n := utf8.RuneCountInString(closeWrapUp(true, strings.Repeat("x", 600))); n > tmuxdesk.MaxReplyRunes {
		t.Errorf("a 600-character brief path already passes the paste (%d)", n)
	}
}

// A close of the wrap-up cut short by a quit is told, asked about and
// picked up in the wrap-up's words, not /close's.
func TestACloseOfTheWrapUpCutByAQuitNamesTheWrapUp(t *testing.T) {
	noCloseCommand(t)
	r := newCloseEnv(t)
	selectAgent(t, r.m, "spec")
	colon(r.m, "close")
	closeStep(r.m, pressCmd(r.m, "y"))
	sent := r.send.all()
	if len(sent) == 0 || sent[len(sent)-1].text != closeWrapUp(false, "") {
		t.Fatalf("typed %v", sent)
	}
	r.set(t, "spec", "working")
	r.cutByQuit(t)
	cleaned, _ := tmuxdesk.CleanReply(closeWrapUp(false, ""))
	r.typedInto(t, "spec", cleaned)
	r.says(t, "spec", wrapUpSummary)

	note := r.startLook(t, "")
	if want := "The close of spec was cut short when Arbor quit: Arbor's wrap-up finished. :close spec picks it up"; !strings.Contains(note, want) {
		t.Fatalf("start notice %q, want %q", note, want)
	}
	colon(r.m, "close spec")
	if p := r.m.closePrompt(); r.m.closing.phase != closeConfirm || !strings.Contains(p, "Arbor's wrap-up finished before Arbor quit") || !strings.Contains(p, "without typing Arbor's wrap-up again") {
		t.Fatalf("phase %v prompt %q notice %q", r.m.closing.phase, p, r.m.notice)
	}
	closeStep(r.m, pressCmd(r.m, "y"))
	if n := len(r.send.all()); n != len(sent) || r.stops != 1 || len(r.starts) != 1 {
		t.Fatalf("sends %d (was %d) stops %d starts %v notice %q", n, len(sent), r.stops, r.starts, r.m.notice)
	}
}

// What a cut close typed decides the words of its refusals.
func TestTheCutCloseErrorsNameWhatItTyped(t *testing.T) {
	wrap := closeRitual{text: closeWrapUp(false, "")}
	for _, c := range []struct {
		err  error
		is   error
		want string
	}{
		{closeRanError{wrap}, errCloseRan, "Arbor's wrap-up from before Arbor quit has run there"},
		{errCloseRan, errCloseRan, "its /close from before Arbor quit has run there, so Arbor does not type it again (:close it again to pick that close up)"},
		{closeMaybeError{wrap}, errCloseMaybe, "Arbor's wrap-up may have been typed into it before"},
		{errCloseMaybe, errCloseMaybe, "/close may have been typed into it before, and its conversation does not show it, so Arbor types nothing: look at its pane, and type /close there yourself for :close to pick it up"},
	} {
		if !errors.Is(c.err, c.is) || !strings.HasPrefix(c.err.Error(), c.want) {
			t.Errorf("%q: is %v", c.err.Error(), errors.Is(c.err, c.is))
		}
	}
}

// The wrap-up reaches the agent as one line: what the checked path delivers
// is the message as built, with no line break, every step in order, and the
// three labels asked for in closeSummaryLabels' terms, in their order.
func TestTheDeliveredWrapUpIsOneLineNamingTheLabelsInOrder(t *testing.T) {
	for _, lead := range []bool{false, true} {
		text := closeWrapUp(lead, "/home/me/arbor/projects/p/brief.md")
		delivered, cut := tmuxdesk.CleanReply(text)
		if cut || delivered != text || strings.ContainsAny(delivered, "\r\n") {
			t.Fatalf("lead %v: delivered %q", lead, delivered)
		}
		at := 0
		for _, step := range []string{"1. ", "2. ", "3. ", "4. "} {
			i := strings.Index(delivered[at:], " "+step)
			if i < 0 {
				t.Fatalf("lead %v: step %q is missing or out of order: %s", lead, step, delivered)
			}
			at += i + 1
		}
		if len(closeWrapUpEnding) != 3 {
			t.Fatalf("%d labels, want three", len(closeWrapUpEnding))
		}
		for _, e := range closeWrapUpEnding {
			known := false
			for _, l := range closeSummaryLabels {
				known = known || l == strings.ToLower(e.label)
			}
			i := strings.Index(delivered[at:], `starts with "`+e.label+`"`)
			if !known || i < 0 {
				t.Fatalf("lead %v: label %q (known %v) missing or out of order: %s", lead, e.label, known, delivered)
			}
			at += i
		}
		if !strings.Contains(delivered, "exactly three lines and nothing else") || asksQuestion(delivered) {
			t.Errorf("lead %v: %s", lead, delivered)
		}
	}
}

// A project's close names what waits for the owner in each agent: /close in
// main's words, Arbor's wrap-up, or both when both wait.
func TestAProjectCloseNamesWhatWaitsForYou(t *testing.T) {
	waiting := func(name string, c closeRitual) *closeItem {
		return &closeItem{name: name, run: &closeState{phase: closeWaiting, ownerSince: time.Now(), ritual: c}}
	}
	own := closeRitual{text: CloseText, command: true}
	wrap := closeRitual{text: closeWrapUp(false, "")}
	for _, c := range []struct {
		items []*closeItem
		want  string
	}{
		{[]*closeItem{waiting("spec", own)}, "; spec waits for you (/close asks something; Arbor waits too)"},
		{[]*closeItem{waiting("spec", wrap)}, "; spec waits for you (Arbor's wrap-up asks something; Arbor waits too)"},
		{[]*closeItem{waiting("spec", wrap), waiting("solo", wrap)}, "; spec, solo wait for you (Arbor's wrap-up asks something; Arbor waits too)"},
		{[]*closeItem{waiting("spec", own), waiting("solo", wrap)}, "; spec, solo wait for you (/close or Arbor's wrap-up asks something; Arbor waits too)"},
	} {
		m := &Model{closeAll: &closeBatch{items: c.items}}
		if got := m.closeAllWaitsForYou(); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}
