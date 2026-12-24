package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func (r *cutStart) owedWhole(t *testing.T, name string, ends ...string) {
	t.Helper()
	r.reopen(t)
	r.heal(t)
	if len(r.s.starts.owed) != 1 {
		t.Fatalf("%d owed, notice %q", len(r.s.starts.owed), r.h.notice)
	}
	text := r.s.starts.owed[0].First.Text
	for _, end := range ends {
		if !strings.Contains(text, end) {
			t.Errorf("the owed text lost %q: %d bytes, ending %q", end, len(text), text[max(0, len(text)-40):])
		}
	}
	row := r.row()
	row.TmuxName, row.ProjectID = name, r.s.starts.owed[0].Project
	r.s.openHold(answerTarget{Name: name, Program: r.k.Program}, row, holdEdit)
	box := &r.s.agents.Answer.Reply
	if box.Input.Value() != text {
		t.Fatalf("r shows %d of %d bytes", len(box.Input.Value()), len(text))
	}
	long := heldTooLong(r.k.Program, text, box.HoldFirst)
	if r.k.FirstPrompt == programs.PromptTyped && long == nil {
		t.Fatalf("%d bytes are not too long for %s", len(text), r.k.Name)
	}
	if long == nil {
		return
	}
	r.s.holdKey(tea.KeyMsg{Type: tea.KeyEnter})
	if !r.s.ReplyOpen() || !strings.Contains(r.h.notice, "Not held: "+long.Sizes()) {
		t.Errorf("Enter: open %v, notice %q", r.s.ReplyOpen(), r.h.notice)
	}
}

func TestAnOwedFirstMessageLongerThanOneTypingIsOfferedWhole(t *testing.T) {
	task := strings.Repeat("é", workspace.MaxWorkerTask-len("task end")) + "task end"
	eachCutStart(t, func(t *testing.T, r *cutStart) {
		path, err := r.h.ws.WriteWorkerPrompt(r.alpha.ID, "w1", strings.Repeat("i", tmuxdesk.MaxSendBytes)+" identity end", "boss", task)
		if err != nil {
			t.Fatal(err)
		}
		opts := tmuxdesk.StartOptions{Program: r.k.Program, Name: "w1", Dir: r.alpha.Path, PromptFile: path}
		first, cut, problem := takeCodexPrompt(&opts)
		if problem != "" {
			t.Fatal(problem)
		}
		started := &WorkerStarted{Parent: "boss", Task: task, Kickoff: !r.k.FirstPromptIsTurn()}
		msg := r.s.startAgentAt(opts, r.alpha.ID, first, cut, "", startPos{workerOf: "boss", worker: started}, nil)().(AgentStartedMsg)
		if msg.Err != nil {
			t.Fatal(msg.Err)
		}
		switch {
		case r.k.FirstPrompt == programs.PromptTyped:
			if !msg.PromptCut || len(msg.FirstMessage) > tmuxdesk.MaxSendBytes {
				t.Errorf("the ordinary start types %d bytes, cut %v", len(msg.FirstMessage), msg.PromptCut)
			}
			r.owedWhole(t, "w1", "identity end", "task end")
		case started.Kickoff:
			r.owedWhole(t, "w1", "task end")
		default:
			r.reopen(t)
			r.heal(t)
			if len(r.s.starts.owed) != 0 {
				t.Errorf("owed %+v, though its prompt went in with the start", r.s.starts.owed)
			}
		}
	})
	for _, way := range []string{"close", "restore"} {
		t.Run("codex "+way, func(t *testing.T) {
			r := newCutStart(t, programs.ByID(programs.IDCodex))
			prompt := filepath.Join(t.TempDir(), "cx.md")
			if err := os.WriteFile(prompt, []byte(strings.Repeat("i", tmuxdesk.MaxSendBytes)+" identity end\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			r.h.resolved = tmuxdesk.StartOptions{Program: tmuxdesk.ProgramCodex, PromptFile: prompt}
			n := r.stopped(t, "keen")
			n.AgentRole = "Cx"
			r.s.syncRoles()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var typed string
			r.s.SetCodexPromptTyper(func(_ context.Context, _, text string) error {
				typed = text
				cancel()
				return ctx.Err()
			})
			ends := []string{"identity end"}
			var err error
			if way == "close" {
				ends = append(ends, "read your brief")
				_, err = r.s.StartCodexFresh(ctx, r.alpha.Path, "keen", false, "", "read your brief")
				if len(typed) > tmuxdesk.MaxSendBytes || !strings.HasSuffix(typed, " read your brief") {
					t.Errorf("typed %d bytes, ending %q", len(typed), typed[max(0, len(typed)-40):])
				}
			} else {
				_, err = r.s.RestoreAgent(ctx, RestoreSpec{Runtime: r.k.Runtime, NoConversation: true, Dir: r.alpha.Path, Name: "keen", AskedName: "keen", ProjectID: r.alpha.ID, Role: "Cx"})
			}
			if err != nil {
				t.Fatal(err)
			}
			r.owedWhole(t, "keen", ends...)
		})
	}
}
