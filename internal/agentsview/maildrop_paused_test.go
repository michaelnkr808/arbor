package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func (r *mailRig) dropTick(t *testing.T, names ...string) {
	t.Helper()
	r.lists(names...)
	r.s.agents.CodexPanes = append(r.s.agents.CodexPanes, CodexPane{Name: "cx1", State: CodexWorking, Path: r.project.Path, PaneID: "%31", ProjectID: r.project.ID, ProjectName: r.project.Name, Found: true})
	runDrops(t, r.s, r.s.mailDropTick())
}

func TestAMailFolderMessageWaitsForAPausedAgent(t *testing.T) {
	for name, stop := range map[string]func(r *mailRig, on bool){
		"paused":               func(r *mailRig, on bool) { r.node.Paused = on },
		"stopped by a restart": func(r *mailRig, on bool) { r.node.StoppedByRestart = on },
	} {
		t.Run(name, func(t *testing.T) {
			eachMailRig(t, func(t *testing.T, r *mailRig) {
				stop(r, true)
				r.node.Process.TmuxPane, r.node.Process.TmuxPID = "%3", 90
				r.folder(t, "the tests pass", 0, "lead")
				for range 4 {
					*r.now = r.now.Add(time.Hour)
					r.dropTick(t, "lead")
					r.polls(t, 1, time.Second)
				}
				if mail := r.mailFile(t); len(mail) != 1 || mail[0].To != "ag" || len(r.told(t, "cx1")) != 0 || r.pasted() != 0 {
					t.Fatalf("paused: mail %+v, notice %q", mail, r.h.notice)
				}
				stop(r, false)
				r.node.Process.TmuxPane, r.node.Process.TmuxPID = "%7", 100
				r.dropTick(t, "ag", "lead")
				r.polls(t, 4, time.Minute)
				if r.pasted() != 1 || !strings.Contains(r.text(), "the tests pass") || len(r.told(t, "cx1")) != 0 {
					t.Errorf("back: pasted %d, mail %+v, notice %q", r.pasted(), r.mailFile(t), r.h.notice)
				}
			})
		})
	}
}

func TestAMailFolderMessageForAPausedAgentIsGivenUpAfterADay(t *testing.T) {
	eachMailRig(t, func(t *testing.T, r *mailRig) {
		r.node.Paused = true
		r.folder(t, "the tests pass", 0, "lead")
		*r.now = r.now.Add(25 * time.Hour)
		r.dropTick(t, "lead")
		r.polls(t, 3, time.Minute)
		if told := r.told(t, "cx1"); len(told) != 1 || !strings.Contains(told[0].Text, "older than a day") {
			t.Errorf("mail %+v, notice %q", r.mailFile(t), r.h.notice)
		}
	})
}

func TestMessagesForAPausedAgentDoNotHoldUpThoseForOthers(t *testing.T) {
	eachMailRig(t, func(t *testing.T, r *mailRig) {
		r.node.Paused = true
		dir := filepath.Join(r.h.ws.MailDropRoot(), "cx1")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		for i := range 25 {
			if _, err := workspace.LeaveMailDrop(dir, workspace.MailDrop{Project: r.project.ID, To: "ag", Text: "wait", At: r.now.Add(time.Duration(i-60) * time.Second).UTC()}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := workspace.LeaveMailDrop(dir, workspace.MailDrop{Project: r.project.ID, To: "lead", Text: "for lead", At: r.now.UTC()}); err != nil {
			t.Fatal(err)
		}
		r.dropTick(t, "lead")
		r.dropTick(t, "lead")
		forLead, forAg := 0, 0
		for _, mail := range r.mailFile(t) {
			switch mail.To {
			case "lead":
				forLead++
			case "ag":
				forAg++
			}
		}
		if left, _ := os.ReadDir(dir); forLead != 1 || forAg != workspace.MaxMailPerAgent || len(left) != 25-workspace.MaxMailPerAgent {
			t.Errorf("lead has %d, ag %d, %d left, notice %q", forLead, forAg, len(left), r.h.notice)
		}
	})
}

func TestARefusedMailFolderMessageNamesTheTrueReason(t *testing.T) {
	eachMailRig(t, func(t *testing.T, r *mailRig) {
		r.folder(t, "the tests pass", 0, "lead")
		*r.now = r.now.Add(4 * time.Minute)
		r.dropTick(t, "lead")
		if told := r.told(t, "cx1"); len(told) != 1 || !strings.Contains(told[0].Text, "ag is not running now") {
			t.Errorf("mail %+v, notice %q", r.mailFile(t), r.h.notice)
		}
	})
}

func TestAMailFolderMessageWaitsWhileAnotherWindowHoldsTheProject(t *testing.T) {
	eachMailRig(t, func(t *testing.T, r *mailRig) {
		r.node.Paused = true
		own := r.h.project
		r.h.project = workspace.Project{ID: "another"}
		r.h.others = []ProjectTree{{ID: own.ID, Tree: r.h.tree, Held: true}}
		r.folder(t, "the tests pass", 0, "lead")
		*r.now = r.now.Add(time.Hour)
		r.dropTick(t, "lead")
		if mail := r.mailFile(t); len(mail) != 0 {
			t.Fatalf("given up: %+v, notice %q", mail, r.h.notice)
		}
		r.h.project, r.h.others = own, nil
		r.dropTick(t, "lead")
		if mail := r.mailFile(t); len(mail) != 1 || mail[0].To != "ag" {
			t.Errorf("mail %+v, notice %q", mail, r.h.notice)
		}
	})
}
