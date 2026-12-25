package agentsview

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

const (
	quitThread    = "0199aaaa-0000-7000-8000-000000000001"
	resumedThread = "0199aaaa-0000-7000-8000-000000000002"
	laterThread   = "0199aaaa-0000-7000-8000-000000000003"
)

type resumedCodex struct {
	*codexInTmux
	m      *State
	opened time.Time
}

func newResumedCodex(t *testing.T, how, words string) *resumedCodex {
	t.Helper()
	c := &resumedCodex{codexInTmux: newCodexInTmux(t), opened: time.Now().Add(-2 * time.Hour)}
	c.m, _, _, _ = newState(t)
	codexThreadFile(t, c.home, c.dir, resumedThread, c.opened.Add(-24*time.Hour), 20000, "")
	codexThreadFile(t, c.home, c.dir, quitThread, c.opened.Add(time.Hour), 70000, "")
	line := codexStandIn(t) + " " + words
	if how == "typed in a shell" {
		c.pane, _ = wBareShell(t, c.run, "a", c.dir)
		c.run("send-keys", "-t", c.pane, line, "Enter")
	} else {
		if how == "in a shell's line" {
			line += "; true"
		}
		c.run("new-session", "-d", "-s", "a", "-c", c.dir, line)
		c.pane = c.run("list-panes", "-t", "=a:", "-F", "#{pane_id}")
	}
	c.waitFor(t, "codex is up")
	return c
}

func (c *resumedCodex) look(records map[string][]codexRecord) (figure string) {
	res := CodexResult{Ok: true, Panes: []CodexPane{{Name: "a", Path: c.dir, PaneID: c.pane, Created: c.opened}}}
	listedPanePIDs(context.Background(), c.desk, nil, &res)
	c.m.agents.CodexPanes = res.Panes
	own := codexConversations(nil, codexHome(c.home), records, res.Panes)
	got, _ := readFiles(&tokens.Cache{}, tokenTargets(c.home, codexHome(c.home), nil, nil, res.Panes, own))
	if fig, ok := got["codex:a"]; ok {
		return fig.Text()
	}
	return ""
}

func TestACodexResumedByHandIsInTheConversationItsLineNames(t *testing.T) {
	for _, how := range []string{"typed in a shell", "in a shell's line", "the pane's own"} {
		t.Run(how, func(t *testing.T) {
			c := newResumedCodex(t, how, "resume "+resumedThread)
			if got := c.look(nil); got != "20%" {
				t.Errorf("the row shows %q, want the resumed one's 20%%", got)
			}
			if got := c.look(map[string][]codexRecord{"a": {{reportAs: "report-of-the-quit-one", conv: quitThread, reported: true}}}); got != "20%" {
				t.Errorf("with a record of the one that was quit the row shows %q", got)
			}
			if side := c.m.SideSource(programs.CodexKey("a"), 5); side.Fork != resumedThread {
				t.Errorf("the side panel takes %q", side.Fork)
			}
			codexThreadFile(t, c.home, c.dir, laterThread, time.Now(), 10000, "")
			if got := c.look(nil); got != "" {
				t.Errorf("another conversation began since and the row shows %q", got)
			}
			if b := c.m.BranchSource(programs.CodexKey("a")); b.Fork != "" || !strings.Contains(b.Why, "another one began there") {
				t.Errorf("b takes %q, says %q", b.Fork, b.Why)
			}
		})
	}
}

func TestBForksTheConversationACodexResumedByHandIsIn(t *testing.T) {
	for _, words := range []string{"resume ", "--yolo resume ", "resume --all "} {
		c := newResumedCodex(t, "typed in a shell", words+resumedThread)
		if got := c.look(nil); got != "20%" {
			t.Errorf("%s: the row shows %q", words, got)
		}
		if b := c.m.BranchSource(programs.CodexKey("a")); b.Fork != resumedThread || b.Why != "" {
			t.Errorf("%s: b forks %q (%q), want %s", words, b.Fork, b.Why, resumedThread)
		}
	}
}

func TestACodexResumedWithNoIDOnItsLineIsNotGuessed(t *testing.T) {
	for _, words := range []string{"resume", "resume --last", "resume my-name", "--image shot.png resume " + resumedThread} {
		t.Run(words, func(t *testing.T) {
			c := newResumedCodex(t, "typed in a shell", words)
			if got := c.look(nil); got != "" {
				t.Errorf("the row shows %q", got)
			}
			if side := c.m.SideSource(programs.CodexKey("a"), 5); side.Fork != "" {
				t.Errorf("the side panel takes %q", side.Fork)
			}
			if b := c.m.BranchSource(programs.CodexKey("a")); b.Fork != "" || !strings.Contains(b.Why, "could not read a conversation id on its command line") {
				t.Errorf("b takes %q, says %q", b.Fork, b.Why)
			}
		})
	}
}
