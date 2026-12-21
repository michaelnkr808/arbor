package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/procgroup"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// Every test in the Claude files talks to the fake claude script in
// internal/claudecode/testdata, never to the real program. Tests never run the
// real "claude", so no session of the owner's is ever touched.

// claudeEnv is a project environment with Claude support wired to the fake.
type claudeEnv struct {
	*projectEnv
	dir string // the folder the fake reads its answers from and logs calls to
	bin string // the fake script
}

// fakeKeys are planted in the environment so tests can prove they never reach
// a child process.
var fakeKeys = []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "GEMINI_API_KEY", "GOOGLE_API_KEY"}

// newClaudeEnv builds a project environment (project A is a git repository)
// whose model polls the fake claude every millisecond.
func newClaudeEnv(t *testing.T) *claudeEnv {
	t.Helper()
	procgroup.ReopenForTest()
	dir := t.TempDir()
	bin := sharedFakeClaude // written and run once in TestMain, see main_test.go
	t.Setenv("FAKE_CLAUDE_DIR", dir)
	for _, name := range fakeKeys {
		t.Setenv(name, "sentinel-"+name)
	}
	env := &claudeEnv{projectEnv: newProjectEnv(t), dir: dir, bin: bin}
	if err := os.Mkdir(filepath.Join(env.a.Path, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	env.m.EnableClaude(env.client())
	env.m.agents.Inner().PollEvery = time.Millisecond
	env.set("agents.json", "[]")
	return env
}

// client makes a Client for the fake script.
func (e *claudeEnv) client() *claudecode.Client {
	c := claudecode.New()
	c.Bin = e.bin
	c.Timeout = 5 * time.Second
	return c
}

// set writes one of the fake's answer files.
func (e *claudeEnv) set(name, content string) {
	if err := os.WriteFile(filepath.Join(e.dir, name), []byte(content), 0o644); err != nil {
		panic(err)
	}
}

// fakeSession describes one entry of the fake's "agents --json" answer.
type fakeSession struct {
	ID, Name, Cwd string
	Kind          string // default "interactive"
	State         string // claude's own word: working, blocked, done, stopped, failed
	Status        string // busy, waiting, idle
	Waiting       string // waitingFor, "" for null
	Age           time.Duration
	PID           int    // the process id claude reports, 0 for none
	SessionID     string // the long conversation id, "" for none
}

// json renders the entry the way claude prints it.
func (s fakeSession) json() string {
	if s.Kind == "" {
		s.Kind = "interactive"
	}
	entry := map[string]any{
		"id": s.ID, "name": s.Name, "cwd": s.Cwd, "kind": s.Kind,
		"state": s.State, "status": s.Status,
		"startedAt": time.Now().Add(-s.Age).UnixMilli(),
	}
	if s.Waiting != "" {
		entry["waitingFor"] = s.Waiting
	}
	if s.PID > 0 {
		entry["pid"] = s.PID
	}
	if s.SessionID != "" {
		entry["sessionId"] = s.SessionID
	}
	data, _ := json.Marshal(entry)
	return string(data)
}

// working, blocked, done, stopped and failed are shortcuts for the common sessions.
func working(id, name, cwd string) fakeSession {
	return fakeSession{ID: id, Name: name, Cwd: cwd, State: "working", Status: "busy", Age: 5 * time.Minute}
}

func blocked(id, name, cwd string) fakeSession {
	return fakeSession{ID: id, Name: name, Cwd: cwd, State: "blocked", Status: "waiting", Waiting: "permission prompt", Age: time.Minute}
}

func finished(id, name, cwd string) fakeSession {
	return fakeSession{ID: id, Name: name, Cwd: cwd, State: "done", Status: "idle", Age: time.Hour}
}

// listing makes these sessions the fake's answer.
func (e *claudeEnv) listing(sessions ...fakeSession) {
	var entries []string
	for _, s := range sessions {
		entries = append(entries, s.json())
	}
	e.set("agents.json", "["+strings.Join(entries, ",")+"]")
}

// poll runs one poll to the end and hands its result to the model.
func (e *claudeEnv) poll(t *testing.T) tea.Cmd {
	t.Helper()
	cmd := e.m.agents.PollNow()
	if cmd == nil {
		t.Fatal("no poll started")
	}
	_, next := e.m.Update(runCmdBounded(cmd))
	return next
}

// cmdDeadline is how long a test waits for one command (a poll, a read) before
// giving up. A command that is working takes milliseconds; this is only the
// limit past which something is stuck.
const cmdDeadline = 60 * time.Second

// runCmdBounded runs a command like cmd() does, but never waits forever. A command
// that has not answered by cmdDeadline stops the test run with a message
// saying so, instead of leaving the package to hit go test's 10 minute
// timeout with no hint about which command was stuck. (It panics rather than
// calling t.Fatal because the many helpers that call it have no t. The
// stuck goroutine is left behind, which is fine as the run is ending.)
func runCmdBounded(cmd tea.Cmd) tea.Msg {
	done := make(chan tea.Msg, 1) // buffered so a late answer does not block the goroutine
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		return msg
	case <-time.After(cmdDeadline):
		panic(fmt.Sprintf("a tea.Cmd did not return within %v (stuck on a process or a channel); see the goroutine dump below", cmdDeadline))
	}
}

// calls returns every call the fake saw, each as its argument list.
func (e *claudeEnv) calls(t *testing.T) [][]string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(e.dir, "args.log"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var calls [][]string
	for _, block := range strings.Split(string(data), "--END--\n") {
		if block != "" {
			calls = append(calls, strings.Split(strings.TrimSuffix(block, "\n"), "\n"))
		}
	}
	return calls
}

// actions returns the calls that change something: not a list, not reading logs.
func (e *claudeEnv) actions(t *testing.T) [][]string {
	t.Helper()
	var out [][]string
	for _, c := range e.calls(t) {
		if c[0] != "agents" && c[0] != "logs" {
			out = append(out, c)
		}
	}
	return out
}

// countCalls counts the calls whose first argument is name.
func (e *claudeEnv) countCalls(t *testing.T, name string) int {
	t.Helper()
	n := 0
	for _, c := range e.calls(t) {
		if c[0] == name {
			n++
		}
	}
	return n
}

// keyMsg turns a key name into the message Bubbletea would send.
func keyMsg(name string) tea.KeyMsg {
	special := map[string]tea.KeyType{
		"enter": tea.KeyEnter, "tab": tea.KeyTab, "esc": tea.KeyEsc,
		"up": tea.KeyUp, "down": tea.KeyDown,
	}
	if k, ok := special[name]; ok {
		return tea.KeyMsg{Type: k}
	}
	return namedKey(name)
}

// pressCmd presses a key and returns the command Update gave back.
func pressCmd(m *Model, name string) tea.Cmd {
	_, cmd := m.Update(keyMsg(name))
	m.View() // as Bubbletea does after every update
	return cmd
}

// messages runs a command (and the commands inside a batch) and returns what
// they produced. It is for tests, where waiting a moment is fine.
func messages(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := runCmdBounded(cmd)
	if batch, ok := msg.(tea.BatchMsg); ok {
		var out []tea.Msg
		for _, c := range batch {
			out = append(out, messages(c)...)
		}
		return out
	}
	return []tea.Msg{msg}
}

// feed runs a command and delivers every message it produced to the model.
// The commands that come back from those are returned, not run.
func feed(m *Model, cmd tea.Cmd) []tea.Cmd {
	var next []tea.Cmd
	for _, msg := range messages(cmd) {
		_, c := m.Update(msg)
		next = append(next, c)
	}
	return next
}

// only returns the one message of type T that a command produced.
func only[T any](t *testing.T, cmd tea.Cmd) T {
	t.Helper()
	var found []T
	for _, msg := range messages(cmd) {
		if v, ok := msg.(T); ok {
			found = append(found, v)
		}
	}
	if len(found) != 1 {
		t.Fatalf("got %d messages of the wanted type, want 1", len(found))
	}
	return found[0]
}

// rowNames lists the text of the Agents rows: headings as "## text", others
// as "name | state".
func rowNames(m *Model) []string {
	var out []string
	for _, r := range m.agents.AgentRows() {
		if r.Header {
			out = append(out, "## "+strings.TrimSpace(r.Name))
		} else {
			out = append(out, r.Name+" | "+r.State)
		}
	}
	return out
}

// claudeNodeOf returns the (single) Claude node in the open tree.
func claudeNodeOf(t *testing.T, m *Model) *tree.Node {
	t.Helper()
	nodes := m.tv.ClaudeNodes()
	if len(nodes) != 1 {
		t.Fatalf("found %d Claude nodes, want 1", len(nodes))
	}
	return nodes[0]
}

// addClaudeNode puts a Claude node for a session under the root.
func addClaudeNode(t *testing.T, m *Model, id, name, state string) *tree.Node {
	t.Helper()
	n, err := m.tree.AddAgentNode(tree.RootID, name, tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.ClaudeName, n.ClaudeWorktree, n.ClaudeState = id, name, name, state
	n.AgentRuntime, n.Kept = tree.RuntimeClaude, true // a session Arbor started stays after it ends
	return n
}
