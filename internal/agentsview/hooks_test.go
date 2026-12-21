package agentsview

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/hooks"
	"github.com/michaelnkr808/arbor/internal/notify"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// hookDesk is a State with the hooks on and past their quiet start, whose
// hooks.json runs a script that appends one line per run to out: the event
// word, its arguments, then the JSON it read.
type hookDesk struct {
	s     *State
	h     *fakeHost
	alpha workspace.Project
	out   string
	dir   string // the script's folder
}

const hookScript = `#!/bin/sh
printf 'event=%s args=%s input=' "$ARBOR_EVENT" "$*" >> "$HOOK_OUT"
cat >> "$HOOK_OUT"
`

func newHookDesk(t *testing.T) *hookDesk {
	t.Helper()
	s, h, alpha, _ := newState(t)
	d := &hookDesk{s: s, h: h, alpha: alpha, dir: t.TempDir()}
	d.out = filepath.Join(d.dir, "out")
	prog := filepath.Join(d.dir, "hook.sh")
	if err := os.WriteFile(prog, []byte(hookScript), 0o755); err != nil {
		t.Fatal(err)
	}
	d.writeHooks(t, map[string][]string{"needs_you": {prog, "fixed"}, "finished": {prog, "fixed"}, "blocked": {prog, "fixed"}})
	d.enable(s, h)
	return d
}

// enable turns the hooks on for a State on this desk's home, past the quiet start.
func (d *hookDesk) enable(s *State, h *fakeHost) {
	s.EnableHooks(hooks.New(h.ws.Home(), append(os.Environ(), "HOOK_OUT="+d.out)))
	s.hooks.StartedAt = time.Now().Add(-time.Minute)
}

func (d *hookDesk) writeHooks(t *testing.T, cfg map[string][]string) {
	t.Helper()
	b, _ := json.Marshal(cfg)
	if err := os.WriteFile(d.h.ws.HooksPath(), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// run starts what FlushHooks queued, waits for each run, and hands the
// results back to the State as Update would.
func (d *hookDesk) run(s *State) int {
	n := 0
	var do func(cmd tea.Cmd)
	do = func(cmd tea.Cmd) {
		if cmd == nil {
			return
		}
		switch msg := cmd().(type) {
		case tea.BatchMsg:
			for _, c := range msg {
				do(c)
			}
		case HookDoneMsg:
			n++
			s.Update(msg)
		}
	}
	do(s.FlushHooks())
	return n
}

// lines are the runs the script recorded.
func (d *hookDesk) lines() []string {
	b, _ := os.ReadFile(d.out)
	var out []string
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}

// input decodes the JSON of one recorded line.
func input(t *testing.T, line string) map[string]any {
	t.Helper()
	_, js, ok := strings.Cut(line, "input=")
	if !ok {
		t.Fatalf("no input in %q", line)
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(js), &v); err != nil {
		t.Fatalf("input %q: %v", js, err)
	}
	return v
}

func TestAHookRunsOnceWhenAnAgentStartsNeedingYou(t *testing.T) {
	d := newHookDesk(t)
	pollWith(d.s, d.alpha, claudecode.StateWorking)
	pollWith(d.s, d.alpha, claudecode.StateNeedsYou)
	if n := d.run(d.s); n != 1 {
		t.Fatalf("%d runs, want 1", n)
	}
	pollWith(d.s, d.alpha, claudecode.StateNeedsYou) // still waiting: no new change
	if n := d.run(d.s); n != 0 {
		t.Errorf("%d runs for a state that did not change", n)
	}
	lines := d.lines()
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "event=needs_you args=fixed input=") {
		t.Fatalf("lines = %q", lines)
	}
	in := input(t, lines[0])
	agent, _ := in["agent"].(map[string]any)
	project, _ := agent["project"].(map[string]any)
	if in["version"] != 1.0 || in["event"] != "needs_you" || agent["name"] != "L1" || agent["state"] != "needs_you" ||
		agent["needs_you"] != true || agent["tmux_session"] != "L1" || project["name"] != "alpha" || in["worker"] != nil {
		t.Errorf("input = %v", in)
	}
	if _, err := time.Parse(time.RFC3339, in["at"].(string)); err != nil {
		t.Errorf("at = %v", in["at"])
	}
}

// The agent object is built by the very code of arbor list --json.
func TestTheHookAgentIsTheListAgent(t *testing.T) {
	d := newHookDesk(t)
	pollWith(d.s, d.alpha, claudecode.StateWorking)
	pollWith(d.s, d.alpha, claudecode.StateNeedsYou)
	d.run(d.s)
	lines := d.lines()
	if len(lines) != 1 {
		t.Fatalf("lines = %q", lines)
	}
	got, _ := json.Marshal(input(t, lines[0])["agent"])
	rows := d.s.treeRows()
	f := d.s.readWhoFacts()
	var want []byte
	for _, r := range rows {
		if r.Key == "claude:L1" && !r.Worker {
			a, _ := d.s.listedRow(liveRecords{m: d.s, f: f}, f, projectNames(rows), r).ListAgent()
			want, _ = json.Marshal(a)
			break
		}
	}
	var gv, wv any
	_ = json.Unmarshal(got, &gv)
	_ = json.Unmarshal(want, &wv)
	gs, _ := json.Marshal(gv)
	ws, _ := json.Marshal(wv)
	if string(gs) != string(ws) {
		t.Errorf("hook agent %s\nlist agent %s", gs, ws)
	}
	// Only list-json's field names.
	known := map[string]bool{"name": true, "project": true, "position": true, "program": true, "model": true, "state": true,
		"needs_you": true, "folder": true, "origin": true, "tmux_session": true, "tmux_pane": true, "started_at": true}
	for k := range gv.(map[string]any) {
		if !known[k] {
			t.Errorf("field %q is not one of list-json's", k)
		}
	}
}

func TestABlockedWorkerRunsTheBlockedHookWithItsLead(t *testing.T) {
	d := newHookDesk(t)
	pollWith(d.s, d.alpha, claudecode.StateIdle) // the baseline: old reports are old news
	pollWith(d.s, d.alpha, claudecode.StateIdle, worker("w2", "new one", true, blockedReport("r-new", "the secret question?")))
	// needs_you is set up too: only blocked runs for this moment.
	if n := d.run(d.s); n != 1 {
		t.Fatalf("%d runs, want 1", n)
	}
	line := d.lines()[0]
	in := input(t, line)
	agent, _ := in["agent"].(map[string]any)
	w, _ := in["worker"].(map[string]any)
	if in["event"] != "blocked" || agent["name"] != "L1" || w["name"] != "new one" {
		t.Errorf("input = %v", in)
	}
	if strings.Contains(line, "secret question") {
		t.Error("the hook was given the worker's question")
	}
}

func TestAFinishRunsTheFinishedHook(t *testing.T) {
	d := newHookDesk(t)
	pollWith(d.s, d.alpha, claudecode.StateWorking)
	pollWith(d.s, d.alpha, claudecode.StateDone)
	d.run(d.s)
	lines := d.lines()
	if len(lines) != 1 || input(t, lines[0])["event"] != "finished" {
		t.Errorf("lines = %q", lines)
	}
}

// An agent that ends with an error runs the failed hook, once, and not the
// finished one; the agent in the input says it failed.
func TestAFailureRunsTheFailedHook(t *testing.T) {
	d := newHookDesk(t)
	prog := filepath.Join(d.dir, "hook.sh")
	d.writeHooks(t, map[string][]string{"finished": {prog, "fixed"}, "failed": {prog, "fixed"}})
	pollWith(d.s, d.alpha, claudecode.StateWorking)
	pollWith(d.s, d.alpha, claudecode.StateFailed)
	pollWith(d.s, d.alpha, claudecode.StateFailed)
	pollWith(d.s, d.alpha, claudecode.StateStopped) // still the same ending
	d.run(d.s)
	lines := d.lines()
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "event=failed ") {
		t.Fatalf("lines = %q", lines)
	}
	in := input(t, lines[0])
	agent, _ := in["agent"].(map[string]any)
	if in["event"] != "failed" || agent["state"] != ListFailed {
		t.Errorf("input = %v", in)
	}
}

// Nothing in the first seconds after Arbor starts, as for the bell.
func TestNoHookDuringTheQuietStart(t *testing.T) {
	d := newHookDesk(t)
	d.s.hooks.StartedAt = time.Now()
	pollWith(d.s, d.alpha, claudecode.StateWorking)
	pollWith(d.s, d.alpha, claudecode.StateNeedsYou)
	if n := d.run(d.s); n != 0 {
		t.Errorf("%d runs during the quiet start", n)
	}
}

// The first poll compares with nothing: an agent already waiting when Arbor
// opened makes no run.
func TestNoHookOnTheFirstPoll(t *testing.T) {
	d := newHookDesk(t)
	pollWith(d.s, d.alpha, claudecode.StateNeedsYou)
	if n := d.run(d.s); n != 0 {
		t.Errorf("%d runs on the first poll", n)
	}
}

func TestAMutedAgentRunsNoHook(t *testing.T) {
	d := newHookDesk(t)
	if _, err := d.h.ws.SetMuted("L1", true); err != nil {
		t.Fatal(err)
	}
	pollWith(d.s, d.alpha, claudecode.StateWorking)
	pollWith(d.s, d.alpha, claudecode.StateNeedsYou)
	if n := d.run(d.s); n != 0 {
		t.Errorf("%d runs for a muted agent", n)
	}
}

func TestArborsOwnSessionRunsNoHook(t *testing.T) {
	d := newHookDesk(t)
	d.s.agents.OwnSession = "L1" // tmux did not say which pane is Arbor's
	pollWith(d.s, d.alpha, claudecode.StateWorking)
	pollWith(d.s, d.alpha, claudecode.StateNeedsYou)
	if n := d.run(d.s); n != 0 {
		t.Errorf("%d runs for Arbor's own session", n)
	}
}

// Two windows on one home see the same change: only the one holding
// hooks.lock runs the hook.
func TestTwoWindowsRunAHookOnce(t *testing.T) {
	d := newHookDesk(t)
	h2 := &fakeHost{ws: workspace.Open(d.h.ws.Home()), project: d.alpha, tree: tree.NewManager("root"), view: common.ViewAgents}
	s2 := &State{}
	s2.Start(h2)
	d.enable(s2, h2)
	for _, s := range []*State{d.s, s2} {
		pollWith(s, d.alpha, claudecode.StateWorking)
	}
	for _, s := range []*State{d.s, s2} {
		pollWith(s, d.alpha, claudecode.StateNeedsYou)
	}
	n := d.run(d.s) + d.run(s2)
	if n != 1 || len(d.lines()) != 1 {
		t.Errorf("%d runs, %d lines: want one", n, len(d.lines()))
	}
	// The window holding the lock quits: the other one takes over.
	d.s.StopHooks()
	pollWith(s2, d.alpha, claudecode.StateWorking)
	pollWith(s2, d.alpha, claudecode.StateNeedsYou)
	if n := d.run(s2); n != 1 {
		t.Errorf("after the first window quit, the second ran %d", n)
	}
}

// A paused Codex agent's record has no origin in a hook's input either (the
// same code as arbor list --json).
func TestAPausedCodexRecordHasNoOriginInTheHookInput(t *testing.T) {
	d := newHookDesk(t)
	n, err := d.h.tree.AddAgentNode(tree.RootID, "cx-sleeper", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.Kept, n.Paused, n.AgentRuntime = "cx-old", true, true, tree.RuntimeCodex
	pollWith(d.s, d.alpha, claudecode.StateWorking)
	key := ""
	for _, r := range d.s.treeRows() {
		if r.NodeID == n.ID {
			key = r.Key
		}
	}
	if key == "" {
		t.Fatalf("no row for the paused Codex record: %v", rowNames(d.s))
	}
	a, _ := d.s.hookAgents()(common.AgentEvent{Kind: common.EventFinished, Name: "cx-sleeper", Key: key})
	b, _ := json.Marshal(a)
	if a.Program != "codex" || a.State != "paused" || strings.Contains(string(b), `"origin"`) {
		t.Errorf("hook agent = %s", b)
	}
}

// No hooks.json: nothing runs, and nothing is written in the home (not even
// hooks.lock).
func TestNoHooksFileRunsNothingAndWritesNothing(t *testing.T) {
	d := newHookDesk(t)
	if err := os.Remove(d.h.ws.HooksPath()); err != nil {
		t.Fatal(err)
	}
	pollWith(d.s, d.alpha, claudecode.StateWorking)
	pollWith(d.s, d.alpha, claudecode.StateNeedsYou)
	if n := d.run(d.s); n != 0 {
		t.Errorf("%d runs with no hooks.json", n)
	}
	if _, err := os.Stat(filepath.Join(d.h.ws.Home(), "hooks.lock")); err == nil {
		t.Error("hooks.lock was made with no hooks.json")
	}
	if d.h.notice != "" {
		t.Errorf("notice = %q", d.h.notice)
	}
}

// An agent name full of shell reaches the hook only inside the JSON: not as
// an argument, not in the environment, and nothing in it runs.
func TestAShellyNameReachesTheHookOnlyInsideTheJSON(t *testing.T) {
	d := newHookDesk(t)
	pwned := filepath.Join(d.dir, "PWNED")
	evil := "x\"; touch " + pwned + "; echo '$(touch " + pwned + ")\n\x60touch " + pwned + "\x60"
	d.s.hooksListener([]common.AgentEvent{{Kind: common.EventNeedsYou, Name: evil, Tmux: evil, Key: "claude:gone"}})
	if n := d.run(d.s); n != 1 {
		t.Fatalf("%d runs", n)
	}
	b, _ := os.ReadFile(d.out)
	head, js, _ := strings.Cut(string(b), "input=")
	if head != "event=needs_you args=fixed " {
		t.Errorf("arguments or event word changed: %q", head)
	}
	var in hookInput
	if err := json.Unmarshal([]byte(js), &in); err != nil {
		t.Fatal(err)
	}
	if in.Agent.Name != evil || in.Agent.TmuxSession != evil {
		t.Errorf("name = %q, want %q", in.Agent.Name, evil)
	}
	if _, err := os.Stat(pwned); err == nil {
		t.Error("something in the name ran")
	}
}

// A hook that keeps failing: one daily-log line per failure, and a notice at
// the third in a row (a success starts the count again).
func TestAFailingHookIsLoggedAndNoticedAfterThree(t *testing.T) {
	d := newHookDesk(t)
	bad := filepath.Join(d.dir, "bad.sh")
	if err := os.WriteFile(bad, []byte("#!/bin/sh\necho 'no route to host'\nexit 7\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	d.writeHooks(t, map[string][]string{"needs_you": {bad}})
	fire := func() {
		d.s.hooksListener([]common.AgentEvent{{Kind: common.EventNeedsYou, Name: "L1", Key: "claude:L1"}})
		d.run(d.s)
	}
	fire()
	fire()
	if len(d.h.logs) != 2 || d.h.logs[0] != "Hook needs_you for L1 failed: exit status 7: no route to host" || d.h.notice != "" {
		t.Fatalf("logs = %q, notice = %q", d.h.logs, d.h.notice)
	}
	fire()
	if !strings.Contains(d.h.notice, "needs_you hook failed 3 times in a row") {
		t.Errorf("notice = %q", d.h.notice)
	}
	if got := d.s.HookLastWords()["needs_you"]; !strings.HasPrefix(got, "failed at ") || !strings.HasSuffix(got, "exit status 7") {
		t.Errorf("last = %q", got)
	}
}

// A hook's log line is filed under the agent's own project, not the
// window's (the lead here is in beta; the window has alpha open).
func TestAHookLogLineIsFiledUnderTheAgentsProject(t *testing.T) {
	s, h, _, beta := newState(t)
	d := &hookDesk{s: s, h: h, dir: t.TempDir()}
	d.out = filepath.Join(d.dir, "out")
	bad := filepath.Join(d.dir, "bad.sh")
	if err := os.WriteFile(bad, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	d.writeHooks(t, map[string][]string{"needs_you": {bad}})
	d.enable(s, h)
	pollWith(s, beta, claudecode.StateWorking)
	pollWith(s, beta, claudecode.StateNeedsYou)
	if n := d.run(s); n != 1 {
		t.Fatalf("%d runs", n)
	}
	if len(h.logProjects) != 1 || h.logProjects[0] != beta.ID {
		t.Errorf("filed under %q, want beta %q (logs %q)", h.logProjects, beta.ID, h.logs)
	}
}

// A problem in hooks.json (here an event word Arbor does not know) is shown,
// once, on the next poll.
func TestAHooksProblemIsShownOnce(t *testing.T) {
	d := newHookDesk(t)
	d.writeHooks(t, map[string][]string{"quiet": {"/bin/echo"}})
	pollWith(d.s, d.alpha, claudecode.StateWorking)
	if !strings.Contains(d.h.notice, `event Arbor does not know: "quiet"`) {
		t.Fatalf("notice = %q", d.h.notice)
	}
	d.h.notice = ""
	pollWith(d.s, d.alpha, claudecode.StateWorking)
	if d.h.notice != "" {
		t.Errorf("shown again: %q", d.h.notice)
	}
}

// The bell is not changed by the hooks or by the blocked kind: the same text,
// the same quiet start.
func TestTheBlockedBellIsUnchanged(t *testing.T) {
	s, _, alpha, _ := newState(t)
	s.EnableNotify(notify.New())
	pollWith(s, alpha, claudecode.StateIdle)
	pollWith(s, alpha, claudecode.StateIdle, worker("w2", "new one", true, blockedReport("r1", "q?")))
	if len(s.notify.Pending) != 0 {
		t.Errorf("rang during the quiet start: %+v", s.notify.Pending)
	}
	s.notify.StartedAt = time.Now().Add(-time.Minute)
	pollWith(s, alpha, claudecode.StateIdle,
		worker("w2", "new one", true, blockedReport("r1", "q?")), worker("w3", "third", true, blockedReport("r2", "q?")))
	if len(s.notify.Pending) != 1 || s.notify.Pending[0].Text != "L1 needs you (third blocked)" {
		t.Errorf("bell = %+v", s.notify.Pending)
	}
}
