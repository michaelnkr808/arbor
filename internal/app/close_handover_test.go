package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/musecli"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

type handedClose struct {
	*deskEnv
	k        programs.Kind
	name     string
	old      string
	question string
	handed   []string
	finish   func()
}

func (c *handedClose) node(t *testing.T) *tree.Node {
	t.Helper()
	n := agentNamed(c.m.tree, c.name)
	if n == nil {
		t.Fatalf("no record of %s", c.name)
	}
	return n
}

func (c *handedClose) asks(t *testing.T, keys ...string) {
	t.Helper()
	selectAgent(t, c.m, c.name)
	colon(c.m, "close")
	if c.m.closing.phase != closeConfirm {
		t.Fatalf("no question: %q", c.m.notice)
	}
	c.question = c.m.closePrompt()
	for _, key := range keys {
		pressCmd(c.m, key)
	}
}

func (c *handedClose) goesThrough(t *testing.T) {
	t.Helper()
	closeStep(c.m, pressCmd(c.m, "y"))
	if c.m.closing.phase != closeWaiting {
		t.Fatalf("after y: phase %v, notice %q", c.m.closing.phase, c.m.notice)
	}
	c.finish()
	if c.m.closing.phase != closeNone || len(c.handed) != 1 {
		t.Fatalf("phase %v, %d starts, notice %q", c.m.closing.phase, len(c.handed), c.m.notice)
	}
}

const leftOff = "Memory: NOTES.md\nGit: abc1234 Wrap up\nOpen loops: none"

func handedOn(t *testing.T, k programs.Kind) *handedClose {
	t.Helper()
	c := &handedClose{k: k}
	hand := func(ctx context.Context) { c.handed = append(c.handed, agentsview.HandoverIn(ctx)) }
	switch k.ID {
	case programs.IDClaudeCode:
		e := newCloseEnv(t)
		was := closeStart
		closeStart = func(m *Model) func(context.Context, string, string, bool, string) (tmuxdesk.Started, error) {
			start := was(m)
			return func(ctx context.Context, dir, name string, skip bool, id string) (tmuxdesk.Started, error) {
				hand(ctx)
				return start(ctx, dir, name, skip, id)
			}
		}
		c.deskEnv, c.name, c.old = e.deskEnv, "solo", "sess-solo.jsonl"
		c.finish = func() {
			e.set(t, c.name, "working")
			e.says(t, c.name, leftOff)
			e.set(t, c.name, "idle")
		}
	case programs.IDCodex:
		e := newCodexCloseEnv(t)
		was := closeStartCodex
		closeStartCodex = func(m *Model) func(context.Context, string, string, bool, string, string) (agentsview.CodexFresh, error) {
			start := was(m)
			return func(ctx context.Context, dir, name string, skip bool, old, greeting string) (agentsview.CodexFresh, error) {
				hand(ctx)
				return start(ctx, dir, name, skip, old, greeting)
			}
		}
		c.deskEnv, c.name, c.old = e.deskEnv, e.name, e.id
		c.finish = func() {
			e.says(t, "user", e.send.all()[0].text)
			e.show(t, workingScreen)
			e.says(t, "assistant", leftOff)
			e.show(t, finishedScreen)
			e.show(t, finishedScreen)
		}
	case programs.IDOpenCode:
		e := newOCCloseEnv(t)
		was := closeStartOpenCode
		closeStartOpenCode = func(m *Model) func(context.Context, string, string, string) (tmuxdesk.Started, error) {
			start := was(m)
			return func(ctx context.Context, dir, name, id string) (tmuxdesk.Started, error) {
				hand(ctx)
				return start(ctx, dir, name, id)
			}
		}
		c.deskEnv, c.name, c.old = e.deskEnv, e.name, ocOldID
		c.finish = func() {
			done := ocCloseScreen(ocIdleRow, "     Memory: NOTES.md", "     Git: abc1234 Wrap up", "     Open loops: none")
			e.show(t, ocCloseScreen(ocWorkRow, "     Looking back over the session"))
			e.show(t, done)
			e.show(t, done)
		}
	case programs.IDGrok:
		e := newGKCloseEnv(t)
		was := closeStartGrok
		closeStartGrok = func(m *Model) func(context.Context, string, string, string) (tmuxdesk.Started, error) {
			start := was(m)
			return func(ctx context.Context, dir, name, id string) (tmuxdesk.Started, error) {
				hand(ctx)
				return start(ctx, dir, name, id)
			}
		}
		c.deskEnv, c.name, c.old = e.deskEnv, e.name, gkOldID
		c.finish = func() {
			e.show(t, gkScreen(t, "turn-thinking"))
			e.show(t, gkScreen(t, "turn-wrapup-answer"))
			e.show(t, gkScreen(t, "turn-wrapup-answer"))
		}
	case programs.IDAntigravity:
		e := newAgyCloseEnv(t)
		was := closeStartAgy
		closeStartAgy = func(m *Model) func(context.Context, string, string, bool, string) (agentsview.AntigravityFresh, error) {
			start := was(m)
			return func(ctx context.Context, dir, name string, skip bool, greeting string) (agentsview.AntigravityFresh, error) {
				hand(ctx)
				return start(ctx, dir, name, skip, greeting)
			}
		}
		c.deskEnv, c.name, c.old = e.deskEnv, e.name, agyOldID
		c.finish = func() {
			e.show(t, agyWorking)
			e.show(t, agyAnswered("Memory: NOTES.md", "Git: abc1234 Wrap up", "Open loops: none"))
			e.show(t, agyIdle)
		}
	case programs.IDMuse:
		e := newMuseCloseEnv(t)
		kept := filepath.Join(musecli.DataDir(e.m.userHome), "sessions", "2026", "12", "17", museOldID)
		if err := os.MkdirAll(kept, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(kept, "session.jsonl"), []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		was := closeStartMuse
		closeStartMuse = func(m *Model) func(context.Context, string, string, bool, string) (agentsview.AntigravityFresh, error) {
			start := was(m)
			return func(ctx context.Context, dir, name string, skip bool, greeting string) (agentsview.AntigravityFresh, error) {
				hand(ctx)
				return start(ctx, dir, name, skip, greeting)
			}
		}
		c.deskEnv, c.name, c.old = e.deskEnv, e.name, museOldID
		c.finish = func() {
			e.show(t, museWorking)
			e.show(t, museAnswered("Memory: NOTES.md", "Git: abc1234 Wrap up", "Open loops: none"))
			e.show(t, museIdle)
		}
	default:
		t.Fatalf("no close of a %s agent in this test", k.ID)
	}
	return c
}

func (c *handedClose) runsAs(t *testing.T, role string) {
	t.Helper()
	c.node(t).AgentRole = role
	if st, ok := c.m.agents.Inner().Started[c.name]; ok {
		st.Role = role
		c.m.agents.Inner().Started[c.name] = st
	}
}

func (c *handedClose) identity(t *testing.T, file, name string) {
	t.Helper()
	c.writeRole(t, file, "---\nname: "+name+"\nkind: agent\nbackend: "+c.k.ID+"\n---\nYou are "+name+".\n")
}

func TestACloseHandsOverWhereAnAgentLeftOffAndKeepsARenamedIdentity(t *testing.T) {
	eachClosingProgram(t, func(t *testing.T, k programs.Kind) {
		c := handedOn(t, k)
		c.identity(t, "presentations.md", "presentations")
		c.runsAs(t, "presentations")
		if err := c.m.ws.RenameRole("presentations.md", "research-presentations.md", "research-presentations"); err != nil {
			t.Fatal(err)
		}
		c.asks(t)
		if strings.Contains(c.question, "can't bring back") {
			t.Errorf("the question: %q", c.question)
		}
		c.goesThrough(t)
		if got := c.node(t).AgentRole; got != "research-presentations" || strings.Contains(c.m.notice, "can't bring back") {
			t.Errorf("its record says %q, notice %q", got, c.m.notice)
		}
		for _, want := range []string{"Memory: ", "Git: ", "Open loops: ", c.old, "Start nothing by yourself: wait for the next message."} {
			if !strings.Contains(c.handed[0], want) {
				t.Errorf("its new conversation was not told %q: %q", want, c.handed[0])
			}
		}
		if strings.Contains(c.handed[0], "\n") {
			t.Errorf("more than one line: %q", c.handed[0])
		}
	})
}

func TestACloseOfALeadHandsOverNothingMore(t *testing.T) {
	for _, id := range []string{programs.IDClaudeCode, programs.IDAntigravity} {
		c := handedOn(t, programs.ByID(id))
		if id == programs.IDClaudeCode {
			c.name = "boss"
		} else {
			makePosition(t, c.deskEnv, c.name, "lead")
		}
		c.asks(t)
		closeStep(c.m, pressCmd(c.m, "y"))
		c.finish()
		if len(c.handed) != 1 || c.handed[0] != "" {
			t.Errorf("%s: handed over %q", id, c.handed)
		}
	}
}

func TestADeletedIdentityIsLostAlsoWhenItsNameIsUsedAgain(t *testing.T) {
	c := handedOn(t, programs.ByID(programs.IDClaudeCode))
	c.identity(t, "talks.md", "talks")
	c.identity(t, "accountant.md", "accountant")
	c.runsAs(t, "talks")
	for _, step := range []error{
		c.m.ws.RenameRole("talks.md", "slides.md", "slides"),
		c.m.ws.DeleteRole("slides.md"),
		c.m.ws.RenameRole("accountant.md", "slides.md", "slides"),
	} {
		if step != nil {
			t.Fatal(step)
		}
	}
	c.asks(t)
	if !strings.Contains(c.question, "without its talks identity, which Arbor can't bring back") {
		t.Errorf("the question: %q", c.question)
	}
	c.goesThrough(t)
	if got := c.node(t).AgentRole; got != "talks" {
		t.Errorf("its record says %q", got)
	}
}

func TestAClosedAgentWithoutItsIdentityIsSaidInItsProgramsWords(t *testing.T) {
	m := newCloseEnv(t).m
	for _, k := range programs.All() {
		n := &tree.Node{AgentRuntime: k.Runtime, AgentRole: "Reader", SkipPermissions: true}
		r := &closeState{}
		r.left = m.closeLeftNow(r, n, "lit", nil)
		if said := m.closeIdentitySaid(r, n); r.left.Identity == "" || said != r.left.Words() {
			t.Errorf("%s: the question says %q, the end %q", k.Name, r.left.Words(), said)
		}
	}
}

func TestALongWrapUpKeepsItsOpenLoops(t *testing.T) {
	long := strings.Repeat("saved a note. ", 200)
	for ending, want := range map[string]string{
		"Memory: " + long + "\nGit: abc1234\nOpen loops: the third figure is missing": "Open loops: the third figure is missing",
		long + "Next: the third figure is missing":                                    "Next: the third figure is missing",
		"Memory: x\nOpen loops: the third figure is missing. " + long:                 "Open loops: the third figure is missing",
	} {
		said := CloseHandoverText(ending, "/old.jsonl")
		if !strings.Contains(said, want) || !strings.Contains(said, "the whole note is the last message of your previous conversation") || !strings.Contains(said, "/old.jsonl") || len([]rune(said)) > closeEndingMax+500 {
			t.Errorf("told %q", said)
		}
	}
	if said := CloseHandoverText(leftOff, "/old.jsonl"); strings.Contains(said, "shortened") {
		t.Errorf("told %q", said)
	}
}

func TestALostIdentityIsSaidBeforeTheAgentIsStopped(t *testing.T) {
	eachClosingProgram(t, func(t *testing.T, k programs.Kind) {
		c := handedOn(t, k)
		c.runsAs(t, "Reader")
		c.asks(t)
		if !strings.Contains(c.question, "without its Reader identity, which Arbor can't bring back") || !strings.Contains(c.question, "i gives it another") {
			t.Errorf("the question: %q", c.question)
		}
		c.goesThrough(t)
		if !strings.Contains(c.m.notice, "without its Reader identity") || !strings.Contains(c.m.notice, ":close "+c.name+", then i, gives it one") {
			t.Errorf("notice %q", c.m.notice)
		}
	})
}

func TestIInTheCloseQuestionGivesTheAgentAnIdentity(t *testing.T) {
	eachClosingProgram(t, func(t *testing.T, k programs.Kind) {
		c := handedOn(t, k)
		c.runsAs(t, "Reader")
		c.identity(t, "aa.md", "aa")
		c.identity(t, "zz.md", "zz")
		c.asks(t, "i")
		p := c.m.closing.picking
		if p == nil {
			t.Fatalf("no choice of identities: %q", c.m.notice)
		}
		for range len(p.names) {
			if p.names[p.at] != "zz" {
				pressCmd(c.m, "j")
			}
		}
		if line := c.m.closePrompt(); !strings.HasPrefix(line, "Identity for "+c.name+": zz (") || !slices.Contains(p.names, "aa") {
			t.Fatalf("the line %q, choices %q", line, p.names)
		}
		pressCmd(c.m, "enter")
		if said := c.m.closePrompt(); !strings.Contains(said, "with the identity zz") || strings.Contains(said, "Reader") {
			t.Errorf("the question after it: %q", said)
		}
		c.goesThrough(t)
		if got := c.node(t).AgentRole; got != "zz" || strings.Contains(c.m.notice, "Reader") {
			t.Errorf("its record says %q, notice %q", got, c.m.notice)
		}
	})
}

func TestEscInTheIdentityChoiceGoesBackToTheQuestion(t *testing.T) {
	c := handedOn(t, programs.ByID(programs.IDClaudeCode))
	c.identity(t, "aa.md", "aa")
	c.asks(t, "i", "esc")
	if c.m.closing.phase != closeConfirm || c.m.closePrompt() != c.question {
		t.Errorf("phase %v, %q", c.m.closing.phase, c.m.closePrompt())
	}
	c.m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if c.m.closing.phase != closeNone {
		t.Errorf("Esc in the question left phase %v", c.m.closing.phase)
	}
}

func TestAProjectCloseSaysALostIdentityFirst(t *testing.T) {
	r := newCloseEnv(t)
	r.m.tree.Get(r.nodes["solo"]).AgentRole = "Reader"
	r.m.agents.PointAgentsAt("head:" + r.a.ID)
	colon(r.m, "close")
	pane := strings.Join(strings.Fields(r.m.closeAllText(200, 60)), " ")
	if !strings.Contains(pane, "solo, without its Reader identity, which Arbor can't bring back") || !strings.Contains(pane, ":close solo, then i, gives it one") {
		t.Errorf("the pane: %s", pane)
	}
}

func TestALostIdentityComesWithItsWayOutAtEveryStartAgain(t *testing.T) {
	eachStartAgain(t, "--chrome", "", func(t *testing.T, e *deskEnv, _ tmuxdesk.StartOptions, before string) {
		if !strings.Contains(before, "Lead") || !strings.Contains(e.m.notice, "bravo, then i, gives it one") && !strings.Contains(e.m.notice, ":close NAME, then i, gives it one") {
			t.Errorf("before %q, after %q", before, e.m.notice)
		}
	}, ranAsLead)
}

func TestPausingAnAgentSaysItsIdentityIsLostFirst(t *testing.T) {
	r := newCloseEnv(t)
	r.m.tree.Get(r.nodes["solo"]).AgentRole = "Reader"
	selectAgent(t, r.m, "solo")
	runFlow(r.m, pressCmd(r.m, "w"))
	if !strings.Contains(r.m.notice, "Pause solo? y/n") || !strings.Contains(r.m.notice, "without its Reader identity, which Arbor can't bring back") || !strings.Contains(r.m.notice, ":close solo, then i, gives it one") {
		t.Errorf("the question: %q", r.m.notice)
	}
	if r.m.tree.Get(r.nodes["solo"]).Paused {
		t.Error("it was paused before the answer")
	}
}

func TestAProjectPauseSaysALostIdentityFirst(t *testing.T) {
	r := newCloseEnv(t)
	r.m.tree.Get(r.nodes["solo"]).AgentRole = "Reader"
	r.m.agents.PointAgentsAt("head:" + r.a.ID)
	pressCmd(r.m, "w")
	if r.m.pauseAll == nil {
		t.Fatalf("no question: %q", r.m.notice)
	}
	pane := strings.Join(strings.Fields(r.m.pauseAllText(300, 60)), " ")
	if !strings.Contains(pane, "solo; w later brings it back, without its Reader identity, which Arbor can't bring back") || !strings.Contains(pane, ":close solo, then i, gives it one") {
		t.Errorf("the pane: %s", pane)
	}
}
