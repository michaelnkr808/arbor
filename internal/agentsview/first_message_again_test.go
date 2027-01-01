package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const codexUpdateQuestion = "  Update available\n\n› 1. Update now\n  2. Skip\n\n  enter continue · esc skip\n"

type slowRig struct {
	*branchRig
	group  int
	screen string
	log    string
	name   string
}

func newSlowRig(t *testing.T) *slowRig {
	t.Helper()
	r := &slowRig{branchRig: newBranchRig(t, tree.RuntimeClaude), group: 500}
	r.h.home = t.TempDir()
	dir := t.TempDir()
	r.screen, r.log = filepath.Join(dir, "screen"), filepath.Join(dir, "log")
	bin, err := filepath.Abs("../tmuxdesk/testdata/fake-tmux.sh")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_TMUX_LOG", r.log)
	t.Setenv("FAKE_TMUX_CAPTURE", r.screen)
	t.Setenv("FAKE_TMUX_PANES", filepath.Join(dir, "panes"))
	t.Setenv("FAKE_TMUX_OWN", "100")
	t.Setenv("FAKE_TMUX_SHOWS_PASTE", "1")
	d := r.s.desk
	d.TmuxBin, d.SettleDelay, d.PollEvery, d.EnterDelay, d.Timeout = bin, 0, 5*time.Millisecond, 0, 5*time.Second
	d.Getenv = func(string) string { return "" }
	d.ReadJob = func(context.Context, int) (tmuxdesk.Job, error) {
		return tmuxdesk.Job{PGID: r.group, TPGID: r.group, TTY: "ttys001"}, nil
	}
	wait := CodexComposerWait
	CodexComposerWait = 30 * time.Millisecond
	t.Cleanup(func() { CodexComposerWait = wait })
	start := func(o tmuxdesk.StartOptions) (tmuxdesk.Started, error) {
		r.group++
		name := o.Name
		if r.name != "" {
			name = r.name
		}
		writeLines(t, filepath.Join(dir, "panes"), name+"\t%7\tcodex\t"+r.alpha.Path+"\t1700000000\tcodex")
		t.Setenv("FAKE_TMUX_PANEINFO", name+"\tcodex\t100\tcodex")
		return tmuxdesk.Started{Name: name, Pane: "%7", PID: 100}, nil
	}
	r.s.SetBranchOps(r.g, func(_ context.Context, o tmuxdesk.StartOptions) (tmuxdesk.Started, error) { return start(o) })
	r.s.SetRestoreStart(func(_ context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
		st, err := start(o)
		return st, false, err
	})
	r.lead(t, "cx")
	r.h.resolved = tmuxdesk.StartOptions{Program: tmuxdesk.ProgramCodex, PromptFile: promptFileWith(t, "You are Px.")}
	r.s.roles.mu.Lock()
	r.s.roles.by = map[string]roleRecord{"cx": {Role: "Px", Project: r.alpha.ID}}
	r.s.roles.mu.Unlock()
	return r
}

func (r *slowRig) shows(t *testing.T, screen string) {
	t.Helper()
	if err := os.WriteFile(r.screen, []byte(screen), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (r *slowRig) begin(t *testing.T, program, first string) error {
	t.Helper()
	opts := tmuxdesk.StartOptions{Program: program, Name: "cx", Dir: r.alpha.Path}
	msg, ok := r.s.startAgentAt(opts, r.alpha.ID, first, false, "Px", startPos{}, nil)().(AgentStartedMsg)
	if !ok || msg.Err != nil {
		t.Fatalf("message %+v", msg)
	}
	if msg.FirstMessage == "" {
		return nil
	}
	return r.s.sendFirstMessageCmd(msg.Name, msg.FirstMessage, msg.PromptCut, msg.LinesCut, false, msg.plain, msg.first)().(PromptSentMsg).Err
}

func (r *slowRig) heldNow(t *testing.T) []workspace.HeldMessage {
	t.Helper()
	all, problem := r.h.ws.LoadHeld()
	if problem != "" {
		t.Fatal(problem)
	}
	var out []workspace.HeldMessage
	for _, e := range all {
		out = append(out, e)
	}
	return out
}

func (r *slowRig) startsSlowly(t *testing.T, first string) {
	t.Helper()
	r.shows(t, codexUpdateQuestion)
	_ = r.begin(t, tmuxdesk.ProgramCodex, first)
	if held := r.heldNow(t); len(held) != 1 || !held[0].First {
		t.Fatalf("held %+v", held)
	}
}

func (r *slowRig) report(t *testing.T, to string) {
	t.Helper()
	if err := r.h.ws.PostMail(workspace.MailMessage{ID: workspace.NewHeldID(), Project: r.alpha.ID, To: to, From: "w1", Text: "done", At: time.Now().UTC(), Pane: "%7", PanePID: 100}); err != nil {
		t.Fatal(err)
	}
}

func (r *slowRig) polls(t *testing.T, name, runtime string) {
	t.Helper()
	a := &r.s.agents
	a.Polled = true
	pane := []CodexPane{{Name: name, Runtime: runtime, State: CodexIdle, PaneID: "%7", Path: r.alpha.Path, ProjectID: r.alpha.ID, ProjectName: r.alpha.Name, Found: true}}
	a.CodexPanes, a.BasicPanes = nil, nil
	if programs.ByRuntime(runtime).IsCodex() {
		a.CodexPanes = pane
	} else {
		a.BasicPanes = pane
	}
	for range 2 {
		if cmd := r.s.heldTick(); cmd != nil {
			if next := r.s.handleHeld(cmd().(heldMsg)); next != nil {
				if msg, ok := next().(heldMsg); ok {
					r.s.handleHeld(msg)
				}
			}
			a.Answer.Held.reading = false
		}
	}
}

func (r *slowRig) startsAgain() map[string]func(t *testing.T) error {
	ctx := context.Background()
	restore := func(name string) func(t *testing.T) error {
		return func(*testing.T) error {
			_, err := r.s.RestoreAgent(ctx, RestoreSpec{Runtime: tree.RuntimeCodex, Dir: r.alpha.Path, Name: "cx", ProjectID: r.alpha.ID, Role: "Px", NoConversation: true})
			return err
		}
	}
	return map[string]func(t *testing.T) error{
		"R, after a reboot or its update": restore("cx"),
		"R under another name": func(t *testing.T) error {
			r.name = "cx-2"
			return restore("cx-2")(t)
		},
		":close": func(*testing.T) error {
			out, err := r.s.StartCodexFresh(ctx, r.alpha.Path, "cx", false, "", "Read your brief.")
			if err == nil && out.PromptErr != nil {
				err = out.PromptErr
			}
			return err
		},
		"c with its name": func(t *testing.T) error { return r.begin(t, tmuxdesk.ProgramCodex, "You are Px.") },
	}
}

func TestANewStartsFirstMessageTakesTheOlderKeptOneAway(t *testing.T) {
	for way := range (&slowRig{}).startsAgain() {
		for _, person := range []bool{false, true} {
			r := newSlowRig(t)
			r.startsSlowly(t, "You are Px.")
			if person {
				if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) {
					for key, e := range all {
						e.First, e.Text = false, "mine"
						all[key] = e
					}
				}); err != nil {
					t.Fatal(err)
				}
			}
			r.shows(t, codexIdleBox)
			if err := r.startsAgain()[way](t); err != nil {
				t.Fatalf("%s: %v", way, err)
			}
			if log := readText(t, r.log); !strings.Contains(log, "You are Px.") {
				t.Fatalf("%s: the identity was not typed: %s", way, log)
			}
			held := r.heldNow(t)
			if person {
				if len(held) != 1 || held[0].Text != "mine" {
					t.Errorf("%s: the person's message: %+v", way, held)
				}
				continue
			}
			if len(held) != 0 {
				t.Errorf("%s: still kept: %+v", way, held)
			}
			name := "cx"
			if r.name != "" {
				name = r.name
			}
			t.Setenv("FAKE_TMUX_SHOWS_PASTE", "")
			r.report(t, name)
			r.polls(t, name, tree.RuntimeCodex)
			if held := r.heldNow(t); len(held) != 1 || held[0].From != "w1" || held[0].Stopped != "" {
				t.Errorf("%s: the worker's report did not go on: %+v, notice %q", way, held, r.h.notice)
			}
		}
	}
}

func TestAStartOfAnotherProgramUnderTheNameTakesTheOlderKeptOneAway(t *testing.T) {
	for _, k := range programs.All() {
		if k.FirstPrompt == programs.PromptTyped {
			continue
		}
		r := newSlowRig(t)
		r.startsSlowly(t, "You are Px.")
		if err := r.begin(t, k.Program, ""); err != nil {
			t.Fatal(err)
		}
		if held := r.heldNow(t); len(held) != 0 {
			t.Errorf("%s: still kept: %+v", k.Name, held)
		}
	}
}

func TestProjectLinesAloneThatAreLateTakeTheOlderKeptOneAwayToo(t *testing.T) {
	r := newSlowRig(t)
	r.startsSlowly(t, "You are Px.")
	if err := r.begin(t, tmuxdesk.ProgramCodex, ""); !FirstHeld(err) {
		t.Fatalf("err %v", err)
	}
	if held, mail := r.heldNow(t), r.toldNow(t, false); len(held) != 0 || len(mail) != 1 {
		t.Errorf("held %+v, mail %+v", held, mail)
	}
}

func TestAKeptWorkersTaskOutlivesAStartThatDoesNotGiveIt(t *testing.T) {
	task := "You are Px. " + workspace.WorkerTaskText("boss", "fix the login page")
	for _, screen := range []string{codexIdleBox, codexUpdateQuestion} {
		r := newSlowRig(t)
		r.startsSlowly(t, task)
		r.shows(t, screen)
		_ = r.startsAgain()["R, after a reboot or its update"](t)
		if held := r.heldNow(t); len(held) != 1 || !strings.Contains(held[0].Text, "fix the login page") {
			t.Errorf("the task is gone: %+v", held)
		}
	}
	r := newSlowRig(t)
	r.startsSlowly(t, task)
	r.shows(t, codexIdleBox)
	if err := r.begin(t, tmuxdesk.ProgramCodex, task); err != nil {
		t.Fatal(err)
	}
	if held := r.heldNow(t); len(held) != 0 {
		t.Errorf("given again and still kept: %+v", held)
	}
}

func TestAResumedConversationKeepsTheUnsentFirstMessageAndSaysWhatWaitsBehindIt(t *testing.T) {
	for _, way := range []string{":restart", "w", "R"} {
		r := newSlowRig(t)
		r.startsSlowly(t, "You are Px.")
		codexThreadForRig(t, r.branchRig, againConversation)
		ctx := context.Background()
		var err error
		switch way {
		case ":restart":
			_, err = r.s.ResumeAgent(ctx, tree.RuntimeCodex, againConversation, r.alpha.Path, "cx", false)
		case "w":
			_, _, err = r.s.ResumePaused(ctx, tree.RuntimeCodex, againConversation, r.alpha.Path, "cx", false)
		default:
			_, err = r.s.RestoreAgent(ctx, RestoreSpec{Runtime: tree.RuntimeCodex, ID: againConversation, Dir: r.alpha.Path, Name: "cx", ProjectID: r.alpha.ID, Role: "Px"})
		}
		if err != nil {
			t.Fatalf("%s: %v", way, err)
		}
		r.toldNow(t, true)
		r.report(t, "cx")
		if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) {
			for key, e := range all {
				e.Stopped = "cx was restarted since"
				all[key] = e
			}
		}); err != nil {
			t.Fatal(err)
		}
		r.polls(t, "cx", tree.RuntimeCodex)
		held := r.heldNow(t)
		if len(held) != 1 || !strings.HasPrefix(held[0].Text, "You are Px.") {
			t.Fatalf("%s: held %+v", way, held)
		}
		row := Row{TmuxName: "cx", ProjectID: r.alpha.ID}
		row.Runtime = tree.RuntimeCodex
		if line := r.s.HeldLine(row); !strings.Contains(line, "1 message to it can't go in before this one is sent or dropped") {
			t.Errorf("%s: the row says %q", way, line)
		}
	}
}
