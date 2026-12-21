package app

import (
	"context"
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/procgroup"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// These tests use the fake tmux script of internal/tmuxdesk/testdata and the
// fake claude script. They never touch a real tmux server or a real session.

// deskEnv is a Claude environment whose model also has a desk wired to the
// fake tmux.
type deskEnv struct {
	*claudeEnv
	desk    *tmuxdesk.Desk
	tmuxLog string
	panes   string
	env     map[string]string // what the desk sees as its environment (TMUX ...)
	procs   map[int]int       // the pretend process table: pid -> parent pid
	psCalls int               // how many times the process table was read
	list    string            // the file the fake prints for list-sessions
	exist   []string          // the tmux sessions that exist
}

// setSessions says which tmux sessions exist (list-sessions).
func (d *deskEnv) setSessions(names ...string) {
	d.exist = names
	var text string
	for _, n := range names {
		text += n + "\t0\t1\t0\n"
	}
	if err := os.WriteFile(d.list, []byte(text), 0o644); err != nil {
		panic(err)
	}
}

// newDeskEnv builds the environment. Arbor starts outside tmux; tests set
// env["TMUX"] to pretend otherwise.
func newDeskEnv(t *testing.T) *deskEnv {
	t.Helper()
	procgroup.ReopenForTest()
	dir := t.TempDir()
	bin := sharedFakeTmux // written and run once in TestMain, see main_test.go
	d := &deskEnv{
		claudeEnv: newClaudeEnv(t),
		tmuxLog:   filepath.Join(dir, "tmux.log"),
		panes:     filepath.Join(dir, "panes.txt"),
		env:       map[string]string{},
		procs:     map[int]int{},
	}
	t.Setenv("FAKE_TMUX_LOG", d.tmuxLog)
	t.Setenv("FAKE_TMUX_PANES", d.panes)
	d.list = filepath.Join(dir, "list.txt")
	t.Setenv("FAKE_TMUX_LIST", d.list)
	d.setSessions()
	d.setPanes()
	d.desk = tmuxdesk.New()
	d.desk.TmuxBin = bin
	d.desk.ClaudeBin = d.bin
	d.desk.Getenv = func(k string) string { return d.env[k] }
	d.desk.ReadProcessTable = func(context.Context) (map[int]int, error) {
		d.psCalls++
		return d.procs, nil
	}
	d.m.EnableDesk(d.desk)
	return d
}

// setPanes writes the fake's pane list, one "pid<TAB>session" line each.
func (d *deskEnv) setPanes(lines ...string) {
	text := strings.Join(lines, "\n")
	if err := os.WriteFile(d.panes, []byte(text+"\n"), 0o644); err != nil {
		panic(err)
	}
}

// inTmux pretends Arbor runs in the tmux session called own.
func (d *deskEnv) inTmux(t *testing.T, own string) {
	t.Helper()
	d.env["TMUX"] = "/tmp/fake,1,0"
	d.env["TMUX_PANE"] = "%1"
	t.Setenv("FAKE_TMUX_OWN", own) // what display-message answers
}

// tmuxCalls returns every call the fake tmux saw, as argument lists.
func (d *deskEnv) tmuxCalls(t *testing.T) [][]string {
	t.Helper()
	data, err := os.ReadFile(d.tmuxLog)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var calls [][]string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if line != "" {
			calls = append(calls, strings.Split(line, "\x1f"))
		}
	}
	return calls
}

// tmuxCallsNamed returns the calls whose subcommand is name.
func (d *deskEnv) tmuxCallsNamed(t *testing.T, name string) [][]string {
	var out [][]string
	for _, c := range d.tmuxCalls(t) {
		if c[0] == name {
			// Arbor records the pane it starts (new-session -P -F <format>);
			// these tests look at the rest of the call.
			if name == "new-session" && len(c) > 4 && c[2] == "-P" && c[3] == "-F" {
				c = append(append([]string{}, c[:2]...), c[5:]...)
			}
			out = append(out, c)
		}
	}
	return out
}

// interactive makes a session in a user's terminal with this process id.
func interactive(id, name, cwd string, pid int, state, status string) fakeSession {
	return fakeSession{ID: id, Name: name, Cwd: cwd, Kind: "interactive", State: state, Status: status, PID: pid}
}

// hostInTmux makes the pretend machine run pid under a shell under a pane of
// the tmux session called session.
func (d *deskEnv) hostInTmux(session string, panePID, pid int) {
	d.setSessions(append(d.exist, session)...)
	d.procs[panePID] = 1
	d.procs[panePID+1] = panePID // a shell in the pane
	d.procs[pid] = panePID + 1   // claude, started from the shell
	lines := []string{}
	if data, err := os.ReadFile(d.panes); err == nil {
		for _, l := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			if l != "" {
				lines = append(lines, l)
			}
		}
	}
	d.setPanes(append(lines, strconv.Itoa(panePID)+"\t"+session+"\t%"+strconv.Itoa(panePID))...)
}

// fixtureHosts remembers the process id each plain fixture session was given
// (per desk environment), so listing the same session again keeps its pid.
var fixtureHosts = map[*deskEnv]map[string]int{}

// listing makes these sessions the fake's answer. A session with no kind and
// no process id (the plain working/blocked/finished fixtures) is an agent in
// its own tmux session, named after it, as every agent Arbor lists is now.
func (d *deskEnv) listing(sessions ...fakeSession) {
	for i := range sessions {
		s := &sessions[i]
		if s.Kind != "" || s.PID != 0 || strings.HasPrefix(s.ID, "bg") {
			continue // (ids that start with bg are the distractors some tests list beside their agents)
		}
		if fixtureHosts[d] == nil {
			fixtureHosts[d] = map[string]int{}
		}
		pid, ok := fixtureHosts[d][s.ID]
		if !ok {
			n := len(fixtureHosts[d]) + 1
			pid = 70000 + n
			fixtureHosts[d][s.ID] = pid
			d.hostInTmux(s.Name, 60000+10*n, pid)
		}
		s.Kind, s.PID = "interactive", pid
	}
	d.claudeEnv.listing(sessions...)
}

// selectAgent opens the Agents view and moves the cursor onto the row.
func selectAgent(t *testing.T, m *Model, name string) {
	t.Helper()
	goView(m, common.ViewAgents)
	m.agents.Inner().OtherOpen = true // Other starts folded; these tests look inside it
	m.agents.Inner().Cursor, m.agents.Inner().CursorKey = 0, ""
	for i := 0; i < 30; i++ {
		if row, ok := m.agents.CursorRow(); ok && row.Name == name {
			return
		}
		press(m, "j")
	}
	t.Fatalf("could not select %q; rows: %v", name, rowNames(m))
}

// ---- sorting and grouping ----

func TestRowsAreGroupedByProjectInTheOrderTheyStarted(t *testing.T) {
	e := newDeskEnv(t)
	needsA := blocked("a0000005", "needs-a", e.a.Path)
	needsA.Age = 2 * time.Minute
	e.listing(
		finished("a0000001", "old-one", e.a.Path),
		fakeSession{ID: "a0000002", Name: "zeta", Cwd: e.a.Path, State: "working", Status: "idle"},
		working("a0000003", "bravo-work", e.a.Path),
		blocked("a0000004", "needs-b", e.a.Path),
		needsA,
		fakeSession{ID: "a0000006", Name: "stopped-one", Cwd: e.a.Path, State: "stopped", Age: 30 * time.Second},
		working("b0000001", "other-work", e.b.Path),
		blocked("b0000002", "other-need", e.b.Path),
		blocked("c0000001", "elsewhere", "/nowhere/at/all"),
	)
	e.poll(t)
	e.m.agents.Inner().OtherOpen = true // Other starts folded to a count
	got := rowNames(e.m)
	want := []string{
		"## " + e.a.Name,
		"old-one | done",
		"bravo-work | working",
		"needs-a | needs you", "needs-b | needs you",
		"stopped-one | stopped",
		"zeta | idle",
		"## " + e.b.Name,
		"other-work | working",
		"other-need | needs you",
		"## Other",
		"elsewhere | needs you",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("rows:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestRowShowsAgeAndNoTagByDefault(t *testing.T) {
	e := newDeskEnv(t)
	e.listing(working("a0000001", "alpha", e.a.Path))
	e.poll(t)
	for _, r := range e.m.agents.AgentRows() {
		if r.Name == "alpha" {
			if r.Age != "5m" || r.Tag != "" {
				t.Errorf("age=%q tag=%q, want 5m and no tag", r.Age, r.Tag)
			}
			return
		}
	}
	t.Fatal("no alpha row")
}

// ---- tmux mapping ----

func TestTmuxSessionNameBecomesTheRowName(t *testing.T) {
	e := newDeskEnv(t)
	e.hostInTmux("arbor-live-one", 400, 500)
	e.hostInTmux("arbor-live-two", 600, 700)
	e.listing(
		interactive("i0000001", "claude-chose-this", e.a.Path, 500, "working", "busy"),
		interactive("i0000002", "", e.a.Path, 700, "blocked", "waiting"),
		interactive("i0000003", "plain-terminal", e.a.Path, 900, "working", "busy"), // no pane above it
		working("ag000001", "arbor-bg", e.a.Path),
	)
	e.poll(t)
	got := rowNames(e.m)
	for _, want := range []string{
		"arbor-live-one | working", // the tmux name, not Claude's own name
		"arbor-live-two | needs you",
		"plain-terminal | terminal", // not in tmux: faint, no actions
		"arbor-bg | working",
	} {
		if !contains(got, want) {
			t.Errorf("rows lack %q: %v", want, got)
		}
	}
	if contains(got, "claude-chose-this | working") {
		t.Error("a tmux agent kept Claude's own name")
	}
	// One snapshot of the panes and of the process table per poll, however
	// many sessions there are.
	// (The Codex lookup asks list-panes for its own format, once.)
	owners, codex := 0, 0
	for _, c := range e.tmuxCallsNamed(t, "list-panes") {
		if strings.Contains(strings.Join(c, " "), "#{pane_pid}") {
			owners++
		} else {
			codex++
		}
	}
	if owners != 1 || codex != 1 {
		t.Errorf("list-panes ran %d times for pane owners and %d for Codex in one poll, want 1 and 1", owners, codex)
	}
	if e.psCalls != 1 {
		t.Errorf("the process table was read %d times in one poll, want 1", e.psCalls)
	}
}

// Claude Code gives terminal sessions no short id, only a long conversation id.
// Each must still get its own row and its own tmux name.
func TestTerminalSessionsWithoutAnIdAreToldApart(t *testing.T) {
	e := newDeskEnv(t)
	e.hostInTmux("arbor-live-one", 400, 500)
	e.hostInTmux("arbor-live-two", 600, 700)
	one := interactive("", "n1", e.a.Path, 500, "working", "busy")
	one.SessionID = "11111111-aaaa"
	two := interactive("", "n2", e.a.Path, 700, "blocked", "waiting")
	two.SessionID = "22222222-bbbb"
	plain := interactive("", "n3", e.a.Path, 900, "working", "busy") // no pane, no conversation id
	e.hostInTmux("arbor-live-far", 800, 850)
	far := interactive("", "n4", "/nowhere", 850, "working", "busy") // a folder of no project
	far.SessionID = "44444444-dddd"
	e.listing(one, two, plain, far)
	e.poll(t)
	e.m.agents.Inner().OtherOpen = true
	got := rowNames(e.m)
	for _, want := range []string{"arbor-live-one | working", "arbor-live-two | needs you", "n3 | terminal",
		"## Other", "arbor-live-far | working"} {
		if !contains(got, want) {
			t.Errorf("rows lack %q: %v", want, got)
		}
	}
	keys := map[string]bool{}
	for _, r := range e.m.agents.AgentRows() {
		if r.Key == "" || r.Head || keys[r.Key] { // headings have keys of their own
			continue
		}
		keys[r.Key] = true
	}
	if len(keys) != 4 {
		t.Errorf("row keys = %v, want 4 different ones", keys)
	}
}

// The helper agents of a lead run as claude processes below the lead's own
// claude. They must not all pose as the lead's tmux session.
func TestAClaudeStartedByAnotherClaudeIsNotATmuxAgent(t *testing.T) {
	e := newDeskEnv(t)
	e.hostInTmux("arbor-live-one", 400, 500)
	e.procs[510] = 500 // a helper claude, started by the claude in the pane
	e.listing(
		interactive("i0000001", "lead", e.a.Path, 500, "working", "busy"),
		interactive("i0000002", "helper", e.a.Path, 510, "working", "busy"),
	)
	e.poll(t)
	got := rowNames(e.m)
	if !contains(got, "arbor-live-one | working") || !contains(got, "helper | terminal") {
		t.Errorf("rows = %v", got)
	}
}

func TestNoTmuxCallsWhenTmuxIsMissing(t *testing.T) {
	e := newDeskEnv(t)
	e.desk.TmuxBin = filepath.Join(e.dir, "no-such-tmux")
	e.listing(interactive("i0000001", "mine", e.a.Path, 500, "working", "busy"))
	e.poll(t)
	if !contains(rowNames(e.m), "mine | terminal") {
		t.Errorf("rows = %v", rowNames(e.m))
	}
	if e.psCalls != 0 {
		t.Error("the process table was read although tmux is missing")
	}
}

// ---- Enter shows the agent inside Arbor (Revision 13) ----

// noLeaving checks that no key made Arbor leave itself: no switch-client and
// no tmux attach, however Enter was pressed.
func noLeaving(t *testing.T, e *deskEnv) {
	t.Helper()
	for _, c := range e.tmuxCalls(t) {
		if c[0] == "switch-client" || c[0] == "attach-session" || c[0] == "attach" {
			t.Errorf("a key left Arbor: tmux %v", c)
		}
	}
}

func TestEnterOutsideTmuxSaysHowToStartAndNeverAttaches(t *testing.T) {
	e := newDeskEnv(t)
	e.hostInTmux("arbor-live-one", 400, 500)
	e.listing(interactive("i0000001", "x", e.a.Path, 500, "working", "busy"))
	e.poll(t)
	sb := e.useStubSidebar()
	selectAgent(t, e.m, "arbor-live-one")

	for i := 0; i < 2; i++ {
		pressCmd(e.m, "enter")
	}
	if e.m.notice != tmuxdesk.NotInTmuxText || len(sb.toggles) != 0 {
		t.Errorf("notice = %q, toggles %d", e.m.notice, len(sb.toggles))
	}
	noLeaving(t, e)
}

func TestEnterShowsTheAgentBesideArborAndMovesFocusIntoIt(t *testing.T) {
	e := newDeskEnv(t)
	// The owner moved the prefix to Ctrl-a and bound Shift+Tab to "pane to the
	// left"; the message names that, read from tmux.
	t.Setenv("FAKE_TMUX_PREFIX", "C-a")
	t.Setenv("FAKE_TMUX_KEYS", writeKeys(t, "bind-key    -T prefix       BTab                      select-pane -L"))
	e.inTmux(t, "arbor-live-home")
	e.hostInTmux("arbor-live-one", 400, 500)
	e.listing(interactive("i0000001", "x", e.a.Path, 500, "working", "busy"))
	e.poll(t)
	sb := e.useStubSidebar()
	selectAgent(t, e.m, "arbor-live-one")

	// One Enter shows it and moves focus into it (no first step).
	pressCmd(e.m, "enter") // showing is done inside the key press
	want := tmuxdesk.Target{PaneID: "%400", Session: "arbor-live-one", PID: 500}
	if len(sb.toggles) != 1 || sb.toggles[0] != want || sb.programs[0] != tmuxdesk.ProgramClaude {
		t.Fatalf("toggles %+v programs %q, want %+v", sb.toggles, sb.programs, want)
	}
	if sb.focuses != 1 {
		t.Errorf("focus moved %d times, want once", sb.focuses)
	}
	for _, w := range []string{"Ctrl-a Shift+Tab back to the list"} {
		if !strings.Contains(e.m.notice, w) {
			t.Errorf("notice %q lacks %q", e.m.notice, w)
		}
	}
	// The right pane says the same in its hint.
	if view := ansi.Strip(e.m.View()); !strings.Contains(view, "Ctrl-a Shift+Tab") {
		t.Errorf("the right pane does not name the way back:\n%s", view)
	}
	// Enter again puts it back, and the same key puts it back.
	sb.outcome = tmuxdesk.PutBack
	press(e.m, "enter")
	if !strings.Contains(e.m.notice, "back where it came from") || len(sb.toggles) != 2 {
		t.Errorf("enter again: notice %q toggles %d", e.m.notice, len(sb.toggles))
	}
	noLeaving(t, e)
	if e.m.agents.Inner().Stopped {
		t.Error("Arbor stopped itself")
	}
}

// Arbor is its own pane, not its session (a regression): a claude in
// another pane of the session Arbor runs in (Arbor is %1, the agent %400) is
// shown beside Arbor like any other; Arbor's own pane is refused.
func TestEnterOnAnAgentInArborsSessionShowsIt(t *testing.T) {
	e := newDeskEnv(t)
	e.inTmux(t, "arbor-live-home")
	e.hostInTmux("arbor-live-home", 400, 500)
	e.listing(interactive("i0000001", "x", e.a.Path, 500, "working", "busy"))
	e.poll(t)
	sb := e.useStubSidebar()
	selectAgent(t, e.m, "arbor-live-home")
	pressCmd(e.m, "enter")
	want := tmuxdesk.Target{PaneID: "%400", Session: "arbor-live-home", PID: 500}
	if len(sb.toggles) != 1 || sb.toggles[0] != want {
		t.Fatalf("notice = %q, toggles %+v, want %+v", e.m.notice, sb.toggles, want)
	}
	noLeaving(t, e)

	e.env["TMUX_PANE"] = "%400" // the agent's pane is Arbor's own
	pressCmd(e.m, "enter")
	if !strings.Contains(e.m.notice, "Arbor's own pane") || len(sb.toggles) != 1 {
		t.Errorf("Arbor's own pane: notice = %q, toggles %d", e.m.notice, len(sb.toggles))
	}
}

// ---- s and d on a tmux agent ----

// ---- layout ----

// checkScreen fails when the view is not exactly width x height at most.
func checkScreen(t *testing.T, view string, width, height int) {
	t.Helper()
	lines := strings.Split(ansi.Strip(view), "\n")
	if len(lines) != height {
		t.Errorf("view has %d lines, want %d", len(lines), height)
	}
	for i, l := range lines {
		if w := ansi.StringWidth(l); w > width {
			t.Errorf("line %d is %d columns wide", i, w)
		}
	}
}

// ---- Home header ----

// ---- the claude session type is untouched ----

// writeKeys writes a fake "tmux list-keys -T prefix" answer and returns its path.
func writeKeys(t *testing.T, bindings ...string) string {
	t.Helper()
	text := "bind-key -r -T prefix       L  resize-pane -R 2\n" + strings.Join(bindings, "\n") + "\n"
	path := filepath.Join(t.TempDir(), "keys.txt")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestStatusBarNamesTheWayBackAt80Columns(t *testing.T) {
	e := newDeskEnv(t)
	t.Setenv("FAKE_TMUX_PREFIX", "C-b")
	t.Setenv("FAKE_TMUX_KEYS", writeKeys(t, "bind-key    -T prefix       BTab                      select-pane -L"))
	send(e.m, tea.WindowSizeMsg{Width: 80, Height: 24})
	e.inTmux(t, "arbor-live-home")
	e.hostInTmux("arbor-live-w74-long-name", 400, 500)
	e.listing(interactive("i0000001", "x", e.a.Path, 500, "working", "busy"))
	e.poll(t)
	e.useStubSidebar()
	selectAgent(t, e.m, "arbor-live-w74-long-name")
	press(e.m, "enter")
	bar := lastLine(e.m)
	if want := "Ctrl-b Shift+Tab"; !strings.Contains(bar, want) {
		t.Errorf("bar = %q, want it to contain %q", bar, want)
	}
	if ansi.StringWidth(bar) != 80 {
		t.Errorf("the bar is the wrong width (%d): %q", ansi.StringWidth(bar), bar)
	}
}

func TestOwnSessionIsKeptWhenAskingAgainFindsNothing(t *testing.T) {
	e := newDeskEnv(t)
	e.inTmux(t, "arbor-live-home")
	e.listing()
	e.poll(t)
	if e.m.agents.Inner().OwnSession != "arbor-live-home" {
		t.Fatalf("own session = %q", e.m.agents.Inner().OwnSession)
	}
	t.Setenv("FAKE_TMUX_OWN", "") // tmux answers with nothing
	e.poll(t)
	if e.m.agents.Inner().OwnSession != "arbor-live-home" {
		t.Errorf("own session was forgotten: %q", e.m.agents.Inner().OwnSession)
	}
	if n := len(e.tmuxCallsNamed(t, "display-message")); n != 1 {
		t.Errorf("display-message ran %d times in two polls, want 1 (once per run)", n)
	}
}

func TestSessionsWithNeitherIdGetTheirPlaceInTheList(t *testing.T) {
	list := []claudecode.Session{{Name: "a"}, {Name: "b"}, {Name: "c", SessionID: "s"}}
	agentsview.GiveIDs(list, nil)
	if list[0].ID != "term-0" || list[1].ID != "term-1" || list[2].ID != "term-s" {
		t.Errorf("ids = %q %q %q", list[0].ID, list[1].ID, list[2].ID)
	}
}

// ---- starting: what the user is told ----

// After c starts a second agent the cursor is on the new agent, and stays on
// it once Claude Code lists it. (A cursor the user had not moved was placed
// anew on every draw and went back to the first agent once the new one was
// listed, so r or :close pressed then acted on the wrong agent.)
func TestTheCursorStaysOnAJustStartedAgentOnceItIsListed(t *testing.T) {
	e := newDeskEnv(t)
	e.agentRoles(t)
	e.listing(working("a0000001", "first-one", e.a.Path))
	e.setSessions("first-one")
	e.poll(t)
	goView(e.m, common.ViewAgents)
	if row, ok := e.m.agents.CursorRow(); !ok || row.Name != "first-one" {
		t.Fatalf("the cursor starts on %q, want first-one", row.Name)
	}
	pickAgent(t, e.m, "Claude Code (plain)")
	started := only[agentsview.AgentStartedMsg](t, nameAndStart(t, e.m, "second-one"))
	_, next := e.m.Update(started)
	e.setSessions("first-one", "second-one")
	if row, ok := e.m.agents.CursorRow(); !ok || row.TmuxName != "second-one" {
		t.Errorf("after the start the cursor is on %q, want second-one", row.Name)
	}
	e.listing(working("a0000001", "first-one", e.a.Path), working("a0000002", "second-one", e.a.Path))
	feed(e.m, next) // the poll the start asked for lists it
	e.m.View()
	if row, ok := e.m.agents.CursorRow(); !ok || row.TmuxName != "second-one" || row.Session == nil {
		t.Errorf("once listed the cursor is on %q (%v), want the listed second-one; rows %v", row.Name, ok, rowNames(e.m))
	}
}

// A start that lands after the user moved or typed (a slow worktree start, say)
// leaves the cursor on the user's pick: a key or :close typed meanwhile keeps
// acting on that agent. A start the user did not make with c (a specialist
// approval) never takes the cursor either.
func TestALateStartDoesNotTakeTheCursorFromTheUsersPick(t *testing.T) {
	e := newDeskEnv(t)
	e.agentRoles(t)
	e.listing(working("a0000001", "first-one", e.a.Path), working("a0000003", "picked", e.a.Path))
	e.setSessions("first-one", "picked")
	e.poll(t)
	goView(e.m, common.ViewAgents)
	pickAgent(t, e.m, "Claude Code (plain)")
	started := only[agentsview.AgentStartedMsg](t, nameAndStart(t, e.m, "slow-one"))
	selectAgent(t, e.m, "picked") // the user moves while the start is slow
	e.m.Update(started)
	if row, ok := e.m.agents.CursorRow(); !ok || row.Name != "picked" {
		t.Errorf("the landing start took the cursor to %q, want the user's pick", row.Name)
	}

	other := agentsview.AgentStartedMsg{Name: "spec-one", Requested: "spec-one", Dir: e.a.Path, ProjectID: e.a.ID, SpecialistRequest: "req-1"}
	e.m.Update(other)
	if row, ok := e.m.agents.CursorRow(); !ok || row.Name != "picked" {
		t.Errorf("a specialist start took the cursor to %q", row.Name)
	}
}

// c with the name of an agent that keeps it (stopped by a restart, waiting on
// its restart row, case "name kept by a restart row" in agent-tracking.md) starts the new agent as name-2, and the
// start still matches what was saved for the name asked for (a review found it): the cursor lands on the new agent, and an approved specialist that
// was renamed says so.
func TestARenamedStartStillLandsOnItsPick(t *testing.T) {
	e := newDeskEnv(t)
	e.agentRoles(t)
	savedTree(t, e.ws, e.b, func(tm *tree.Manager) {
		n, err := tm.AddAgentNode(tree.RootID, "kept-one", tree.NodeAgent, "")
		if err != nil {
			t.Fatal(err)
		}
		n.ClaudeID, n.Kept, n.AgentRuntime, n.StoppedByRestart = "term-kept", true, tree.RuntimeClaude, true
		n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID, n.ResumeID = "kept-one", "%9", 900, "conv-kept"
	})
	e.listing(working("a0000001", "first-one", e.a.Path))
	e.setSessions("first-one")
	e.poll(t)
	goView(e.m, common.ViewAgents)
	pickAgent(t, e.m, "Claude Code (plain)")
	started := only[agentsview.AgentStartedMsg](t, nameAndStart(t, e.m, "kept-one"))
	if started.Name == "kept-one" || started.Requested != "kept-one" {
		t.Fatalf("started as %q (asked for %q): the kept name was taken", started.Name, started.Requested)
	}
	e.m.Update(started)
	e.setSessions("first-one", started.Name)
	if row, ok := e.m.agents.CursorRow(); !ok || row.TmuxName != started.Name {
		t.Errorf("after the renamed start the cursor is on %q, want %s", row.Name, started.Name)
	}
	// The same start as an approved specialist says it runs under another
	// name than the one approved.
	spec := started
	spec.SpecialistRequest = "req-kept"
	_, cmd := e.m.Update(spec)
	var note string
	for _, msg := range messages(cmd) {
		if m, ok := msg.(agentsview.SpecialistMarkedMsg); ok {
			note = m.Note
		}
	}
	if !strings.Contains(note, "NOT kept-one as approved") {
		t.Errorf("the renamed specialist's note: %q", note)
	}
}

// A project file that can't be read leaves the name as asked (which names
// are kept can't be told) and never holds the start up.
func TestAnUnreadableProjectFileLeavesTheNameAsAsked(t *testing.T) {
	e := newDeskEnv(t)
	e.agentRoles(t)
	path := filepath.Join(e.ws.Home(), "projects", e.b.ID, "session.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil { // damaged: it can't be read
		t.Fatal(err)
	}
	e.poll(t)
	goView(e.m, common.ViewAgents)
	pickAgent(t, e.m, "Claude Code (plain)")
	done := make(chan agentsview.AgentStartedMsg, 1)
	go func() { done <- only[agentsview.AgentStartedMsg](t, nameAndStart(t, e.m, "as-asked")) }()
	select {
	case started := <-done:
		if started.Name != "as-asked" {
			t.Errorf("started as %q, want the name asked for", started.Name)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the start waited on the unreadable project file")
	}
}

func TestAStartedAgentGetsAJumpableRowBeforeClaudeListsIt(t *testing.T) {
	e := newDeskEnv(t)
	e.agentRoles(t)
	pickAgent(t, e.m, "Lead (skip permissions)")
	started := only[agentsview.AgentStartedMsg](t, nameAndStart(t, e.m, "arbor-live-new"))
	_, next := e.m.Update(started)
	for _, want := range []string{"Started arbor-live-new", "stuck? Enter shows it"} {
		if !strings.Contains(e.m.notice, want) {
			t.Errorf("notice %q lacks %q", e.m.notice, want)
		}
	}
	e.setSessions("arbor-live-new") // tmux has it; Claude Code does not list it
	feed(e.m, next)
	goView(e.m, common.ViewAgents)
	if !contains(rowNames(e.m), "arbor-live-new | starting") {
		t.Fatalf("rows = %v", rowNames(e.m))
	}
	if tag := rowTag(e.m, "arbor-live-new"); tag != "skip" {
		t.Errorf("tag = %q", tag)
	}
	// After 15 seconds the row still says "starting" (it is not called "not
	// listed"), warns, and the detail explains.
	st := e.m.agents.Inner().Started["arbor-live-new"]
	st.At = st.At.Add(-20 * time.Second)
	e.m.agents.Inner().Started["arbor-live-new"] = st
	if !contains(rowNames(e.m), "arbor-live-new | starting") || contains(rowNames(e.m), "arbor-live-new | not listed") {
		t.Fatalf("rows = %v", rowNames(e.m))
	}
	selectAgent(t, e.m, "arbor-live-new")
	want := "arbor-live-new is still starting: it is in tmux but Claude Code hasn't listed it yet, so it may be waiting on a prompt"
	if row, _ := e.m.agents.CursorRow(); e.m.agents.UnlistedDetail(row).Reason != want {
		t.Errorf("reason = %q", e.m.agents.UnlistedDetail(row).Reason)
	}
	// Arbor can't tell which pane an unlisted agent is in, so Enter shows
	// nothing (and never leaves Arbor).
	sb := e.useStubSidebar()
	press(e.m, "enter")
	if len(sb.toggles) != 0 || e.m.notice == "" {
		t.Errorf("toggles %d, notice %q", len(sb.toggles), e.m.notice)
	}
	noLeaving(t, e)
	// Once the tmux session is gone the row goes too.
	e.setSessions()
	e.listing()
	e.poll(t)
	if contains(rowNames(e.m), "arbor-live-new | starting") {
		t.Errorf("the row of a gone session stayed: %v", rowNames(e.m))
	}
}

func TestAPlainStartSaysItMayWaitOnAPrompt(t *testing.T) {
	msg := agentsview.StartedNotice(agentsview.AgentStartedMsg{Name: "x"})
	if msg != "Started x; stuck? Enter shows it" {
		t.Errorf("notice = %q", msg)
	}
}
