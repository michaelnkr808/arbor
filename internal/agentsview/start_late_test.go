package agentsview

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func (r *cutStart) lateOnce() {
	late, real := true, r.s.desk.StartRecorded
	r.s.SetBranchOps(realFolders{r.g, r.seen}, func(ctx context.Context, o tmuxdesk.StartOptions) (tmuxdesk.Started, error) {
		st, err := real(ctx, o)
		if err == nil && late {
			late = false
			return tmuxdesk.Started{}, errors.New("tmux did not answer in time")
		}
		return st, err
	})
}

func shortLateWait(t *testing.T) {
	t.Helper()
	was := lateAnswerWait
	lateAnswerWait = 0
	t.Cleanup(func() { lateAnswerWait = was })
}

func (r *cutStart) fresh(ctx context.Context, name string) error {
	o := tmuxdesk.StartOptions{Program: r.k.Program, Name: name, Dir: r.alpha.Path, ProjectID: r.alpha.ID, NoLeftover: true}
	if r.k.Learns(programs.ConversationNamed) {
		o.SessionID = strings.Replace(r.conv(), "1", "2", 1)
	}
	_, _, err := r.s.startAgain()(ctx, o, 0)
	return err
}

func (r *cutStart) restore() error {
	_, err := r.s.RestoreAgent(context.Background(), RestoreSpec{Runtime: r.k.Runtime, ID: r.conv(), Dir: r.alpha.Path, Name: "keen", AskedName: "keen", ProjectID: r.alpha.ID})
	return err
}

func (r *cutStart) oneNamed(t *testing.T, name string) {
	t.Helper()
	if got := r.sessions(); got != name {
		t.Fatalf("sessions %q, want only %q", got, name)
	}
}

func TestAStartTmuxAnswersLateIsNeverStartedTwice(t *testing.T) {
	ways := map[string]func(r *cutStart) error{
		"close": func(r *cutStart) error { return r.fresh(context.Background(), "keen") },
		"w":     func(r *cutStart) error { _, err := r.again("keen"); return err },
	}
	for way, start := range ways {
		t.Run(way, func(t *testing.T) {
			eachCutStart(t, func(t *testing.T, r *cutStart) {
				n := r.stopped(t, "keen")
				r.lateOnce()
				err := start(r)
				if session, runs := tmuxdesk.RunsIn(err); !runs || session != "keen" || !tmuxdesk.StartMayHaveRun(err) || strings.Contains(err.Error(), "did not start") {
					t.Fatalf("a start that runs answered %v", err)
				}
				if _, err := r.again("keen"); err == nil || !strings.Contains(err.Error(), "it is running already, in tmux session keen") {
					t.Errorf("w answered %v", err)
				}
				r.oneNamed(t, "keen")
				r.heal(t)
				if n.Paused || n.Process.TmuxPane == "%77" || n.Process.TmuxPID <= 1 {
					t.Errorf("the record does not follow the running agent: %+v", n.Process)
				}
				if way == "w" && n.ResumeID != r.conv() || way == "close" && n.ResumeID == r.conv() {
					t.Errorf("its record is in conversation %q", n.ResumeID)
				}
				if r.notes(t) != 0 || !strings.Contains(r.h.notice, "keen runs, though tmux had not said so in time") {
					t.Errorf("%d notes left, notice %q", r.notes(t), r.h.notice)
				}
				r.oneNamed(t, "keen")
			})
		})
	}
}

func TestAStartTmuxAnswersLateIsTakenBackWithNoKeyPressed(t *testing.T) {
	shortLateWait(t)
	eachCutStart(t, func(t *testing.T, r *cutStart) {
		r.lateOnce()
		opts := tmuxdesk.StartOptions{Program: r.k.Program, Name: "fresh", Dir: r.alpha.Path}
		msg := r.s.startAgentWith(opts, r.alpha.ID, "", false, "Impl")().(AgentStartedMsg)
		if !msg.late || !tmuxdesk.StartUnsure(msg.Err) {
			t.Fatalf("late %v, err %v", msg.late, msg.Err)
		}
		r.s.HandleAgentStarted(msg)
		if strings.Contains(r.h.notice, "Could not start") || !strings.Contains(r.h.notice, "fresh runs, in tmux session fresh, though tmux did not say so in time") {
			t.Errorf("notice %q", r.h.notice)
		}
		r.heal(t)
		if st, ok := r.s.agents.Started["fresh"]; !ok || st.Role != "Impl" || st.PID <= 1 || r.notes(t) != 0 {
			t.Errorf("its start is known as %+v (there %v), %d notes left", st, ok, r.notes(t))
		}
		r.oneNamed(t, "fresh")
	})
}

func TestAStartThatProvablyDoesNotRunIsStillAFailedStart(t *testing.T) {
	eachCutStart(t, func(t *testing.T, r *cutStart) {
		if r.k.IsMuse() {
			r.id = fmt.Sprintf("0199aaaa-0000-4000-8000-%012d", rand.Int63n(1e12))
		}
		r.stopped(t, "keen")
		real := r.s.desk.StartRecorded
		r.s.SetBranchOps(realFolders{r.g, r.seen}, func(ctx context.Context, o tmuxdesk.StartOptions) (tmuxdesk.Started, error) {
			if _, err := real(ctx, o); err != nil {
				return tmuxdesk.Started{}, err
			}
			r.run("kill-session", "-t", "=keen")
			return tmuxdesk.Started{}, errors.New("tmux broke")
		})
		if _, err := r.again("keen"); err == nil || tmuxdesk.StartUnsure(err) || err.Error() != "tmux broke" {
			t.Errorf("err %v", err)
		}
		r.s.SetBranchOps(realFolders{r.g, r.seen}, nil)
		if _, err := r.again("keen"); err != nil {
			t.Errorf("the next w: %v", err)
		}
		r.oneNamed(t, "keen")
	})
}

func TestADamagedStartJournalIsSetAsideAndTheStartGoesOn(t *testing.T) {
	eachCutStart(t, func(t *testing.T, r *cutStart) {
		r.stopped(t, "keen")
		path := filepath.Join(r.h.ws.Home(), workspace.StartJournalFile)
		if err := os.WriteFile(path, []byte("{\"notes\": "), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := r.again("keen"); err != nil {
			t.Fatalf("w over a damaged journal: %v", err)
		}
		r.oneNamed(t, "keen")
		aside, _ := filepath.Glob(path + ".damaged-*")
		if len(aside) != 1 {
			t.Fatalf("set aside: %q", aside)
		}
		if data, _ := os.ReadFile(aside[0]); string(data) != "{\"notes\": " {
			t.Errorf("the damaged file was changed to %q", data)
		}
		r.heal(t)
		if !strings.Contains(r.h.notice, aside[0]) || !strings.Contains(strings.Join(r.h.logs, "\n"), "was damaged, so it was set aside") {
			t.Errorf("notice %q, log %q", r.h.notice, r.h.logs)
		}
	})
}

func TestANewAgentAskedUnderAPausedOnesNameIsNotThatAgent(t *testing.T) {
	eachCutStart(t, func(t *testing.T, r *cutStart) {
		if r.k.IsMuse() {
			r.id = fmt.Sprintf("0199aaaa-0000-4000-8000-%012d", rand.Int63n(1e12))
		}
		r.stopped(t, "keen")
		msg := r.s.startAgentWith(tmuxdesk.StartOptions{Program: r.k.Program, Name: "keen", Dir: r.alpha.Path}, r.alpha.ID, "", false, "")().(AgentStartedMsg)
		if msg.Err != nil || msg.Name != "keen-2" {
			t.Fatalf("started as %q: %v", msg.Name, msg.Err)
		}
		if r.notes(t) != 1 {
			t.Fatalf("%d notes", r.notes(t))
		}
		if _, err := r.again("keen"); err != nil {
			t.Errorf("the paused one: %v", err)
		}
		if got := r.sessions(); got != "keen keen-2" {
			t.Errorf("sessions %q", got)
		}
	})
}

func TestAnAgentWhoseFolderCantBeReadYetIsLookedAtAgain(t *testing.T) {
	r := newCutStart(t, programs.ByID(programs.IDMuse))
	r.stopped(t, "keen")
	stand, err := exec.LookPath("sleep")
	if err != nil {
		t.Fatal(err)
	}
	r.run("new-session", "-d", "-s", "keen", "-c", r.alpha.Path, stand, "600")
	pid, _ := strconv.Atoi(r.run("list-panes", "-t", "=keen", "-F", "#{pane_pid}"))
	words := []string{"/opt/bin/" + r.k.Process(), "--resume", r.conv()}
	lines, argv, dir, looks := processLines, processWords, processDir, 0
	t.Cleanup(func() { processLines, processWords, processDir = lines, argv, dir })
	processLines = func(context.Context) ([]processLine, error) {
		return []processLine{{pid, strings.Join(words, " ")}}, nil
	}
	processWords = func(int) ([]string, error) { return words, nil }
	processDir = func(context.Context, int) string {
		if looks++; looks < 3 {
			return "/"
		}
		return r.alpha.Path
	}
	if st, err := r.again("keen"); err != nil || !st.Running || st.PID != pid || looks != 3 {
		t.Errorf("not taken back: %+v %v after %d looks", st, err, looks)
	}
	r.oneNamed(t, "keen")
}
