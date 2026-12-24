package app

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestACheckingRowShowsItsHeldMessageAndTheRightPaneTheWholeReason(t *testing.T) {
	for _, k := range programs.All() {
		for _, width := range []int{80, 160} {
			t.Run(k.ID, func(t *testing.T) {
				e := homeEnvAt(t, keys.DefaultSettings(), width, 45)
				m := e.m
				n, _ := stoppedAgent(t, m)
				n.StoppedByRestart, n.AgentRuntime, n.WorktreePath = false, k.Runtime, n.ClaudeCwd
				n.ResumeID = "0199aaaa-0000-4000-8000-000000000001"
				if k.IsOpenCode() {
					n.ResumeID = "ses_000000000001abcdefghijklmn"
				}
				a := m.agents.Inner()
				why, short := "tmux can't list its panes, so "+k.Name+"'s agents can't be seen now", "waits: tmux fails"
				if k.IsClaudeCode() {
					a.ClaudeListFailed, a.PollErr = true, "claude agents took too long"
					why, short = "Claude Code's agent list can't be read (claude agents took too long)", "waits: claude fails"
				} else {
					a.PanesUnread = true
				}
				m.showViewRaw(common.ViewAgents)
				m.View()
				for range 20 {
					if row, ok := m.agents.CursorRow(); ok && row.NodeID == n.ID {
						break
					}
					pressDrawn(m, "j")
				}
				row, ok := m.agents.CursorRow()
				if !ok || row.NodeID != n.ID {
					t.Fatalf("cursor on %+v", row)
				}
				if strings.Contains(oneScreenText(m), ui.HeldMark) {
					t.Fatal("marked with nothing held")
				}
				a.Answer.Held.All = map[string]workspace.HeldMessage{workspace.HeldKey(row.ProjectID, "bright-moss"): {
					ID: workspace.NewHeldID(), State: workspace.HeldWaiting, Project: row.ProjectID, Agent: "bright-moss", Shown: "bright-moss",
					Program: k.Program, Pane: "%1", PID: 100, Text: "run the tests", At: time.Now().UTC(),
				}}
				screen := oneScreenText(m)
				if !strings.Contains(screen, "moss "+ui.HeldMark) || !strings.Contains(screen, "checking") || !strings.Contains(screen, short) {
					t.Errorf("the row (%s) does not say that a message waits:\n%s", row.State, screen)
				}
				if d := m.oneDetail(); d == nil || !strings.Contains(d.Held, "waiting: "+why) {
					t.Fatalf("the right pane: %+v", d)
				} else if text := flat(ui.RenderOneDetail(*d, 40, 30)); !strings.Contains(text, why) {
					t.Errorf("the right pane cuts it: %q", text)
				}
				if text := flat(strings.Split(m.agents.Detail(60, 30), "\n")); !strings.Contains(text, why) {
					t.Errorf("its details: %q", text)
				}
			})
		}
	}
}

func TestTheOwedBoxSaysAt80ColumnsThatThePromptWasOver64KB(t *testing.T) {
	const note = "Prompt over 64 KB: only its start is here"
	for _, cut := range []bool{false, true} {
		m := homeEnvAt(t, keys.DefaultSettings(), 80, 24).m
		m.showViewRaw(common.ViewAgents)
		box := &m.agents.Inner().Answer.Reply
		box.Open, box.Hold, box.HoldFirst, box.HoldCut = true, 2, true, cut
		box.Who.Name, box.Who.Program = "keen", programs.ByID(programs.IDCodex).Program
		box.HoldOwed, box.HoldNote = &workspace.StartNote{Session: "keen"}, "it started without its first message"
		if screen := oneScreenText(m); strings.Contains(screen, note) != cut || !strings.Contains(screen, "Hold for keen") {
			t.Errorf("cut %v:\n%s", cut, screen)
		}
	}
}

func flat(lines []string) string {
	return strings.Join(strings.Fields(ansi.Strip(strings.Join(lines, " "))), " ")
}

func TestTheBriefFlagOfALeadThatAskedSaysTheNudgeWaits(t *testing.T) {
	l := newLeadEnv(t)
	l.setTimes(t, 3*24*time.Hour, time.Hour)
	var key string
	for _, r := range l.m.leadRows() {
		key = r.Key
	}
	inner := l.m.agents.Inner()
	if inner.Tokens == nil {
		inner.Tokens = map[string]tokens.Figure{}
	}
	f := inner.Tokens[key]
	f.Asked = true
	inner.Tokens[key] = f
	l.tick(t)
	if it, ok := l.flag("brief:"); !ok || !strings.Contains(it.Line, "waits for your answer") || len(l.send.all()) != 0 {
		t.Errorf("asked: %+v, typed %+v", it, l.send.all())
	}
	f.Asked = false
	inner.Tokens[key] = f
	l.tick(t)
	if it, ok := l.flag("brief:"); !ok || !strings.HasPrefix(it.Line, "nudged at") || len(l.send.all()) != 1 {
		t.Errorf("answered: %+v, typed %+v", it, l.send.all())
	}
}
