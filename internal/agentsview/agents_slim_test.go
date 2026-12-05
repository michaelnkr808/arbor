package agentsview

import (
	"fmt"

	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// The slim preview: a header line, the agent's last message from its
// conversation file, and one hint line from the key table. The transcript and
// rollout files here are invented, in the documented shape.

const screenSentinel = "SCREEN-INPUT-BOX-SENTINEL"

// slimRig is the live rig (Claude agent s1 in tmux) with a Codex agent cx1 in
// the same folder, and a screen capture on file that must never be drawn.
type slimRig struct {
	*answerRig
	home, cwd string
}

func newSlimRig(t *testing.T) *slimRig {
	t.Helper()
	r, _ := liveRig(t)
	sr := &slimRig{answerRig: r, home: t.TempDir(), cwd: t.TempDir()}
	t.Setenv("CODEX_HOME", filepath.Join(sr.home, ".codex"))
	a := &r.s.agents
	a.Sessions[0].Cwd, a.Sessions[0].SessionID = sr.cwd, "sess-1"
	a.CodexPanes = []CodexPane{{Name: "cx1", State: CodexIdle, Path: sr.cwd, PaneID: "%11",
		ProjectID: r.h.project.ID, ProjectName: r.h.project.Name, Found: true}}
	a.Preview.Name, a.Preview.Pane, a.Preview.Text = "ag", "%7", screenSentinel+"\n❯ \n  ? for shortcuts"
	return sr
}

func (r *slimRig) claudeLine(ago time.Duration, id, text string) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":"%s","message":{"id":"%s","content":[{"type":"text","text":%q}]}}`+"\n", tsAgo(ago), id, text)
}

// readLast puts the files' last messages on the model the way a poll does.
func (r *slimRig) readLast(t *testing.T) {
	t.Helper()
	a := &r.s.agents
	targets := tokenTargets(r.home, codexHome(r.home), a.Sessions, a.TmuxNames, a.CodexPanes)
	_, a.Last = readFiles(&tokens.Cache{}, targets)
}

func (r *slimRig) writeClaude(t *testing.T, content string) {
	t.Helper()
	putFile(t, filepath.Join(claudeSessionDir(r.home, r.cwd), r.s.agents.Sessions[0].SessionID+".jsonl"), content)
}

func (r *slimRig) writeCodex(t *testing.T, lines ...string) {
	t.Helper()
	meta := fmt.Sprintf(`{"type":"session_meta","payload":{"id":"thr-1","cwd":%q,"originator":"codex-tui","source":"cli"}}`+"\n", r.cwd)
	putFile(t, filepath.Join(r.home, ".codex", "sessions", "2026", "11", "12", "rollout-2026-11-12T10-00-00-thr-1.jsonl"), meta+strings.Join(lines, "\n")+"\n")
}

func codexSays(text string) string {
	return fmt.Sprintf(`{"timestamp":"%s","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":%q}]}}`, tsAgo(time.Minute), text)
}

func (r *slimRig) pane(width, height int) string {
	return ansi.Strip(r.s.agentsDetail(width, height))
}

func noOldNoise(t *testing.T, pane string) {
	t.Helper()
	for _, stale := range []string{"Recent output", "Screen", screenSentinel, "? for shortcuts", "s stops", "d removes", "x kills", "v shows", "Project:", "State:", "Started:"} {
		if strings.Contains(pane, stale) {
			t.Errorf("the preview still holds %q:\n%s", stale, pane)
		}
	}
}

func TestSlimPreviewForAClaudeAgentIsHeaderLastMessageAndHint(t *testing.T) {
	r := newSlimRig(t)
	r.writeClaude(t, r.claudeLine(10*time.Minute, "m1", "an older message")+r.claudeLine(time.Minute, "m2", "I fixed the login bug and the tests pass."))
	r.readLast(t)
	r.s.agents.Since = map[string]stateStamp{"claude:s1": {Word: "needs", At: time.Now().Add(-5*time.Minute - 10*time.Second)}}

	pane := r.pane(100, 30)
	lines := strings.Split(pane, "\n")
	head := lines[0]
	for _, want := range []string{"ag", "alpha", "needs you", "for 5m"} {
		if !strings.Contains(head, want) {
			t.Errorf("header %q lacks %q", head, want)
		}
	}
	if !strings.Contains(pane, "I fixed the login bug and the tests pass.") || strings.Contains(pane, "an older message") {
		t.Errorf("the body is not the last message:\n%s", pane)
	}
	hint := ui.PreviewHint(ui.HintAgentsSession, r.s.LabelOf("claude:s1"))
	if !strings.Contains(hint, "shows it") || lastNonEmpty(lines) != hint {
		t.Errorf("hint %q is not the last line:\n%s", hint, pane)
	}
	noOldNoise(t, pane)
}

func TestSlimPreviewForACodexAgentReadsTheRolloutTail(t *testing.T) {
	r := newSlimRig(t)
	r.writeCodex(t, codexSays("first thing"), `{"type":"response_item","payload":{"type":"function_call","name":"shell"}}`, codexSays("Renamed the helper and ran go vet."))
	r.readLast(t)
	r.s.agents.CursorKey = "codex:cx1"

	pane := r.pane(100, 30)
	lines := strings.Split(pane, "\n")
	if !strings.Contains(lines[0], "cx1") || !strings.Contains(lines[0], "alpha") || !strings.Contains(lines[0], "idle") {
		t.Errorf("header = %q", lines[0])
	}
	if !strings.Contains(pane, "Renamed the helper and ran go vet.") || strings.Contains(pane, "first thing") {
		t.Errorf("body is not the last assistant message:\n%s", pane)
	}
	if want := ui.PreviewHint(ui.HintAgentsSession, r.s.LabelOf("codex:cx1")); lastNonEmpty(lines) != want {
		t.Errorf("last line %q, want the table hint %q", lastNonEmpty(lines), want)
	}
	noOldNoise(t, pane)
}

func TestSlimPreviewWithNoReadableMessageHasNoBodyAndNeverCopiesTheScreen(t *testing.T) {
	r := newSlimRig(t)
	// No transcript file at all, and a screen that is on hand: nothing is drawn from it.
	r.readLast(t)
	pane := r.pane(100, 30)
	noOldNoise(t, pane)
	var nonEmpty []string
	for _, l := range strings.Split(pane, "\n") {
		if strings.TrimSpace(l) != "" {
			nonEmpty = append(nonEmpty, l)
		}
	}
	// the header, the line saying how to reply, and the hint: no body between them
	if len(nonEmpty) != 3 || !strings.Contains(nonEmpty[2], "shows it") {
		t.Errorf("expected header, reply line and hint only:\n%s", pane)
	}

	// The same for Codex with a rollout that has no assistant message.
	r.writeCodex(t, `{"type":"response_item","payload":{"type":"function_call","name":"shell"}}`)
	r.readLast(t)
	r.s.agents.CursorKey = "codex:cx1"
	pane = r.pane(100, 30)
	noOldNoise(t, pane)
	if strings.Count(strings.TrimSpace(pane), "\n\n") > 2 {
		t.Errorf("a body was drawn:\n%s", pane)
	}
}

func TestSlimPreviewMessageIsWrappedAndCutToThePane(t *testing.T) {
	r := newSlimRig(t)
	r.writeClaude(t, r.claudeLine(time.Minute, "m1", strings.Repeat("word ", 400)))
	r.readLast(t)
	pane := r.pane(30, 9)
	lines := strings.Split(pane, "\n")
	if len(lines) > 9 {
		t.Errorf("%d lines in a 9 line pane:\n%s", len(lines), pane)
	}
	for _, l := range lines {
		if ansi.StringWidth(l) > 30 {
			t.Errorf("line %q is wider than the pane", l)
		}
	}
	if want := ui.PreviewHint(ui.HintAgentsSession, r.s.LabelOf("claude:s1")); lastNonEmpty(lines) != want {
		t.Errorf("the hint was cut off: last line %q\n%s", lastNonEmpty(lines), pane)
	}
	if !strings.Contains(pane, "…") {
		t.Errorf("a cut message should end with an ellipsis:\n%s", pane)
	}
}

func TestSlimPreviewHintComesFromTheKeyTable(t *testing.T) {
	r := newSlimRig(t)
	r.writeClaude(t, r.claudeLine(time.Minute, "m1", "done"))
	r.readLast(t)
	letter := r.s.LabelOf("claude:s1")
	if letter == "" {
		r.s.syncLabels()
		letter = r.s.LabelOf("claude:s1")
	}
	if !strings.Contains(r.pane(100, 20), letter+" shows it") {
		t.Fatalf("the hint is not the agent's letter and the table's verb:\n%s", r.pane(100, 20))
	}
	// Change the table and the pane follows: nothing in the preview is its own text.
	for i := range ui.KeyTable {
		if ui.KeyTable[i].Preview != "" {
			old := ui.KeyTable[i].Preview
			ui.KeyTable[i].Preview = "jumps in"
			defer func(i int) { ui.KeyTable[i].Preview = old }(i)
		}
	}
	if !strings.Contains(r.pane(100, 20), letter+" jumps in") {
		t.Errorf("the hint did not follow the key table:\n%s", r.pane(100, 20))
	}
	// An agent with no letter gets the Enter row's words.
	r.s.labels.byKey = map[string]string{}
	if got := ui.PreviewHint(ui.HintAgentsSession, ""); got != "↵ show it" {
		t.Errorf("fallback hint = %q", got)
	}
}

func lastNonEmpty(lines []string) string {
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.TrimSpace(lines[i]) != "" {
			return strings.TrimRight(lines[i], " ")
		}
	}
	return ""
}

func TestTrackStatesStartsTheClockOnAStateChangeOnly(t *testing.T) {
	r := newSlimRig(t)
	now := time.Now()
	a := &r.s.agents
	a.Now = func() time.Time { return now }
	r.s.trackStates()
	if got := r.s.stateAge("claude:s1"); got != "" {
		t.Fatalf("age right after first seen = %q", got)
	}
	now = now.Add(7 * time.Minute)
	r.s.trackStates() // same state: the clock keeps running
	if got := r.s.stateAge("claude:s1"); got != "7m" {
		t.Errorf("age = %q, want 7m", got)
	}
	a.Sessions[0].State = "working"
	r.s.trackStates() // a new state starts a new clock
	if got := r.s.stateAge("claude:s1"); got != "" {
		t.Errorf("age after a state change = %q", got)
	}
}

// ---- background and terminal Claude rows ----

// notInTmux turns the rig's Claude row s1 into a row Arbor did not put in
// tmux, of the given kind.
func (r *slimRig) notInTmux(kind claudecode.SessionKind) {
	a := &r.s.agents
	a.TmuxNames, a.TmuxPanes = nil, nil
	a.Sessions[0].Kind = kind
	a.CursorKey = "claude:s1"
}

func TestSlimPreviewForATerminalSessionReadsOnlyAndMarksNoTokens(t *testing.T) {
	r := newSlimRig(t)
	r.notInTmux(claudecode.KindInteractive)
	r.writeClaude(t, r.claudeLine(time.Minute, "m1", "Here is the plan for the refactor."))
	r.readLast(t)

	targets := tokenTargets(r.home, codexHome(r.home), r.s.agents.Sessions, r.s.agents.TmuxNames, nil)
	if len(targets) != 1 || !targets[0].TextOnly {
		t.Fatalf("targets = %+v, want one text-only target for the terminal", targets)
	}
	figs, _ := readFiles(&tokens.Cache{}, targets)
	if len(figs) != 0 {
		t.Errorf("a terminal session got a token figure: %v", figs)
	}

	pane := r.pane(100, 30)
	lines := strings.Split(pane, "\n")
	if !strings.Contains(lines[0], "terminal session") {
		t.Errorf("header = %q", lines[0])
	}
	if !strings.Contains(pane, "Here is the plan for the refactor.") {
		t.Errorf("last message missing:\n%s", pane)
	}
	if want := ui.PreviewHint(r.s.hintContext(), r.s.LabelOf("claude:s1")); want == "" || lastNonEmpty(lines) != want {
		t.Errorf("last line %q, want the table hint %q", lastNonEmpty(lines), want)
	}
	if strings.Contains(pane, "leaves it alone.") && strings.Contains(pane, "This is one of your own terminals") {
		t.Errorf("the old terminal sentence is still drawn:\n%s", pane)
	}
	noOldNoise(t, pane)
}

func TestWorkerRowsKeepTheirOwnDetail(t *testing.T) {
	s, _, alpha, _ := newState(t)
	withCrew(s, alpha, "L1", claudecode.StateIdle, worker("w1", "pick color", true, blockedReport("r1", "which color?")))
	openCrew(s, "claude:L1")
	s.agents.CursorKey = "worker:L1:w1"
	row, _ := s.CursorRow()
	if d := s.workerDetail(row); d.Slim {
		t.Error("a worker row became slim")
	}
	pane := ansi.Strip(s.agentsDetail(100, 30))
	for _, want := range []string{"pick color", "BLOCKED", "which color?"} {
		if !strings.Contains(pane, want) {
			t.Errorf("worker pane lacks %q:\n%s", want, pane)
		}
	}
}
