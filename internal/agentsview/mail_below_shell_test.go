package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

const belowShellPID = 777

func eachMailBelowAShell(t *testing.T, run func(t *testing.T, r *mailRig, parents map[int]int)) {
	t.Helper()
	eachMailRig(t, func(t *testing.T, r *mailRig) {
		t.Setenv("FAKE_TMUX_PANEINFO", "ag\t"+r.k.Process()+"\t100\t/bin/sh")
		parents := map[int]int{belowShellPID: 100, 4242: 100, 100: 1}
		r.s.desk.ReadProcessTable = func(context.Context) (map[int]int, error) { return parents, nil }
		if !r.k.IsClaudeCode() {
			r.node.Process.TmuxPID, r.node.Process.AgentPID = belowShellPID, belowShellPID
		}
		run(t, r, parents)
	})
}

func (r *mailRig) arrivedOnce(t *testing.T) {
	t.Helper()
	if r.pasted() != 1 || !strings.Contains(r.text(), "run the tests") {
		t.Fatalf("typed %q, mail %+v, held %+v, notice %q", r.calls(), r.mailFile(t), r.heldFile(t), r.h.notice)
	}
	r.polls(t, 4, time.Minute)
	if mail := r.mailFile(t); r.pasted() != 1 || len(mail) != 0 {
		t.Errorf("pasted %d times, mail %+v", r.pasted(), mail)
	}
}

func TestMailReachesAnAgentResumedByHandBelowAShell(t *testing.T) {
	for name, was := range map[string]struct {
		pane string
		pid  int
	}{"sent to it": {"%7", 100}, "sent to its run before, in another pane": {"%3", 90}, "sent to its run before, in this pane": {"%7", 90}} {
		t.Run(name, func(t *testing.T) {
			eachMailBelowAShell(t, func(t *testing.T, r *mailRig, _ map[int]int) {
				r.mail(t, "lead", "run the tests", was.pane, was.pid, r.now.Add(-time.Minute))
				r.polls(t, 2, time.Minute)
				r.arrivedOnce(t)
			})
		})
	}
}

func TestMailHeldForTheRunBeforeReachesTheOneResumedByHandBelowAShell(t *testing.T) {
	for name, was := range map[string]struct {
		pane, process, stopped string
		pid                    int
	}{
		"in the same shell":      {"%7", "100/700", "", 4000},
		"in another pane":        {"%3", "90/90", "", 90},
		"kept back when it left": {"%3", "90/90", "ag is not listed", 90},
	} {
		t.Run(name, func(t *testing.T) {
			eachMailBelowAShell(t, func(t *testing.T, r *mailRig, _ map[int]int) {
				e := workspace.HeldMessage{ID: workspace.NewHeldID(), State: workspace.HeldWaiting, Project: r.project.ID, Agent: "ag", Program: r.k.Program, Pane: was.pane, PID: was.pid,
					Process: was.process, Conversation: "before", Text: MailText("lead", "run the tests"), At: r.now.Add(-time.Minute).UTC(), From: "lead", Stopped: was.stopped, Gone: was.stopped != ""}
				if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) { all[workspace.HeldKey(e.Project, e.Agent)] = e }); err != nil {
					t.Fatal(err)
				}
				r.polls(t, 6, time.Minute)
				r.arrivedOnce(t)
			})
		})
	}
}

func TestAMailFolderMessageReachesAnAgentResumedByHandBelowAShell(t *testing.T) {
	eachMailBelowAShell(t, func(t *testing.T, r *mailRig, _ map[int]int) {
		dir := filepath.Join(r.h.ws.MailDropRoot(), "cx1")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		r.s.agents.CodexPanes = append(r.s.agents.CodexPanes, CodexPane{Name: "cx1", State: CodexIdle, Path: r.project.Path, PaneID: "%31", ProjectID: r.project.ID, ProjectName: r.project.Name, Found: true})
		r.dropMail(t, dir, r.project.ID, "ag", "run the tests")
		runDrops(t, r.s, r.s.mailDropTick())
		r.polls(t, 2, time.Minute)
		r.arrivedOnce(t)
	})
}

func TestMailIsNotTypedWhenTheRecordsProcessIsNotInThePane(t *testing.T) {
	eachMailBelowAShell(t, func(t *testing.T, r *mailRig, parents map[int]int) {
		if r.k.IsClaudeCode() {
			r.node.Process.TmuxPID = belowShellPID
		}
		parents[belowShellPID] = 1
		r.mail(t, "lead", "run the tests", "%3", 90, r.now.Add(-time.Minute))
		r.polls(t, 5, time.Minute)
		if mail := r.mailFile(t); r.pasted() != 0 || len(mail) != 1 || mail[0].To != "ag" {
			t.Fatalf("pasted %d times, mail %+v, held %+v", r.pasted(), mail, r.heldFile(t))
		}
		r.polls(t, 1, 25*time.Hour)
		r.notices(t, "older than a day")
	})
}
