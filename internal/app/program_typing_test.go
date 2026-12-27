package app

import (
	"context"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func typingTarget(k programs.Kind) tmuxdesk.Target {
	target := tmuxdesk.Target{PaneID: "%7", Session: "lead"}
	if k.Tracking == programs.TrackByProcess {
		target.PID = 4242
	}
	return target
}

func TestAReplyNeverGoesIntoAPaneThatRunsSomethingElse(t *testing.T) {
	for _, k := range programs.All() {
		for name, pane := range map[string]string{
			"a shell":       "lead\tzsh\t100\tzsh",
			"other program": "lead\tvim\t555\tvim",
			"other session": "else\t" + k.Process() + "\t100\t" + k.Program,
		} {
			t.Run(k.ID+"/"+name, func(t *testing.T) {
				s := leadScreensOf(t, k.ID)
				d, log := leadDesk(t, k, "100", s.empty, s.typed, s.typed)
				t.Setenv("FAKE_TMUX_PANEINFO", pane)
				if _, err := d.ReplyMessage(context.Background(), typingTarget(k), k.Program, s.text); err == nil {
					t.Error("it says the reply was sent")
				}
				if typed := leadTyped(t, log); len(typed) != 0 {
					t.Errorf("typed %q", typed)
				}
			})
		}
	}
}

func TestAReplyNeverGoesInWhileTheAgentWorksOrAsks(t *testing.T) {
	for _, k := range programs.All() {
		s := leadScreensOf(t, k.ID)
		for name, screen := range map[string]string{"works": s.working, "asks": s.asking} {
			t.Run(k.ID+"/"+name, func(t *testing.T) {
				d, log := leadDesk(t, k, "100", screen, s.typed, s.typed)
				if _, err := d.ReplyMessage(context.Background(), typingTarget(k), k.Program, s.text); err == nil {
					t.Error("it says the reply was sent")
				}
				if typed := leadTyped(t, log); len(typed) != 0 {
					t.Errorf("typed %q", typed)
				}
			})
		}
	}
}

func TestADigitNeverAnswersAPromptThatChanged(t *testing.T) {
	prompts := map[string]string{
		programs.IDClaudeCode: leadScreensOf(t, programs.IDClaudeCode).asking,
		programs.IDCodex:      approvalScreen,
		programs.IDGrok:       gkScreen(t, "approval-command-captured-80x24"),
	}
	for _, k := range programs.All() {
		if !k.Has(programs.NumberedAnswers) {
			continue
		}
		asked := prompts[k.ID]
		want := tmuxdesk.ParsePromptFor(k.Program, asked)
		want.PaneID = "%7"
		if !want.Answerable() {
			t.Errorf("%s: no prompt to answer: %+v", k.Name, want)
			continue
		}
		changed := strings.ReplaceAll(asked, "Yes", "Yep")
		if changed == asked {
			t.Errorf("%s: the changed prompt is the same", k.Name)
		}
		for name, screen := range map[string]string{"gone": leadScreensOf(t, k.ID).empty, "changed": changed} {
			t.Run(k.ID+"/"+name, func(t *testing.T) {
				d, log := leadDesk(t, k, "100", screen)
				if _, err := d.AnswerChoice(context.Background(), typingTarget(k), want, 1); err == nil {
					t.Error("it says the prompt was answered")
				}
				if typed := leadTyped(t, log); len(typed) != 0 {
					t.Errorf("typed %q", typed)
				}
			})
		}
		t.Run(k.ID+"/the same", func(t *testing.T) {
			d, log := leadDesk(t, k, "100", asked)
			if _, err := d.AnswerChoice(context.Background(), typingTarget(k), want, 1); err != nil || len(leadTyped(t, log)) != 1 {
				t.Errorf("%v, typed %q", err, leadTyped(t, log))
			}
		})
	}
}
