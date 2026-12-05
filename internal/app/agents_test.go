package app

import (
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/common"
)

// ---- polling ----

func TestOnlyOnePollInFlight(t *testing.T) {
	e := newClaudeEnv(t)
	first := e.m.agents.PollNow()
	if first == nil {
		t.Fatal("the first poll did not start")
	}
	if e.m.agents.PollNow() != nil {
		t.Error("a second poll started while one was in flight")
	}
	// A tick that arrives meanwhile must not start another one either.
	if _, cmd := e.m.Update(agentsview.ClaudeTickMsg{}); cmd != nil {
		t.Error("a tick started a poll while one was in flight")
	}
	_, next := e.m.Update(first())
	if next == nil {
		t.Fatal("a finished poll must schedule the next one")
	}
	// Only one tick may wait at a time, or the loop would fork into two.
	if _, again := e.m.Update(agentsview.ClaudePollMsg{}); again != nil {
		t.Error("a second tick was scheduled while one was waiting")
	}
	if e.m.agents.PollNow() == nil {
		t.Error("no new poll after the first one finished")
	}
}

func TestPollLoopKeepsGoingWithoutDoubling(t *testing.T) {
	e := newClaudeEnv(t)
	cmd := e.m.Init()
	polls := 0
	for round := 0; round < 9; round++ {
		var cmds []tea.Cmd
		for _, msg := range messages(cmd) {
			if _, ok := msg.(agentsview.ClaudePollMsg); ok {
				polls++
			}
			_, c := e.m.Update(msg)
			cmds = append(cmds, c)
		}
		cmd = tea.Batch(cmds...)
	}
	if polls < 3 {
		t.Fatalf("only %d polls happened, the loop stalled", polls)
	}
	// Every list call is one poll the model knows about (plus none extra).
	if got := e.countCalls(t, "agents"); got != polls {
		t.Errorf("claude was asked %d times for %d polls: the loop forked", got, polls)
	}
}

func TestPollingStopsOnQuit(t *testing.T) {
	e := newClaudeEnv(t)
	e.poll(t) // the loop is running: a tick is waiting
	press(e.m, "q")
	if !e.m.agents.Inner().Stopped || e.m.agents.Inner().Ctx.Err() == nil {
		t.Fatal("quitting did not stop the polling loop")
	}
	if e.m.agents.PollNow() != nil {
		t.Error("a poll started after quit")
	}
	// The tick that was waiting arrives after the quit: it starts nothing.
	if _, cmd := e.m.Update(agentsview.ClaudeTickMsg{}); cmd != nil {
		t.Error("a tick after quit started more work")
	}
	// A poll that was in flight cannot restart the loop either.
	e.m.agents.Inner().TickPending = false
	if _, cmd := e.m.Update(agentsview.ClaudePollMsg{}); cmd != nil {
		t.Error("a poll result after quit scheduled another poll")
	}
}

// ---- grouping ----

func TestGroupingThisProjectOtherProjectsAndOther(t *testing.T) {
	e := newDeskEnv(t)
	elsewhere := realDir(t) // a folder that is no project
	worktree := filepath.Join(e.a.Path, ".claude", "worktrees", "arbor-w")
	e.listing(
		working("aaaa0001", "here-main", e.a.Path),
		working("aaaa0002", "here-worktree", worktree),
		blocked("bbbb0001", "there", e.b.Path),
		finished("cccc0001", "stray", elsewhere),
		fakeSession{ID: "dddd0001", Name: "mine", Cwd: e.a.Path, Kind: "interactive", State: "working", Status: "busy"},
	)
	e.poll(t)
	e.m.agents.Inner().OtherOpen = true
	rows := rowNames(e.m)
	want := []string{
		"## " + e.a.Name,
		"here-main | working",
		"here-worktree | working",
		"mine | terminal",
		"## " + e.b.Name,
		"there | needs you",
		"## Other",
		"stray | done",
	}
	if len(rows) != len(want) {
		t.Fatalf("rows = %q\nwant   %q", rows, want)
	}
	// Sessions are sorted newest first; compare as sets inside each group.
	for _, w := range want {
		if !contains(rows, w) {
			t.Errorf("row %q missing from %q", w, rows)
		}
	}
	// The groups come in the promised order.
	order := []string{"## " + e.a.Name, "## " + e.b.Name, "## Other"}
	last := -1
	for _, h := range order {
		i := indexOf(rows, h)
		if i <= last {
			t.Errorf("heading %q out of order in %q", h, rows)
		}
		last = i
	}
}

// An empty project is its heading alone: no "nothing running" note.
func TestEmptyProjectIsJustItsHeading(t *testing.T) {
	e := newClaudeEnv(t)
	e.poll(t)
	goView(e.m, common.ViewAgents)
	view := ansi.Strip(e.m.View())
	if strings.Contains(view, "nothing running") || !strings.Contains(view, e.m.projectName()) {
		t.Errorf("empty project:\n%s", view)
	}
}

// ---- interactive sessions get no actions ----

// ---- the keys ----

// selectSession polls and puts the Agents cursor on the one session.
func selectSession(t *testing.T, e *claudeEnv, s fakeSession) {
	t.Helper()
	e.listing(s)
	e.poll(t)
	feed(e.m, goView(e.m, common.ViewAgents)) // opening the view reads the selected session's output
	row, ok := e.m.agents.CursorRow()
	if !ok || row.Session == nil || row.Session.ID != s.ID {
		t.Fatalf("the cursor is not on the session: %+v", row)
	}
}

func TestEnterOnABackgroundSessionOutsideTmuxSaysHowToStart(t *testing.T) {
	e := newDeskEnv(t)
	sb := e.useStubSidebar()
	selectSession(t, e.claudeEnv, working("aaaa1111", "arbor-live-x", e.a.Path))
	if cmd := pressCmd(e.m, "enter"); cmd != nil {
		t.Fatal("enter returned a command outside tmux")
	}
	if !strings.Contains(e.m.notice, "your own terminals") || len(sb.attaches) != 0 {
		t.Errorf("notice %q attaches %q", e.m.notice, sb.attaches)
	}
}

// ---- the right pane ----

func TestRightPaneShowsCleanOutputWorktreeAndNeverTheReasonOfOthers(t *testing.T) {
	e := newClaudeEnv(t)
	worktree := filepath.Join(e.a.Path, ".claude", "worktrees", "arbor-live-x")
	s := blocked("aaaa1111", "someone-elses", worktree)
	e.set("logs.txt", "line one\x1b[31m red\x1b[0m\nSECRET-OUTPUT-LINE\n")
	selectSession(t, e, s)
	view := ansi.Strip(e.m.View())
	// The background row is the slim preview now: no screen/log dump.
	if strings.Contains(view, "SECRET-OUTPUT-LINE") || strings.Contains(view, "Recent output") {
		t.Errorf("the background row still dumps its output:\n%s", view)
	}
	if !strings.Contains(view, "someone-elses") || !strings.Contains(view, "needs you") {
		t.Errorf("the slim header is missing:\n%s", view)
	}
	// This session is not Arbor's: the reason text (from its prompt) is not shown.
	if strings.Contains(view, "waiting for your permission") {
		t.Errorf("another session's waiting reason is shown:\n%s", view)
	}
}

func TestSlimBackgroundPreviewHasNoChangedFilesSection(t *testing.T) {
	e := newClaudeEnv(t)
	worktree := filepath.Join(e.a.Path, ".claude", "worktrees", "arbor-live-x")
	if err := os.MkdirAll(worktree, 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, worktree, "init", "-q")
	gitIn(t, worktree, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "start")
	if err := os.WriteFile(filepath.Join(worktree, "hello.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}

	// A background row is the slim preview: no changed-files section, working or done.
	selectSession(t, e, working("aaaa1111", "arbor-live-x", worktree))
	e.listing(finished("aaaa1111", "arbor-live-x", worktree))
	feed(e.m, e.poll(t))
	view := ansi.Strip(e.m.View())
	if strings.Contains(view, "Changed files") || strings.Contains(view, "hello.txt") {
		t.Errorf("the slim background preview lists changed files:\n%s", view)
	}
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// ---- the need-you count ----

func lastLine(m *Model) string {
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	return lines[len(lines)-1]
}

// ---- small helpers ----

func contains(list []string, want string) bool { return indexOf(list, want) >= 0 }

func indexOf(list []string, want string) int {
	for i, s := range list {
		if s == want {
			return i
		}
	}
	return -1
}
