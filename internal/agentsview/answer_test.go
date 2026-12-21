package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const (
	permScreen = ` Bash command
 ls -la
╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌

 Do you want to proceed?
 ❯ 1. Yes
   2. Yes, and always allow access to /tmp/x from this project
   3. No
 Esc to cancel · Tab to amend
`
	idleClaudeScreen  = "\n────────────────────────────────\n❯ \n────────────────────────────────\n  ? for shortcuts\n"
	codexApprovalText = "  Would you like to run the following command?\n  Environment: local\n  $ touch a.txt\n› 1. Yes, proceed (y)\n  2. No, and tell Codex what to do differently (esc)\n  Press enter to confirm or esc to cancel\n"
	trustScreen       = " Quick safety check: Is this a project you created or one you trust?\n ❯ No, exit\n   Yes, I trust this folder\n Enter to confirm · Esc to cancel\n"
	shellScreen       = "~/code on main\n❯ ls\nfile.go\n❯ \n"
)

// typedClaude is the idle screen with text on the input line.
func typedClaude(text string) string {
	return "\n────────────────────────────────\n❯ " + text + "\n────────────────────────────────\n  ? for shortcuts\n"
}

// answerRig is a State with one Claude Code agent "ag" (pane %7, pid 4242) in
// a fake tmux, whose screens are files the test can change.
type answerRig struct {
	s   *State
	h   *fakeHost
	log string
	dir string
}

func newAnswerRig(t *testing.T, screen string) *answerRig {
	t.Helper()
	s, h, alpha, _ := newState(t)
	bin, err := filepath.Abs("../tmuxdesk/testdata/fake-tmux.sh")
	if err != nil {
		t.Fatal(err)
	}
	r := &answerRig{s: s, h: h, log: filepath.Join(t.TempDir(), "calls.log"), dir: t.TempDir()}
	t.Setenv("FAKE_TMUX_LOG", r.log)
	t.Setenv("FAKE_TMUX_CAPDIR", r.dir)
	t.Setenv("FAKE_TMUX_PANEINFO", "ag\tclaude\t100\tclaude")
	d := tmuxdesk.New()
	d.TmuxBin, d.EnterDelay, d.Timeout = bin, 0, 5*time.Second
	d.Getenv = func(string) string { return "" }
	d.ReadProcessTable = func(context.Context) (map[int]int, error) {
		return map[int]int{4242: 100, 4343: 100, 100: 1}, nil
	}
	s.EnableDesk(d)
	r.setScreens(t, "_7", screen)

	sess := claudecode.Session{ID: "s1", Name: "s1", Kind: claudecode.KindInteractive, PID: 4242, State: claudecode.StateNeedsYou, Started: time.Now()}
	place(s, map[string]workspace.Project{"s1": alpha}, sess)
	a := &s.agents
	a.Ctx = context.Background()
	a.TmuxNames = map[string]string{"s1": "ag"}
	a.TmuxPanes = map[string]string{"s1": "%7"}
	a.OwnSession = "arbor"
	r.selectFirst(t)
	return r
}

// setScreens sets what successive captures of a pane show (the pane's file
// name is "_7" for %7); the last one repeats. One screen is shown every time.
func (r *answerRig) setScreens(t *testing.T, pane string, screens ...string) {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(r.dir, pane+"*"))
	for _, f := range files {
		os.Remove(f)
	}
	for i, text := range screens {
		name := pane
		if len(screens) > 1 {
			name += "." + strconv.Itoa(i+1)
		}
		if err := os.WriteFile(filepath.Join(r.dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// selectFirst puts the cursor on the first agent row.
func (r *answerRig) selectFirst(t *testing.T) {
	r.s.agents.OtherOpen = true // Other starts folded
	t.Helper()
	for i, row := range r.s.AgentRows() {
		if row.Session != nil || row.Runtime == runtimeCodex {
			r.s.agents.Cursor, r.s.agents.CursorKey = i, row.Key
			return
		}
	}
	t.Fatal("no agent row")
}

// seePrompt stands for the preview poll: the prompt on the screen is read
// from pane %7.
func (r *answerRig) seePrompt(screen string) {
	p := tmuxdesk.ParsePrompt(screen)
	p.PaneID = "%7"
	r.s.agents.Preview = ScreenPreview{Name: "ag", Pane: "%7", Text: "x", Prompt: p}
}

// run runs a command and gives its message to the view.
func (r *answerRig) run(t *testing.T, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		t.Fatalf("no command; notice %q", r.h.notice)
	}
	for cmd != nil {
		msg := cmd()
		next, used := r.s.Update(msg)
		if !used {
			t.Fatalf("message %T not handled", msg)
		}
		cmd = nil
		if _, waits := msg.(ReplyWaitingMsg); waits {
			cmd = next
		}
	}
}

// choose is the answer: A, then the digit.
func (r *answerRig) choose(n string) (tea.Cmd, bool) {
	r.key("A")
	return r.key(n)
}

func (r *answerRig) key(s string) (tea.Cmd, bool) {
	msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
	if s == "enter" {
		msg = tea.KeyMsg{Type: tea.KeyEnter}
	}
	if s == "esc" {
		msg = tea.KeyMsg{Type: tea.KeyEsc}
	}
	return r.s.HandleKey(msg)
}

// typeText types a string into the open reply box.
func (r *answerRig) typeText(text string) {
	for _, ch := range text {
		r.key(string(ch))
	}
}

// calls are the lines of the fake tmux log.
func (r *answerRig) calls() []string {
	data, _ := os.ReadFile(r.log)
	var out []string
	for _, line := range strings.Split(string(data), "\n") {
		if line != "" {
			out = append(out, strings.ReplaceAll(line, "\x1f", " "))
		}
	}
	return out
}

// typed is the typing calls the fake tmux saw, one per line.
func (r *answerRig) typed() []string {
	var out []string
	for _, line := range r.calls() {
		if strings.HasPrefix(line, "send-keys") || strings.HasPrefix(line, "set-buffer") || strings.HasPrefix(line, "paste-buffer") {
			out = append(out, line)
		}
	}
	return out
}

func TestDigitAnswersAPermissionPrompt(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	r.seePrompt(permScreen)
	pane := r.s.agentsDetail(100, 40)
	for _, want := range []string{"Options (A answers)", "1  Yes", "3  No", "A then 1-3"} { // the options and how to answer them
		if !strings.Contains(pane, want) {
			t.Errorf("right pane lacks %q:\n%s", want, pane)
		}
	}
	cmd, used := r.choose("3")
	if !used {
		t.Fatal("the digit was not used")
	}
	r.run(t, cmd)
	if got := r.typed(); len(got) != 1 || got[0] != "send-keys -t %7 -l -- 3" {
		t.Errorf("typed %q", got)
	}
	if len(r.h.logs) != 1 || r.h.logs[0] != "answered ag: 3 No" {
		t.Errorf("log = %q", r.h.logs)
	}
	if r.s.agents.Preview.Prompt.Answerable() {
		t.Error("the answered prompt is still listed")
	}
}

func TestTheLogNeverHoldsACommandOrPath(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	r.seePrompt(permScreen)
	cmd, _ := r.choose("2")
	r.run(t, cmd)
	if len(r.h.logs) != 1 || r.h.logs[0] != "answered ag: 2 Yes, and always allow" {
		t.Errorf("log = %q", r.h.logs)
	}
	if strings.Contains(r.h.logs[0], "/tmp") || strings.Contains(r.h.notice, "/tmp") {
		t.Error("a path reached the log or the notice")
	}
}

func TestDigitNeedsAListedOption(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	r.seePrompt(idleClaudeScreen)
	if _, used := r.key("1"); used {
		t.Error("a digit was used with no prompt on screen (the view numbers need it)")
	}
	r.seePrompt(permScreen)
	if cmd, _ := r.choose("4"); cmd != nil { // there are only three options
		t.Error("digit 4 answered a three-option prompt")
	}
	if len(r.typed()) != 0 {
		t.Errorf("typed %q", r.typed())
	}
}

func TestFirstRunScreensOfferNoOptions(t *testing.T) {
	for name, c := range map[string]struct{ screen, notice string }{
		"codex update": {"  Update available · 0.166.0 → 0.167.0\n› 1. Update now (runs `npm install -g @openai/codex`)\n  2. Skip\n  3. Skip until next version\n  enter continue · esc skip\n", "That's Codex's update screen; answer it yourself"},
	} {
		r := newAnswerRig(t, c.screen)
		r.seePrompt(c.screen)
		if !strings.Contains(r.s.agentsDetail(100, 40), c.notice) {
			t.Errorf("%s: the pane lacks %q", name, c.notice)
		}
		if _, used := r.key("1"); used {
			t.Errorf("%s: digit 1 was used", name)
		}
		if cmd := r.s.beginReply(); cmd != nil {
			r.s.Update(cmd())
		}
		if r.s.ReplyOpen() || r.h.notice != c.notice {
			t.Errorf("%s: reply opened=%v notice=%q", name, r.s.ReplyOpen(), r.h.notice)
		}
		if len(r.typed()) != 0 {
			t.Errorf("%s: typed %q", name, r.typed())
		}
	}
}

func TestChangedScreenRefusesTheDigit(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	r.seePrompt(permScreen)
	r.setScreens(t, "_7", strings.Replace(permScreen, "ls -la", "rm -rf ~", 1)) // a different prompt took its place
	cmd, _ := r.choose("1")
	r.run(t, cmd)
	if r.h.notice != "The screen changed; look again" {
		t.Errorf("notice = %q", r.h.notice)
	}
	if len(r.typed()) != 0 || len(r.h.logs) != 0 {
		t.Errorf("typed %q, logged %q", r.typed(), r.h.logs)
	}
	if r.s.agents.Answer.Busy {
		t.Error("still busy after a refusal")
	}
}

// The session's active pane is a shell; the agent is in another pane. The
// screen and the options both come from the agent's pane.
func TestOptionsComeFromTheAgentsPaneNotTheActiveOne(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	r.setScreens(t, "__ag_", shellScreen) // what "=ag:" (the active pane) would show
	r.s.agents.Preview = ScreenPreview{}
	r.s.agents.Answer.Reply.Probing = false
	cmd := r.s.fetchPreview()
	if cmd == nil {
		t.Fatal("no preview command")
	}
	r.s.Update(cmd())
	pre := r.s.agents.Preview
	if pre.Pane != "%7" || !pre.Prompt.Answerable() || pre.Prompt.PaneID != "%7" || !strings.Contains(pre.Text, "Do you want to proceed?") || strings.Contains(pre.Text, "file.go") {
		t.Errorf("preview %+v", pre)
	}
	for _, c := range r.calls() {
		if strings.Contains(c, "capture-pane") && strings.Contains(c, "=ag:") {
			t.Errorf("the session's active pane was captured: %s", c)
		}
	}
	if n := strings.Count(strings.Join(r.calls(), "\n"), "capture-pane"); n != 1 {
		t.Errorf("%d captures for one preview, want 1", n)
	}
}

// A prompt read from another pane than the target's is not offered.
func TestAPromptFromAnotherPaneIsNotOffered(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	r.seePrompt(permScreen)
	r.s.agents.Preview.Prompt.PaneID = "%9"
	if cmd, _ := r.choose("1"); cmd != nil {
		t.Error("a digit answered a prompt that was read from another pane")
	}
	r.seePrompt(permScreen)
	r.s.agents.Preview.Pane = "%9"
	if cmd, _ := r.choose("1"); cmd != nil {
		t.Error("a digit answered after the preview was of another pane")
	}
}

// Two rows can share a tmux session name; moving between them reads again.
func TestMovingBetweenRowsOfOneSessionReadsAgain(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	a := &r.s.agents
	second := claudecode.Session{ID: "s2", Name: "s2", Kind: claudecode.KindInteractive, PID: 4343, State: claudecode.StateWorking, Started: time.Now()}
	a.Sessions = append(a.Sessions, second)
	a.Groups["s2"] = a.Groups["s1"]
	a.TmuxNames["s2"], a.TmuxPanes["s2"] = "ag", "%8"
	r.selectFirst(t)
	for _, row := range r.s.AgentRows() {
		if row.Session != nil && row.Session.ID == "s1" {
			a.CursorKey = row.Key
		}
	}
	r.seePrompt(permScreen)
	if cmd := r.s.fetchPreviewIfNew(); cmd != nil {
		t.Error("read again with the cursor on the same row")
	}
	for i, row := range r.s.AgentRows() {
		if row.Session != nil && row.Session.ID == "s2" {
			a.Cursor, a.CursorKey = i, row.Key
		}
	}
	if cmd := r.s.fetchPreviewIfNew(); cmd == nil {
		t.Error("did not read again after moving to a row of the same session in another pane")
	}
	if cmd, _ := r.choose("1"); cmd != nil {
		t.Error("the other row's pane was answered with the first row's prompt")
	}
}

// A read that began before an answer is dropped, and the same prompt is not
// answered twice in quick succession.
func TestAnswerGenerationAndTheTwoSecondRule(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	r.seePrompt(permScreen)
	now := time.Now()
	r.s.agents.Now = func() time.Time { return now }
	oldRead := r.s.fetchPreview()
	r.s.agents.Preview.Busy = false
	cmd, _ := r.choose("1")
	r.run(t, cmd)
	stale := oldRead() // began before the answer
	r.s.Update(stale)
	if r.s.agents.Preview.Prompt.Answerable() {
		t.Error("a read that began before the answer brought the old prompt back")
	}
	// The old prompt shows again at once (the screen was not updated yet).
	r.seePrompt(permScreen)
	now = now.Add(time.Second)
	if _, used := r.choose("1"); !used || r.h.notice != "Just answered that one; wait for the screen to update" {
		t.Errorf("used=%v notice=%q", used, r.h.notice)
	}
	if len(r.typed()) != 1 {
		t.Errorf("typed %q", r.typed())
	}
	now = now.Add(3 * time.Second)
	cmd, _ = r.choose("1")
	r.run(t, cmd)
	if len(r.typed()) != 2 {
		t.Errorf("after 2 seconds the prompt could not be answered again: %q", r.typed())
	}
}

func TestReplyIsPastedAndNeverLogged(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	// capture 1: the probe; 2: before the paste; 3: after it
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude("my secret reply"))
	cmd, used := r.key("r")
	if !used {
		t.Fatal("r not used")
	}
	r.run(t, cmd)
	if !r.s.ReplyOpen() {
		t.Fatalf("the box did not open; notice %q", r.h.notice)
	}
	if !strings.Contains(r.s.agentsDetail(100, 40), "Reply to ag (Enter sends") {
		t.Error("the right pane does not show the box")
	}
	r.typeText("my secret reply")
	cmd, _ = r.key("enter")
	if r.s.ReplyOpen() {
		t.Error("the box stayed open after Enter")
	}
	r.run(t, cmd)
	got := r.typed()
	if len(got) != 2 || !strings.HasPrefix(got[0], "set-buffer -b arbor-reply-") || !strings.Contains(got[0], " -- my secret reply ; if-shell ") || !strings.Contains(got[0], "paste-buffer -p -d -b ") || got[1] != "send-keys -t %7 Enter" {
		t.Errorf("typed %q", got)
	}
	if len(r.h.logs) != 1 || r.h.logs[0] != "replied to ag" {
		t.Errorf("log = %q", r.h.logs)
	}
	for _, l := range r.h.logs {
		if strings.Contains(l, "secret") {
			t.Error("the reply text reached the log")
		}
	}
	if strings.Contains(r.h.notice, "secret") {
		t.Errorf("the reply text is in the notice: %q", r.h.notice)
	}
}

func TestReplyEnterIsNotPressedWhenTheScreenChangedAfterThePaste(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, permScreen)
	cmd, _ := r.key("r")
	r.run(t, cmd)
	r.typeText("go on")
	cmd, _ = r.key("enter")
	r.run(t, cmd)
	if r.h.notice != "The message is sitting unsent in ag's input box; open the agent to send or clear it" || len(r.h.logs) != 0 || r.s.ReplyOpen() {
		t.Errorf("notice %q logs %q open %v", r.h.notice, r.h.logs, r.s.ReplyOpen())
	}
	for _, c := range r.typed() {
		if strings.HasPrefix(c, "send-keys") {
			t.Errorf("a key was sent: %q", c)
		}
	}
}

// A working agent gets the box that holds the message (held.go); a question
// and a shell are refused as before.
func TestReplyHoldsForAWorkingAgentAndRefusesAPrompt(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen+"✻ Working (3s · esc to interrupt)\n")
	cmd, _ := r.key("r")
	r.run(t, cmd)
	if !r.s.ReplyOpen() || r.s.agents.Answer.Reply.Hold != holdNew {
		t.Errorf("open=%v hold=%v notice=%q", r.s.ReplyOpen(), r.s.agents.Answer.Reply.Hold, r.h.notice)
	}
	r.key("esc")
	r.setScreens(t, "_7", permScreen)
	cmd, _ = r.key("r")
	r.run(t, cmd)
	if r.s.ReplyOpen() || !strings.Contains(r.h.notice, "numbered options") {
		t.Errorf("open=%v notice=%q", r.s.ReplyOpen(), r.h.notice)
	}
	r.setScreens(t, "_7", shellScreen)
	cmd, _ = r.key("r")
	r.run(t, cmd)
	if r.s.ReplyOpen() {
		t.Error("the box opened over a shell screen")
	}
	if len(r.typed()) != 0 {
		t.Errorf("typed %q", r.typed())
	}
}

func TestReplyEscCancels(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	cmd, _ := r.key("r")
	r.run(t, cmd)
	r.key("h")
	r.key("esc")
	if r.s.ReplyOpen() || len(r.typed()) != 0 {
		t.Errorf("open=%v typed=%q", r.s.ReplyOpen(), r.typed())
	}
}

// The box was opened at the input line; before the send a prompt came up.
func TestReplyRefusesWhenTheScreenChangedAfterTheBoxOpened(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	r.setScreens(t, "_7", idleClaudeScreen, permScreen)
	cmd, _ := r.key("r")
	r.run(t, cmd)
	r.typeText("ok")
	cmd, _ = r.key("enter")
	r.run(t, cmd)
	if r.h.notice != "The screen changed; look again. Your message is back in the box" || len(r.typed()) != 0 || len(r.h.logs) != 0 {
		t.Errorf("notice %q typed %q logs %q", r.h.notice, r.typed(), r.h.logs)
	}
	if !r.s.ReplyOpen() || r.s.agents.Answer.Reply.Input.Value() != "ok" {
		t.Errorf("the message is not back in the box: open %v, %q", r.s.ReplyOpen(), r.s.agents.Answer.Reply.Input.Value())
	}
}

func TestReplyStartingWithASlashStaysInTheBox(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	cmd, _ := r.key("r")
	r.run(t, cmd)
	r.typeText("/clear")
	if cmd, _ = r.key("enter"); cmd != nil {
		t.Error("a command was returned for a reply that starts with /")
	}
	if !r.s.ReplyOpen() || !strings.Contains(r.h.notice, "which the agent would treat as a command") || len(r.typed()) != 0 {
		t.Errorf("open=%v notice=%q typed=%q", r.s.ReplyOpen(), r.h.notice, r.typed())
	}
}

func TestReplyReportsACut(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	r.setScreens(t, "_7", idleClaudeScreen, typedClaude("Re x: aaaaaaaaaaaaaaaa"))
	// A reply sent in one go is one line of at most 2,000 characters (the box
	// stops at its own limit); a long text from the crew code is cut by
	// tmuxdesk and the notice says so.
	r.run(t, r.s.ReplyToLead("s1", "x", strings.Repeat("a", 2500)))
	if !strings.Contains(r.h.notice, "cut to 2,000 characters") {
		t.Errorf("notice = %q", r.h.notice)
	}
}

func TestNeverTargetsAnUnidentifiedOrOwnPane(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	a := &r.s.agents
	row := func() Row { r.selectFirst(t); got, _ := r.s.CursorRow(); return got }

	// A terminal session that no tmux pane was found for.
	delete(a.TmuxNames, "s1")
	delete(a.TmuxPanes, "s1")
	if _, why := r.s.answerTargetFor(row()); why == "" {
		t.Error("an unidentified terminal session was accepted")
	}
	// Mapped to a session but with no pane id.
	a.TmuxNames["s1"] = "ag"
	if _, why := r.s.answerTargetFor(row()); why == "" {
		t.Error("a session without a pane id was accepted")
	}
	// No process id known.
	a.TmuxPanes["s1"] = "%7"
	a.Sessions[0].PID = 0
	if _, why := r.s.answerTargetFor(row()); why == "" {
		t.Error("an agent without a process id was accepted")
	}
	a.Sessions[0].PID = 4242
	// Arbor's own session.
	a.OwnSession = "ag"
	if _, why := r.s.answerTargetFor(row()); why == "" {
		t.Error("Arbor's own session was accepted")
	}
	// A tmux session Claude Code has not listed has no identified pane.
	if _, why := r.s.answerTargetFor(Row{TmuxName: "x"}); why == "" {
		t.Error("an unlisted tmux row was accepted")
	}
	// Headings, worktrees and Arbor's nodes are not agents.
	for _, bad := range []Row{{Head: true}, {Worktree: "/w"}, {NodeID: "n1"}} {
		if _, why := r.s.answerTargetFor(bad); why == "" {
			t.Errorf("row %+v was accepted", bad)
		}
	}
	r.seePrompt(permScreen)
	if cmd, _ := r.choose("1"); cmd != nil {
		t.Error("a digit answered Arbor's own session")
	}
	if len(r.typed()) != 0 {
		t.Errorf("typed %q", r.typed())
	}
}

// The pane the poll named has since been taken by a shell: the key is refused
// and nothing is typed.
func TestAShellInTheAgentsPaneIsNeverTypedInto(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	r.seePrompt(permScreen)
	t.Setenv("FAKE_TMUX_PANEINFO", "ag\tzsh\t100\tzsh")
	cmd, _ := r.choose("1")
	r.run(t, cmd)
	if !strings.Contains(r.h.notice, "isn't running the agent any more") || len(r.typed()) != 0 || len(r.h.logs) != 0 {
		t.Errorf("notice %q typed %q logs %q", r.h.notice, r.typed(), r.h.logs)
	}
}

func TestCodexApprovalCanBeAnswered(t *testing.T) {
	r := newAnswerRig(t, codexApprovalText)
	t.Setenv("FAKE_TMUX_PANEINFO", "ag\tcodex\t100\tcodex")
	a := &r.s.agents
	a.Sessions, a.TmuxNames, a.TmuxPanes = nil, map[string]string{}, map[string]string{}
	a.CodexPanes = []CodexPane{{Name: "ag", State: CodexNeedsYou, PaneID: "%7", Path: "/w"}}
	r.selectFirst(t)
	r.seePrompt(codexApprovalText)
	cmd, used := r.choose("2")
	if !used {
		t.Fatal("digit not used")
	}
	r.run(t, cmd)
	if got := r.typed(); len(got) != 1 || got[0] != "send-keys -t %7 -l -- 2" {
		t.Errorf("typed %q", got)
	}
	if len(r.h.logs) != 1 || r.h.logs[0] != "answered ag: 2 No, and tell Codex what to do differently" {
		t.Errorf("log = %q", r.h.logs)
	}
}

// A reply for a blocked worker is bound to the lead: the cursor can be on the
// worker's row (here another agent's row) and the box still works.
func TestReplyToLeadWorksWithTheCursorOnAnotherRow(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	a := &r.s.agents
	other := claudecode.Session{ID: "s9", Name: "s9", Kind: claudecode.KindInteractive, PID: 4343, State: claudecode.StateWorking, Started: time.Now()}
	a.Sessions = append(a.Sessions, other)
	a.Groups["s9"] = a.Groups["s1"]
	a.TmuxNames["s9"], a.TmuxPanes["s9"] = "other", "%8"
	for i, row := range r.s.AgentRows() {
		if row.Session != nil && row.Session.ID == "s9" {
			a.Cursor, a.CursorKey = i, row.Key
		}
	}
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude("Re build the parser: use option b"))
	r.run(t, r.s.BeginReplyToLead("s1", "build the\nparser"))
	if !r.s.ReplyOpen() {
		t.Fatalf("the box did not open; notice %q", r.h.notice)
	}
	if lines := r.s.ReplyLines(); len(lines) != 3 || !strings.Contains(lines[0], "Reply to ag") {
		t.Errorf("ReplyLines = %q", lines)
	}
	r.typeText("use option b")
	cmd, _ := r.key("enter")
	r.run(t, cmd)
	got := r.typed()
	if len(got) != 2 || !strings.Contains(got[0], " -- Re build the parser: use option b ; ") || got[1] != "send-keys -t %7 Enter" {
		t.Errorf("typed %q", got)
	}
	if len(r.h.logs) != 1 || r.h.logs[0] != "replied to ag" {
		t.Errorf("log = %q", r.h.logs)
	}
}

func TestReplyToLeadAddsThePrefixInOneGo(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	r.setScreens(t, "_7", idleClaudeScreen, typedClaude("Re build the parser: use option b"))
	r.run(t, r.s.ReplyToLead("s1", "build the\nparser", "use option b"))
	got := r.typed()
	if len(got) != 2 || !strings.Contains(got[0], " -- Re build the parser: use option b ; ") {
		t.Errorf("typed %q", got)
	}
}

// If the lead's pane changed between the open and the send, the reply is
// refused before anything is typed.
func TestReplyIsRefusedWhenTheTargetChangedMeanwhile(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	cmd, _ := r.key("r")
	r.run(t, cmd)
	r.typeText("hello")
	r.s.agents.TmuxPanes["s1"] = "%9" // the poll found the agent in another pane
	if cmd, _ = r.key("enter"); cmd != nil {
		t.Error("a reply was sent to a changed target")
	}
	if r.h.notice != "The agent changed; press r again. Your message is kept: r on ag brings it back" || len(r.typed()) != 0 || r.s.ReplyOpen() {
		t.Errorf("notice %q typed %q open %v", r.h.notice, r.typed(), r.s.ReplyOpen())
	}
	r.setScreens(t, "_9", idleClaudeScreen)
	cmd, _ = r.key("r")
	r.run(t, cmd)
	if !r.s.ReplyOpen() || r.s.agents.Answer.Reply.Input.Value() != "hello" || r.h.notice != "Your message is back in the box" {
		t.Errorf("r again: open %v, box %q, notice %q", r.s.ReplyOpen(), r.s.agents.Answer.Reply.Input.Value(), r.h.notice)
	}
}

// A probe that comes back after the user left the Agents view must not open
// the box (it would swallow the other view's keys).
func TestReplyBoxDoesNotOpenInAnotherView(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	cmd, _ := r.key("r")
	r.h.view = common.ViewSettings
	r.run(t, cmd)
	if r.s.ReplyOpen() {
		t.Error("the box opened in another view")
	}
}

// ---- answer mode (the A key) ----

// Digits never answer by themselves, even with options listed: 1 to 5 stay the
// view keys.
func TestADigitAloneNeverAnswers(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	r.seePrompt(permScreen)
	for _, d := range "123456789" {
		if cmd, used := r.key(string(d)); cmd != nil || used {
			t.Errorf("digit %c: cmd %v used %v", d, cmd != nil, used)
		}
	}
	if len(r.typed()) != 0 || len(r.h.logs) != 0 {
		t.Errorf("typed %q logs %q", r.typed(), r.h.logs)
	}
}

func TestAnswerModeShowsInTheRightPane(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	r.seePrompt(permScreen)
	pane := r.s.agentsDetail(100, 40)
	if !strings.Contains(pane, "Options (A answers):") || strings.Contains(pane, "> 1  Yes") {
		t.Errorf("listed, not in mode:\n%s", pane)
	}
	r.key("A")
	pane = r.s.agentsDetail(100, 40)
	if !strings.Contains(pane, "Press a number to answer, Esc cancels:") || !strings.Contains(pane, "> 1  Yes") {
		t.Errorf("in answer mode:\n%s", pane)
	}
}

func TestPrefixThenDigitAnswers(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	r.seePrompt(permScreen)
	if cmd, used := r.key("A"); cmd != nil || !used {
		t.Fatalf("A: cmd %v used %v", cmd != nil, used)
	}
	cmd, used := r.key("3")
	if !used {
		t.Fatal("the digit was not used in answer mode")
	}
	r.run(t, cmd)
	if got := r.typed(); len(got) != 1 || got[0] != "send-keys -t %7 -l -- 3" {
		t.Errorf("typed %q", got)
	}
	if r.s.agents.Answer.Mode.On {
		t.Error("answer mode stayed on after the answer")
	}
	// The next digit is only a digit again.
	if cmd, used := r.key("3"); cmd != nil || used {
		t.Error("a second digit answered without A")
	}
}

func TestPrefixThenAnythingElseTypesNothing(t *testing.T) {
	for _, k := range []string{"esc", "x", "j", "r", "A", "s"} {
		r := newAnswerRig(t, permScreen)
		r.seePrompt(permScreen)
		r.key("A")
		if cmd, used := r.key(k); cmd != nil || !used {
			t.Errorf("%s: cmd %v used %v", k, cmd != nil, used)
		}
		if r.s.agents.Answer.Mode.On || r.s.ReplyOpen() {
			t.Errorf("%s: still in a mode", k)
		}
		if cmd, _ := r.key("1"); cmd != nil {
			t.Errorf("%s: a digit answered after leaving the mode", k)
		}
		if len(r.typed()) != 0 {
			t.Errorf("%s: typed %q", k, r.typed())
		}
	}
}

func TestPrefixWithNoOptionsSaysSo(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	r.seePrompt(idleClaudeScreen)
	cmd, _ := r.key("A")
	if cmd == nil {
		t.Fatalf("A said no from the stored read without looking again: %q", r.h.notice)
	}
	r.run(t, cmd)
	if r.s.agents.Answer.Mode.On || r.h.notice != "No numbered options to answer here" {
		t.Errorf("mode %v notice %q", r.s.agents.Answer.Mode.On, r.h.notice)
	}
}

func TestAnswerModeEndsWhenTheCursorViewOrOptionsChange(t *testing.T) {
	// the options change
	r := newAnswerRig(t, permScreen)
	r.seePrompt(permScreen)
	r.key("A")
	r.seePrompt(strings.Replace(permScreen, "ls -la", "rm -rf ~", 1))
	if cmd, _ := r.key("1"); cmd != nil || r.h.notice != "The options changed; look again" {
		t.Errorf("options changed: cmd %v notice %q", cmd != nil, r.h.notice)
	}
	// the view changes
	r = newAnswerRig(t, permScreen)
	r.seePrompt(permScreen)
	r.key("A")
	r.h.view = common.ViewSettings
	if cmd, _ := r.key("1"); cmd != nil {
		t.Error("answered from another view")
	}
	// the cursor moves (a poll re-sorted the rows)
	r = newAnswerRig(t, permScreen)
	r.seePrompt(permScreen)
	r.key("A")
	r.s.agents.Cursor, r.s.agents.CursorKey = 0, "claude:gone"
	if cmd, _ := r.key("1"); cmd != nil {
		t.Error("answered with the cursor elsewhere")
	}
	// a preview that no longer shows the prompt ends the mode by itself
	r = newAnswerRig(t, permScreen)
	r.seePrompt(permScreen)
	r.key("A")
	r.seePrompt(idleClaudeScreen)
	r.s.handlePreview(PreviewMsg{Name: "ag", Pane: "%7", Text: "x", Prompt: r.s.agents.Preview.Prompt})
	if r.s.agents.Answer.Mode.On {
		t.Error("answer mode outlived its prompt")
	}
	for _, c := range r.typed() {
		t.Errorf("typed %q", c)
	}
}

// The 2 s rule still holds through the prefix path.
func TestTheTwoSecondRuleHoldsInAnswerMode(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	now := time.Now()
	r.s.agents.Now = func() time.Time { return now }
	r.seePrompt(permScreen)
	cmd, _ := r.choose("1")
	r.run(t, cmd)
	r.seePrompt(permScreen)
	now = now.Add(time.Second)
	if cmd, used := r.choose("1"); cmd != nil || !used || r.h.notice != "Just answered that one; wait for the screen to update" {
		t.Errorf("cmd %v used %v notice %q", cmd != nil, used, r.h.notice)
	}
	if len(r.typed()) != 1 {
		t.Errorf("typed %q", r.typed())
	}
}

// assertPromptAboveOptions checks a right pane for a listed prompt: the
// command and the question come first, then the options, and no Screen heading.
func assertPromptAboveOptions(t *testing.T, pane string) {
	t.Helper()
	cmd := strings.Index(pane, "ls -la")
	ask := strings.Index(pane, "Do you want to proceed?")
	opts := strings.Index(pane, "Options (A answers):")
	if cmd < 0 || ask < cmd || opts < ask {
		t.Errorf("want the command, the question, then the options (at %d, %d, %d):\n%s", cmd, ask, opts, pane)
	}
	if strings.Contains(pane, "Screen") {
		t.Errorf("the pane has a Screen section:\n%s", pane)
	}
}

func TestAgentsPaneShowsTheListedPromptAboveTheOptionsAndNoScreen(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	r.s.agents.Preview = ScreenPreview{} // no prompt listed yet
	pane := r.s.agentsDetail(100, 30)
	if strings.Contains(pane, "Screen") || strings.Contains(pane, "Do you want to") {
		t.Errorf("a pane with no listed prompt shows screen text:\n%s", pane)
	}
	r.seePrompt(permScreen)
	assertPromptAboveOptions(t, r.s.agentsDetail(100, 30))
	r.key("A") // answer mode keeps the prompt visible
	pane = r.s.agentsDetail(100, 30)
	if !strings.Contains(pane, "Press a number") || !strings.Contains(pane, "ls -la") {
		t.Errorf("answer mode lost the prompt:\n%s", pane)
	}
}

// A paste step that fails on a reply you typed: the text may be in the
// agent's box, so the box does not open again, but the text is kept for r.
func TestReplyPasteFailureKeepsTheText(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	cmd, _ := r.key("r")
	r.run(t, cmd)
	r.typeText("keep me")
	t.Setenv("FAKE_TMUX_FAIL_PASTE", "1")
	cmd, _ = r.key("enter")
	r.run(t, cmd)
	if !strings.Contains(r.h.notice, "may be sitting unsent in ag's input box") || !strings.Contains(r.h.notice, "kept: r on ag brings it back") {
		t.Errorf("notice %q", r.h.notice)
	}
	if k := r.s.agents.Answer.Kept; k == nil || k.Text != "keep me" || r.s.ReplyOpen() {
		t.Errorf("kept %+v open %v", k, r.s.ReplyOpen())
	}
}
