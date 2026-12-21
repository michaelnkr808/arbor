package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
)

// These tests run the poll loop of a desk tick by tick (the poll rig of
// started_record_test.go: a stand-in claude, the fake tmux, a cards folder and
// a fake process table) and count every program each poll starts, for the
// calm pace of agents_calm.go.

// countingRig is a poll rig that counts the programs its polls start.
type countingRig struct {
	*pollRig
	claudeLog, tmuxLog string
	table, ps          atomic.Int32
	now                time.Time
	working            map[string]bool
}

func newCountingRig(t *testing.T, agents int) *countingRig {
	t.Helper()
	r := newPollRig(t)
	c := &countingRig{pollRig: r, claudeLog: filepath.Join(t.TempDir(), "claude.log"), tmuxLog: os.Getenv("FAKE_TMUX_LOG"), now: time.Now(), working: map[string]bool{}}
	script := "#!/bin/sh\necho \"$1\" >> " + c.claudeLog + "\ncase \"$1\" in\n  --version) echo '2.1.322 (Claude Code)' ;;\n  agents) cat " + r.list + " ;;\nesac\n"
	if err := os.WriteFile(r.s.claude.Bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	table := r.s.desk.ReadProcessTable
	r.s.desk.ReadProcessTable = func(ctx context.Context) (map[int]int, error) {
		c.table.Add(1)
		return table(ctx)
	}
	r.s.SetOutsideOps(r.cards, func(pid int) (string, error) {
		c.ps.Add(1)
		return r.procs.ps(pid)
	}, nil)
	for i := 0; i < agents; i++ {
		n := strconv.Itoa(i)
		r.add(t, pollAgent{id: "term-" + n, sid: "conv-" + n, session: "web-" + n, pane: "%" + strconv.Itoa(40+i), pid: 4200 + i, cwd: r.web.Path})
	}
	r.s.agents.PollEvery = time.Millisecond
	r.s.agents.calm.clock = func() time.Time { return c.now }
	return c
}

// started is how many programs the polls started so far: claude, tmux and the
// process table (one ps each), and the process start reads.
func (c *countingRig) started(t *testing.T) (programs, psReads int) {
	t.Helper()
	return lineCount(t, c.claudeLog) + lineCount(t, c.tmuxLog) + int(c.table.Load()), int(c.ps.Load())
}

func lineCount(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(data), "\n")
}

// listings is how many times claude was asked for the list.
func (c *countingRig) listings(t *testing.T) int {
	t.Helper()
	data, _ := os.ReadFile(c.claudeLog)
	return strings.Count(string(data), "agents\n")
}

// write puts the listing and panes in place, each agent listed idle or, when
// it is in working, busy.
func (c *countingRig) write(t *testing.T) {
	t.Helper()
	c.pollRig.write(t)
	data, err := os.ReadFile(c.list)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, a := range c.agents {
		state := `"state":"idle","status":"idle"`
		if c.working[a.id] {
			state = `"state":"working","status":"busy"`
		}
		text = strings.Replace(text, `"state":"idle","name":"`+a.session+`"`, state+`,"name":"`+a.session+`"`, 1)
	}
	if err := os.WriteFile(c.list, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// tick lets the next pause of the loop end at once and takes in the poll it
// starts, if any; it reports whether a poll ran.
func (c *countingRig) tick(t *testing.T) bool {
	t.Helper()
	c.write(t)
	a := &c.s.agents
	a.TickPending = false
	cmd := c.s.scheduleTick()
	if cmd == nil {
		t.Fatal("the loop scheduled no tick")
	}
	tick := cmd()
	waited := a.calm.waited
	next := c.s.handleClaudeMsg(tick)
	if _, calm := tick.(PollWaitMsg); calm && a.calm.waited == waited {
		handed, ok := next().(ClaudeTickMsg)
		if !ok || a.Polling {
			t.Fatalf("a calm tick that polls handed over %T (polling already: %v), want a normal tick", handed, a.Polling)
		}
		next = c.s.handleClaudeMsg(handed)
	}
	if !a.Polling {
		return false
	}
	msg, ok := next().(ClaudePollMsg)
	if !ok || msg.Err != nil {
		t.Fatalf("poll: %+v", msg)
	}
	c.s.handlePoll(msg)
	return true
}

// ticks runs n ticks and says which of them polled, as a string of p (poll)
// and . (no poll).
func (c *countingRig) ticks(t *testing.T, n int) string {
	t.Helper()
	var b strings.Builder
	for i := 0; i < n; i++ {
		if c.tick(t) {
			b.WriteByte('p')
		} else {
			b.WriteByte('.')
		}
	}
	return b.String()
}

// settle polls until the desk has seen the same answer twice and moves the
// clock past calmAfter: the desk is calm from the next tick on.
func (c *countingRig) settle(t *testing.T) {
	t.Helper()
	if got := c.ticks(t, 2); got != "pp" {
		t.Fatalf("the first ticks = %q, want a poll on each", got)
	}
	c.now = c.now.Add(calmAfter + time.Second)
}

// touchCard rewrites an agent's card with a new status and a later change
// time, as Claude Code does when the session starts or ends a turn.
func (c *countingRig) touchCard(t *testing.T, a pollAgent, status string) {
	t.Helper()
	path := filepath.Join(c.cards, strconv.Itoa(a.pid)+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(data), `"status":"`+a.status+`"`, `"status":"`+status+`"`, 1)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
}

// An idle desk nobody types at polls on every other tick once it is calm, and
// each poll starts the same few programs whatever it found: 12 ticks (36
// seconds at the default pace) start 6 polls, where every tick polled before.
func TestACalmDeskPollsOnEveryOtherTick(t *testing.T) {
	for _, agents := range []int{3, 12} {
		t.Run(strconv.Itoa(agents)+" agents", func(t *testing.T) {
			c := newCountingRig(t, agents)
			c.settle(t)
			before, psBefore := c.started(t)
			listed := c.listings(t)
			if got := c.ticks(t, 12); got != ".p.p.p.p.p.p" {
				t.Fatalf("calm ticks = %q, want a poll on every other one", got)
			}
			programs, psReads := c.started(t)
			t.Logf("12 calm ticks: %d programs, %d process start reads", programs-before, psReads-psBefore)
			if n := c.listings(t) - listed; n != 6 {
				t.Errorf("claude listed %d times over 12 calm ticks, want 6", n)
			}
			if n := programs - before; n > 6*calmPollPrograms {
				t.Errorf("12 calm ticks started %d programs, want at most %d (%d a poll)", n, 6*calmPollPrograms, calmPollPrograms)
			}
			if n := psReads - psBefore; n > 6*agents {
				t.Errorf("12 calm ticks read %d process starts, want at most %d", n, 6*agents)
			}
		})
	}
}

// calmPollPrograms is the most programs one poll of the rig's idle desk
// starts: claude's list, the tmux reads and the process table.
const calmPollPrograms = 5

// A session card that changes (a turn starts or ends, an agent starts or
// quits) wakes the calm tick: the poll runs at once, not a tick later.
func TestAChangedCardWakesTheCalmTick(t *testing.T) {
	c := newCountingRig(t, 3)
	c.settle(t)
	if got := c.ticks(t, 2); got != ".p" {
		t.Fatalf("calm ticks = %q", got)
	}
	c.touchCard(t, c.agents[1], "busy")
	if !c.tick(t) {
		t.Fatal("the tick after a card changed did not poll")
	}
}

// A key or a click brings back a poll on every tick at once, for calmAfter.
func TestAKeyBringsBackAPollOnEveryTick(t *testing.T) {
	c := newCountingRig(t, 3)
	c.settle(t)
	if got := c.ticks(t, 2); got != ".p" {
		t.Fatalf("calm ticks = %q", got)
	}
	c.s.NoteUserInput()
	if got := c.ticks(t, 4); got != "pppp" {
		t.Fatalf("ticks after a key = %q, want a poll on each", got)
	}
	c.now = c.now.Add(calmAfter + time.Second)
	if got := c.ticks(t, 4); got != ".p.p" {
		t.Fatalf("ticks once the key is old = %q, want calm again", got)
	}
}

// While an agent works every tick polls; when it stops the desk turns calm
// again.
func TestAWorkingAgentKeepsAPollOnEveryTick(t *testing.T) {
	c := newCountingRig(t, 3)
	c.settle(t)
	if got := c.ticks(t, 2); got != ".p" {
		t.Fatalf("calm ticks = %q", got)
	}
	c.working["term-2"] = true
	c.touchCard(t, c.agents[2], "busy")
	if got := c.ticks(t, 6); got != "pppppp" {
		t.Fatalf("ticks while an agent works = %q, want a poll on each", got)
	}
	if c.s.agents.Sessions[2].State != claudecode.StateWorking {
		t.Fatalf("the agent is not working: %+v", c.s.agents.Sessions[2])
	}
	c.working["term-2"] = false
	c.touchCard(t, c.agents[2], "idle")
	if got := c.ticks(t, 6); got != "pp.p.p" {
		t.Fatalf("ticks after it stopped = %q, want one poll that sees it, one that sees nothing new, then calm", got)
	}
}

// What only a poll can see (here a session renamed with no card written)
// shows at most two ticks late, and the poll that sees it brings back a poll
// on every tick until the desk is still again.
func TestSomethingNewFoundByAPollKeepsTheNormalPace(t *testing.T) {
	c := newCountingRig(t, 3)
	c.settle(t)
	if got := c.ticks(t, 2); got != ".p" {
		t.Fatalf("calm ticks = %q", got)
	}
	c.agents[0].session = "web-renamed"
	if got := c.ticks(t, 2); got != ".p" {
		t.Fatalf("ticks after the rename = %q", got)
	}
	if name := c.s.agents.TmuxNames["term-0"]; name != "web-renamed" {
		t.Fatalf("the poll did not see the rename: %q", name)
	}
	if got := c.ticks(t, 4); got != "p.p." {
		t.Fatalf("ticks after the change was seen = %q, want one more poll, then calm", got)
	}
}
