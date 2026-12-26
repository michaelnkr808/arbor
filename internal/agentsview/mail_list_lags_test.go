package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func (r *mailRig) paneGone(t *testing.T, pane string) (back func()) {
	t.Helper()
	real := r.s.desk.TmuxBin
	bin := filepath.Join(t.TempDir(), "tmux")
	script := "#!/bin/sh\ncase \" $* \" in *\" -t " + pane + " \"*) echo \"can't find pane: " + pane + "\" >&2; exit 1;; esac\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	r.s.desk.TmuxBin = bin
	return func() { r.s.desk.TmuxBin = real }
}

func (r *mailRig) holdNow(t *testing.T, conversation string) {
	t.Helper()
	e := workspace.HeldMessage{ID: workspace.NewHeldID(), State: workspace.HeldWaiting, Project: r.project.ID, Agent: "ag", Program: r.k.Program, Pane: "%7", PID: 100,
		Process: "100/777", Conversation: conversation, Text: MailText("lead", "run the tests"), At: r.now.UTC(), From: "lead"}
	if r.k.IsClaudeCode() {
		e.PID = 4242
	}
	if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) { all[workspace.HeldKey(e.Project, e.Agent)] = e }); err != nil {
		t.Fatal(err)
	}
}

func TestMailWaitsWhileTheListStillShowsThePaneBeforeARestart(t *testing.T) {
	for _, at := range []string{"in the mailbox", "already held"} {
		t.Run(at, func(t *testing.T) {
			eachMailRig(t, func(t *testing.T, r *mailRig) {
				if at == "already held" {
					r.holdNow(t, "conv-ag")
				} else {
					r.mail(t, "lead", "run the tests", "%7", 100, *r.now)
				}
				r.node.Process.TmuxPane, r.node.Process.TmuxPID = "%9", 110
				back := r.paneGone(t, "%7")
				r.polls(t, 3, 20*time.Second)
				if len(r.told(t, "lead")) != 0 || len(r.heldFile(t))+len(r.mailFile(t)) != 1 || r.pasted() != 0 || strings.Contains(r.h.notice, "Could not") {
					t.Fatalf("held %+v, mail %+v, notice %q", r.heldFile(t), r.mailFile(t), r.h.notice)
				}
				back()
				r.node.Process.TmuxPane, r.node.Process.TmuxPID = "%7", 100
				r.polls(t, 4, time.Minute)
				if r.pasted() != 1 || len(r.told(t, "lead")) != 0 {
					t.Errorf("pasted %d, held %+v, mail %+v, notice %q", r.pasted(), r.heldFile(t), r.mailFile(t), r.h.notice)
				}
			})
		})
	}
}

func TestAnOldMailFolderMessageWaitsForARestart(t *testing.T) {
	eachMailRig(t, func(t *testing.T, r *mailRig) {
		r.node.Process.Since = r.now.Add(-10 * time.Hour).UnixMilli()
		r.folder(t, "the tests pass", 2*time.Hour, "lead")
		if mail := r.mailFile(t); len(mail) != 0 {
			t.Fatalf("given up: %+v, notice %q", mail, r.h.notice)
		}
		cx := r.s.agents.CodexPanes[len(r.s.agents.CodexPanes)-1]
		r.lists("ag", "lead")
		r.s.agents.CodexPanes = append(r.s.agents.CodexPanes, cx)
		runDrops(t, r.s, r.s.mailDropTick())
		if mail := r.mailFile(t); len(mail) != 1 || mail[0].To != "ag" || mail[0].Text != "the tests pass" {
			t.Errorf("mail %+v, notice %q", mail, r.h.notice)
		}
	})
}

func TestHeldMailFollowsANewConversationOfTheSameProcess(t *testing.T) {
	eachMailRig(t, func(t *testing.T, r *mailRig) {
		r.node.Process.Since = 0
		r.holdNow(t, "before the clear")
		r.polls(t, 5, time.Minute)
		if r.pasted() != 1 || len(r.told(t, "lead")) != 0 {
			t.Errorf("pasted %d, held %+v, notice %q", r.pasted(), r.heldFile(t), r.h.notice)
		}
	})
}

func TestThePersonSeesThatASenderInAHeldProjectWasNotTold(t *testing.T) {
	eachMailRig(t, func(t *testing.T, r *mailRig) {
		r.mail(t, "lead", "run the tests", "%7", 100, *r.now)
		own := r.h.project
		r.h.project = workspace.Project{ID: "another"}
		r.h.others = []ProjectTree{{ID: own.ID, Tree: r.h.tree, Held: true}}
		r.began = r.now.Add(time.Hour)
		r.lists("lead")
		for _, panes := range [][]CodexPane{r.s.agents.CodexPanes, r.s.agents.OpenCodePanes, r.s.agents.BasicPanes} {
			for i := range panes {
				panes[i].Created = r.began
			}
		}
		r.polls(t, 2, 25*time.Hour)
		if len(r.told(t, "lead")) != 0 || !strings.Contains(r.h.notice, "(lead was not told: another Arbor window holds its project") {
			t.Errorf("mail %+v, the person sees %q", r.mailFile(t), r.h.notice)
		}
	})
}
