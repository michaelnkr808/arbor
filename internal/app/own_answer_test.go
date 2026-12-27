package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/agentsview"
)

func TestAnotherAgentsNoticeDoesNotEndABringBack(t *testing.T) {
	r := newResumeEnv(t)
	inner := resumeAllOne
	resumeAllOne = func(m *Model, row agentsview.Row) (tea.Cmd, string) {
		if row.Name == "boss" {
			return nil, ""
		}
		return inner(m, row)
	}
	r.pauseOf(t, "boss", "spec", "solo")
	r.onHeading()
	pressCmd(r.m, "y")
	b := r.m.pauseAll
	r.m.notice = "Not resumed: stranger: tmux had not answered in time, and nothing of that start runs"
	r.m.Update(pauseTick{})
	if b.items[0].done || b.cur != b.items[0] {
		t.Errorf("boss was ended by a line about another agent: %q", b.items[0].why)
	}
}

func holder(t *testing.T, answer func(id string) (string, bool)) {
	t.Helper()
	was := conversationHolder
	conversationHolder = func(_, _, id, _ string) (string, bool) { return answer(id) }
	t.Cleanup(func() { conversationHolder = was })
}

func endRun(t *testing.T, p *pauseEnv, step func()) {
	t.Helper()
	for i := 0; i < 40 && p.m.pauseAll != nil; i++ {
		step()
		_, cmd := p.m.Update(pauseTick{})
		pauseFlow(p.m, cmd)
	}
	if p.m.pauseAll != nil {
		t.Fatalf("the run did not end: %q", p.m.notice)
	}
}

func TestAStrangersLineDoesNotEndAStartThatOpensNoPane(t *testing.T) {
	p := newPauseEnv(t)
	p.T = t
	p.pauseOf(t, "boss", "spec", "solo")
	holder(t, func(string) (string, bool) { return "process 7 has it", true })
	for _, name := range []string{"boss", "spec", "solo"} {
		n := p.node(name)
		n.Process.TmuxPane, n.WorktreePath = "", ""
	}
	p.onHeading()
	cmd := pressCmd(p.m, "y")
	b := p.m.pauseAll
	if b == nil || b.cur == nil || b.cur.name != "boss" || b.cur.folded {
		t.Fatalf("boss is not being started without a pane: %q", p.m.notice)
	}
	p.m.notice = "Not resumed: stranger: tmux had not answered in time, and nothing of that start runs"
	p.m.Update(pauseTick{})
	if b.cur != b.items[0] || b.items[0].done {
		t.Fatalf("a stranger's line ended boss: %q", b.items[0].why)
	}
	pauseFlow(p.m, cmd)
	endRun(t, p, func() {})
	if log := closeLogText(p.m); strings.Contains(log, "stranger") || !strings.Contains(log, "boss: "+agentops.ConversationAlreadyRuns) {
		t.Errorf("the log does not give boss its own reason:\n%s", log)
	}
}

func TestAnAnswerOutlivesTheLineUntilTheRecordCanBeRead(t *testing.T) {
	p := newPauseEnv(t)
	p.T = t
	p.pauseOf(t, "boss", "spec", "solo")
	holder(t, func(string) (string, bool) { return "process 7 has it", true })
	p.onHeading()
	cmd := pressCmd(p.m, "y")
	b := p.m.pauseAll
	if b == nil || b.cur == nil || !b.cur.folded {
		t.Fatalf("boss's start opened no pane: %q", p.m.notice)
	}
	boss := b.cur
	for _, msg := range messages(cmd) {
		p.m.updateMsg(msg)
	}
	if p.m.tv.AgentFoldOpen() || boss.done {
		t.Fatalf("the answer is not in, or was taken already: done %v", boss.done)
	}
	release := holdOpenLock(t, p.m, p.a.ID)
	p.m.Update(pauseTick{})
	if boss.done {
		t.Fatal("decided on a record it could not read")
	}
	p.m.notice = "Settings saved"
	release()
	p.m.Update(pauseTick{})
	if !boss.done || !strings.HasPrefix(boss.why, agentops.ConversationAlreadyRuns) || !boss.skip {
		t.Errorf("done %v skip %v why %q, want boss's own reason", boss.done, boss.skip, boss.why)
	}
}
