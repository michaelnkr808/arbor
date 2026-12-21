package app

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/sys/unix"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// writeCommands writes commands.json in the model's Arbor home.
func writeCommands(t *testing.T, m *Model, text string) {
	t.Helper()
	if err := os.WriteFile(m.ws.CommandsPath(), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// openPalette presses ":" and types text, and returns the rows the list
// above the line shows.
func openPalette(m *Model, text string) []string {
	pressK(m, ":")
	typeText(m, text)
	return m.paletteRows(m.line.text)
}

func TestOwnCommandsAreListedAfterTheBuiltIns(t *testing.T) {
	e := newHomeEnv(t, true, keys.DefaultSettings())
	m := e.m
	writeCommands(t, m, `{"version": 1, "commands": [
		{"name": "lint", "about": "Run the linter in the agent's folder", "run": "make lint"},
		{"name": "mcp-sync", "run": "x"}]}`)
	rows := openPalette(m, "lin")
	if len(rows) == 0 || rows[len(rows)-1] != "lint  yours · Run the linter in the agent's folder" {
		t.Errorf("rows = %q", rows)
	}
	pressK(m, "esc")
	// A built-in that matches as well comes first: it is the one Enter runs.
	rows = openPalette(m, "mcp")
	if len(rows) < 2 || !strings.HasPrefix(rows[len(rows)-1], "mcp  ") || !strings.HasPrefix(rows[len(rows)-2], "mcp-sync  yours") {
		t.Errorf("rows = %q", rows)
	}
	if got := m.paletteMatches("mcp"); got[0].own != nil || got[1].own == nil {
		t.Errorf("matches: %q, %q", got[0].name, got[1].name)
	}
	// The whole screen draws the row too.
	if s := m.View(); !strings.Contains(s, "mcp-sync  yours") {
		t.Errorf("the screen lacks the row:\n%s", s)
	}
}

// The file is read again each time the line opens: an edit needs no
// restart, a broken file leaves only the person's commands out with one row
// saying why, and fixing it takes the row away.
func TestOwnCommandsFileIsReadEachTimeTheLineOpens(t *testing.T) {
	e := newHomeEnv(t, true, keys.DefaultSettings())
	m := e.m
	if rows := openPalette(m, "lint"); len(rows) != 0 {
		t.Errorf("no file, rows = %q", rows)
	}
	pressK(m, "esc")
	writeCommands(t, m, `{"version": 1, "commands": [{"name": "lint", "run": "x"}]}`)
	if rows := openPalette(m, "lint"); len(rows) != 1 || rows[0] != "lint  yours" {
		t.Errorf("after the edit, rows = %q", rows)
	}
	pressK(m, "esc")
	writeCommands(t, m, `{"version": 1, "commands": [{"name": "Lint", "run": "x"}]}`)
	rows := openPalette(m, "")
	if len(rows) == 0 || !strings.HasPrefix(rows[0], "commands.json: command 1 (\"Lint\"): a name is lowercase") {
		t.Errorf("rows = %q", rows)
	}
	if len(rows) < 2 || !strings.HasPrefix(rows[len(rows)-1], "home  ") {
		t.Errorf("the built-ins went with the broken file: %q", rows)
	}
	pressK(m, "ctrl+u")
	typeText(m, "lint")
	pressK(m, "enter")
	if !strings.HasPrefix(m.notice, "Unknown command: lint · commands.json: command 1") {
		t.Errorf("notice = %q", m.notice)
	}
	// A built-in's name: that one is left out, the row names it, the rest stay.
	writeCommands(t, m, `{"version": 1, "commands": [{"name": "quit", "run": "x"}, {"name": "lint", "run": "x"}]}`)
	rows = openPalette(m, "lint")
	if len(rows) != 2 || rows[0] != "commands.json: quit is Arbor's own command or the start of one, so yours of that name is left out" || rows[1] != "lint  yours" {
		t.Errorf("rows = %q", rows)
	}
	if got := m.paletteMatches("quit"); got[0].own != nil {
		t.Error("a person's quit came before Arbor's")
	}
}

// Every refusal says why in a true sentence, and a run never starts.
func TestOwnCommandRefusals(t *testing.T) {
	e := newHomeEnv(t, true, keys.DefaultSettings())
	m := e.m
	c := workspace.OwnCommand{Name: "lint", Run: "x", NeedsAgent: true, Timeout: time.Minute}
	dir := t.TempDir()
	agent := func(name string) agentsview.Row {
		return agentsview.Row{AgentRow: ui.AgentRow{Name: name, State: "idle"}, Key: "claude:" + name, ProjectID: e.a.ID}
	}
	withSession := func(name, cwd string) agentsview.Row {
		r := agent(name)
		r.Session = &claudecode.Session{ID: name, SessionID: "conv-" + name, Cwd: cwd}
		return r
	}
	remote := agent("far-one")
	remote.Remote = &agentsview.RemoteRef{Machine: "laptop", ID: "x"}
	recent := agent("old")
	recent.ProjectID = agentsview.RecentKey
	heading := agentsview.Row{AgentRow: ui.AgentRow{Header: true, Name: e.a.Name}, Head: true, ProjectID: e.a.ID}
	for _, tc := range []struct {
		row  agentsview.Row
		ok   bool
		says string
	}{
		{agentsview.Row{}, false, "Not run: put the cursor on an agent first (:lint runs on the agent under the cursor)"},
		{heading, true, "Not run: the cursor is on a heading, and :lint runs on an agent: put the cursor on one"},
		{remote, true, "Not run: the cursor is on laptop's list, and :lint runs only on this computer's agents and projects"},
		{recent, true, "Not run: old has ended (Recent keeps a line about it)"},
		{agent("nowhere"), true, "Not run: Arbor does not know which folder nowhere works in"},
		{withSession("moved", filepath.Join(dir, "gone")), true, "Not run: moved's folder is gone (" + filepath.Join(dir, "gone") + ")"},
	} {
		if _, why := m.ownTargetOn(c, tc.row, tc.ok); why != tc.says {
			t.Errorf("%q: %q, want %q", tc.row.Name, why, tc.says)
		}
	}
	// A project's command on another computer's heading, or on no project.
	p := c
	p.NeedsAgent = false
	if _, why := m.ownTargetOn(p, remote, true); !strings.Contains(why, "laptop's list") {
		t.Errorf("project command on a remote row: %q", why)
	}
	// The agent's facts.
	tg, why := m.ownTargetOn(c, withSession("head", dir), true)
	if why != "" || tg.dir != dir || tg.agent != "head" || tg.conversation != "conv-head" || tg.state != "idle" ||
		tg.project != e.a.Name || tg.projectDir != e.a.Path || tg.shown != "on head" || tg.key != "claude:head" {
		t.Errorf("target = %+v (%q)", tg, why)
	}
	// A row Arbor keeps for an agent that is not running (paused, stopped
	// by a restart) runs in the folder its record keeps.
	paused := agent("resting")
	if got := m.ownAgentDir(paused, &tree.Node{WorktreePath: dir}); got != dir {
		t.Errorf("paused agent's folder = %q", got)
	}
	if got := m.ownAgentDir(paused, &tree.Node{ClaudeCwd: dir}); got != dir {
		t.Errorf("stopped agent's folder = %q", got)
	}
	// On a page the list's row is hidden.
	command(m, "home")
	if !m.pageOpen() {
		t.Fatal("home did not open")
	}
	if _, why := m.ownTargetFor(c); !strings.HasPrefix(why, ":lint works on the agent under the list's cursor, which this page hides") {
		t.Errorf("on a page: %q", why)
	}
}

func TestOwnCommandIsRefusedInTheInbox(t *testing.T) {
	e := newHomeEnv(t, true, keys.DefaultSettings())
	m := e.m
	writeCommands(t, m, `{"version": 1, "commands": [
		{"name": "here", "run": "echo hi > out.txt", "needs_agent": false},
		{"name": "lint", "run": "echo hi > out.txt", "needs_agent": true}]}`)
	command(m, "project "+e.b.Name)
	press(m, "tab")
	if !m.inboxShowing() {
		t.Fatal("Tab did not open the inbox")
	}
	for word, thing := range map[string]string{"here": "project", "lint": "agent"} {
		m.notice = ""
		cmd := command(m, word)
		want := ":" + word + " works on the " + thing + " under the list's cursor, which the Inbox hides: Tab goes back to the list; check the row there, then type it"
		if m.notice != want {
			t.Errorf(":%s in the inbox: notice %q, want %q", word, m.notice, want)
		}
		feed(m, cmd)
		if _, err := os.Stat(filepath.Join(e.b.Path, "out.txt")); err == nil {
			t.Fatalf(":%s ran in the inbox", word)
		}
	}
	press(m, "tab")
	if m.inboxShowing() {
		t.Fatal("Tab did not go back to the list")
	}
	feed(m, command(m, "here"))
	if _, err := os.Stat(filepath.Join(e.b.Path, "out.txt")); err != nil {
		t.Errorf(":here did not run on the list: %v", err)
	}
}

// A command for a project, from the ":" line with an argument: it runs in
// the project's folder, the bottom line says so at once and how it ended,
// and the daily log keeps what it printed.
func TestOwnProjectCommandRunsFromTheLine(t *testing.T) {
	e := newHomeEnv(t, true, keys.DefaultSettings())
	m := e.m
	writeCommands(t, m, `{"version": 1, "commands": [
		{"name": "here", "run": "echo \"$ARBOR_ARG|$ARBOR_PROJECT|$ARBOR_AGENT_NAME|$(pwd)\" > out.txt; echo hello-from-here", "needs_agent": false},
		{"name": "boom", "run": "echo first; echo last-words; exit 4", "needs_agent": false}]}`)
	command(m, "project "+e.b.Name)
	cmd := command(m, "here two words")
	if m.notice != "here: running for "+e.b.Name {
		t.Fatalf("notice = %q", m.notice)
	}
	feed(m, cmd)
	if m.notice != "here: done · hello-from-here · whole output in the daily log" {
		t.Errorf("notice = %q", m.notice)
	}
	b, err := os.ReadFile(filepath.Join(e.b.Path, "out.txt"))
	real, _ := filepath.EvalSymlinks(e.b.Path)
	if err != nil || strings.TrimSpace(string(b)) != "two words|"+e.b.Name+"||"+real {
		t.Errorf("out.txt = %q (%v)", b, err)
	}
	feed(m, command(m, "boom"))
	if m.notice != "boom: failed (exit 4) · last-words · whole output in the daily log" {
		t.Errorf("notice = %q", m.notice)
	}
	log := dailyLog(t, m)
	for _, want := range []string{"here for " + e.b.Name + ": done, its output:", "    hello-from-here", "boom for " + e.b.Name + ": failed (exit 4), its output:", "    first", "    last-words"} {
		if !strings.Contains(log, want) {
			t.Errorf("the log lacks %q:\n%s", want, log)
		}
	}
}

// dailyLog is today's log of the model's Arbor home.
func dailyLog(t *testing.T, m *Model) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(m.ws.Home(), "log", time.Now().Format(workspace.DayLayout)+".md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// confirm asks first: n leaves it, y runs it.
func TestOwnCommandAsksFirst(t *testing.T) {
	e := newHomeEnv(t, true, keys.DefaultSettings())
	m := e.m
	writeCommands(t, m, `{"version": 1, "commands": [{"name": "sure", "run": "touch made", "confirm": true, "needs_agent": false}]}`)
	command(m, "project "+e.b.Name)
	if cmd := command(m, "sure"); m.line.ask == nil || len(m.paletteRows("")) != 0 {
		t.Fatalf("no question: notice %q", m.notice)
	} else if _ = cmd; !strings.Contains(barOf(m), "Run sure for "+e.b.Name+"? y/n") {
		t.Errorf("bar = %q", barOf(m))
	}
	pressK(m, "n")
	if m.line.open() || m.notice != "sure: not run" {
		t.Errorf("after n: line %v notice %q", m.line.open(), m.notice)
	}
	if _, err := os.Stat(filepath.Join(e.b.Path, "made")); err == nil {
		t.Fatal("n ran it")
	}
	command(m, "sure")
	_, cmd := m.Update(keyNamed("y"))
	feed(m, cmd)
	if _, err := os.Stat(filepath.Join(e.b.Path, "made")); err != nil || m.notice != "sure: done (no output)" {
		t.Errorf("after y: notice %q, %v", m.notice, err)
	}
}

// The same command on the same agent (or project) never runs twice at once:
// the second try says so and starts nothing. Quitting ends what runs.
func TestOwnCommandTwiceAtOnceAndQuit(t *testing.T) {
	e := newHomeEnv(t, true, keys.DefaultSettings())
	m := e.m
	writeCommands(t, m, `{"version": 1, "commands": [{"name": "here", "run": "touch ran", "needs_agent": false}]}`)
	command(m, "project "+e.b.Name)
	r := m.ownRunnerOf()
	r.claim("here\x00project:" + e.b.ID) // one is running
	if cmd := command(m, "here"); cmd != nil && len(messages(cmd)) > 0 || m.notice != "here is already running for "+e.b.Name+"; it never runs twice at once there, so nothing started" {
		t.Errorf("notice = %q", m.notice)
	}
	if _, err := os.Stat(filepath.Join(e.b.Path, "ran")); err == nil {
		t.Error("the second try ran")
	}
	command(m, "quit")
	if r.claim("other") {
		t.Error("quitting left the runner taking runs")
	}
}

func TestOwnCommandWhileQuittingSaysArborIsQuitting(t *testing.T) {
	e := newHomeEnv(t, true, keys.DefaultSettings())
	m := e.m
	writeCommands(t, m, `{"version": 1, "commands": [{"name": "here", "run": "touch ran", "needs_agent": false}]}`)
	command(m, "project "+e.b.Name)
	m.ownRunnerOf().stop()
	for _, key := range []string{"here", "here"} {
		if cmd := command(m, key); cmd != nil && len(messages(cmd)) > 0 {
			t.Error("a command was started while quitting")
		}
		if m.notice != "Not run: Arbor is quitting" {
			t.Errorf("notice = %q", m.notice)
		}
		m.notice = ""
	}
	if _, err := os.Stat(filepath.Join(e.b.Path, "ran")); err == nil {
		t.Error("it ran")
	}
}

// Reading the file is cheap enough to do on the UI goroutine each time the
// line opens: the largest file Arbor reads is read and parsed well under a
// frame (16 ms at 60 frames a second), even with the race detector, and an
// unchanged file is not read again at all.
func TestOwnCommandsFileReadsWithinAFrame(t *testing.T) {
	e := newHomeEnv(t, true, keys.DefaultSettings())
	m := e.m
	var b strings.Builder
	b.WriteString(`{"version": 1, "commands": [`)
	for i := 0; b.Len() < 15<<10; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"name": "cmd-%d", "about": "a command of the person's own, number %d", "run": "echo %d", "timeout_seconds": 30}`, i, i, i)
	}
	b.WriteString("]}")
	writeCommands(t, m, b.String())
	// The best of three reads, each of the whole file, so a loaded machine
	// does not fail the test.
	first := time.Hour
	for i := 0; i < 3; i++ {
		m.own.read = false
		start := time.Now()
		m.ownLoad()
		first = min(first, time.Since(start))
	}
	if m.own.problem != "" || len(m.own.cmds) < 50 {
		t.Fatalf("problem %q, %d commands", m.own.problem, len(m.own.cmds))
	}
	if first > 16*time.Millisecond {
		t.Errorf("reading %d bytes took %v", b.Len(), first)
	}
	const n = 50
	start := time.Now()
	for i := 0; i < n; i++ {
		m.ownLoad()
	}
	again := time.Since(start) / n
	if again > time.Millisecond {
		t.Errorf("an unchanged file took %v", again)
	}
	t.Logf("first read of %d bytes: %v; again: %v", b.Len(), first, again)
	// A change of mode alone is seen (a file others may change is refused).
	if err := os.Chmod(m.ws.CommandsPath(), 0o666); err != nil {
		t.Fatal(err)
	}
	if m.ownLoad(); !strings.Contains(m.own.problem, "can be changed by others") || len(m.own.cmds) != 0 {
		t.Errorf("after chmod: %q, %d commands", m.own.problem, len(m.own.cmds))
	}
}

// Every built-in that matches the typed text ranks above every one of the
// person's commands, whatever the scores: ":wt" runs Arbor's worktrees
// though an own "wt-clean" starts with it, ":rs" a built-in (restart and
// worktrees both have r and s in order) though an own "rsync" starts with it.
// Theirs runs on its full name, or as the top row when no built-in matches
// at all.
func TestBuiltInsWinTheMatch(t *testing.T) {
	e := newHomeEnv(t, true, keys.DefaultSettings())
	m := e.m
	writeCommands(t, m, `{"version": 1, "commands": [{"name": "wt-clean", "run": "x"}, {"name": "rsync", "run": "x"}, {"name": "zzlint", "run": "x"}]}`)
	m.ownLoad()
	for word, want := range map[string]string{"wt": "worktrees", "rs": "a built-in", "wt-clean": "wt-clean", "rsync": "rsync", "zzl": "zzlint"} {
		got := m.paletteMatches(word)
		if len(got) == 0 || got[0].name != want && !(want == "a built-in" && got[0].own == nil) {
			names := []string{}
			for _, c := range got {
				names = append(names, c.name)
			}
			t.Errorf(":%s runs %v, want %s first", word, names, want)
			continue
		}
		if mine := got[0].own != nil; mine != (want == word || want == "zzlint") {
			t.Errorf(":%s: own %v", word, mine)
		}
	}
	// Every built-in match comes before the first of theirs.
	got := m.paletteMatches("r")
	seenOwn := false
	for _, c := range got {
		if c.own != nil {
			seenOwn = true
		} else if seenOwn {
			t.Errorf("built-in %s after one of the person's", c.name)
		}
	}
}

// A name that is the start of a built-in's name (or of another spelling) is
// left out like a full clash, with a row naming the built-in.
func TestHalfTypedBuiltInNamesAreLeftOut(t *testing.T) {
	e := newHomeEnv(t, true, keys.DefaultSettings())
	m := e.m
	writeCommands(t, m, `{"version": 1, "commands": [{"name": "clos", "run": "x"}, {"name": "mc", "run": "x"}, {"name": "res", "run": "x"}, {"name": "zzlint", "run": "x"}]}`)
	m.ownLoad()
	if len(m.own.cmds) != 1 || m.own.cmds[0].Name != "zzlint" {
		t.Errorf("commands = %+v", m.own.cmds)
	}
	want := "commands.json: clos (start of close), mc (start of mcp), res (start of " + builtinWord("res") + ") are Arbor's own commands or the start of one of them, so yours of those names are left out"
	if m.own.problem != want {
		t.Errorf("problem = %q\nwant      %q", m.own.problem, want)
	}
	for _, w := range []string{"clos", "mc", "res"} {
		if got := m.paletteMatches(w); len(got) == 0 || got[0].own != nil {
			t.Errorf(":%s runs one of the person's", w)
		}
	}
}

// Shutdown (every way out of Arbor: q, the window closing, SIGTERM) ends a
// running command and whatever it started. The command runs in a session of
// its own, with no terminal to draw a prompt on.
func TestOwnCommandsEndOnShutdownAndHaveNoTerminal(t *testing.T) {
	e := newHomeEnv(t, true, keys.DefaultSettings())
	m := e.m
	writeCommands(t, m, `{"version": 1, "commands": [{"name": "long", "run": "echo $$ > pid; sleep 60 & echo $! > child; if (: </dev/tty) 2>/dev/null; then echo tty > tty; else echo none > tty; fi; wait", "needs_agent": false, "timeout_seconds": 600}]}`)
	command(m, "project "+e.b.Name)
	cmd := command(m, "long")
	if cmd == nil {
		t.Fatalf("not started: %q", m.notice)
	}
	done := make(chan []tea.Msg, 1)
	go func() { done <- messages(cmd) }()
	read := func(name string) string {
		var s string
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			b, _ := os.ReadFile(filepath.Join(e.b.Path, name))
			if s = strings.TrimSpace(string(b)); s != "" {
				return s
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("no %s", name)
		return ""
	}
	pid, _ := strconv.Atoi(read("pid"))
	child, _ := strconv.Atoi(read("child"))
	if got := read("tty"); got != "none" {
		t.Errorf("the command could open a terminal: %q", got)
	}
	if sid, err := unix.Getsid(pid); err != nil || sid != pid {
		t.Errorf("session %d (%v), want its own (%d)", sid, err, pid)
	}
	m.Shutdown()
	var msgs []tea.Msg
	select {
	case msgs = <-done:
	case <-time.After(10 * time.Second): // without the stop the command runs on for its 600 s
		t.Fatal("Shutdown left the command running")
	}
	if len(msgs) != 1 || msgs[0].(ownCmdMsg).line != "long: stopped: Arbor quit (no output)" {
		t.Errorf("msgs = %#v", msgs)
	}
	deadline := time.Now().Add(5 * time.Second)
	for syscall.Kill(child, 0) == nil && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if syscall.Kill(child, 0) == nil {
		_ = syscall.Kill(child, syscall.SIGKILL)
		t.Error("the command's background child outlived Shutdown")
	}
}

// What a script prints reaches the log and the bottom line without control
// or text-direction characters, with keys hidden (the hooks' masking, which
// errs on the side of hiding).
func TestOwnOutputIsCleanedAndMasked(t *testing.T) {
	const c1, bidi = "\xc2\x9b", "\xe2\x80\xae" // an 8-bit CSI and a right-to-left override
	key := "sk-ant-api03-" + strings.Repeat("Ab3", 12)
	hexKey := "sk-or-v1-" + strings.Repeat("0123456789abcdef", 4) // a short prefix and 64 hex digits
	raw := "start" + c1 + "31m " + bidi + "evil\x07 " + key + " " + hexKey + "\nend " + hexKey
	var o ownOutput
	o.Head, o.Total = []byte(raw), int64(len(raw))
	log := ownLogOutput(o, "")
	for _, bad := range []string{c1, bidi, "\x07", key, hexKey, strings.Repeat("0123456789abcdef", 4)} {
		if strings.Contains(log, bad) {
			t.Errorf("the log keeps %q: %q", bad, log)
		}
	}
	for _, keep := range []string{"start", "evil [hidden] [hidden]", "end [hidden]"} {
		if !strings.Contains(log, keep) {
			t.Errorf("the log lacks %q: %q", keep, log)
		}
	}
	line, _ := ownSummary(workspace.OwnCommand{Name: "x"}, ownTarget{shown: "on a"}, ownResult{Out: o})
	for _, bad := range []string{c1, bidi, "\x07", key, hexKey} {
		if strings.Contains(line, bad) {
			t.Errorf("the line keeps %q: %q", bad, line)
		}
	}
	if !strings.Contains(line, "evil [hidden] [hidden]") {
		t.Errorf("line = %q", line)
	}
}

// A command for a project gets no ARBOR_AGENT_ values, its branch neither.
func TestProjectCommandGetsNoAgentValues(t *testing.T) {
	e := newHomeEnv(t, true, keys.DefaultSettings())
	m := e.m
	if out, err := exec.Command("git", "-C", e.b.Path, "init", "-q", "-b", "main").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	writeCommands(t, m, `{"version": 1, "commands": [{"name": "vars", "run": "env | grep '^ARBOR_' | sort > vars.txt", "needs_agent": false}]}`)
	command(m, "project "+e.b.Name)
	feed(m, command(m, "vars"))
	b, err := os.ReadFile(filepath.Join(e.b.Path, "vars.txt"))
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if k, v, _ := strings.Cut(l, "="); strings.HasPrefix(k, "ARBOR_AGENT_") {
			seen++
			if v != "" {
				t.Errorf("%s = %q, want empty", k, v)
			}
		}
	}
	if seen != 7 {
		t.Errorf("%d ARBOR_AGENT_ variables:\n%s", seen, b)
	}
}

// Text that does not fit is never put on the ":" line (nor the "/" line,
// which shares it): a paste past the limit leaves the line as it was and
// says so, a typed character at the limit is not added. And once anything
// that arrived for the line was dropped, Enter runs nothing, for any command
// and for a search, until Ctrl+U empties the line or it closes, whatever
// way the text came. So nothing ever runs with a piece of the text missing.
func TestTheLineNeverRunsCutText(t *testing.T) {
	e := newHomeEnv(t, true, keys.DefaultSettings())
	m := e.m
	writeCommands(t, m, `{"version": 1, "commands": [{"name": "here", "run": "printf %s \"$ARBOR_ARG\" > arg", "needs_agent": false}]}`)
	command(m, "project "+e.b.Name)
	paste := func(s string) { send(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s), Paste: true}) }
	enter := func() { _, cmd := m.Update(keyNamed("enter")); feed(m, cmd) }
	arg := func() (string, bool) {
		b, err := os.ReadFile(filepath.Join(e.b.Path, "arg"))
		_ = os.Remove(filepath.Join(e.b.Path, "arg"))
		return string(b), err == nil
	}
	refusedAtEnter := func(what string) {
		t.Helper()
		if got, ran := arg(); ran {
			t.Errorf("%s: ran with %d characters", what, len(got))
		}
		if m.line.open() || m.notice != "Not run: more text arrived than the line holds (200 characters)" {
			t.Errorf("%s: line open %v, notice %q", what, m.line.open(), m.notice)
		}
	}
	const notPasted = "Not pasted: the line holds at most 200 characters"

	// Onto an empty line: nothing goes on it, the notice shows, Enter runs nothing.
	pressK(m, ":")
	paste(strings.Repeat("x", maxLineRunes+1))
	if m.line.text != "" || m.notice != notPasted || !strings.Contains(m.View(), notPasted) {
		t.Errorf("line %q, notice %q", m.line.text, m.notice)
	}
	enter()
	refusedAtEnter("an empty line after a refused paste")

	// After a command's name: the line keeps only the name, and Enter runs
	// nothing, Backspace or not; the list above the line says why.
	pressK(m, ":")
	typeText(m, "here ")
	paste(strings.Repeat("x", maxLineRunes-len("here ")+1))
	if m.line.text != "here " || m.notice != notPasted {
		t.Errorf("line %q, notice %q", m.line.text, m.notice)
	}
	pressK(m, "backspace")
	typeText(m, " a")
	if rows := m.paletteRows(m.line.text); len(rows) != 1 || !strings.HasPrefix(rows[0], "More text arrived than the line holds") {
		t.Errorf("rows = %q", rows)
	}
	enter()
	refusedAtEnter("a refused paste, then Backspace")

	// Ctrl+U empties the line and takes the mark away: a short command runs.
	pressK(m, ":")
	paste(strings.Repeat("x", maxLineRunes+1))
	pressK(m, "ctrl+u")
	typeText(m, "here short")
	enter()
	if got, ran := arg(); !ran || got != "short" {
		t.Errorf("after Ctrl+U: ran %v with %q", ran, got)
	}

	// A paste that exactly fits goes on whole, and all of it arrives.
	pressK(m, ":")
	typeText(m, "here ")
	fits := strings.Repeat("y", maxLineRunes-len("here "))
	paste(fits)
	if m.line.text != "here "+fits || m.line.dropped {
		t.Errorf("line %q (%d), dropped %v", m.line.text, len(m.line.text), m.line.dropped)
	}
	enter()
	if got, ran := arg(); !ran || got != fits {
		t.Errorf("ran %v with %d characters, want %d", ran, len(got), len(fits))
	}
	// A character typed at the limit is not added, and the line then runs nothing.
	pressK(m, ":")
	typeText(m, "here "+fits+"z")
	if m.line.text != "here "+fits || m.notice != "Not added: the line holds at most 200 characters" {
		t.Errorf("line %q, notice %q", m.line.text, m.notice)
	}
	enter()
	refusedAtEnter("a character typed at the limit")

	// A paste that is not bracketed comes word by word: a word that does not
	// fit is refused, shorter ones after it go in, and Enter runs nothing.
	pressK(m, ":")
	for _, k := range []tea.KeyMsg{burst("here"), {Type: tea.KeySpace}, burst(strings.Repeat("w", maxLineRunes)), {Type: tea.KeySpace}, burst("short")} {
		send(m, k)
	}
	if m.line.text != "here  short" {
		t.Errorf("line %q", m.line.text)
	}
	enter()
	refusedAtEnter("a word-by-word paste with a word too long")

	// The "/" search line has the same rule.
	pressK(m, "/")
	paste(strings.Repeat("x", maxLineRunes+1))
	if m.line.text != "" || m.notice != notPasted {
		t.Errorf("search line %q, notice %q", m.line.text, m.notice)
	}
	enter()
	refusedAtEnter("a search after a refused paste")
}

// ":", a command, its text and Enter can arrive as one burst from the list
// (keyburst.go types the text one key at a time). When the text overflowed,
// the burst's own Enter runs nothing; a burst that fits runs as typed.
func TestABurstThatOverflowsTheLineRunsNothing(t *testing.T) {
	e := newHomeEnv(t, true, keys.DefaultSettings())
	m := e.m
	writeCommands(t, m, `{"version": 1, "commands": [{"name": "here", "run": "printf %s \"$ARBOR_ARG\" > arg", "needs_agent": false}]}`)
	command(m, "project "+e.b.Name)
	oneBurst := func(keys ...tea.KeyMsg) {
		var cmds []tea.Cmd
		for _, k := range keys {
			_, c := m.Update(k)
			cmds = append(cmds, c)
		}
		if m.burstGroup.on {
			_, c := m.Update(burstFlushMsg{seq: m.burstGroup.seq})
			cmds = append(cmds, c)
		}
		for _, c := range cmds {
			feed(m, c)
		}
		m.View()
	}
	argFile := filepath.Join(e.b.Path, "arg")
	oneBurst(burst(":here"), tea.KeyMsg{Type: tea.KeySpace}, burst(strings.Repeat("x", 300)), tea.KeyMsg{Type: tea.KeyEnter})
	if b, err := os.ReadFile(argFile); err == nil {
		t.Errorf("the burst ran here with %d characters", len(b))
	}
	if m.line.open() || m.notice != "Not run: more text arrived than the line holds (200 characters)" {
		t.Errorf("line open %v, notice %q", m.line.open(), m.notice)
	}
	// A burst that fits runs.
	oneBurst(burst(":here"), tea.KeyMsg{Type: tea.KeySpace}, burst("fits"), tea.KeyMsg{Type: tea.KeyEnter})
	if b, err := os.ReadFile(argFile); err != nil || string(b) != "fits" {
		t.Errorf("a burst that fits: %q %v (notice %q)", b, err, m.notice)
	}
	// And a fast ":restart" Enter of Arbor's own still runs.
	oneBurst(burst(":restart"), tea.KeyMsg{Type: tea.KeyEnter})
	if m.line.open() || strings.HasPrefix(m.notice, "Not run: more text") || strings.HasPrefix(m.notice, "Unknown command") {
		t.Errorf(":restart in one burst: line open %v, notice %q", m.line.open(), m.notice)
	}
}

// The docs' examples (your-commands.md) hold: "lin" runs an own lint, as no
// built-in matches it, and "tests" typed in full runs an own tests.
func TestTheDocsExamplesRunTheirs(t *testing.T) {
	e := newHomeEnv(t, true, keys.DefaultSettings())
	m := e.m
	writeCommands(t, m, `{"version": 1, "commands": [{"name": "lint", "run": "make lint"}, {"name": "tests", "run": "go test ./... $ARBOR_ARG", "timeout_seconds": 600}]}`)
	m.ownLoad()
	if m.own.problem != "" {
		t.Fatalf("problem = %q", m.own.problem)
	}
	for word, want := range map[string]string{"lin": "lint", "tests": "tests"} {
		if got := m.paletteMatches(word); len(got) == 0 || got[0].name != want || got[0].own == nil {
			t.Errorf(":%s does not run the person's %s", word, want)
		}
	}
}

// The output is cut to its start and its end before the masking runs; the
// partial line at each edge of the cut goes too, so a key lying across an
// edge never leaves a readable piece in the log or on the bottom line.
func TestOwnOutputDropsThePartialLinesAtTheCut(t *testing.T) {
	headKey := "AKIAABCDEFGHIJKLMNOP"                      // AWS shape: hidden whole, not when cut short
	tailKey := "sk-ant-api03-" + strings.Repeat("Ab3", 12) // its last 20 characters alone look like nothing
	var b strings.Builder
	b.WriteString("first\n")
	for b.Len() < ownHeadMax-12 {
		b.WriteString("h\n")
	}
	for b.Len() < ownHeadMax-12 {
		b.WriteString("h")
	}
	b.WriteString(headKey) // the head ends 12 characters into it
	b.WriteString("\n" + strings.Repeat("m\n", 5000))
	tailPiece := tailKey[len(tailKey)-20:]
	end := "\nLAST\n"
	filler := strings.Repeat("t\n", (ownTailMax-20-1-len(end))/2)
	filler += strings.Repeat("t", ownTailMax-20-1-len(end)-len(filler))
	b.WriteString(tailKey + "\n" + filler + end) // the tail starts 20 characters before the key's end
	c := &ownCapture{}
	c.add([]byte(b.String()))
	o := c.result()
	if o.whole() || !strings.Contains(string(o.Head), headKey[:12]) || !strings.HasSuffix(string(o.Head), headKey[:12]) {
		t.Fatalf("the head does not end inside the key: %q", string(o.Head[len(o.Head)-30:]))
	}
	if !strings.Contains(string(o.Tail), tailPiece) || strings.Contains(string(o.Tail), tailKey) {
		t.Fatalf("the tail does not start inside the key: %q", string(o.Tail[:40]))
	}
	log := ownLogOutput(o, "")
	for _, piece := range []string{headKey[:12], tailPiece} {
		if strings.Contains(log, piece) {
			t.Errorf("the log keeps %q", piece)
		}
	}
	if !strings.Contains(log, "first") || !strings.Contains(log, "LAST") || !strings.Contains(log, " bytes left out …") {
		t.Errorf("log lacks its start, end or the gap line")
	}
	if l := o.lastLine(); l != "LAST" {
		t.Errorf("last line %q", l)
	}
}

// Shutdown ends the person's commands as its very first step, so nothing a
// later step waits on (a save under the project's lock, a pause settling)
// can keep them running.
func TestShutdownEndsOwnCommandsFirst(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "host_tree.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "Shutdown" || fn.Recv == nil {
			continue
		}
		name := ""
		if es, ok := fn.Body.List[0].(*ast.ExprStmt); ok {
			if call, ok := es.X.(*ast.CallExpr); ok {
				if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
					name = sel.Sel.Name
				}
			}
		}
		if name != "ownCmdsQuit" {
			t.Errorf("Shutdown's first step is not m.ownCmdsQuit() (line %d)", fset.Position(fn.Body.List[0].Pos()).Line)
		}
		return
	}
	t.Fatal("no Shutdown in host_tree.go")
}
