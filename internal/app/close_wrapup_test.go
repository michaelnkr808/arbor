package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// :close with no /close command of the owner's (close_message.go): Arbor
// types its own wrap-up message, as one message through the checked path,
// and the close goes on as with /close. With a /close command of the
// owner's, it types exactly "/close".

// noCloseCommand makes :close find no /close command for one test.
func noCloseCommand(t *testing.T) {
	t.Helper()
	was := closeCommandFound
	closeCommandFound = func(string, string) bool { return false }
	t.Cleanup(func() { closeCommandFound = was })
}

// wrapUpSummary is a last message in the shape the wrap-up asks for.
const wrapUpSummary = "Memory: added a dated entry to NOTES.md\nGit: abc1234 Wrap up the session\nOpen loops: none"

func TestCloseWithoutACloseCommandTypesArborsWrapUp(t *testing.T) {
	noCloseCommand(t)
	r := newCloseEnv(t)
	m := r.m
	selectAgent(t, m, "solo")
	colon(m, "close")
	if m.closing.phase != closeConfirm {
		t.Fatalf("no question without a /close command: %q", m.notice)
	}
	if b := bottomLine(m); !strings.Contains(b, "Close solo? It runs Arbor's wrap-up, then starts again as a new conversation. y/n") {
		t.Errorf("bottom line %q", b)
	}
	if notes := strings.Join(m.homeView().Notes, "\n"); strings.Contains(notes, "/close") {
		t.Errorf("Home's notes speak of /close: %q", notes)
	}
	before := len(r.send.all())
	closeStep(m, pressCmd(m, "y"))
	if m.closing.phase != closeWaiting {
		t.Fatalf("after y: phase %v, notice %q", m.closing.phase, m.notice)
	}
	sent := r.send.all()
	if len(sent) != before+1 {
		t.Fatalf("typed %d messages, want one: %v", len(sent)-before, sent[before:])
	}
	text := sent[before].text
	if text != closeWrapUp(false, "") || sent[before].pane != m.closing.target.Pane {
		t.Fatalf("typed %q into %s", text, sent[before].pane)
	}
	if !strings.HasPrefix(text, closeWrapUpOpening) || !strings.HasSuffix(text, `Its third line starts with "Open loops:" and says what is left, or says none.`) {
		t.Errorf("the wrap-up does not end with the three labelled lines:\n%s", text)
	}
	if !strings.HasPrefix(m.notice, "Typed Arbor's wrap-up into solo;") {
		t.Errorf("notice %q", m.notice)
	}

	r.set(t, "solo", "idle")
	m.notice = ""
	if b := bottomLine(m); r.stops != 0 || !strings.Contains(b, "Closing solo: waiting for Arbor's wrap-up to start") {
		t.Fatalf("stops %d, bottom line %q", r.stops, b)
	}
	r.set(t, "solo", "working")
	m.notice = ""
	if b := bottomLine(m); !strings.Contains(b, "Closing solo: waiting for Arbor's wrap-up to finish and solo to be idle again") {
		t.Errorf("bottom line %q", b)
	}
	r.says(t, "solo", wrapUpSummary)
	r.set(t, "solo", "idle")
	if r.stops != 1 || len(r.starts) != 1 || r.starts[0] != r.a.Path+" solo" {
		t.Fatalf("stops %d starts %v phase %v notice %q", r.stops, r.starts, m.closing.phase, m.notice)
	}
	if m.closing.phase != closeNone || m.notice != "Closed solo: it starts again as a new conversation" {
		t.Errorf("after: %v %q", m.closing.phase, m.notice)
	}
	if m.ws.ClosingAgent("solo", "", time.Now()) {
		t.Error("the claim outlived the close")
	}
}

func TestCloseWithACloseCommandTypesExactlySlashClose(t *testing.T) {
	was := closeCommandFound
	closeCommandFound = func(string, string) bool { return true }
	t.Cleanup(func() { closeCommandFound = was })
	r := newCloseEnv(t)
	selectAgent(t, r.m, "spec")
	colon(r.m, "close")
	if b := bottomLine(r.m); !strings.Contains(b, "Close spec? It runs /close, then starts again as a new conversation. y/n") {
		t.Errorf("bottom line %q", b)
	}
	before := len(r.send.all())
	closeStep(r.m, pressCmd(r.m, "y"))
	sent := r.send.all()
	if len(sent) != before+1 || sent[before].text != "/close" {
		t.Fatalf("typed %v, want exactly /close", sent[before:])
	}
	if !strings.HasPrefix(r.m.notice, "Typed /close into spec;") {
		t.Errorf("notice %q", r.m.notice)
	}
}

func TestCloseWrapUpOfALeadNamesItsBrief(t *testing.T) {
	noCloseCommand(t)
	r := newCloseEnv(t)
	selectAgent(t, r.m, "boss")
	colon(r.m, "close")
	before := len(r.send.all())
	closeStep(r.m, pressCmd(r.m, "y"))
	sent := r.send.all()
	if len(sent) != before+1 {
		t.Fatalf("typed %v (notice %q)", sent[before:], r.m.notice)
	}
	text := sent[before].text
	if r.brief == "" || !strings.Contains(text, "you are the project's lead, so update your brief ("+r.brief+")") {
		t.Errorf("the lead's wrap-up does not name its brief %q:\n%s", r.brief, text)
	}
	if strings.Contains(text, "notes file") {
		t.Errorf("the lead's wrap-up sends it to a notes file:\n%s", text)
	}
	if other := closeWrapUp(false, ""); !strings.Contains(other, "the project's notes file") || strings.Contains(other, "brief") {
		t.Errorf("another agent's wrap-up:\n%s", other)
	}
	if noPath := closeWrapUp(true, ""); !strings.Contains(noPath, "update your project's brief with") {
		t.Errorf("a lead with no brief path:\n%s", noPath)
	}
}

// The ending the wrap-up asks for is what closeSummary takes for the end of
// a close, and the wrap-up itself asks nothing.
func TestCloseWrapUpEndingIsWhatTheRecogniserAccepts(t *testing.T) {
	var reply []string
	for _, e := range closeWrapUpEnding {
		label := strings.ToLower(e.label)
		known := false
		for _, l := range closeSummaryLabels {
			known = known || l == label
		}
		if !known {
			t.Errorf("label %q is not one closeSummary knows", e.label)
		}
		reply = append(reply, e.label+" "+e.says)
	}
	if text := strings.Join(reply, "\n"); !closeSummary(text) || asksQuestion(text) {
		t.Errorf("the ending the wrap-up asks for is not taken for a summary:\n%s", text)
	}
	if !closeSummary(wrapUpSummary) || asksQuestion(wrapUpSummary) {
		t.Errorf("a filled-in ending is not taken: %q", wrapUpSummary)
	}
	for _, lead := range []bool{false, true} {
		text := closeWrapUp(lead, "/home/me/arbor/projects/p/brief.md")
		if asksQuestion(text) {
			t.Errorf("the wrap-up asks something:\n%s", text)
		}
		if !strings.HasSuffix(text, `starts with "Open loops:" and says what is left, or says none.`) {
			t.Errorf("the wrap-up does not end with the labelled lines:\n%s", text)
		}
	}
}

// The checked path (leadSend: tmuxdesk.Reply) pastes one line: the wrap-up
// fits whole, with a long brief path too, and starts with nothing an agent
// takes for a command.
func TestCloseWrapUpFitsOnePaste(t *testing.T) {
	text := closeWrapUp(true, "/Users/someone/Library/Application Support/arbor/projects/a-project-with-a-long-name-123456/brief.md")
	cleaned, cut := tmuxdesk.CleanReply(text)
	if cut || len([]rune(text)) > tmuxdesk.MaxReplyRunes {
		t.Fatalf("the wrap-up is cut by the paste (%d characters)", len([]rune(text)))
	}
	if why := tmuxdesk.ReplyPrefixProblem(cleaned); why != "" {
		t.Errorf("the wrap-up %s", why)
	}
	if strings.Contains(cleaned, "\n") || !strings.HasPrefix(cleaned, closeWrapUpOpening) || !strings.HasSuffix(cleaned, `and says what is left, or says none.`) {
		t.Errorf("pasted as %q", cleaned)
	}
}

// A conversation that holds the wrap-up (as Claude Code keeps a long paste)
// shows that the close typed it, as a /close line does: a close cut short by
// a quit is picked up.
func TestClosePickupFindsTheWrapUp(t *testing.T) {
	cleaned, _ := tmuxdesk.CleanReply(closeWrapUp(false, ""))
	for name, c := range map[string]struct {
		text string
		want bool
	}{
		"the long paste":  {"\n\n<pasted_content id=\"ab\">\n" + cleaned + "\n</pasted_content id=\"ab\">\n", true},
		"the paste as is": {cleaned, true},
		"another message": {"please wrap up the session", false},
	} {
		line, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": c.text}})
		if got := closeCommandLine(line); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// Never seen working on the wrap-up: the first wait keeps its meaning, and
// the notice does not ask whether /close is a command there.
func TestCloseWrapUpNeverSeenWorkingRestartsNothing(t *testing.T) {
	noCloseCommand(t)
	r := newCloseEnv(t)
	selectAgent(t, r.m, "spec")
	colon(r.m, "close")
	closeStep(r.m, pressCmd(r.m, "y"))
	r.set(t, "spec", "idle")
	r.clock.jump(closeSeenWait + time.Second)
	r.set(t, "spec", "idle")
	if r.stops != 0 || len(r.starts) != 0 || r.m.closing.phase != closeNone ||
		!strings.Contains(r.m.notice, "it was not seen working on Arbor's wrap-up in 2 minutes; nothing was restarted") {
		t.Errorf("stops %d starts %v phase %v notice %q", r.stops, r.starts, r.m.closing.phase, r.m.notice)
	}
}

// Only Claude Code and Codex have a close message for now.
func TestCloseRitualIsChosenPerProgram(t *testing.T) {
	for _, k := range programs.All() {
		for _, own := range []bool{false, true} {
			c, ok := closeRitualFor(k, own, false, "")
			switch {
			case k.IsCodex():
				if !ok || c.command || !c.codex || c.text != closeWrapUpCodex(false, "") {
					t.Errorf("%s: %+v", k.Name, c)
				}
			case k.IsAntigravity():
				if !ok || c.command || !c.codex || !c.agy || c.text != closeWrapUpCodex(false, "") {
					t.Errorf("%s: %+v", k.Name, c)
				}
			case k.IsOpenCode():
				if !ok || c.command || !c.codex || !c.oc || c.text != closeWrapUpCodex(false, "") {
					t.Errorf("%s: %+v", k.Name, c)
				}
			case k.IsGrok():
				if !ok || c.command || !c.codex || !c.gk || c.text != closeWrapUpCodex(false, "") {
					t.Errorf("%s: %+v", k.Name, c)
				}
			case k.IsMuse():
				if !ok || c.command || !c.codex || !c.muse || c.text != closeWrapUpCodex(false, "") {
					t.Errorf("%s: %+v", k.Name, c)
				}
			case !k.IsClaudeCode():
				if ok {
					t.Errorf("%s: a close message %q", k.Name, c.text)
				}
			case own:
				if !ok || !c.command || c.text != CloseText {
					t.Errorf("%s with its own /close: %+v", k.Name, c)
				}
			default:
				if !ok || c.command || c.text != closeWrapUp(false, "") {
					t.Errorf("%s without one: %+v", k.Name, c)
				}
			}
		}
	}
}
