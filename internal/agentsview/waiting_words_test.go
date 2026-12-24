package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestTheLineUnderARowStartsWithWhyItsMessageWaits(t *testing.T) {
	eachListRig(t, func(t *testing.T, r *listRig) {
		r.polls(t, 1, true, true)
		r.put(t, "held")
		r.polls(t, 1, !r.k.IsClaudeCode(), r.k.IsClaudeCode())
		row, found := Row{}, false
		for _, x := range r.s.agentRowsWith(false) {
			if x.TmuxName == "ag" {
				row, found = x, true
			}
		}
		if !found {
			t.Fatal("no row")
		}
		short := r.s.HeldShort(row)
		why, text, _ := strings.Cut(short, " · ")
		if !strings.HasPrefix(why, "waits: ") || !strings.HasSuffix(why, " fails") || ansi.StringWidth(why) > 19 || text != r.text {
			t.Errorf("%q", short)
		}
		r.polls(t, 1, true, true)
		if r.s.HeldShort(row) != r.s.HeldLine(row) {
			t.Errorf("with its list read: %q", r.s.HeldShort(row))
		}
	})
}

func TestMailToAnAgentThatIsStartingOrEndedNamesNoUnknownProgram(t *testing.T) {
	for _, state := range []string{"starting", "ended"} {
		t.Run(state, func(t *testing.T) {
			eachListRig(t, func(t *testing.T, r *listRig) {
				r.polls(t, 1, true, true)
				project := r.msg.Groups["s1"].ProjectID
				for _, p := range append(append(r.msg.Codex.Panes, r.msg.OpenCode.Panes...), r.msg.Basic.Panes...) {
					project = p.ProjectID
				}
				r.msg.Tmux.Live["new"] = true
				r.s.agents.Started = map[string]StartedAgent{"new": {At: *r.now, ProjectID: project, Pane: "%8", PID: 300, Program: r.k.Program, Ended: state == "ended"}}
				if err := r.h.ws.PostMail(workspace.MailMessage{ID: workspace.NewHeldID(), Project: project, To: "new", From: "lead", Text: r.text, At: r.now.UTC(), Pane: "%8", PanePID: 300}); err != nil {
					t.Fatal(err)
				}
				r.h.notice = ""
				r.polls(t, 2, true, false)
				if want := "A message from lead to new waits: tmux can't list its panes, so Arbor can't tell whether new is running"; r.h.notice != want || r.arrived() != 0 {
					t.Errorf("notice %q, typed %d times", r.h.notice, r.arrived())
				}
			})
		})
	}
}

func (r *cutStart) longIdentity(t *testing.T, size int) {
	t.Helper()
	prompt := filepath.Join(t.TempDir(), "cx.md")
	if err := os.WriteFile(prompt, []byte(strings.Repeat("i", size)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.h.resolved = tmuxdesk.StartOptions{Program: r.k.Program, PromptFile: prompt}
	r.stopped(t, "keen").AgentRole = "Cx"
	r.s.syncRoles()
}

func TestARestoreSaysThatItCutTheFirstPrompt(t *testing.T) {
	cutAt := "(cut at " + strconv.Itoa(tmuxdesk.MaxSendBytes) + " characters)"
	for size, want := range map[int]string{
		20:                        "",
		tmuxdesk.MaxSendBytes + 5: "keen: only the start of its identity's prompt went in",
	} {
		t.Run(strconv.Itoa(size), func(t *testing.T) {
			eachCutStart(t, func(t *testing.T, r *cutStart) {
				if r.k.FirstPrompt != programs.PromptTyped && r.k.FirstPrompt != programs.PromptArg {
					t.Skip("it reads its prompt from a file, whole")
				}
				if r.k.Learns(programs.ConversationNamed) {
					t.Skip("Arbor names its session, so it never comes back without a conversation")
				}
				r.longIdentity(t, size)
				r.s.SetCodexPromptTyper(func(context.Context, string, string) error { return nil })
				r.h.notice = ""
				if _, err := r.s.RestoreAgent(context.Background(), RestoreSpec{Runtime: r.k.Runtime, ID: r.conv(), NoConversation: true, Dir: r.alpha.Path, Name: "keen", AskedName: "keen", ProjectID: r.alpha.ID, Role: "Cx"}); err != nil {
					t.Fatal(err)
				}
				r.s.showRoleNote()
				if want == "" && r.h.notice != "" || !strings.HasPrefix(r.h.notice, want) || want != "" && !strings.HasSuffix(r.h.notice, cutAt) {
					t.Errorf("%d bytes: %q", size, r.h.notice)
				}
			})
		})
	}
}

func TestTheStartNoticeNeverCallsACutPromptWhole(t *testing.T) {
	for _, first := range []string{"", "typed"} {
		for _, lines := range []string{"", cutLines, cutRules, cutRulesAndLines} {
			if got := StartedNotice(AgentStartedMsg{Name: "cx", FirstMessage: first, PromptCut: true, LinesCut: lines}); strings.Contains(got, "whole") {
				t.Errorf("%q, %q: %q", first, lines, got)
			}
		}
	}
	if got := StartedNotice(AgentStartedMsg{Name: "cx", FirstMessage: "typed", LinesCut: cutLines}); !strings.Contains(got, "with its whole identity prompt, but the end of its project lines did not fit") {
		t.Errorf("only the lines cut: %q", got)
	}
}

func TestTheBoxSaysThatAPromptFileOver64KBIsNotAllThere(t *testing.T) {
	for size, cut := range map[int]bool{MaxPromptFile - 100: false, MaxPromptFile + 100: true} {
		r := newCutStart(t, programs.ByID(programs.IDCodex))
		r.longIdentity(t, size)
		ctx, cancel := context.WithCancel(context.Background())
		r.s.SetCodexPromptTyper(func(context.Context, string, string) error { cancel(); return ctx.Err() })
		_, err := r.s.RestoreAgent(ctx, RestoreSpec{Runtime: r.k.Runtime, NoConversation: true, Dir: r.alpha.Path, Name: "keen", AskedName: "keen", ProjectID: r.alpha.ID, Role: "Cx"})
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		r.reopen(t)
		r.s.syncRoles()
		r.heal(t)
		r.box(t, r.s)
		if lines := r.s.ReplyBoxLines(46); slices.Contains(lines, "Prompt over 64 KB: only its start is here") != cut {
			t.Errorf("%d bytes: %q", size, lines[:4])
		}
	}
}
