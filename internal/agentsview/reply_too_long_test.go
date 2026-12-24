package agentsview

import (
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

var longReplyCases = []struct {
	id    string
	most  int
	takes string
}{
	{programs.IDClaudeCode, 10000, "Claude Code takes 10,000"},
	{programs.IDCodex, 2000, "Codex takes 2,000"},
	{programs.IDOpenCode, 10000, "OpenCode takes 10,000"},
	{programs.IDGrok, 10000, "Grok Build takes 10,000"},
	{programs.IDAntigravity, 2000, "Antigravity takes 2,000"},
	{programs.IDMuse, 2000, "Muse Code takes 2,000"},
}

func pasteText(r *answerRig, text string) {
	r.s.HandleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text), Paste: true})
}

func oneLine(lines []string) string {
	return strings.Join(strings.Fields(strings.Join(lines, " ")), " ")
}

func TestAReplyTooLongForItsProgramIsKeptWholeAndNotSent(t *testing.T) {
	for _, c := range longReplyCases {
		k := programs.ByID(c.id)
		t.Run(k.Name, func(t *testing.T) {
			r := newAnswerRig(t, idleClaudeScreen)
			r.openBox(t)
			r.s.agents.Answer.Reply.Who.Program = k.Program
			text := strings.Repeat("a", 19999) + "z"
			pasteText(r, text)
			if r.value() != text {
				t.Fatalf("the box holds %d of %d characters", utf8.RuneCountInString(r.value()), len(text))
			}
			for _, width := range []int{30, 60, 100} {
				lines := r.s.ReplyBoxLines(width)
				said := oneLine(lines)
				if !strings.Contains(said, "20,000 characters") || !strings.Contains(said, c.takes) || !strings.Contains(said, "Enter sends nothing") || !strings.Contains(said, "paste it there") {
					t.Errorf("at %d columns the box says %q", width, lines[2+8:])
				}
			}
			cmd, _ := r.key("enter")
			if cmd != nil || !r.s.ReplyOpen() || r.value() != text || len(r.typed()) != 0 {
				t.Errorf("open %v, %d characters, typed %d", r.s.ReplyOpen(), utf8.RuneCountInString(r.value()), len(r.typed()))
			}
			if n := r.h.notice; !strings.Contains(n, "Not sent") || !strings.Contains(n, "20,000 characters") || !strings.Contains(n, c.takes) || !strings.Contains(n, "shorten it") {
				t.Errorf("notice %q", n)
			}
		})
	}
}

func TestAHeldMessageTooLongForItsProgramIsKeptInTheBox(t *testing.T) {
	for _, c := range longReplyCases {
		k := programs.ByID(c.id)
		t.Run(k.Name, func(t *testing.T) {
			r, _ := heldRig(t)
			cmd, _ := r.key("r")
			r.run(t, cmd)
			r.s.agents.Answer.Reply.Who.Program = k.Program
			text := strings.Repeat("b", c.most+1)
			pasteText(r, text)
			cmd, _ = r.key("enter")
			if cmd != nil || !r.s.ReplyOpen() || r.value() != text || !strings.Contains(r.h.notice, "Not held") || !strings.Contains(r.h.notice, c.takes) {
				t.Errorf("open %v, %d characters, notice %q", r.s.ReplyOpen(), utf8.RuneCountInString(r.value()), r.h.notice)
			}
		})
	}
}

func TestAMessageHeldTooLongIsNotSentCut(t *testing.T) {
	r, now := heldRig(t)
	r.hold(t, "short")
	long := strings.Repeat("c", 10001)
	if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) {
		for key, e := range all {
			e.Text = long
			all[key] = e
		}
	}); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(time.Minute)
	r.setScreens(t, "_7", idleClaudeScreen)
	r.s.agents.Sessions[0].State = "idle"
	r.tick(t)
	r.tick(t)
	if e := onlyHeld(t, r.heldFile(t)); e.Text != long || !strings.Contains(e.Stopped, "10,001 characters") || len(r.typed()) != 0 {
		t.Errorf("stopped %q, %d characters, typed %d, notice %q", e.Stopped, len(e.Text), len(r.typed()), r.h.notice)
	}
}

func TestTheLimitCountsWhatArrives(t *testing.T) {
	for _, c := range longReplyCases {
		k := programs.ByID(c.id)
		t.Run(k.Name, func(t *testing.T) {
			r := newAnswerRig(t, idleClaudeScreen)
			r.openBox(t)
			box := &r.s.agents.Answer.Reply
			box.Who.Program = k.Program
			pasteText(r, strings.Repeat("é", c.most)+"\n\n  \n")
			if said := oneLine(r.s.ReplyBoxLines(80)); strings.Contains(said, "sends nothing") {
				t.Errorf("a message of just the limit is refused: %q", said[len(said)-120:])
			}
			box.Prefix = "Re x: "
			if said := oneLine(r.s.ReplyBoxLines(80)); !strings.Contains(said, "sends nothing") || !strings.Contains(said, "with the words Arbor puts in front") {
				t.Errorf("the words in front are not counted: %q", said[len(said)-120:])
			}
		})
	}
}

func TestAMessageToAProjectTooLongForOneOfThemIsSentToNone(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	pr := &r.s.agents.Answer.Project
	pr.id, pr.name, pr.count = "p", "proj", 6
	for _, c := range longReplyCases {
		pr.agents = append(pr.agents, projectAgent{name: "ag-" + c.id, program: programs.ByID(c.id).Program})
	}
	r.s.agents.Answer.Reply = replyBox{Open: true, Project: "p", Limit: tmuxdesk.MaxReplyRunes, Who: answerTarget{Program: tmuxdesk.ProgramClaude, Shown: "proj"}}
	text := strings.Repeat("d", 2001)
	r.s.ProjectReplyKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text), Paste: true})
	if said := oneLine(r.s.ProjectReplyLines(80)); !strings.Contains(said, "Too long for ag-codex and 2 more, so Enter sends nothing: 2,001 characters, Codex takes 2,000. Shorten it, or open ag-codex and paste it there.") {
		t.Errorf("the box says %q", said[len(said)-120:])
	}
	cmd := r.s.ProjectReplyKey(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil || !r.s.ProjectReplyOpen() || r.value() != text || !strings.Contains(r.h.notice, "Not sent to any of them: too long for ag-codex and 2 more (2,001 characters, Codex takes 2,000)") {
		t.Errorf("open %v, %d characters, notice %q", r.s.ProjectReplyOpen(), len(r.value()), r.h.notice)
	}
}

func TestDiffNotesTooLongForTheProgramDoNotFit(t *testing.T) {
	for _, c := range longReplyCases {
		k := programs.ByID(c.id)
		if n, fits := notesSize(strings.Repeat("e", c.most), k.Program); !fits || n != c.most {
			t.Errorf("%s: %d fits %v", k.Name, n, fits)
		}
		if n, fits := notesSize(strings.Repeat("e", c.most+1), k.Program); fits || n != c.most+1 {
			t.Errorf("%s: %d fits %v", k.Name, n, fits)
		}
	}
}

func TestAPasteOfMoreLinesThanTheBoxHoldsIsNotTakenInPart(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	r.openBox(t)
	r.typeText("kept")
	pasteText(r, strings.Repeat("\n", 10001)+"the end")
	if r.value() != "kept" || !strings.Contains(r.h.notice, "Not pasted") {
		t.Errorf("%d characters, notice %q", len(r.value()), r.h.notice)
	}
}

func TestAMessageToAProjectNamesTheAgentItIsTooLongFor(t *testing.T) {
	for _, c := range longReplyCases {
		k := programs.ByID(c.id)
		t.Run(k.Name, func(t *testing.T) {
			r := newAnswerRig(t, idleClaudeScreen)
			r.s.agents.Answer.Project.agents = []projectAgent{{name: "worker-7", program: k.Program}}
			r.s.agents.Answer.Reply = replyBox{Open: true, Project: "p", Limit: c.most, Who: answerTarget{Program: k.Program, Shown: "proj"}}
			text := strings.Repeat("d", c.most+1)
			r.s.ProjectReplyKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text), Paste: true})
			if said := oneLine(r.s.ProjectReplyLines(80)); !strings.Contains(said, "Too long for worker-7, so") || !strings.Contains(said, c.takes) {
				t.Errorf("the box says %q", said[len(said)-160:])
			}
			r.s.ProjectReplyKey(tea.KeyMsg{Type: tea.KeyEnter})
			if !strings.Contains(r.h.notice, "too long for worker-7 (") || !strings.Contains(r.h.notice, c.takes) || r.value() != text {
				t.Errorf("notice %q", r.h.notice)
			}
		})
	}
}

func TestMailIsCountedAsItArrives(t *testing.T) {
	for _, c := range longReplyCases {
		k := programs.ByID(c.id)
		t.Run(k.Name, func(t *testing.T) {
			room := c.most - utf8.RuneCountInString(MailText("lead", ""))
			if why := MailProblem("lead", strings.Repeat("a", room), k.Program); why != "" {
				t.Errorf("a message of just the limit: %q", why)
			}
			tabbed := strings.Repeat("a", room-2) + "\tz"
			full := MailText("lead", tabbed)
			why, refused := MailProblem("lead", tabbed, k.Program), tmuxdesk.TooLong(k.Program, full) != nil
			if (why != "") != refused {
				t.Errorf("arbor send says %q, the send refuses: %v", why, refused)
			}
		})
	}
}

func TestMailTooLongForItsAgentDoesNotHoldUpTheNextOne(t *testing.T) {
	for _, at := range []string{"in the mailbox", "already held"} {
		t.Run(at, func(t *testing.T) {
			r, now := heldRig(t)
			project := r.cursor(t).ProjectID
			long := strings.Repeat("\tx", 2400)
			if at == "in the mailbox" {
				r.postMail(t, project, long, *now)
			} else {
				e := r.putHeld(t, MailText("lead", long))
				if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) {
					e.From = "lead"
					all[workspace.HeldKey(e.Project, e.Agent)] = e
				}); err != nil {
					t.Fatal(err)
				}
			}
			r.postMail(t, project, "run the tests", now.Add(time.Second))
			want := MailText("lead", "run the tests")
			r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude(want))
			r.s.agents.Sessions[0].State = "idle"
			var notices []string
			for range 4 {
				*now = now.Add(time.Minute)
				r.tick(t)
				notices = append(notices, r.h.notice)
			}
			got := r.typed()
			if len(got) != 2 || !strings.Contains(got[0], "run the tests") || got[1] != "send-keys -t %7 Enter" {
				t.Errorf("typed %d, notices %q, held %+v", len(got), notices, r.heldFile(t))
			}
		})
	}
}

func TestMailTooLongForItsAgentIsKeptInAFileAndItsSenderIsTold(t *testing.T) {
	long := strings.Repeat("\tx", 2400) + " the end"
	filed := func(t *testing.T, r *answerRig, notice string) {
		t.Helper()
		_, path, _ := strings.Cut(notice, "Its text is in ")
		data, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(data), long) || !strings.Contains(string(data), " to ag, not delivered ") || !strings.HasPrefix(path, r.h.ws.Home()) {
			t.Errorf("notice %q, %d bytes, err %v", notice, len(data), err)
		}
		if info, err := os.Stat(path); err == nil && info.Mode().Perm() != 0o600 {
			t.Errorf("mode %v", info.Mode())
		}
	}
	for _, at := range []string{"in the mailbox", "already held"} {
		t.Run(at, func(t *testing.T) {
			r, now := heldRig(t)
			project := r.cursor(t).ProjectID
			r.codexSender(t, "lead")
			if at == "in the mailbox" {
				r.postMail(t, project, long, *now)
			} else {
				e := r.putHeld(t, MailText("lead", long))
				if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) {
					e.From = "lead"
					all[workspace.HeldKey(e.Project, e.Agent)] = e
				}); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("FAKE_TMUX_OWN", "4242")
			r.setScreens(t, "_7", idleClaudeScreen)
			r.s.agents.Sessions[0].State = "idle"
			var notice string
			var told []workspace.MailMessage
			for i := 0; i < 4 && notice == ""; i++ {
				*now = now.Add(time.Minute)
				cmd := r.s.heldTick()
				for j := 0; cmd != nil && j < 6 && notice == ""; j++ {
					cmd = r.s.handleHeld(cmd().(heldMsg))
					if strings.Contains(r.h.notice, "was not delivered") {
						notice, told = r.h.notice, r.mailFile(t)
					}
				}
			}
			filed(t, r, notice)
			if len(told) != 1 || told[0].To != "lead" || told[0].Pane != "%31" || !strings.Contains(told[0].Text, "your message to ag was not delivered: it is too long") {
				t.Fatalf("the sender's mail: %+v", told)
			}
			if said := MailText(told[0].From, told[0].Text); strings.Contains(said, "arbor send") || !strings.HasPrefix(said, "Message from Arbor, not from an agent") || workspace.ValidAgentName(told[0].From) {
				t.Errorf("the sender reads %q", said)
			}
			if held := r.heldFile(t); len(held) != 0 || len(r.typed()) != 0 {
				t.Errorf("held %+v, typed %d", held, len(r.typed()))
			}
		})
	}
	t.Run("in a mail folder", func(t *testing.T) {
		r, _ := heldRig(t)
		t.Setenv("FAKE_TMUX_OWN", "4242")
		r.dropMail(t, r.codexSender(t, "cx1"), r.cursor(t).ProjectID, "ag", long)
		runDrops(t, r.s, r.s.mailDropTick())
		filed(t, r, r.h.notice)
	})
}
