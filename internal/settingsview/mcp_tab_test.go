package settingsview

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/mcpview"
	"github.com/michaelnkr808/arbor/internal/testkit"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// testClaudeRoot is the run's temp folder: the stand-in for Claude Code's
// folder, CLAUDE_CONFIG_DIR and HOME are all inside it.
var testClaudeRoot string

// TestMain keeps the MCP tab away from the owner's own Claude files: the
// tab's CLAUDE_CONFIG_DIR is an empty folder of the run (a test that needs
// one gives its own), the environment points there too, and git is never
// asked for worktrees.
func TestMain(m *testing.M) {
	unhide := testkit.HideFromPath("claude", "codex", "opencode", "grok", "agy", "muse")
	tmp, err := os.MkdirTemp("", "arbtest-settingsview")
	if err != nil {
		panic(err)
	}
	testClaudeRoot = tmp
	for env, dir := range map[string]string{"CLAUDE_CONFIG_DIR": "claude-config", "HOME": "home"} {
		path := filepath.Join(tmp, dir)
		if err := os.MkdirAll(path, 0o700); err != nil {
			panic(err)
		}
		os.Setenv(env, path)
	}
	claudeConfigDir = func() string { return filepath.Join(tmp, "claude-config") }
	mcpWorktrees = nil
	// The MCP tests run the page's background commands, the Codex login
	// check among them: no test starts the real codex.
	common.CodexStatus = func() string { return "codex not found on PATH" }
	mcpTailGap = 0
	mcpAnswerHold = 0 // a y counts at once; TestMCPTabYWaitsForTheQuestion has the hold
	code := m.Run()
	unhide()
	os.RemoveAll(tmp)
	os.Exit(code)
}

// The file the tab reads Claude Code's servers from is inside the run's temp
// folder.
func TestTheClaudeReaderStaysInTheTempFolder(t *testing.T) {
	h := &fakeHost{}
	home, _ := os.UserHomeDir()
	for _, path := range []string{mcpview.ClaudeFile(claudeConfigDir(), h.UserHome()), mcpview.ClaudeFile(os.Getenv("CLAUDE_CONFIG_DIR"), home), mcpview.ClaudeFile("", home)} {
		if !strings.HasPrefix(path, testClaudeRoot+string(filepath.Separator)) {
			t.Fatalf("Claude's file %s is outside the test's temp folder %q", path, testClaudeRoot)
		}
	}
}

// mcpEnv is an Arbor home with one project, a Claude config folder of its
// own, and the page on the MCP tab. After every key a frame is drawn at
// w x hgt, as the app draws one, and the background read is run to its end.
type mcpEnv struct {
	t       *testing.T
	ws      *workspace.Workspace
	fake    *fakeWS
	h       *fakeHost
	s       *State
	proj    workspace.Project
	claude  string // the stand-in CLAUDE_CONFIG_DIR
	changes int
	w, hgt  int
	frame   string // the last frame of the right pane, without colours
	list    string // the last frame of the list, without colours (oldDraw)
}

func newMCPEnv(t *testing.T, list string) *mcpEnv {
	t.Helper()
	home := t.TempDir()
	e := &mcpEnv{t: t, ws: workspace.Open(home), claude: t.TempDir(), w: 100, hgt: 60}
	was := claudeConfigDir
	claudeConfigDir = func() string { return e.claude }
	t.Cleanup(func() { claudeConfigDir = was })
	p, err := e.ws.AddProject(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e.proj = p
	if list != "" {
		if err := os.WriteFile(e.ws.MCPPath(), []byte(list), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	e.fake = &fakeWS{home: home, onChange: func() { e.changes++ }}
	e.h = &fakeHost{ws: e.fake}
	e.s = newState(t, e.h, nil)
	e.s.Enter(e.h)
	e.s.ShowMCP(e.h)
	e.settle()
	return e
}

// settle runs the commands the page asked for (the read of Claude's files)
// and draws a frame.
func (e *mcpEnv) settle() {
	e.t.Helper()
	run(e, e.s.CodexCheckCmd())
	e.draw()
}

func run(e *mcpEnv, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			run(e, c)
		}
	default:
		e.s.Update(e.h, msg)
	}
}

func (e *mcpEnv) draw() { e.frame = ansi.Strip(e.s.Detail(e.h, e.w, e.hgt)) }

// reload reads the lists again, as opening the tab does.
func (e *mcpEnv) reload() {
	e.s.reloadMCPTab(e.h)
	e.settle()
}

// claudeHas writes the stand-in .claude.json with these user servers.
func (e *mcpEnv) claudeHas(servers string) {
	e.t.Helper()
	if err := os.WriteFile(filepath.Join(e.claude, ".claude.json"), []byte(`{"mcpServers": `+servers+`}`), 0o600); err != nil {
		e.t.Fatal(err)
	}
}

// to puts the cursor on the row whose text starts with prefix.
func (e *mcpEnv) to(prefix string) {
	e.t.Helper()
	for i, r := range e.s.mcpRows() {
		if strings.HasPrefix(r.Text, prefix) {
			*e.s.TabCursor(TabMCP) = i
			e.draw()
			return
		}
	}
	e.t.Fatalf("no row %q in %v", prefix, mcpRowTexts(e.s))
}

func (e *mcpEnv) keys(ks ...string) {
	e.t.Helper()
	for _, k := range ks {
		cmd, _ := e.s.HandleKey(e.h, press(k))
		if e.s.page.mcp.enterPending {
			run(e, cmd)
		}
		e.settle()
	}
}

// server is the server of that name as a start reads it.
func (e *mcpEnv) server(name string) (workspace.MCPServer, bool) {
	for _, sv := range e.ws.LoadMCP().Servers {
		if sv.Name == name {
			return sv, true
		}
	}
	return workspace.MCPServer{}, false
}

// shown is everything the right pane holds, unwrapped: the open pick or
// question whole, or the selected row's detail.
func (e *mcpEnv) shown() string {
	if e.s.page.mcp.mode != mcpBrowse {
		title, body, question, keys := e.s.mcpOpenParts()
		return strings.Join(append(append([]string{title}, body...), question, keys), "\n")
	}
	d := e.s.mcpDetail()
	return strings.Join(append([]string{d.Title, d.Value, d.Problem, d.Explain, d.Question, d.Keys}, d.Extra...), "\n")
}

// question is the open question ("" for none).
func (e *mcpEnv) question() string {
	if e.s.page.mcp.mode != mcpAsk {
		return ""
	}
	_, _, q, _ := e.s.mcpOpenParts()
	return q
}

// endsWith reports whether the last frame ends with text, however it is
// wrapped.
func (e *mcpEnv) endsWith(text string) bool {
	return strings.HasSuffix(strings.Join(strings.Fields(e.frame), " "), text)
}

func mcpRowTexts(s *State) []string {
	var out []string
	for _, r := range s.mcpRows() {
		out = append(out, r.Text)
	}
	return out
}

const twoServers = `{"version": 1, "servers": {
  "gh": {"all": true, "server": {"command": "gh-mcp", "args": ["--token", "sekret-one"], "env": {"GH_TOKEN": "sekret-two"}}},
  "remote": {"all": false, "server": {"type": "http", "url": "https://h.example/mcp?key=sekret-three", "oauth": {"clientId": "c", "extra": 1}}}}}`

// The tab shows each server in the very lines arbor mcp prints, masked.
func TestMCPTabShowsTheCLIsLinesMasked(t *testing.T) {
	e := newMCPEnv(t, twoServers)
	cfg := e.ws.LoadMCP()
	names := map[string]string{e.proj.ID: e.proj.Name}
	for _, sv := range cfg.Servers {
		e.to(sv.Name + ":")
		want := mcpview.ServerLines(sv.Name, sv.Def, mcpview.WhereOn(sv.MCPEntry, names), nil)
		if got := e.s.mcpDetail().Extra; strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("%s:\n got  %q\n want %q", sv.Name, got, want)
		}
		all := e.s.List(120, 40) + e.s.Detail(e.h, 120, 60)
		for _, secret := range []string{"sekret-one", "sekret-two", "sekret-three"} {
			if strings.Contains(all, secret) {
				t.Errorf("%s shows %s:\n%s", sv.Name, secret, all)
			}
		}
	}
	// The field left out inside oauth is named in the list too.
	e.to("remote:")
	if !strings.Contains(e.shown(), "left out, Claude Code does not document it: oauth.extra") {
		t.Errorf("left-out oauth field not named:\n%s", e.shown())
	}
	if !strings.Contains(strings.Join(mcpRowTexts(e.s), "\n"), "Add a server: press a") {
		t.Errorf("no footer for adding: %v", mcpRowTexts(e.s))
	}
}

// Off, on (after a y/n naming where and what it runs), a new place and
// remove: each goes through ChangeMCP once, and says what the CLI says.
func TestMCPTabActionsGoThroughTheOneWritePath(t *testing.T) {
	e := newMCPEnv(t, twoServers)
	e.to("gh:")
	e.keys(" ")
	if sv, _ := e.server("gh"); mcpview.IsOn(sv.MCPEntry, nil) || !sv.All || e.changes != 1 || !strings.Contains(e.h.notice, "gh is now off. Claude agents Arbor starts or restarts from now on don't get it") {
		t.Fatalf("off: %+v, %d changes, %q", sv.MCPEntry, e.changes, e.h.notice)
	}
	// Space on it again asks y/n, naming where it will run and what it runs.
	e.to("gh:")
	e.keys(" ")
	if e.question() != "Turn gh on for all projects? y/n" || !strings.Contains(e.shown(), "runs: gh-mcp") || strings.Contains(e.frame, "sekret") {
		t.Fatalf("no y/n before on:\n%s", e.shown())
	}
	e.keys("n")
	if sv, _ := e.server("gh"); mcpview.IsOn(sv.MCPEntry, nil) || e.changes != 1 {
		t.Fatal("n turned it on")
	}
	e.to("gh:")
	e.keys(" ", "y")
	if sv, _ := e.server("gh"); !sv.All || sv.Off || e.changes != 2 || !strings.Contains(e.h.notice, "gh is now on for all projects. Claude agents Arbor starts or restarts from now on get it") {
		t.Fatalf("on: %+v, %d changes, %q", sv.MCPEntry, e.changes, e.h.notice)
	}
	// w: the picker starts on the place it has (every agent); j picks the
	// project, and a y/n follows.
	e.to("gh:")
	e.keys("w")
	if !strings.Contains(e.shown(), "Where should gh go?") || !e.s.CapturesKeys() || e.s.page.mcp.open.pick != 0 {
		t.Fatalf("no picker, or not on the place it has:\n%s", e.shown())
	}
	e.keys("j", "enter")
	if e.question() != "Turn gh on for "+e.proj.Name+"? y/n" || e.changes != 2 {
		t.Fatalf("no y/n after the pick: %q", e.question())
	}
	e.keys("y")
	sv, _ := e.server("gh")
	if sv.All || !sv.Projects[e.proj.ID] || e.changes != 3 || !strings.Contains(e.h.notice, "gh is now on for "+e.proj.Name+". Claude agents Arbor starts or restarts from now on get it") {
		t.Fatalf("project: %+v, %d changes, %q", sv.MCPEntry, e.changes, e.h.notice)
	}
	// The picker starts on the project it is on; k, Enter, y: every agent.
	e.to("gh:")
	e.keys("w")
	if e.s.page.mcp.open.pick != 1 {
		t.Fatalf("picker starts at %d", e.s.page.mcp.open.pick)
	}
	e.keys("k", "enter", "y")
	if sv, _ := e.server("gh"); !sv.All || len(sv.Projects) != 0 || e.changes != 4 {
		t.Fatalf("every agent: %+v, %d changes", sv.MCPEntry, e.changes)
	}
	// Esc in the picker changes nothing.
	e.to("gh:")
	e.keys("w", "j", "esc")
	if e.changes != 4 {
		t.Fatalf("esc wrote: %d changes", e.changes)
	}
	// d asks; n leaves it, y removes it.
	e.to("gh:")
	e.keys("d")
	if q := e.question(); q != "Remove gh from Arbor's list? y/n" {
		t.Fatalf("question %q", q)
	}
	e.keys("n")
	if _, ok := e.server("gh"); !ok || e.changes != 4 {
		t.Fatal("n removed it")
	}
	e.to("gh:")
	e.keys("d", "y")
	if _, ok := e.server("gh"); ok || e.changes != 5 || !strings.Contains(e.h.notice, "Removed gh. Claude agents Arbor starts or restarts from now on don't get it") {
		t.Fatalf("y: %d changes, %q", e.changes, e.h.notice)
	}
	// The definition of the other server was never touched.
	if sv, _ := e.server("remote"); !strings.Contains(string(sv.Server), "sekret-three") {
		t.Fatalf("remote changed: %s", sv.Server)
	}
}

// Off then on puts a server back exactly where it was, exceptions
// included; the picker's highlight is that place.
func TestMCPTabOffThenOnKeepsThePlace(t *testing.T) {
	e := newMCPEnv(t, "")
	other, err := e.ws.AddProject(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	list := `{"version": 1, "servers": {"s": {"all": true, "projects": {"` + e.proj.ID + `": false}, "server": {"command": "srv"}}}}`
	if err := os.WriteFile(e.ws.MCPPath(), []byte(list), 0o600); err != nil {
		t.Fatal(err)
	}
	e.reload()
	want := "on for all projects except " + e.proj.Name
	e.to("s:")
	e.keys(" ")
	if sv, _ := e.server("s"); mcpview.IsOn(sv.MCPEntry, nil) || len(e.ws.LoadMCP().For(other.ID)) != 0 {
		t.Fatalf("not off: %+v", sv.MCPEntry)
	}
	e.to("s:")
	if !strings.Contains(mcpRowTexts(e.s)[e.s.page.cursors[TabMCP]], "off ("+want+" when turned on)") {
		t.Fatalf("the row does not say where it goes back: %v", mcpRowTexts(e.s))
	}
	e.keys("w")
	if c := e.s.page.mcp.open; c.choices[c.pick].label != "As it was: "+want {
		t.Fatalf("the picker's highlight is %q", c.choices[c.pick].label)
	}
	e.keys("esc", " ")
	if e.question() != "Turn s "+want+"? y/n" {
		t.Fatalf("question %q", e.question())
	}
	e.keys("y")
	sv, _ := e.server("s")
	if !sv.All || sv.Off || sv.Projects[e.proj.ID] || len(sv.Projects) != 1 {
		t.Fatalf("not back where it was: %+v", sv.MCPEntry)
	}
	if len(e.ws.LoadMCP().For(e.proj.ID)) != 0 || len(e.ws.LoadMCP().For(other.ID)) != 1 {
		t.Fatal("on reached the project it skips, or missed the other")
	}
}

// Taking over one of Claude's user servers: shown masked with the count, s
// shows everything once, nothing but y passes, and it is saved off with the
// warning; the name is marked while Claude's copy is there, and turning it on
// asks y/n with the same warning.
func TestMCPTabTakeOver(t *testing.T) {
	e := newMCPEnv(t, "")
	e.claudeHas(`{"theirs": {"command": "their-mcp", "args": ["--api-key", "sekret-four"], "env": {"K": "sekret-five"}}}`)
	e.reload()
	for _, key := range []string{"n", "enter", " ", "Y", "esc", "t"} {
		e.to("theirs (")
		e.keys("t")
		if !strings.Contains(e.question(), "2 values are hidden above. y/n, or s to see everything first") || strings.Contains(e.frame, "sekret") {
			t.Fatalf("the question:\n%s", e.frame)
		}
		e.keys(key)
		if _, ok := e.server("theirs"); ok || e.changes != 0 {
			t.Fatalf("%q took it over", key)
		}
	}
	e.to("theirs (")
	e.keys("t", "s")
	if !strings.Contains(e.shown(), "sekret-four") || !strings.Contains(e.shown(), "sekret-five") || strings.Contains(e.question(), "s to see") {
		t.Fatalf("s did not show everything:\n%s", e.shown())
	}
	e.keys("s") // a second s is a no, as on the terminal
	if _, ok := e.server("theirs"); ok || e.s.CapturesKeys() {
		t.Fatal("a second s took it over or left the question open")
	}
	e.to("theirs (")
	e.keys("t", "y")
	sv, ok := e.server("theirs")
	if !ok || mcpview.IsOn(sv.MCPEntry, nil) || !sv.All || e.changes != 1 {
		t.Fatalf("not saved off, on for all when turned on: %+v %v", sv.MCPEntry, ok)
	}
	for _, w := range []string{"saved off", "Claude Code still has its own copy of theirs", "an agent gets one of the two, and which one is not known", "claude mcp remove theirs"} {
		if !strings.Contains(e.h.notice, w) {
			t.Errorf("notice lacks %q: %s", w, e.h.notice)
		}
	}
	var marked bool
	for _, r := range e.s.mcpRows() {
		marked = marked || strings.HasPrefix(r.Text, "theirs:") && r.Tag == "also in Claude Code"
	}
	if !marked {
		t.Fatalf("not marked: %+v", e.s.mcpRows())
	}
	var given map[string]json.RawMessage
	_ = json.Unmarshal(sv.Server, &given)
	if string(given["command"]) != `"their-mcp"` {
		t.Fatalf("kept %s", sv.Server)
	}

	// The first turn-on asks y/n with the warning while the clash lasts.
	e.to("theirs:")
	e.keys(" ")
	if !strings.Contains(e.shown(), "which one is not known") || !strings.Contains(e.shown(), "runs: their-mcp") || e.question() != "Turn theirs on for all projects? y/n" {
		t.Fatalf("no warning on:\n%s", e.shown())
	}
	e.keys("n")
	if sv, _ := e.server("theirs"); mcpview.IsOn(sv.MCPEntry, nil) {
		t.Fatal("n turned it on")
	}
	e.to("theirs:")
	e.keys(" ", "y")
	if sv, _ := e.server("theirs"); !mcpview.IsOn(sv.MCPEntry, nil) {
		t.Fatal("y did not turn it on")
	}
	// Once Claude's copy is gone: no mark, and on asks without the warning.
	e.claudeHas("{}")
	e.reload()
	e.to("theirs:")
	e.keys(" ") // off
	e.to("theirs:")
	e.keys(" ")
	if strings.Contains(e.shown(), "which one is not known") || e.question() == "" {
		t.Fatalf("the y/n is wrong with no clash:\n%s", e.shown())
	}
	e.keys("y")
	for _, r := range e.s.mcpRows() {
		if r.Tag == "also in Claude Code" {
			t.Fatalf("still marked: %+v", r)
		}
	}
}

// A server of a project's .mcp.json comes with the repository: the tab says
// so and never claims Claude Code runs it; a take-over warns that Arbor's
// agents would get it without Claude Code's question, places it on that
// project only, and its first turn-on asks y/n naming the project and what
// it runs.
func TestMCPTabTakeOverFromAProjectFile(t *testing.T) {
	e := newMCPEnv(t, "")
	file := filepath.Join(e.proj.Path, ".mcp.json")
	if err := os.WriteFile(file, []byte(`{"mcpServers": {"repo": {"command": "repo-mcp", "args": ["--key", "sekret-six"]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	e.reload()
	e.to("repo (")
	row := mcpRowTexts(e.s)[e.s.page.cursors[TabMCP]]
	if !strings.Contains(row, "a file in the repository") || !strings.Contains(row, e.proj.Name) {
		t.Fatalf("the row does not say where it is defined: %q", row)
	}
	d := e.s.mcpDetail()
	if !strings.Contains(d.Explain, "Claude Code asks before it runs this one") || strings.Contains(d.Explain, "starts this server") {
		t.Fatalf("the detail claims what is not known: %q", d.Explain)
	}
	e.keys("t")
	for _, w := range []string{"comes from a file in the repository", "Claude Code would ask before running it", "Arbor's agents get it without that question", "on for " + e.proj.Name + " when turned on"} {
		if !strings.Contains(e.shown(), w) {
			t.Errorf("the take-over lacks %q:\n%s", w, e.shown())
		}
	}
	e.keys("y")
	sv, ok := e.server("repo")
	if !ok || !sv.Off || sv.All || len(sv.Projects) != 1 || !sv.Projects[e.proj.ID] {
		t.Fatalf("not saved off on that project only: %+v", sv.MCPEntry)
	}
	e.to("repo:")
	e.keys(" ")
	if e.question() != "Turn repo on for "+e.proj.Name+"? y/n" || !strings.Contains(e.shown(), "runs: repo-mcp --key ••••") || strings.Contains(e.frame, "sekret") {
		t.Fatalf("the first turn-on did not ask with the place and the program:\n%s", e.shown())
	}
	e.keys("y")
	if sv, _ := e.server("repo"); sv.Off || sv.All || !sv.Projects[e.proj.ID] {
		t.Fatalf("on: %+v", sv.MCPEntry)
	}
}

// A server Arbor already has is not taken over again; a definition Arbor's
// check refuses, or a name Arbor can't keep, is not taken over at all, and
// the row says why before any question.
func TestMCPTabTakeOverRefusals(t *testing.T) {
	e := newMCPEnv(t, twoServers)
	e.claudeHas(`{"gh": {"command": "x"}, "bad": {"command": "x", "Command": "y"}, "esc\u001b[31mred": {"command": "x"}}`)
	e.reload()
	e.to("gh (")
	e.keys("t")
	if e.s.CapturesKeys() || !strings.Contains(e.h.notice, "already") {
		t.Fatalf("took over a name Arbor has: %q", e.h.notice)
	}
	e.to("bad (")
	e.keys("t")
	if e.s.CapturesKeys() || !strings.Contains(e.h.notice, "can't take bad over") {
		t.Fatalf("took over a refused definition: %q", e.h.notice)
	}
	e.to("esc")
	if p := e.s.mcpDetail().Problem; !strings.Contains(p, "can't take it over") || !strings.Contains(p, "letters, digits") {
		t.Fatalf("the row does not say the name can't be kept: %q", p)
	}
	e.keys("t")
	if e.s.CapturesKeys() || !strings.Contains(e.h.notice, "letters, digits") || strings.Contains(e.h.notice, "\x1b") {
		t.Fatalf("a name Arbor can't keep got a question: %q", e.h.notice)
	}
	if e.changes != 0 {
		t.Fatalf("%d changes", e.changes)
	}
}

// On a small pane the question stays on its last line, with the lines above
// it cut and marked; y works then. Too small for the question: the pane says
// to make the window taller and y saves nothing. After s, the long
// definition scrolls with marks.
func TestMCPTabQuestionStaysOnScreen(t *testing.T) {
	e := newMCPEnv(t, "")
	args := `"--api-key", "sekret-a"`
	for i := 0; i < 30; i++ {
		args += `, "--flag-` + strings.Repeat("x", i) + `"`
	}
	e.claudeHas(`{"theirs": {"command": "their-mcp", "args": [` + args + `], "env": {"A": "sekret-b", "B": "sekret-c"}}}`)
	e.reload()
	e.w, e.hgt = 46, 18 // the right pane of an 80x24 window
	e.to("theirs (")
	e.keys("t")
	if !e.endsWith("y/n, or s to see everything first") {
		t.Fatalf("the question is not the last line:\n%s", e.frame)
	}
	if !strings.Contains(e.frame, "3 values are hidden above") || !strings.Contains(e.frame, "more below") {
		t.Fatalf("the count or the mark is missing:\n%s", e.frame)
	}
	if n := strings.Count(e.frame, "\n") + 1; n > e.hgt {
		t.Fatalf("%d lines in a pane of %d", n, e.hgt)
	}
	// s: everything, scrolled with marks, the question still last.
	e.keys("s")
	if !strings.Contains(e.frame, "more below") || !e.endsWith("saved off? y/n") {
		t.Fatalf("after s:\n%s", e.frame)
	}
	for i := 0; i < 80; i++ {
		e.keys("j")
	}
	if !strings.Contains(e.frame, "more above") || strings.Contains(e.frame, "more below") || !strings.Contains(e.frame, "sekret-c") {
		t.Fatalf("scrolled to the end:\n%s", e.frame)
	}
	// Too small: no answer is taken.
	e.w, e.hgt = 46, 3
	e.draw()
	if !strings.Contains(e.frame, "Make the window taller") {
		t.Fatalf("a pane too small says nothing:\n%s", e.frame)
	}
	e.s.HandleKey(e.h, press("y")) // no frame in between
	if _, ok := e.server("theirs"); ok || !strings.Contains(e.h.notice, "make the window taller") {
		t.Fatalf("y saved with the question off screen: %q", e.h.notice)
	}
	// A y that comes before the question was ever drawn is not taken either.
	e.w, e.hgt = 46, 18
	e.keys("esc")
	e.to("theirs (")
	e.s.HandleKey(e.h, press("t"))
	e.s.HandleKey(e.h, press("y"))
	if _, ok := e.server("theirs"); ok {
		t.Fatal("y before the question was drawn took it over")
	}
	e.draw()
	e.keys("y")
	if _, ok := e.server("theirs"); !ok {
		t.Fatalf("y on the drawn question did nothing: %q", e.h.notice)
	}
}

// Claude's files are read in the background: the tab says so meanwhile,
// Arbor's own list works at once, a turn-on asks with a word that Claude's
// names are not known yet, a slow read gives up with a plain line, and a
// question the answer changes closes, saving nothing.
func TestMCPTabSlowClaudeReadDoesNotBlock(t *testing.T) {
	var release chan struct{} // nil: the read does not wait
	wasLook, wasLimit := mcpClaudeLook, mcpReadLimit
	t.Cleanup(func() { mcpClaudeLook, mcpReadLimit = wasLook, wasLimit })
	mcpClaudeLook = func(ctx context.Context, dir, home string, projects []workspace.Project, wt func(context.Context, string) []string) ([]mcpview.ClaudeServer, []string) {
		return mcpview.ClaudeLookWithin(ctx, dir, home, projects, func(ctx context.Context, _ string) []string {
			if release != nil {
				select {
				case <-release:
				case <-ctx.Done():
				}
			}
			return nil
		})
	}
	e := newMCPEnv(t, "")
	e.claudeHas(`{"gh": {"command": "theirs"}}`)
	if err := os.WriteFile(e.ws.MCPPath(), []byte(twoServers), 0o600); err != nil {
		t.Fatal(err)
	}
	release = make(chan struct{})
	e.s.reloadMCPTab(e.h)
	cmd := e.s.CodexCheckCmd()
	if cmd == nil {
		t.Fatal("no background read")
	}
	answer := make(chan tea.Msg, 1)
	go func() { answer <- cmd() }()
	e.draw()
	if !strings.Contains(strings.Join(mcpRowTexts(e.s), "\n"), "Reading Claude Code's servers") {
		t.Fatalf("no word of the read: %v", mcpRowTexts(e.s))
	}
	// Keys work while it reads: gh off at once, then on asks, saying what is
	// not known yet.
	e.to("gh:")
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.s.HandleKey(e.h, press(" "))
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("a key waited on the read")
	}
	e.draw()
	e.to("gh:")
	e.keys(" ")
	if !strings.Contains(e.shown(), "has not finished reading Claude Code's servers") || e.question() == "" {
		t.Fatalf("on asked nothing about the read:\n%s", e.shown())
	}
	close(release)
	e.s.Update(e.h, <-answer)
	e.draw()
	if e.question() != "" || !strings.Contains(e.h.notice, "look again") {
		t.Fatalf("a question the read changed stayed open: %q", e.h.notice)
	}
	if sv, _ := e.server("gh"); mcpview.IsOn(sv.MCPEntry, nil) || e.changes != 1 {
		t.Fatalf("saved: %+v", sv.MCPEntry)
	}
	if r, ok := e.s.mcpSelected(); !ok || r.kind != mcpRowServer || r.server.Name != "gh" {
		t.Fatalf("the cursor moved off gh: %+v", r.row)
	}

	// Past the limit: the tab says the files are not answering and the rest
	// works; coming back meanwhile waits for the same read; its late answer
	// replaces the message by itself.
	limit := make(chan time.Time, 1)
	wasAfter := mcpAfter
	t.Cleanup(func() { mcpAfter = wasAfter })
	mcpAfter = func(time.Duration) <-chan time.Time { return limit }
	release = make(chan struct{})
	e.claudeHas(`{"late": {"command": "x"}}`)
	e.s.reloadMCPTab(e.h)
	cmd = e.s.CodexCheckCmd()
	answer = make(chan tea.Msg, 1)
	go func() { answer <- cmd() }()
	limit <- time.Now()
	rest, _ := e.s.Update(e.h, <-answer)
	rows := strings.Join(mcpRowTexts(e.s), "\n")
	if !strings.Contains(rows, "not answering") || strings.Contains(rows, "Reading Claude Code's servers") || rest == nil {
		t.Fatalf("past the limit: %v", rows)
	}
	e.to("gh:")
	e.keys(" ")
	if !strings.Contains(e.shown(), "can't tell whether Claude Code's own files use the name gh") {
		t.Fatalf("on during a read past its limit did not say what is not known:\n%s", e.shown())
	}
	e.keys("esc")
	seq := e.s.page.mcp.readSeq
	e.s.Enter(e.h)
	e.s.ShowMCP(e.h)
	e.settle()
	if e.s.page.mcp.readSeq != seq || !strings.Contains(strings.Join(mcpRowTexts(e.s), "\n"), "not answering") {
		t.Fatalf("coming back started another read or lost the message: %v", mcpRowTexts(e.s))
	}
	close(release)
	e.s.Update(e.h, rest())
	rows = strings.Join(mcpRowTexts(e.s), "\n")
	if strings.Contains(rows, "not answering") || !strings.Contains(rows, "late (") {
		t.Fatalf("the late answer did not replace the message: %v", rows)
	}
}

// Coming back to the tab while a read is inside its limit says it is
// reading and uses that read's answer when it lands.
func TestMCPTabComingBackDuringARead(t *testing.T) {
	var release chan struct{}
	wasLook, wasAfter := mcpClaudeLook, mcpAfter
	t.Cleanup(func() { mcpClaudeLook, mcpAfter = wasLook, wasAfter })
	mcpAfter = func(time.Duration) <-chan time.Time { return nil } // the limit never passes
	mcpClaudeLook = func(ctx context.Context, dir, home string, projects []workspace.Project, wt func(context.Context, string) []string) ([]mcpview.ClaudeServer, []string) {
		if release != nil {
			<-release
		}
		return mcpview.ClaudeLookWithin(ctx, dir, home, projects, nil)
	}
	e := newMCPEnv(t, "")
	e.claudeHas(`{"one": {"command": "x"}}`)
	release = make(chan struct{})
	e.s.reloadMCPTab(e.h)
	cmd := e.s.CodexCheckCmd()
	answer := make(chan tea.Msg, 1)
	go func() { answer <- cmd() }()
	e.s.Enter(e.h)
	e.s.ShowMCP(e.h)
	e.settle()
	rows := strings.Join(mcpRowTexts(e.s), "\n")
	if !strings.Contains(rows, "Reading Claude Code's servers") || strings.Contains(rows, "not answering") {
		t.Fatalf("coming back during a read: %v", rows)
	}
	close(release)
	e.s.Update(e.h, <-answer)
	if rows := strings.Join(mcpRowTexts(e.s), "\n"); !strings.Contains(rows, "one (") {
		t.Fatalf("the read's answer was not used: %v", rows)
	}
}

// Names and folders from Claude's files and project names reach the screen
// with their odd characters as escapes, never as terminal codes.
func TestMCPTabEscapesNamesAndFolders(t *testing.T) {
	odd := filepath.Join(t.TempDir(), "p\x1b[31mred")
	if err := os.MkdirAll(odd, 0o700); err != nil {
		t.Fatal(err)
	}
	e := newMCPEnv(t, "")
	p, err := e.ws.AddProject(odd)
	if err != nil {
		t.Fatal(err)
	}
	list := `{"version": 1, "servers": {"s": {"projects": {"` + p.ID + `": true}, "server": {"command": "srv"}}}}`
	if err := os.WriteFile(e.ws.MCPPath(), []byte(list), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(odd, ".mcp.json"), []byte(`{"mcpServers": {"x\u001b]0;t\u0007y": {"command": "c"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	e.reload()
	all := e.s.List(120, 40) + strings.Join(mcpRowTexts(e.s), "\n")
	for i := range e.s.mcpRows() {
		*e.s.TabCursor(TabMCP) = i
		all += e.s.Detail(e.h, 120, 60)
	}
	if strings.ContainsAny(ansi.Strip(all), "\x1b\x07") || !strings.Contains(all, "]0;t") {
		t.Fatalf("an odd character reached the screen, or the name is not shown:\n%q", mcpRowTexts(e.s))
	}
}

// At 80 columns a server's row keeps where it is on and the "also in Claude
// Code" mark: the name is cut first, with a mark.
func TestMCPTabNarrowRowsKeepThePlaceAndTheMark(t *testing.T) {
	for _, room := range []int{60, 34, 28, 22} {
		text, tag := fitServerRow("server-with-a-rather-long-name", "off (on for all projects when turned on)", mcpAlsoTag, room)
		shown := text + "  " + tag
		if ansi.StringWidth(text)+len(tag) > room+len(tag) || ansi.StringWidth(text) > room {
			t.Errorf("%d: %q is wider than the row", room, text)
		}
		if !strings.Contains(shown, "Claude") {
			t.Errorf("%d: the mark is gone: %q", room, shown)
		}
		if !strings.Contains(text, ": off") {
			t.Errorf("%d: the place is cut: %q", room, text)
		}
		if room < 56 && !strings.Contains(text, "…") || room >= 56 && !strings.HasPrefix(text, "server-with-a-rather-long-name: off") {
			t.Errorf("%d: the name is cut with no mark: %q", room, text)
		}
	}
	if text, _ := fitServerRow("server-with-a-rather-long-name", "on for all projects", "", 30); !strings.HasSuffix(text, "…: on for all projects") {
		t.Errorf("a long name hides the place: %q", text)
	}
	for _, room := range []int{25, 23, 18, 14, 9} {
		text, _ := fitServerRow("server-with-a-rather-long-name", "on for all projects", "", room)
		if ansi.StringWidth(text) > room || !strings.Contains(text, ": on") {
			t.Errorf("%d: a long name on for all projects hides the place: %q", room, text)
		}
	}

	e := newMCPEnv(t, `{"version": 1, "servers": {"server-with-a-rather-long-name": {"all": true, "server": {"command": "x"}}, "theirs": {"all": true, "off": true, "server": {"command": "y"}}}}`)
	e.claudeHas(`{"theirs": {"command": "y"}}`)
	e.reload()
	list := ansi.Strip(e.s.List(32, 20))
	if !strings.Contains(list, "…: on for all projects") || !strings.Contains(list, "Claude") {
		t.Fatalf("the narrow list:\n%s", list)
	}
}

// A list longer than the pane says how much is above and below the rows it
// shows, and the cursor's row is always among them.
func TestMCPTabLongListHasScrollMarks(t *testing.T) {
	var servers []string
	for i := 0; i < 30; i++ {
		servers = append(servers, `"s`+strconv.Itoa(i)+`": {"all": true, "server": {"command": "x"}}`)
	}
	e := newMCPEnv(t, `{"version": 1, "servers": {`+strings.Join(servers, ", ")+`}}`)
	list := ansi.Strip(e.s.List(40, 12))
	if !strings.Contains(list, "more lines below") || strings.Contains(list, "above") || strings.Count(list, "\n")+1 > 12 {
		t.Fatalf("top of the list:\n%s", list)
	}
	e.to("s20:")
	list = ansi.Strip(e.s.List(40, 12))
	if !strings.Contains(list, "more lines above") || !strings.Contains(list, "more lines below") || !strings.Contains(list, "s20:") || strings.Count(list, "\n")+1 > 12 {
		t.Fatalf("the middle of the list:\n%s", list)
	}
}

// A change made elsewhere (arbor mcp, a second window) shows on the tab's
// next look, and closes a question it makes stale, saving nothing.
func TestMCPTabSeesAChangeMadeElsewhere(t *testing.T) {
	e := newMCPEnv(t, twoServers)
	other := &fakeWS{home: e.fake.home}
	elsewhere := func(change func(d *workspace.MCPDoc) error) {
		t.Helper()
		time.Sleep(10 * time.Millisecond) // a new modification time
		if err := other.ChangeMCP(change); err != nil {
			t.Fatal(err)
		}
	}
	elsewhere(func(d *workspace.MCPDoc) error {
		return d.ChangeEntry("gh", func(e *workspace.MCPEntry) error { e.Off = true; return nil })
	})
	e.settle()
	if !strings.Contains(strings.Join(mcpRowTexts(e.s), "\n"), "gh: off") {
		t.Fatalf("the change made elsewhere is not shown: %v", mcpRowTexts(e.s))
	}
	e.to("gh:")
	e.keys("d")
	elsewhere(func(d *workspace.MCPDoc) error { d.Remove("gh"); return nil })
	e.settle()
	if e.question() != "" || !strings.Contains(e.h.notice, "look again") {
		t.Fatalf("a question about a server removed elsewhere stayed open: %q", e.h.notice)
	}
	if strings.Contains(strings.Join(mcpRowTexts(e.s), "\n"), "gh:") {
		t.Fatalf("a removed server is still listed: %v", mcpRowTexts(e.s))
	}
}

// msgsOf runs a command and the commands it batches, and gives their
// messages.
func msgsOf(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		var out []tea.Msg
		for _, c := range msg {
			out = append(out, msgsOf(c)...)
		}
		return out
	default:
		return []tea.Msg{msg}
	}
}

// An answer of an older read never replaces a newer one: not when the newer
// read answers first, and not after Settings was opened again (which starts
// the tab afresh).
func TestMCPTabLateReadsAreDropped(t *testing.T) {
	e := newMCPEnv(t, "")
	claudeRows := func() string {
		var out []string
		for _, r := range e.s.mcpRowList() {
			if r.kind == mcpRowClaude {
				out = append(out, r.claude.Name)
			}
		}
		return strings.Join(out, ",")
	}
	deliver := func(msgs []tea.Msg) {
		for _, m := range msgs {
			e.s.Update(e.h, m)
		}
	}
	// An answer held up on its way (the read ended, its message is late)
	// arrives after a newer read answered: the newer one stays.
	e.claudeHas(`{"old": {"command": "x"}}`)
	e.s.reloadMCPTab(e.h)
	first := msgsOf(e.s.CodexCheckCmd())
	e.claudeHas(`{"new": {"command": "x"}}`)
	e.s.reloadMCPTab(e.h)
	deliver(msgsOf(e.s.CodexCheckCmd()))
	deliver(first)
	if got := claudeRows(); got != "new" {
		t.Fatalf("a late answer replaced a newer one: %q", got)
	}
	// The same across Settings closing and opening again: the late answer
	// arrives before the new read answers, and after.
	e.claudeHas(`{"old": {"command": "x"}}`)
	e.s.reloadMCPTab(e.h)
	before := msgsOf(e.s.CodexCheckCmd())
	e.s.Enter(e.h)
	e.s.ShowMCP(e.h)
	e.claudeHas(`{"new": {"command": "x"}}`)
	after := e.s.CodexCheckCmd()
	deliver(before)
	if got := claudeRows(); got != "" || !strings.Contains(strings.Join(mcpRowTexts(e.s), "\n"), "Reading Claude Code's servers") {
		t.Fatalf("the answer of a read from before the reopen was taken: %q", got)
	}
	deliver(msgsOf(after))
	deliver(before)
	if got := claudeRows(); got != "new" {
		t.Fatalf("after the reopen: %q", got)
	}
}

// A y counts only once the question has been on screen for a moment: Space
// then y in quick succession answers nothing.
func TestMCPTabYWaitsForTheQuestion(t *testing.T) {
	now := time.Unix(1000, 0)
	wasHold, wasNow := mcpAnswerHold, MCPNow
	t.Cleanup(func() { mcpAnswerHold, MCPNow = wasHold, wasNow })
	mcpAnswerHold, MCPNow = 300*time.Millisecond, func() time.Time { return now }
	e := newMCPEnv(t, `{"version": 1, "servers": {"gh": {"all": true, "off": true, "server": {"command": "x"}}}}`)
	e.to("gh:")
	e.keys(" ")
	now = now.Add(25 * time.Millisecond)
	e.keys("y")
	if sv, _ := e.server("gh"); mcpview.IsOn(sv.MCPEntry, nil) || e.question() == "" || !strings.Contains(e.h.notice, "not taken") {
		t.Fatalf("a quick y was taken: %q", e.h.notice)
	}
	now = now.Add(300 * time.Millisecond)
	e.keys("y")
	if sv, _ := e.server("gh"); !mcpview.IsOn(sv.MCPEntry, nil) {
		t.Fatalf("y after the moment was not taken: %q", e.h.notice)
	}
}

// A read that answers while another tab is showing keeps the MCP tab's
// cursor on its row.
func TestMCPTabCursorStaysWhenAReadLandsElsewhere(t *testing.T) {
	e := newMCPEnv(t, twoServers)
	e.s.reloadMCPTab(e.h)
	read := e.s.CodexCheckCmd()
	e.to("Add a server")
	e.s.page.tab = TabGeneral
	e.s.page.cursors[TabGeneral] = 0
	e.claudeHas(`{"a": {"command": "x"}, "b": {"command": "y"}}`)
	for _, m := range msgsOf(read) {
		e.s.Update(e.h, m)
	}
	e.s.page.tab = TabMCP
	if r, ok := e.s.mcpSelected(); !ok || !strings.HasPrefix(r.row.Text, "Add a server") {
		t.Fatalf("the cursor moved to %q", r.row.Text)
	}
	if e.s.page.cursors[TabGeneral] != 0 {
		t.Fatal("the General tab's cursor moved")
	}
}

// A server that came from a project's .mcp.json, put anywhere wider than
// that project, is said again to come from the repository on the y/n.
func TestMCPTabRepositoryWarningOnAWiderPlace(t *testing.T) {
	e := newMCPEnv(t, "")
	if err := os.WriteFile(filepath.Join(e.proj.Path, ".mcp.json"), []byte(`{"mcpServers": {"repo": {"command": "repo-mcp"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	e.reload()
	e.to("repo (")
	e.keys("t", "y")
	e.to("repo:")
	e.keys(" ")
	if strings.Contains(e.shown(), "without that question") {
		t.Fatalf("its own project got the wider warning:\n%s", e.shown())
	}
	e.keys("esc")
	e.to("repo:")
	e.keys("w")
	for e.s.page.mcp.open.choices[e.s.page.mcp.open.pick].label != "Every agent (all projects)" {
		e.keys("k")
	}
	e.keys("enter")
	if !strings.Contains(e.shown(), "from a file in the repository") || !strings.Contains(e.shown(), "Turned on for all projects on Arbor's list, Arbor's agents get it without that question") {
		t.Fatalf("no repository warning on every agent:\n%s", e.shown())
	}
}

// Pressing s on a take-over shows the whole definition: the pause before a
// y counts starts again. A name given twice in mcp.json is said on the tab.
func TestMCPTabSRestartsThePauseAndTwiceIsSaid(t *testing.T) {
	now := time.Unix(1000, 0)
	wasHold, wasNow := mcpAnswerHold, MCPNow
	t.Cleanup(func() { mcpAnswerHold, MCPNow = wasHold, wasNow })
	mcpAnswerHold, MCPNow = 300*time.Millisecond, func() time.Time { return now }
	e := newMCPEnv(t, `{"version": 1, "servers": {"a": {"all": true, "server": {"command": "x"}}, "a": {"all": true, "server": {"command": "y"}}}}`)
	if !strings.Contains(strings.Join(mcpRowTexts(e.s), "\n"), `Given twice: mcp.json gives "a" twice`) {
		t.Fatalf("not said: %v", mcpRowTexts(e.s))
	}
	e.claudeHas(`{"theirs": {"command": "their-mcp"}}`)
	e.reload()
	e.to("theirs (")
	e.keys("t")
	now = now.Add(400 * time.Millisecond)
	e.keys("s")
	now = now.Add(100 * time.Millisecond)
	e.keys("y")
	if e.question() == "" || !strings.Contains(e.h.notice, "not taken") {
		t.Fatalf("a y just after s was taken: %q", e.h.notice)
	}
}

func TestEveryMCPQuestionSaysItIsAsking(t *testing.T) {
	e := newMCPEnv(t, twoServers)
	e.claudeHas(`{"theirs": {"command": "their-mcp"}}`)
	e.reload()
	open := map[string]func(){
		"remove":    func() { e.to("gh:"); e.keys("d") },
		"take over": func() { e.to("theirs ("); e.keys("t") },
		"add": func() {
			e.keys("a")
			e.s.HandleKey(e.h, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(`{"fresh": {"command": "fresh-mcp"}}`), Paste: true})
			e.keys("enter")
		},
		"restart": func() { e.keys("R") },
	}
	for name, o := range open {
		o()
		if e.s.page.mcp.mode != mcpAsk && name != "restart" {
			t.Fatalf("%s opened no question:\n%s", name, e.frame)
		}
		if e.s.page.mcp.mode == mcpAsk && (!e.s.QuestionOpen() || e.s.TypesText()) {
			t.Errorf("%s: asking %v, takes text %v", name, e.s.QuestionOpen(), e.s.TypesText())
		}
		e.keys("esc")
		if e.s.QuestionOpen() {
			t.Errorf("%s: Esc left it asking", name)
		}
	}
}
