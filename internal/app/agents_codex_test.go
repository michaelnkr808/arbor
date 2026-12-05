package app

import (
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// approvalScreen is what Codex shows when it asks to run a command.
const approvalScreen = `Would you like to run the following command?
Environment: local
Reason: May I run ` + "`curl -sI https://example.com`" + ` outside the sandbox with network access?
$ curl -sI https://example.com
› 1. Yes, proceed (y)
  2. Yes, and don't ask again for commands that start with ` + "`curl -sI https://example.com`" + ` (p)
  3. No, and tell Codex what to do differently (esc)
Press enter to confirm or esc to cancel`

// The next three screens were captured from a real Codex 0.166 on a private
// tmux server (paths shortened): idle at the composer, working (the status
// line with "esc to interrupt"), and finished.
const (
	idleScreen = `  >_ OpenAI Codex (v0.166.0)
     /work/repo
› Ask Codex to do anything
  GPT-6-Luna low · /work/repo
  ? for shortcuts                                                       ⚠ 1 warning · f2 to view`

	workingScreen = `  >_ OpenAI Codex (v0.166.0)
     /work/repo
› Run the shell command: sleep 12. Then reply with the single word done.
• Working (4s • esc to interrupt) · 1 background terminal running · /ps to view · /stop to close
› Ask Codex to do anything
  GPT-6-Luna low · /work/repo
  ? for shortcuts                                                       ⚠ 1 warning · f2 to view`

	finishedScreen = `› Run the shell command: sleep 12. Then reply with the single word done.
• Ran sleep 12
  └ (no output)
• done
  Worked for 14s • 4:37 PM
› Ask Codex to do anything
  GPT-6-Luna low · /work/repo
  ? for shortcuts                                                       ⚠ 1 warning · f2 to view`

	// The words of the prompt shown as ordinary text (a model quoting source
	// code), with the composer below: not a prompt.
	quotedSource = `• Here is the code:
    const confirm = "Press enter to confirm or esc to cancel"
    const q = "Would you like to run the following command?"
› Ask Codex to do anything
  GPT-6-Luna low · /work/repo
  ? for shortcuts`

	// A prompt that was answered: the output of the command is below it.
	answeredPrompt = approvalScreen + `
✔ You approved codex to run curl -sI https://example.com
• Ran curl -sI https://example.com
  └ HTTP/2 200
› Ask Codex to do anything
  GPT-6-Luna low · /work/repo`
)

func TestCodexScreenState(t *testing.T) {
	cases := []struct {
		name, screen string
		want         agentsview.CodexState
	}{
		{"idle", idleScreen, "idle"},
		{"working", workingScreen, "working"},
		{"finished is idle", finishedScreen, "idle"},
		{"approval", approvalScreen, "needs you"},
		{"quoted source is not a prompt", quotedSource, "idle"},
		{"answered prompt is not a prompt", answeredPrompt, "idle"},
		{"nothing recognisable is starting", "starting up...\n", "starting"},
		{"empty is starting", "", "starting"},
	}
	for _, c := range cases {
		if got := agentsview.CodexScreenState(c.screen); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestCodexNeedsApprovalMatcher(t *testing.T) {
	var scrolled strings.Builder
	scrolled.WriteString(approvalScreen + "\n")
	for i := 0; i < 30; i++ {
		scrolled.WriteString("later output line\n")
	}
	cases := []struct {
		name   string
		screen string
		want   bool
	}{
		{"full prompt", approvalScreen, true},
		{"only the question, no confirm line", "stuff\nWould you like to run the following command?\n$ ls", false},
		{"only the confirm line", "  Press enter to confirm or esc to cancel", true},
		{"inside a box", "│ Press enter to confirm or esc to cancel │", true},
		{"trailing blank lines", approvalScreen + "\n\n\n", true},
		{"working screen", "› Ask Codex to do anything\n\nGPT-6-Luna low · ~/code", false},
		{"empty", "", false},
		{"partial question", "Would you like to run", false},
		{"partial confirm", "Press enter to continue", false},
		{"another question", "Would you like to apply these changes?", false},
		{"an old prompt scrolled away", scrolled.String(), false},
		{"phrases in displayed source", quotedSource, false},
		{"answered prompt with output below", answeredPrompt, false},
		{"idle", idleScreen, false},
		{"working", workingScreen, false},
		{"question with a footer line below the confirm", approvalScreen + "\n  footer", true},
	}
	for _, c := range cases {
		if got := agentsview.CodexNeedsApproval(c.screen); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

// codexPaneLine is a list-panes line for a pane running codex in dir.
func codexPaneLine(session, dir string) string {
	return session + "\t%1\tcodex\t" + dir + "\t1700000000\t/usr/bin/env -u CODEX_API_KEY codex"
}

// setCapture makes the fake tmux answer capture-pane with this text.
func setCapture(t *testing.T, text string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "capture.txt")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_TMUX_CAPTURE", path)
}

func TestCodexPaneBecomesARowWithState(t *testing.T) {
	e := newDeskEnv(t)
	e.setSessions("codex-one")
	e.setPanes(codexPaneLine("codex-one", e.a.Path))
	e.listing()

	setCapture(t, workingScreen)
	e.poll(t)
	got := rowNames(e.m)
	if !contains(got, "codex-one | working") {
		t.Fatalf("rows = %v", got)
	}
	if !contains(got, "## "+e.m.projectName()) {
		t.Errorf("the row is not under its project: %v", got)
	}
	row := codexRowNamed(t, e.m, "codex-one")
	if row.Runtime != "codex" || row.Warn {
		t.Errorf("row = %+v", row.AgentRow)
	}

	setCapture(t, idleScreen)
	e.poll(t)
	if !contains(rowNames(e.m), "codex-one | idle") {
		t.Errorf("rows = %v", rowNames(e.m))
	}
	if row := codexRowNamed(t, e.m, "codex-one"); row.Rank != agentsview.RankIdle || row.Age == "" {
		t.Errorf("idle row rank %d, age %q", row.Rank, row.Age)
	}

	setCapture(t, approvalScreen)
	e.poll(t)
	if !contains(rowNames(e.m), "codex-one | needs you") {
		t.Errorf("rows = %v", rowNames(e.m))
	}
	if row := codexRowNamed(t, e.m, "codex-one"); !row.Warn || row.Rank != agentsview.RankNeedsYou {
		t.Errorf("a waiting Codex row is not marked: %+v", row)
	}
}

// codexRowNamed finds a codex row in the Agents list.
func codexRowNamed(t *testing.T, m *Model, name string) agentsview.Row {
	t.Helper()
	for _, r := range m.agents.AgentRows() {
		if r.Name == name && r.Runtime == "codex" {
			return r
		}
	}
	t.Fatalf("no codex row %q in %v", name, rowNames(m))
	return agentsview.Row{}
}

func TestOnlyCodexPanesAreCaptured(t *testing.T) {
	e := newDeskEnv(t)
	e.setSessions("codex-one", "plain-shell")
	e.setPanes(
		codexPaneLine("codex-one", e.a.Path),
		"plain-shell\t%2\tzsh\t"+e.a.Path+"\t1700000000\tzsh",
	)
	e.listing()
	setCapture(t, "nothing\n")
	e.poll(t)
	var targets []string
	for _, c := range e.tmuxCallsNamed(t, "capture-pane") {
		targets = append(targets, strings.Join(c, " "))
	}
	if len(targets) != 1 || !strings.Contains(targets[0], "-t %1 ") || !strings.Contains(targets[0], "-S -20") {
		t.Errorf("capture calls = %q, want one tail-20 read of the codex pane %%1", targets)
	}
	if contains(rowNames(e.m), "plain-shell | working") {
		t.Error("a plain shell became an agent row")
	}
}

func TestCodexRowIsShownBesideArborButNeverStoppable(t *testing.T) {
	e := newDeskEnv(t)
	e.inTmux(t, "arbor-live-home")
	// Arbor's own pane is another pane than the Codex one (%1 here): Arbor
	// refuses its own pane, so the two must not share an id as they did.
	e.env["TMUX_PANE"] = "%90"
	e.setSessions("codex-one")
	e.setPanes(codexPaneLine("codex-one", e.a.Path))
	e.listing()
	setCapture(t, "ready\n")
	e.poll(t)
	sb := e.useStubSidebar()
	selectAgent(t, e.m, "codex-one")

	press(e.m, "enter")
	want := tmuxdesk.Target{PaneID: "%1", Session: "codex-one"}
	if len(sb.toggles) != 1 || sb.toggles[0] != want || sb.programs[0] != tmuxdesk.ProgramCodex || sb.focuses != 1 {
		t.Fatalf("toggles %+v programs %q focuses %d", sb.toggles, sb.programs, sb.focuses)
	}
	noLeaving(t, e)

	if acts := e.actions(t); len(acts) != 0 {
		t.Errorf("Arbor acted on a Codex agent through claude: %v", acts)
	}
	for _, c := range e.tmuxCalls(t) {
		if strings.HasPrefix(c[0], "kill") || c[0] == "send-keys" {
			t.Errorf("Arbor touched the Codex session: %v", c)
		}
	}
}

func TestCodexDetailShowsPromptAndKeepsNoScreenText(t *testing.T) {
	e := newDeskEnv(t)
	e.setSessions("codex-one")
	e.setPanes(codexPaneLine("codex-one", e.a.Path))
	e.listing()
	setCapture(t, approvalScreen)
	e.poll(t)
	selectAgent(t, e.m, "codex-one")
	row, _ := e.m.agents.CursorRow()
	d := e.m.agents.CodexRowDetail(row)
	if d.State != "needs you" || !strings.Contains(d.Reason, "approve") {
		t.Errorf("detail = %+v", d)
	}
	// The poll keeps the state only: no field of the stored pane holds text.
	if pane := e.m.agents.Inner().CodexPanes[0]; pane.State != "needs you" || pane.Name != "codex-one" {
		t.Errorf("stored pane = %+v", pane)
	}
	if e.m.agents.Inner().Preview.Text != "" && e.m.agents.Inner().Preview.Name != "codex-one" {
		t.Error("the preview holds another agent's screen")
	}
}

func TestStartedCodexSessionIsNotAlsoAnUnlistedClaudeRow(t *testing.T) {
	e := newDeskEnv(t)
	e.setSessions("codex-one")
	e.setPanes(codexPaneLine("codex-one", e.a.Path))
	e.listing()
	setCapture(t, "ready\n")
	e.m.agents.Inner().Started["codex-one"] = agentsview.StartedAgent{At: time.Now().Add(-time.Minute), ProjectID: e.m.project.ID}
	e.poll(t)
	n := 0
	for _, r := range e.m.agents.AgentRows() {
		if r.TmuxName == "codex-one" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("codex-one has %d rows: %v", n, rowNames(e.m))
	}
}

func TestClaudeRowsCarryTheClaudeRuntime(t *testing.T) {
	e := newDeskEnv(t)
	e.listing(working("bg000001", "arbor-bg", e.a.Path))
	e.poll(t)
	found := false
	for _, r := range e.m.agents.AgentRows() {
		if r.Name == "arbor-bg" {
			found = true
			if r.Runtime != "claude" {
				t.Errorf("runtime = %q", r.Runtime)
			}
		}
	}
	if !found {
		t.Errorf("rows = %v", rowNames(e.m))
	}
}
