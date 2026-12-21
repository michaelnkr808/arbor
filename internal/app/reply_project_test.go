package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const (
	projIdle    = "\n────────────────────────────────\n❯ \n────────────────────────────────\n  ? for shortcuts\n"
	projWorking = "✻ Thinking… (3s · esc to interrupt)\n\n────────────────────────────────\n❯ \n────────────────────────────────\n  ? for shortcuts\n"
	projInfoOne = "arbor-live-one\tclaude\t400\tclaude"
	projInfoTwo = "arbor-live-two\tclaude\t600\tclaude"
)

func projShown(lines ...string) string {
	return "\n────────────────────────────────\n❯ " + strings.Join(lines, "\n  ") + "\n────────────────────────────────\n  ? for shortcuts\n"
}

func projScreens(t *testing.T, panes map[string][]string) {
	t.Helper()
	dir := t.TempDir()
	for pane, screens := range panes {
		for i, s := range screens {
			if err := os.WriteFile(filepath.Join(dir, "_"+pane+"."+strconv.Itoa(i+1)), []byte(s), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Setenv("FAKE_TMUX_CAPDIR", dir)
}

func newProjectReplyEnv(t *testing.T) *previewEnv {
	t.Helper()
	e := newPreviewEnv(t)
	e.answerable(t)
	e.setScreen(projIdle)
	oneOnAt(e.m, 160, 40)
	e.pick(t, "arbor-live-one")
	for i := 0; i < 5; i++ {
		if row, ok := e.m.agents.CursorRow(); ok && row.Head {
			break
		}
		e.key("k")
	}
	if row, ok := e.m.agents.CursorRow(); !ok || !row.Head || row.Name != "proj-005" {
		t.Fatalf("the cursor is not on the heading of proj-005: %+v; rows %q", row.Name, rowNames(e.m))
	}
	e.m.View()
	return e
}

func (e *previewEnv) typeBox(t *testing.T, text string) {
	t.Helper()
	for i, line := range strings.Split(text, "\n") {
		if i > 0 {
			e.m.Update(tea.KeyMsg{Type: tea.KeyCtrlJ})
		}
		for _, r := range line {
			e.m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		}
	}
	e.m.View()
}

func (e *previewEnv) askProject(t *testing.T, text string) {
	t.Helper()
	e.key("r")
	if s := screenOf(e.m); !strings.Contains(s, "Message to 2 agents of proj-005 (Enter asks first, Esc cancels):") {
		t.Fatalf("r on the heading opened no box for the project; notice %q\n%s", e.m.notice, s)
	}
	e.typeBox(t, text)
	_, cmd := e.m.Update(keyMsg("enter"))
	if got := e.sent(t); len(got) != 0 {
		t.Fatalf("Enter typed into an agent before the question: %q", got)
	}
	feed(e.m, cmd)
	e.m.View()
}

func (e *previewEnv) bottom() string {
	lines := strings.Split(screenOf(e.m), "\n")
	return strings.TrimSpace(ansi.Strip(strings.Join(lines[len(lines)-2:], " ")))
}

func (e *previewEnv) runSends(t *testing.T, cmd tea.Cmd, infos ...string) {
	t.Helper()
	at := 0
	if len(infos) > 0 {
		t.Setenv("FAKE_TMUX_PANEINFO", infos[0])
	}
	for n := 0; n < 20 && cmd != nil; n++ {
		var next []tea.Cmd
		for _, msg := range messages(cmd) {
			if _, tick := msg.(agentsview.ClaudeTickMsg); tick {
				continue
			}
			if fmt.Sprintf("%T", msg) == "agentsview.ProjectReplyStepMsg" {
				at++
				if at < len(infos) {
					t.Setenv("FAKE_TMUX_PANEINFO", infos[at])
				}
			}
			_, c := e.m.Update(msg)
			e.m.View()
			next = append(next, c)
		}
		cmd = tea.Batch(next...)
	}
}

func TestReplyToAProjectSendsToEachAgentOneAfterAnother(t *testing.T) {
	e := newProjectReplyEnv(t)
	projScreens(t, map[string][]string{
		"400": {projIdle, projIdle, projIdle, projShown("first line", "second line")},
		"600": {projIdle, projIdle, projIdle, projShown("first line", "second line")},
	})
	e.askProject(t, "first line\nsecond line")
	want := "Send to 2 of 4 agents of proj-005: arbor-live-one, arbor-live-two? Left out:"
	if b := e.bottom(); !strings.Contains(b, want) || !strings.HasSuffix(b, "y/n") {
		t.Fatalf("the question on the bottom line: %q, want %q ... y/n", b, want)
	}
	_, cmd := e.m.Update(keyMsg("y"))
	if len(e.sent(t)) != 0 {
		t.Fatalf("y typed before its command ran: %q", e.sent(t))
	}
	e.runSends(t, cmd, projInfoOne, projInfoOne, projInfoTwo, projInfoTwo)
	var all []string
	for _, c := range e.tmuxCalls(t) {
		if c[0] == "send-keys" || c[0] == "paste-buffer" {
			all = append(all, strings.Join(c, " "))
		}
	}
	lastOne, firstTwo := -1, len(all)
	for i, l := range all {
		if strings.Contains(l, "-t %400") {
			lastOne = i
		}
		if strings.Contains(l, "-t %600") && i < firstTwo {
			firstTwo = i
		}
	}
	if lastOne < 0 || lastOne > firstTwo {
		t.Fatalf("the sends were not one after another:\n%s", strings.Join(all, "\n"))
	}
	for _, pane := range []string{"%400", "%600"} {
		got := strings.Join(e.sentTo(t, pane), "\n")
		if !strings.Contains(got, "first line\x1esecond line") || !strings.Contains(got, "send-keys -t "+pane+" Enter") {
			t.Errorf("%s did not get the two lines and Enter:\n%s", pane, got)
		}
	}
	if want := "Sent to 2 of 4 agents of proj-005 (arbor-live-one, arbor-live-two); not sent: arbor-bg ("; !strings.HasPrefix(e.m.notice, want) {
		t.Errorf("closing line %q, want it to start %q", e.m.notice, want)
	}
}

func TestReplyToAProjectNSendsNothingAndKeepsTheText(t *testing.T) {
	e := newProjectReplyEnv(t)
	projScreens(t, map[string][]string{"400": {projIdle}, "600": {projIdle}})
	e.askProject(t, "keep me")
	if b := e.bottom(); !strings.HasSuffix(b, "y/n") {
		t.Fatalf("no question: %q", b)
	}
	e.key("n")
	if got := e.sent(t); len(got) != 0 {
		t.Errorf("n typed %q", got)
	}
	if want := "Nothing sent; r on proj-005 brings your message back"; e.m.notice != want {
		t.Errorf("notice %q, want %q", e.m.notice, want)
	}
	e.m.View()
	e.key("r")
	if s := screenOf(e.m); !strings.Contains(s, "keep me") {
		t.Errorf("r on the heading again did not bring the text back:\n%s", s)
	}
}

func TestReplyToAProjectLeavesOutAnAgentThatAsks(t *testing.T) {
	e := newProjectReplyEnv(t)
	projScreens(t, map[string][]string{
		"400": {projIdle, projIdle, projIdle, projShown("hello all")},
		"600": {treePermScreen},
	})
	e.askProject(t, "hello all")
	if b := e.bottom(); !strings.Contains(b, "Send to 1 of 4 agents of proj-005: arbor-live-one?") || !strings.Contains(b, "arbor-live-two (asking a question)") {
		t.Fatalf("the question does not leave out the asking agent: %q", b)
	}
	_, cmd := e.m.Update(keyMsg("y"))
	e.runSends(t, cmd, projInfoOne)
	if got := e.sentTo(t, "%600"); len(got) != 0 {
		t.Errorf("the asking agent was typed into: %q", got)
	}
	if got := strings.Join(e.sentTo(t, "%400"), "\n"); !strings.Contains(got, "hello all") {
		t.Errorf("arbor-live-one did not get it: %q", got)
	}
	if !strings.HasPrefix(e.m.notice, "Sent to 1 of 4 agents of proj-005 (arbor-live-one)") || !strings.Contains(e.m.notice, "arbor-live-two (asking a question)") {
		t.Errorf("closing line %q", e.m.notice)
	}
}

func TestReplyToAProjectSkipsAnAgentThatChangedBeforeItsSend(t *testing.T) {
	e := newProjectReplyEnv(t)
	projScreens(t, map[string][]string{
		"400": {projIdle, projIdle, projIdle, projShown("hi")},
		"600": {projIdle, projIdle, projIdle, projShown("hi")},
	})
	e.askProject(t, "hi")
	if b := e.bottom(); !strings.Contains(b, "Send to 2 of 4") {
		t.Fatalf("no question for both: %q", b)
	}
	e.listing(
		interactive("i0000001", "x", e.a.Path, 500, "working", "busy"),
		interactive("i0000003", "plain-terminal", e.a.Path, 900, "working", "busy"),
		working("bg000001", "arbor-bg", e.a.Path),
	)
	e.pollAndSettle(t)
	e.m.View()
	_, cmd := e.m.Update(keyMsg("y"))
	e.runSends(t, cmd, projInfoOne)
	if got := e.sentTo(t, "%600"); len(got) != 0 {
		t.Errorf("the agent that went was typed into: %q", got)
	}
	if !strings.HasPrefix(e.m.notice, "Sent to 1 of 4 agents of proj-005 (arbor-live-one)") || !strings.Contains(e.m.notice, "arbor-live-two (it is gone)") {
		t.Errorf("closing line %q", e.m.notice)
	}
}

func TestReplyToAProjectQuestionTakesNoBurstOrPaste(t *testing.T) {
	e := newProjectReplyEnv(t)
	projScreens(t, map[string][]string{"400": {projIdle}, "600": {projIdle}})
	e.askProject(t, "careful")
	t.Setenv("FAKE_TMUX_PANEINFO", projInfoOne)
	for _, k := range []tea.KeyMsg{
		{Type: tea.KeyRunes, Runes: []rune("yy")},
		{Type: tea.KeyRunes, Runes: []rune("y"), Paste: true},
		{Type: tea.KeyRunes, Runes: []rune("jy")},
	} {
		_, cmd := e.m.Update(k)
		e.runSends(t, cmd)
		e.m.View()
		if got := e.sent(t); len(got) != 0 {
			t.Fatalf("%q typed %q", string(k.Runes), got)
		}
		if b := e.bottom(); !strings.Contains(b, "Send to 2 of 4 agents of proj-005") {
			t.Fatalf("after %q the question is gone: %q (notice %q)", string(k.Runes), b, e.m.notice)
		}
	}
	e.key("j")
	if b := e.bottom(); !strings.Contains(b, "Send to 2 of 4 agents of proj-005") {
		t.Errorf("j answered the question: %q", b)
	}
}

func TestReplyToAProjectWithNobodyToTakeItOpensNothing(t *testing.T) {
	e := newProjectReplyEnv(t)
	e.listing(
		interactive("i0000003", "plain-terminal", e.a.Path, 900, "working", "busy"),
		working("bg000001", "arbor-bg", e.a.Path),
	)
	e.pollAndSettle(t)
	e.m.View()
	if row, ok := e.m.agents.CursorRow(); !ok || !row.Head {
		t.Fatalf("the cursor left the heading: %+v", row.Name)
	}
	e.key("r")
	if want := "No agent of proj-005 can take a message now, so r opened nothing"; !strings.HasPrefix(e.m.notice, want) {
		t.Errorf("notice %q, want it to start %q", e.m.notice, want)
	}
	if s := screenOf(e.m); strings.Contains(s, "Message to") || e.m.onePanelKind() == panelReply {
		t.Errorf("a box opened:\n%s", s)
	}
}

func TestReplyToAProjectHeldByAnotherWindowRefusesY(t *testing.T) {
	e := newProjectReplyEnv(t)
	projScreens(t, map[string][]string{"400": {projIdle}, "600": {projIdle}})
	e.askProject(t, "wait")
	row, _ := e.m.agents.CursorRow()
	lock, err := workspace.Open(e.m.ws.Home()).LockProject(row.ProjectID, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	t.Setenv("FAKE_TMUX_PANEINFO", projInfoOne)
	_, cmd := e.m.Update(keyMsg("y"))
	e.runSends(t, cmd)
	if got := e.sent(t); len(got) != 0 {
		t.Errorf("y typed %q while another window holds the project", got)
	}
	if !strings.Contains(e.m.notice, "Another Arbor window is changing") {
		t.Errorf("notice %q", e.m.notice)
	}
}

func TestReplyToAProjectHoldsTheMessageForAWorkingAgent(t *testing.T) {
	e := newProjectReplyEnv(t)
	projScreens(t, map[string][]string{
		"400": {projIdle, projIdle, projIdle, projShown("later")},
		"600": {projWorking},
	})
	e.askProject(t, "later")
	if b := e.bottom(); !strings.Contains(b, "held until at rest)?") {
		t.Fatalf("the question does not say a message is held: %q", b)
	}
	if q := e.m.agents.ProjectAskQuestion(0); !strings.Contains(q, "(arbor-live-two working: held until at rest)") {
		t.Fatalf("the whole question does not say the working agent's message is held: %q", q)
	}
	_, cmd := e.m.Update(keyMsg("y"))
	e.runSends(t, cmd, projInfoOne)
	if got := e.sentTo(t, "%600"); len(got) != 0 {
		t.Errorf("the working agent was typed into: %q", got)
	}
	if !strings.Contains(e.m.notice, "held until at rest: arbor-live-two") {
		t.Errorf("closing line %q", e.m.notice)
	}
	for _, r := range e.m.agents.AgentRows() {
		if r.Name == "arbor-live-two" {
			if held, _ := e.m.agents.HeldOf(r); !held {
				t.Error("no held message for arbor-live-two")
			}
		}
	}
}

func TestReplyToAProjectCountsAndNamesEndedAgents(t *testing.T) {
	e := newProjectReplyEnv(t)
	row, _ := e.m.agents.CursorRow()
	started := e.m.agents.Inner().Started
	at := time.Now().Add(-time.Hour)
	started["quit-to-shell"] = agentsview.StartedAgent{At: at, ProjectID: row.ProjectID, Pane: "%801", PID: 801, Program: tmuxdesk.ProgramClaude, ShellOnly: true}
	started["pane-closed"] = agentsview.StartedAgent{At: at, ProjectID: row.ProjectID, Pane: "%802", PID: 802, Program: tmuxdesk.ProgramClaude, Ended: true, PaneGone: true}
	e.m.View()
	projScreens(t, map[string][]string{"400": {projIdle}, "600": {projIdle}})
	e.askProject(t, "hello")
	if b := e.bottom(); !strings.Contains(b, "(ended)") {
		t.Errorf("no ended reason on the bottom line: %q", b)
	}
	whole := e.m.agents.ProjectAskQuestion(0)
	if !strings.Contains(whole, "Send to 2 of 6 agents of proj-005") {
		t.Fatalf("the ended agents are not counted: %q", whole)
	}
	if !strings.Contains(whole, "quit-to-shell, pane-closed (ended)") && !strings.Contains(whole, "pane-closed, quit-to-shell (ended)") {
		t.Errorf("the ended agents are not named: %q", whole)
	}
}

func TestReplyToAProjectNamesAnAgentThatStartedAskingAndKeepsTheText(t *testing.T) {
	e := newProjectReplyEnv(t)
	projScreens(t, map[string][]string{
		"400": {projIdle, projIdle, projIdle, projShown("hello both")},
		"600": {projIdle, treePermScreen},
	})
	e.askProject(t, "hello both")
	if b := e.bottom(); !strings.Contains(b, "Send to 2 of 4") {
		t.Fatalf("no question for both: %q", b)
	}
	_, cmd := e.m.Update(keyMsg("y"))
	e.runSends(t, cmd, projInfoOne, projInfoOne, projInfoTwo, projInfoTwo)
	if got := e.sentTo(t, "%600"); len(got) != 0 {
		t.Fatalf("the agent that started asking was typed into: %q", got)
	}
	if !strings.Contains(e.m.notice, "arbor-live-two (it is asking a question now)") {
		t.Errorf("closing line %q does not give the plain reason", e.m.notice)
	}
	if strings.Contains(e.m.notice, "look again") {
		t.Errorf("closing line %q asks the user to look again", e.m.notice)
	}
	if !strings.HasSuffix(e.m.notice, "r on arbor-live-two brings your message back") {
		t.Errorf("closing line %q does not say the text is kept", e.m.notice)
	}
	projScreens(t, map[string][]string{"600": {projIdle}})
	t.Setenv("FAKE_TMUX_PANEINFO", projInfoTwo)
	e.pick(t, "arbor-live-two")
	e.key("r")
	if s := screenOf(e.m); !strings.Contains(s, "Reply to arbor-live-two") || !strings.Contains(s, "hello both") {
		t.Fatalf("r on arbor-live-two did not bring the message back (notice %q):\n%s", e.m.notice, s)
	}
	if got := e.sentTo(t, "%600"); len(got) != 0 {
		t.Errorf("the kept message was sent by itself: %q", got)
	}
}

func TestReplyToAProjectQuestionRefusesABurstAndAPastedY(t *testing.T) {
	e := newProjectReplyEnv(t)
	projScreens(t, map[string][]string{"400": {projIdle}, "600": {projIdle}})
	e.askProject(t, "careful")
	t.Setenv("FAKE_TMUX_PANEINFO", projInfoOne)
	m := e.m
	m.letterHold = true
	move := walkClock(m)
	move(time.Second)
	m.View()
	runReadsApart(m, [][]tea.KeyMsg{{keyMsg("y"), keyMsg("y")}}, move, 0)
	if got := e.sent(t); len(got) != 0 || !m.agents.ProjectAskOn() {
		t.Fatalf("a burst of y answered: asking %v, typed %q, notice %q", m.agents.ProjectAskOn(), got, m.notice)
	}
	if !strings.Contains(m.notice, "none was taken") {
		t.Errorf("the burst was refused without a word: notice %q", m.notice)
	}
	move(time.Second)
	m.View()
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y"), Paste: true})
	e.runSends(t, cmd)
	if got := e.sent(t); len(got) != 0 || !m.agents.ProjectAskOn() {
		t.Fatalf("a pasted y answered: asking %v, typed %q", m.agents.ProjectAskOn(), got)
	}
	if c, ok := m.agents.ProjectAskKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y"), Paste: true}); !ok || c != nil || !m.agents.ProjectAskOn() {
		t.Fatalf("the question itself took a pasted y: handled %v, asking %v", ok, m.agents.ProjectAskOn())
	}
	if !strings.Contains(m.notice, "A paste does not answer") {
		t.Errorf("notice %q", m.notice)
	}
}

func TestReplyToAProjectColonOverTheQuestionAnswersNothing(t *testing.T) {
	e := newProjectReplyEnv(t)
	projScreens(t, map[string][]string{"400": {projIdle}, "600": {projIdle}})
	e.askProject(t, "colon")
	t.Setenv("FAKE_TMUX_PANEINFO", projInfoOne)
	e.key(":")
	if !e.m.line.open() {
		t.Fatalf(": did not open the command line (notice %q)", e.m.notice)
	}
	e.key("y")
	e.key("esc")
	e.m.View()
	if e.m.line.open() {
		t.Fatal("Esc did not close the command line")
	}
	if got := e.sent(t); len(got) != 0 {
		t.Fatalf(": then y typed %q", got)
	}
	if !e.m.agents.ProjectAskOn() {
		t.Fatalf("the question is gone after the command line closed (notice %q)", e.m.notice)
	}
	if b := e.bottom(); !strings.Contains(b, "Send to 2 of 4 agents of proj-005") {
		t.Errorf("the question is not back on the bottom line: %q", b)
	}
}

func TestReplyToAProjectNamesAnAgentArborDidNotStart(t *testing.T) {
	e := newProjectReplyEnv(t)
	if _, ok := e.m.agents.Inner().Started["arbor-live-one"]; ok {
		t.Fatal("arbor-live-one has a start record: this test needs an agent started by hand")
	}
	projScreens(t, map[string][]string{"400": {projIdle}, "600": {projIdle}})
	e.askProject(t, "hand")
	if b := e.bottom(); !strings.Contains(b, ": arbor-live-one, arbor-live-two?") {
		t.Errorf("the agent started by hand is not named among those who get it: %q", b)
	}
}
