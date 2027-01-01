package agentsview

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const owedText = "Read your brief\nand carry on."

func (r *cutStart) cutWith(t *testing.T, f *FirstMessage) startsLook {
	t.Helper()
	r.stopped(t, "keen")
	if err := r.fresh(WithFirstMessage(context.Background(), f), "keen"); err != nil {
		t.Fatal(err)
	}
	r.reopen(t)
	return lookAtStarts(context.Background(), r.s.desk, r.h.ws, claudecode.PSStart)
}

func (r *cutStart) row() Row {
	return Row{AgentRow: ui.AgentRow{Runtime: r.k.Runtime}, Key: r.k.RowKey("keen"), TmuxName: "keen", ProjectID: r.alpha.ID}
}

func (r *cutStart) box(t *testing.T, s *State) *replyBox {
	t.Helper()
	if held, _ := s.HeldOf(r.row()); !held {
		t.Fatal("r offers nothing")
	}
	n := agentNodeNamed(r.h.tree, "keen")
	s.openHold(answerTarget{Name: "keen", Program: r.k.Program, Pane: tmuxdesk.Target{PaneID: n.Process.TmuxPane, PID: n.Process.TmuxPID}}, r.row(), holdEdit)
	return &s.agents.Answer.Reply
}

func (r *cutStart) press(t *testing.T, s *State, key tea.KeyType) heldMsg {
	t.Helper()
	cmd, used := s.holdKey(tea.KeyMsg{Type: key})
	if !used || cmd == nil {
		t.Fatalf("%v did nothing: %q", key, r.h.notice)
	}
	msg := cmd().(heldMsg)
	s.handleHeld(msg)
	return msg
}

func (r *cutStart) kept(t *testing.T) (owed int, held map[string]workspace.HeldMessage) {
	t.Helper()
	notes, err := r.h.ws.StartNotes()
	held, mail, problem := r.h.ws.LoadHeldMail()
	if err != nil || problem != "" || len(mail) != 0 {
		t.Fatalf("%v, %q, mail %+v", err, problem, mail)
	}
	return len(notes) - r.notes(t), held
}

func TestAnAgentTakenBackSaysWhatItIsOwedAndArborSendsNothing(t *testing.T) {
	for _, c := range []struct {
		name, says string
		before     func(f *FirstMessage) error
		owed       int
		recorded   bool
	}{
		{"not yet", "it started without its first message", func(*FirstMessage) error { return nil }, 1, false},
		{"its record is there already", "it started without its first message", func(*FirstMessage) error { return nil }, 1, true},
		{"while it went in", "Arbor can't tell whether its first message went in", (*FirstMessage).Going, 1, false},
		{"after it went in", "", func(f *FirstMessage) error { f.Settle(); return nil }, 0, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			eachCutStart(t, func(t *testing.T, r *cutStart) {
				f, n := NewFirstMessage(owedText), r.stopped(t, "keen")
				if err := r.fresh(WithFirstMessage(context.Background(), f), "keen"); err != nil {
					t.Fatal(err)
				}
				if panes, err := r.s.desk.MarkedPanes(context.Background()); err != nil {
					t.Fatal(err)
				} else if c.recorded {
					for _, p := range panes.Panes {
						n.Paused, n.Process.TmuxPane, n.Process.TmuxPID = false, p.Pane, p.PID
					}
				}
				r.heal(t)
				if len(r.s.starts.owed) != 0 {
					t.Error("offered while this window still sends it itself")
				}
				if err := c.before(f); err != nil {
					t.Fatal(err)
				}
				r.reopen(t)
				r.heal(t)
				if !strings.Contains(r.h.notice, "it runs again") || !strings.Contains(r.h.notice, c.says) || !strings.Contains(r.s.HeldLine(r.row()), c.says) {
					t.Errorf("notice %q, row %q", r.h.notice, r.s.HeldLine(r.row()))
				}
				r.h.notice = ""
				r.heal(t)
				owed, held := r.kept(t)
				if owed != c.owed || len(held) != 0 || r.notes(t) != 0 || r.h.notice != "" {
					t.Errorf("%d owed, held %+v, %d notes, notice %q", owed, held, r.notes(t), r.h.notice)
				}
				if _, err := r.again("keen"); err != nil && strings.Contains(err.Error(), "Arbor stopped while it was starting it") {
					t.Errorf("the text it is owed stands in the way of a start: %v", err)
				}
			})
		})
	}
}

func TestAnOwedFirstMessageIsSentOnceWhateverTheWindows(t *testing.T) {
	eachCutStart(t, func(t *testing.T, r *cutStart) {
		look, one := r.cutWith(t, NewFirstMessage(owedText)), r.s
		r.open()
		two := r.s
		one.takeCutStarts(look)
		r.h.notice = ""
		two.takeCutStarts(look)
		if owed, held := r.kept(t); owed != 1 || len(held) != 0 || r.h.notice != "" {
			t.Fatalf("%d owed, held %+v, the second window said %q", owed, held, r.h.notice)
		}
		r.heal(t)
		for _, s := range []*State{one, two} {
			if b := r.box(t, s); b.Input.Value() != owedText || !strings.Contains(strings.Join(s.ReplyLines(), " "), "it started without its first message") {
				t.Fatalf("the box has %q under %q", b.Input.Value(), s.ReplyLines())
			}
		}
		stale, both := two.starts.owed, make(chan heldMsg, 2)
		for _, s := range []*State{one, two} {
			cmd, _ := s.holdKey(tea.KeyMsg{Type: tea.KeyEnter})
			go func() { both <- cmd().(heldMsg) }()
		}
		if a, b := <-both, <-both; a.err != nil || b.err != nil || a.gone == b.gone || a.clash || b.clash {
			t.Errorf("sent at once: %+v and %+v", a, b)
		}
		owed, all := r.kept(t)
		if e := onlyHeld(t, all); owed != 0 || e.Text != owedText || e.State != workspace.HeldWaiting {
			t.Fatalf("%d owed, held %+v", owed, e)
		}
		if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) { clear(all) }); err != nil {
			t.Fatal(err)
		}
		two.starts.owed = stale
		r.box(t, two)
		if msg := r.press(t, two, tea.KeyEnter); !msg.gone || two.agents.Answer.Kept != nil {
			t.Errorf("sent again after the first went: %+v, kept %+v", msg, two.agents.Answer.Kept)
		}
		r.heal(t)
		if _, all := r.kept(t); len(all) != 0 {
			t.Errorf("held a second time: %+v", all)
		}
		if held, _ := r.s.HeldOf(r.row()); held {
			t.Error("a window still offers it")
		}
	})
}

func TestAnOwedFirstMessageGoesOnlyWhenItIsSentThrownAwayOrItsAgentDeleted(t *testing.T) {
	eachCutStart(t, func(t *testing.T, r *cutStart) {
		r.s.takeCutStarts(r.cutWith(t, NewFirstMessage(owedText)))
		n := agentNodeNamed(r.h.tree, "keen")
		note := r.s.starts.owed[0]
		r.box(t, r.s).Input.SetValue("Read it twice.")
		if err := os.WriteFile(r.h.ws.HeldPath(), nil, 0o666); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(r.h.ws.HeldPath(), 0o666); err != nil {
			t.Fatal(err)
		}
		if msg := r.press(t, r.s, tea.KeyEnter); msg.err == nil {
			t.Fatal("held.json that others can change was written")
		}
		if err := os.Remove(r.h.ws.HeldPath()); err != nil {
			t.Fatal(err)
		}
		if owed, _ := r.kept(t); owed != 1 {
			t.Fatal("a failed save dropped the text")
		}
		if got := r.box(t, r.s).Input.Value(); got != "Read it twice." {
			t.Errorf("r brought back %q", got)
		}
		r.s.holdKey(tea.KeyMsg{Type: tea.KeyEsc})
		if owed, _ := r.kept(t); owed != 1 {
			t.Error("Esc dropped it")
		}
		r.box(t, r.s)
		r.press(t, r.s, tea.KeyCtrlX)
		if owed, held := r.kept(t); owed != 0 || len(held) != 0 {
			t.Errorf("thrown away, yet %d owed, held %+v", owed, held)
		}
		if err := r.h.ws.PutStartNote(note); err != nil {
			t.Fatal(err)
		}
		r.heal(t)
		n.Process.TmuxSession = "keen"
		r.s.RowDeleted(r.alpha.ID, n.ID, r.row().Key, "")
		if owed, _ := r.kept(t); owed != 0 {
			t.Error("its agent is deleted, and the text is still on disk")
		}
	})
}

func TestROnAnOwedFirstMessageSaysWhenTheConversationHasTurns(t *testing.T) {
	eachCutStart(t, func(t *testing.T, r *cutStart) {
		r.s.takeCutStarts(r.cutWith(t, NewFirstMessage(owedText)))
		if b := r.box(t, r.s); strings.Contains(b.HoldNote, "turns") {
			t.Errorf("a new conversation: %q", b.HoldNote)
		}
		if r.k.Learns(programs.ConversationOwnFolder) {
			agentNodeNamed(r.h.tree, "keen").ResumeID = cutID
			r.s.syncRoles()
		} else {
			r.s.agents.Tokens = map[string]tokens.Figure{r.row().Key: {Tokens: 1200}}
		}
		if b := r.box(t, r.s); !strings.Contains(b.HoldNote, "its conversation has turns already") || b.Input.Value() != owedText {
			t.Errorf("a used one: %q with %q", b.HoldNote, b.Input.Value())
		}
	})
}

func TestALateWorkerKeepsItsRequestAndItsTaskWaitsForR(t *testing.T) {
	shortLateWait(t)
	eachCutStart(t, func(t *testing.T, r *cutStart) {
		r.lateOnce()
		task, typed := "fix the flaky test", ""
		started := &WorkerStarted{Parent: "boss", Task: task, Kickoff: !r.k.FirstPromptIsTurn()}
		if r.k.FirstPrompt == programs.PromptTyped {
			typed = "You are a worker. Your task: " + task
		}
		opts := tmuxdesk.StartOptions{Program: r.k.Program, Name: "w1", Dir: r.alpha.Path}
		msg := r.s.startAgentAt(opts, r.alpha.ID, typed, false, "", startPos{workerOf: "boss", request: "req1", attempt: "try1", worker: started}, nil)().(AgentStartedMsg)
		if !msg.late {
			t.Fatalf("err %v", msg.Err)
		}
		msg.SpecialistRequest, msg.SpecialistAttempt, msg.Worker = "req1", "try1", started
		r.s.HandleAgentStarted(msg)
		r.heal(t)
		r.heal(t)
		if owed, _ := r.kept(t); owed != len(r.s.starts.owed) || owed != 0 && !strings.Contains(r.s.starts.owed[0].First.Text, task) || (owed == 1) != (typed != "" || started.Kickoff) {
			t.Errorf("%d owed, %+v", owed, r.s.starts.owed)
		}
	})
}

func TestACodexCloseCutWhileItsFirstMessageGoesIn(t *testing.T) {
	for want, cut := range []bool{false, true} {
		r := newCutStart(t, programs.ByID(programs.IDCodex))
		r.stopped(t, "keen")
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		r.s.SetCodexPromptTyper(func(context.Context, string, string) error {
			if cut {
				cancel()
			}
			return ctx.Err()
		})
		if _, err := r.s.StartCodexFresh(ctx, r.alpha.Path, "keen", false, "", "read your brief"); err != nil {
			t.Fatal(err)
		}
		r.reopen(t)
		r.heal(t)
		if owed, _ := r.kept(t); owed != want {
			t.Errorf("cut %v: %d owed, notice %q", cut, owed, r.h.notice)
		}
	}
}

func TestAnOwedFirstMessageIsTypedWholeAndOnlyAfterEnter(t *testing.T) {
	long := "# You are Impl. " + strings.Repeat("word ", 1000) + "end"
	for name, codex := range map[string]bool{"claude": false, "codex": true} {
		t.Run(name, func(t *testing.T) {
			r, _ := heldRig(t)
			project, text := r.cursor(t).ProjectID, "Read your brief."
			screens := []string{idleClaudeScreen, idleClaudeScreen, idleClaudeScreen, typedClaude(text)}
			if codex {
				codexRun(t, r, 555)
				t.Setenv("FAKE_TMUX_SHOWS_PASTE", "1")
				a := &r.s.agents
				a.Sessions, a.TmuxNames, a.TmuxPanes = nil, map[string]string{}, map[string]string{}
				a.CodexPanes = []CodexPane{{Name: "ag", State: CodexIdle, PaneID: "%7", Path: "/w", ProjectID: project, Found: true}}
				r.selectFirst(t)
				text, screens = long, []string{"  gpt\n\n› \x1b[2mAsk Codex to do anything\x1b[0m\n\n  ? for shortcuts\n"}
			}
			note := workspace.StartNote{Token: strings.Repeat("ab", 16), Project: project, Session: "ag", At: time.Now(), First: &workspace.StartFirst{Text: text}}
			if err := r.h.ws.PutStartNote(note); err != nil {
				t.Fatal(err)
			}
			if _, took := r.s.takeNote(note, "ag"); !took {
				t.Fatal("not taken")
			}
			r.setScreens(t, "_7", screens[0])
			r.tick(t)
			r.tick(t)
			if cmd, _ := r.key("r"); cmd != nil || !r.s.ReplyOpen() || r.value() != text || len(r.typed()) != 0 {
				t.Fatalf("r: open %v with %d characters, typed %q", r.s.ReplyOpen(), len(r.value()), r.typed())
			}
			r.setScreens(t, "_7", screens...)
			cmd, _ := r.key("enter")
			r.runHeld(t, cmd)
			got := r.typed()
			if len(got) != 2 || !strings.Contains(got[0], text) || !strings.HasSuffix(got[1], "Enter") {
				t.Fatalf("typed %d keys, notice %q, held %+v", len(got), r.h.notice, r.heldFile(t))
			}
		})
	}
}
