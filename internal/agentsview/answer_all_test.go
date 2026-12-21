package agentsview

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Answering them all: after a numbered answer, the other agents that show
// the very same question are offered the same answer (answer_all.go).

// choiceScreen is Claude Code's plugin question (tmuxdesk testdata
// claude-plugin-choice.txt) wholly on screen under the agent's transcript;
// choiceOther asks about another plugin; choiceCut is the same dialog cut off
// at the top of the capture (no rule, no "☐ Plugins" line).
var (
	choiceDialog = " ☐ Plugins\n" +
		"│ Turn on the plugin notes@example-plugins?\n" +
		"│ It was installed while this session was open.\n" +
		"❯ 1. Not now\n" +
		"  2. Turn it on\n" +
		"────────────────\n" +
		"  3. Chat about this\n" +
		"Enter to select · ↑/↓ to navigate · Esc to cancel\n"
	choiceScreen = "⏺ Done.\n\n" + strings.Repeat("─", 60) + "\n" + choiceDialog
	choiceOther  = strings.Replace(choiceScreen, "notes@example-plugins", "mail@example-plugins", 1)
	choiceCut    = choiceDialog[strings.Index(choiceDialog, "│ It was"):]
)

// newAllRig is the answer rig with two more agents in the fake tmux (which
// answers every pane's session as "ag"): s1 in %7 under the cursor (project
// alpha), s2 in %8 (project beta) and s3 in %9 (alpha). screens are what %8
// and %9 show, by the fake's file name ("_8", "_9").
func newAllRig(t *testing.T, screens map[string][]string) *answerRig {
	t.Helper()
	r := newAnswerRig(t, choiceScreen)
	r.s.desk.ReadProcessTable = func(context.Context) (map[int]int, error) {
		return map[int]int{4242: 100, 4343: 100, 4444: 100, 100: 1}, nil
	}
	alpha := r.h.project
	beta, err := r.h.ws.AddProject(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	beta.Name = "beta"
	sess := func(id string, pid int) claudecode.Session {
		return claudecode.Session{ID: id, Name: id, Kind: claudecode.KindInteractive, PID: pid, State: claudecode.StateNeedsYou, Started: time.Now()}
	}
	place(r.s, map[string]workspace.Project{"s1": alpha, "s2": beta, "s3": alpha}, sess("s1", 4242), sess("s2", 4343), sess("s3", 4444))
	a := &r.s.agents
	a.TmuxNames = map[string]string{"s1": "ag", "s2": "ag", "s3": "ag"}
	a.TmuxPanes = map[string]string{"s1": "%7", "s2": "%8", "s3": "%9"}
	for pane, s := range screens {
		r.setScreens(t, pane, s...)
	}
	r.cursorOn(t, "s1")
	return r
}

// cursorOn puts the cursor on the row of the session with this id.
func (r *answerRig) cursorOn(t *testing.T, id string) {
	t.Helper()
	for i, row := range r.s.agentRowsWith(true) {
		if row.Session != nil && row.Session.ID == id {
			r.s.agents.Cursor, r.s.agents.CursorKey = i, row.Key
			return
		}
	}
	t.Fatalf("no row for %s", id)
}

// settle runs a command and gives the view what answering them all sends
// back (the look at the other screens, the run), as Bubble Tea would; the
// settled messages are returned. Polls and screen reads are not delivered.
func (r *answerRig) settle(t *testing.T, cmd tea.Cmd) []AnswerAllSettledMsg {
	t.Helper()
	var settled []AnswerAllSettledMsg
	queue := []tea.Cmd{cmd}
	for len(queue) > 0 {
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		switch msg := c().(type) {
		case tea.BatchMsg:
			queue = append(queue, msg...)
		case AnswerDoneMsg, AnswerAllScanMsg, AnswerAllDoneMsg:
			next, _ := r.s.Update(msg)
			queue = append(queue, next)
		case AnswerAllSettledMsg:
			settled = append(settled, msg)
		}
	}
	return settled
}

// answerFirst is A and digit on s1, with every result delivered.
func (r *answerRig) answerFirst(t *testing.T, digit string) []AnswerAllSettledMsg {
	t.Helper()
	r.seePrompt(choiceScreen)
	cmd, used := r.choose(digit)
	if !used || cmd == nil {
		t.Fatalf("A %s did not answer; notice %q", digit, r.h.notice)
	}
	return r.settle(t, cmd)
}

// typedInto is the typing calls into one pane.
func (r *answerRig) typedInto(pane string) []string {
	var out []string
	for _, c := range r.typed() {
		if strings.Contains(c, "-t "+pane+" ") {
			out = append(out, c)
		}
	}
	return out
}

// Only the agent that shows the very same question is offered; y sends the
// same digit to it through the checked path, and the notice and the log say
// so. The one with another command is never offered and never typed into.
func TestAnswerAllOffersOnlyTheSameQuestion(t *testing.T) {
	r := newAllRig(t, map[string][]string{"_8": {choiceScreen}, "_9": {choiceOther}})
	if settled := r.answerFirst(t, "1"); len(settled) != 0 {
		t.Fatalf("settled before the offer was answered: %v", settled)
	}
	if !r.s.AnswerAllOn() || !r.s.AnswerAllPending() {
		t.Fatalf("no offer; notice %q", r.h.notice)
	}
	if want := "1 more agent shows this same question. Answer it 1 (Not now) too? y/n"; r.h.notice != want {
		t.Errorf("notice %q, want %q", r.h.notice, want)
	}
	pane := strings.Join(r.s.AnswerAllLines(80, 30), "\n")
	for _, want := range []string{"s2 (beta)", "notes@example-plugins", "Answer: 1  Not now", "y answers them all"} {
		if !strings.Contains(pane, want) {
			t.Errorf("the pane lacks %q:\n%s", want, pane)
		}
	}
	if strings.Contains(pane, "(alpha)") {
		t.Errorf("the pane lists the agent with another question:\n%s", pane)
	}
	cmd, used := r.s.AnswerAllKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	if !used {
		t.Fatal("y was not taken")
	}
	settled := r.settle(t, cmd)
	if got := r.typedInto("%8"); len(got) != 1 || got[0] != "send-keys -t %8 -l -- 1" {
		t.Errorf("typed into %%8: %q", got)
	}
	if got := r.typedInto("%9"); len(got) != 0 {
		t.Errorf("typed into the agent with another question: %q", got)
	}
	if r.h.notice != "Answered 1 of 1 (s2): 1 Not now" {
		t.Errorf("notice %q", r.h.notice)
	}
	if len(r.h.logs) != 2 || r.h.logs[1] != "answered s2: 1 Not now (the same question as another agent)" {
		t.Errorf("log %q", r.h.logs)
	}
	if len(settled) != 1 || settled[0].Name != "ag" || len(settled[0].Also) != 1 || settled[0].Also[0] != "ag" || r.s.AnswerAllPending() {
		t.Errorf("settled %v, pending %v", settled, r.s.AnswerAllPending())
	}
	if name, ok := AnswerSent(settled[0]); !ok || name != "ag" {
		t.Errorf("AnswerSent(settled) = %q, %v", name, ok)
	}
}

// n, Esc or any other key drops the offer: nothing is typed and the notice
// says the others still wait.
func TestAnswerAllAnyOtherKeyDrops(t *testing.T) {
	for _, key := range []tea.KeyMsg{
		{Type: tea.KeyRunes, Runes: []rune("n")},
		{Type: tea.KeyEsc},
		{Type: tea.KeyRunes, Runes: []rune("j")},
		{Type: tea.KeyRunes, Runes: []rune("Y")},
		{Type: tea.KeyEnter},
	} {
		r := newAllRig(t, map[string][]string{"_8": {choiceScreen}, "_9": {choiceScreen}})
		r.answerFirst(t, "2")
		if !r.s.AnswerAllOn() || !strings.HasPrefix(r.h.notice, "2 more agents show this same question. Answer them all 2 (") {
			t.Fatalf("%s: no offer; notice %q", key, r.h.notice)
		}
		cmd, used := r.s.AnswerAllKey(key)
		settled := r.settle(t, cmd)
		if !used || r.s.AnswerAllOn() || len(settled) != 1 {
			t.Errorf("%s: used %v, still on %v, settled %v", key, used, r.s.AnswerAllOn(), settled)
		}
		if got := append(r.typedInto("%8"), r.typedInto("%9")...); len(got) != 0 {
			t.Errorf("%s typed %q", key, got)
		}
		if !strings.Contains(r.h.notice, "Not answered: 2 other agents still wait") {
			t.Errorf("%s: notice %q", key, r.h.notice)
		}
	}
}

// A pane whose screen changed between the offer and y is skipped and named:
// AnswerChoice reads it again and types nothing.
func TestAnswerAllSkipsAChangedScreen(t *testing.T) {
	r := newAllRig(t, map[string][]string{"_8": {choiceScreen}, "_9": {choiceScreen, idleClaudeScreen}})
	r.answerFirst(t, "1")
	r.s.AnswerAllLines(80, 40) // the pane drew the list
	cmd, _ := r.s.AnswerAllKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	r.settle(t, cmd)
	if got := r.typedInto("%8"); len(got) != 1 {
		t.Errorf("typed into %%8: %q", got)
	}
	if got := r.typedInto("%9"); len(got) != 0 {
		t.Errorf("typed into the changed screen: %q", got)
	}
	if want := "Answered 1 of 2 (s2): 1 Not now; skipped: s3 (its screen changed)"; r.h.notice != want {
		t.Errorf("notice %q, want %q", r.h.notice, want)
	}
}

// writeAutopilot saves an autopilot run that owns the agent in pane.
func writeAutopilot(t *testing.T, r *answerRig, pane string) {
	t.Helper()
	st := autopilot.State{Phase: autopilot.PhaseOn, Target: autopilot.Target{Name: "x", Session: "someone", Pane: pane}}
	data, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.h.ws.Home(), "autopilot.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// Never offered: an agent an autopilot run owns, and one in Arbor's own tmux
// session (a refusal of a single answer). Their screens are not even read.
func TestAnswerAllNeverForAgentsArborMayNotAnswer(t *testing.T) {
	r := newAllRig(t, map[string][]string{"_8": {choiceScreen}, "_9": {choiceScreen}})
	writeAutopilot(t, r, "%8")
	r.s.agents.TmuxNames["s3"] = "arbor" // Arbor's own session (OwnSession)
	settled := r.answerFirst(t, "1")
	if r.s.AnswerAllOn() || r.s.AnswerAllPending() || len(settled) != 0 {
		t.Errorf("offered %v, pending %v, settled %v; notice %q", r.s.AnswerAllOn(), r.s.AnswerAllPending(), settled, r.h.notice)
	}
	for _, c := range r.calls() {
		if strings.HasPrefix(c, "capture-pane") && (strings.Contains(c, "%8") || strings.Contains(c, "%9")) {
			t.Errorf("read a screen it may not answer: %s", c)
		}
	}
	if !strings.HasPrefix(r.h.notice, "Answered s1") {
		t.Errorf("notice %q", r.h.notice)
	}
}

// An autopilot run that takes an agent after the offer was made: y skips it
// and types nothing into it.
func TestAnswerAllSkipsAnAgentTheAutopilotTookMeanwhile(t *testing.T) {
	r := newAllRig(t, map[string][]string{"_8": {choiceScreen}, "_9": {choiceScreen}})
	r.answerFirst(t, "1")
	writeAutopilot(t, r, "%9")
	r.s.AnswerAllLines(80, 40)
	cmd, _ := r.s.AnswerAllKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	r.settle(t, cmd)
	if got := r.typedInto("%9"); len(got) != 0 {
		t.Errorf("typed into the autopilot's agent: %q", got)
	}
	if want := "Answered 1 of 2 (s2): 1 Not now; skipped: s3 (an autopilot run owns it)"; r.h.notice != want {
		t.Errorf("notice %q, want %q", r.h.notice, want)
	}
}

// With nobody else showing the question, nothing is offered and the answer
// settles at once (the "next agent" setting moves right away).
func TestAnswerAllNothingToOfferSettles(t *testing.T) {
	r := newAllRig(t, map[string][]string{"_8": {idleClaudeScreen}, "_9": {choiceOther}})
	settled := r.answerFirst(t, "1")
	if r.s.AnswerAllOn() || r.s.AnswerAllPending() || len(settled) != 1 || settled[0].Name != "ag" {
		t.Errorf("offered %v, pending %v, settled %v", r.s.AnswerAllOn(), r.s.AnswerAllPending(), settled)
	}
}

// The offer is not made while the owner has opened something else meanwhile
// (here the reply box).
func TestAnswerAllNotOfferedWhileTheReplyBoxIsOpen(t *testing.T) {
	r := newAllRig(t, map[string][]string{"_8": {choiceScreen}})
	r.seePrompt(choiceScreen)
	cmd, _ := r.choose("1")
	done := cmd()
	scan, _ := r.s.Update(done)
	r.s.agents.Answer.Reply.Open = true
	settled := r.settle(t, scan)
	if r.s.AnswerAllOn() || len(settled) != 1 {
		t.Errorf("offered %v under the reply box; settled %v", r.s.AnswerAllOn(), settled)
	}
}

// The same question means the same text and options, and only Claude
// Code's plain choice dialog, wholly on screen, counts.
func TestSameQuestion(t *testing.T) {
	a := tmuxdesk.ParsePrompt(choiceScreen)
	b := a
	b.PaneID = "%8" // another pane is fine
	if !sameQuestion(a, b) {
		t.Error("the same prompt in another pane is not the same question")
	}
	c := a
	c.Options = append([]tmuxdesk.Option(nil), a.Options...)
	c.Options[0].Label = "Not now, and more"
	d := a
	d.Kind = tmuxdesk.PromptCodexApproval
	cut := tmuxdesk.ParsePrompt(choiceCut)
	perm := tmuxdesk.ParsePrompt(permScreen)
	for name, p := range map[string]tmuxdesk.Prompt{"options": c, "kind": d, "text": tmuxdesk.ParsePrompt(choiceOther), "none": {}, "cut": cut} {
		if sameQuestion(a, p) {
			t.Errorf("a question with other %s counts as the same", name)
		}
	}
	if cut.Kind != tmuxdesk.PromptClaudeChoice || !sameQuestion(a, a) || sameQuestion(cut, cut) {
		t.Errorf("a cut-off question matches itself: %+v", cut)
	}
	if perm.Kind != tmuxdesk.PromptClaudePermission || sameQuestion(perm, perm) {
		t.Errorf("a permission prompt counts as the same question: %+v", perm)
	}
}

// Permission prompts are never offered, whatever the option: one y could
// approve a command, or write a "don't ask again" rule, in many repositories
// at once. The other screens are not even read.
func TestAnswerAllNeverForPermissionPrompts(t *testing.T) {
	for _, digit := range []string{"1", "2"} {
		r := newAllRig(t, map[string][]string{"_8": {permScreen}, "_9": {permScreen}})
		r.setScreens(t, "_7", permScreen)
		r.seePrompt(permScreen)
		cmd, used := r.choose(digit)
		if !used || cmd == nil {
			t.Fatalf("A %s did not answer; notice %q", digit, r.h.notice)
		}
		settled := r.settle(t, cmd)
		if r.s.AnswerAllOn() || r.s.AnswerAllPending() || len(settled) != 0 {
			t.Errorf("%s: offered %v, pending %v, settled %v; notice %q", digit, r.s.AnswerAllOn(), r.s.AnswerAllPending(), settled, r.h.notice)
		}
		if got := r.typedInto("%7"); len(got) != 1 {
			t.Errorf("%s: the single answer typed %q", digit, got)
		}
		r.noScreenRead(t, "%8", "%9")
	}
}

// noScreenRead fails when a screen of these panes was read.
func (r *answerRig) noScreenRead(t *testing.T, panes ...string) {
	t.Helper()
	for _, c := range r.calls() {
		for _, p := range panes {
			if strings.HasPrefix(c, "capture-pane") && strings.Contains(c, p+" ") || strings.HasPrefix(c, "capture-pane") && strings.HasSuffix(c, p) {
				t.Errorf("read a screen it may not answer: %s", c)
			}
		}
	}
}

// A question cut off at the top of a capture is never offered and never
// matched: its last lines can be the same while the part above the cut
// differs. Neither when the answered agent's question is cut, nor when the
// others' are.
func TestAnswerAllNeverACutOffQuestion(t *testing.T) {
	r := newAllRig(t, map[string][]string{"_8": {choiceCut}, "_9": {choiceCut}})
	if settled := r.answerFirst(t, "1"); r.s.AnswerAllOn() || len(settled) != 1 {
		t.Errorf("offered for cut-off questions: settled %v, notice %q", settled, r.h.notice)
	}
	r = newAllRig(t, map[string][]string{"_8": {choiceScreen}, "_9": {choiceScreen}})
	r.setScreens(t, "_7", choiceCut)
	r.seePrompt(choiceCut)
	cmd, _ := r.choose("1")
	if settled := r.settle(t, cmd); r.s.AnswerAllOn() || r.s.AnswerAllPending() || len(settled) != 0 {
		t.Errorf("offered after answering a cut-off question: settled %v, notice %q", settled, r.h.notice)
	}
	r.noScreenRead(t, "%8", "%9")
}

// Another machine's agent is never offered, and its pane id is never looked
// up on this computer.
func TestAnswerAllNeverForRemoteRows(t *testing.T) {
	r := newAllRig(t, map[string][]string{"_8": {idleClaudeScreen}, "_9": {idleClaudeScreen}, "_10": {choiceScreen}})
	withRemote(r.s, studioStatus(machines.Row{ID: "claude:a", Project: "web", Runtime: "claude", Pane: "%10", Name: "faraway", State: "needs you", Warn: true}))
	settled := r.answerFirst(t, "1")
	if r.s.AnswerAllOn() || len(settled) != 1 {
		t.Errorf("offered a remote agent: settled %v, notice %q", settled, r.h.notice)
	}
	r.noScreenRead(t, "%10")
	if got := r.typedInto("%10"); len(got) != 0 {
		t.Errorf("typed into %%10: %q", got)
	}
}

// The agent shown beside Arbor is never offered (the owner may be typing in
// it), and one shown there after the offer was made is skipped at y.
func TestAnswerAllNeverForTheAgentShownBeside(t *testing.T) {
	r := newAllRig(t, map[string][]string{"_8": {choiceScreen}, "_9": {choiceScreen}})
	fs := &fakeSidebar{origins: map[string]string{"%8": "x"}}
	r.s.sidebar = fs
	r.answerFirst(t, "1")
	if !r.s.AnswerAllOn() {
		t.Fatalf("no offer; notice %q", r.h.notice)
	}
	pane := strings.Join(r.s.AnswerAllLines(80, 40), "\n")
	if strings.Contains(pane, "s2 (") || !strings.Contains(pane, "s3 (") {
		t.Errorf("the list:\n%s", pane)
	}
	r.noScreenRead(t, "%8")
	fs.origins = map[string]string{"%9": "x"} // now s3 is shown beside Arbor
	cmd, _ := r.s.AnswerAllKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	r.settle(t, cmd)
	if got := append(r.typedInto("%8"), r.typedInto("%9")...); len(got) != 0 {
		t.Errorf("typed %q", got)
	}
	if want := "Answered 0 of 1; skipped: s3 (it is open beside Arbor)"; r.h.notice != want {
		t.Errorf("notice %q, want %q", r.h.notice, want)
	}
}

// A Codex pane that shows the very same dialog text is never offered and
// never typed into: the dialog is Claude Code's.
func TestAnswerAllNeverTypesIntoACodexPane(t *testing.T) {
	r := newAllRig(t, map[string][]string{"_8": {idleClaudeScreen}, "_9": {idleClaudeScreen}, "_10": {choiceScreen}})
	r.s.agents.CodexPanes = []CodexPane{{Name: "cx", State: CodexNeedsYou, PaneID: "%10", Path: r.h.project.Path}}
	settled := r.answerFirst(t, "1")
	if r.s.AnswerAllOn() || len(settled) != 1 {
		t.Errorf("offered a Codex pane: settled %v, notice %q", settled, r.h.notice)
	}
	if got := r.typedInto("%10"); len(got) != 0 {
		t.Errorf("typed into the Codex pane: %q", got)
	}
}

// A list taller than the pane: y is refused until every line has been on
// screen, Shift+Down scrolls it without dropping the offer, and then y counts.
// When everything fits, y counts at once (the other tests).
func TestAnswerAllWantsTheWholeListSeen(t *testing.T) {
	r := newAllRig(t, map[string][]string{"_8": {choiceScreen}, "_9": {choiceScreen}})
	r.answerFirst(t, "1")
	if !r.s.AnswerAllOn() {
		t.Fatalf("no offer; notice %q", r.h.notice)
	}
	short := strings.Join(r.s.AnswerAllLines(80, 9), "\n")
	if strings.Contains(short, "s3 (") || !strings.Contains(short, "below") {
		t.Fatalf("the short pane:\n%s", short)
	}
	y := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")}
	if cmd, used := r.s.AnswerAllKey(y); !used || cmd != nil || !r.s.AnswerAllOn() {
		t.Errorf("y while part of the list was never shown: used %v, cmd %v, offer %v", used, cmd != nil, r.s.AnswerAllOn())
	}
	if !strings.Contains(r.h.notice, "Scroll to see all 2 agents first") {
		t.Errorf("notice %q", r.h.notice)
	}
	if _, used := r.s.AnswerAllKey(tea.KeyMsg{Type: tea.KeyShiftDown}); used || !r.s.AnswerAllOn() {
		t.Errorf("Shift+Down was taken (used %v) or dropped the offer (%v)", used, r.s.AnswerAllOn())
	}
	for i := 0; i < 10; i++ {
		r.s.ScrollAnswerAll(3)
		if s := strings.Join(r.s.AnswerAllLines(80, 9), "\n"); strings.Contains(s, "above") {
			break
		}
	}
	if s := strings.Join(r.s.AnswerAllLines(80, 9), "\n"); !strings.Contains(s, "s3 (") {
		t.Fatalf("scrolled to the end:\n%s", s)
	}
	r.s.ScrollAnswerAll(-30) // back up: what was seen stays seen
	r.s.AnswerAllLines(80, 9)
	cmd, used := r.s.AnswerAllKey(y)
	if !used || cmd == nil {
		t.Fatalf("y after the whole list was shown: used %v; notice %q", used, r.h.notice)
	}
	r.settle(t, cmd)
	if got := append(r.typedInto("%8"), r.typedInto("%9")...); len(got) != 2 {
		t.Errorf("typed %q; notice %q", got, r.h.notice)
	}
}

// Only the digits that answer are named: a choice dialog's "Type something"
// (4 here) is not one of them.
func TestOptionDigits(t *testing.T) {
	question := "────────────────\n  ☐ Color\nWhich color?\n❯ 1. Red\n     You like red.\n  2. Blue\n  3. Green\n  4. Type something.\n────────────────\n  5. Chat about this\nEnter to select · ↑/↓ to navigate · Esc to cancel\n"
	for screen, want := range map[string]string{choiceScreen: "1-3", question: "1-3 or 5", permScreen: "1-3"} {
		p := tmuxdesk.ParsePrompt(screen)
		if got := optionDigits(p); got != want {
			t.Errorf("optionDigits = %q, want %q (options %+v)", got, want, p.Options)
		}
	}
	if got := optionDigits(tmuxdesk.Prompt{Options: []tmuxdesk.Option{{Number: 1}, {Number: 3}, {Number: 5}}}); got != "1, 3 or 5" {
		t.Errorf("optionDigits = %q", got)
	}
	r := newAnswerRig(t, question)
	r.seePrompt(question)
	r.s.beginAnswerMode()
	if r.h.notice != "Press 1-3 or 5 to answer, Esc to cancel" {
		t.Errorf("hint %q", r.h.notice)
	}
}
