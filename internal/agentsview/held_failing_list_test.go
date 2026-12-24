package agentsview

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

var errClaudeList = errors.New("claude agents took too long")

type listRig struct {
	*answerRig
	k    programs.Kind
	now  *time.Time
	pid  int
	msg  ClaudePollMsg
	text string
}

func newListRig(t *testing.T, k programs.Kind) *listRig {
	t.Helper()
	answer, now := heldRig(t)
	*now = now.Add(-time.Hour)
	r := &listRig{answerRig: answer, k: k, now: now, pid: 100, text: "run the tests"}
	project := r.cursor(t).ProjectID
	a := &r.s.agents
	session, group := a.Sessions[0], a.Groups["s1"]
	session.State = claudecode.StateIdle
	a.Sessions, a.TmuxNames, a.TmuxPanes, a.Polled, a.Polls = nil, map[string]string{}, map[string]string{}, false, 0
	r.msg = ClaudePollMsg{Tmux: tmuxResult{Ok: true, Live: map[string]bool{"ag": true}, Own: "arbor"}, Codex: CodexResult{Ok: true}, OpenCode: CodexResult{Ok: true}, Basic: CodexResult{Ok: true}}
	pane := CodexPane{Name: "ag", Runtime: k.Runtime, State: CodexIdle, PaneID: "%7", Path: group.Path, ProjectID: project, ProjectName: group.ProjectName, Found: true}
	switch {
	case k.IsClaudeCode():
		r.pid = 4242
		r.msg.Sessions, r.msg.Groups = []claudecode.Session{session}, map[string]SessionGroup{"s1": group}
		r.msg.Tmux.Names, r.msg.Tmux.Panes = map[string]string{"s1": "ag"}, map[string]string{"s1": "%7"}
		t.Setenv("FAKE_TMUX_OWN", "4242")
	case k.IsCodex():
		r.msg.Codex.Panes = []CodexPane{pane}
	case k.IsOpenCode():
		r.msg.OpenCode.Panes = []CodexPane{pane}
	default:
		r.msg.Basic.Panes = []CodexPane{pane}
	}
	if !k.IsClaudeCode() {
		codexRun(t, r.answerRig, 777)
		t.Setenv("FAKE_TMUX_PANEINFO", "ag\t"+k.Program+"\t100\t"+k.Program)
	}
	r.setScreens(t, "_7", map[string][]string{
		programs.IDClaudeCode:  {idleClaudeScreen},
		programs.IDCodex:       {"  gpt\n\n› \x1b[2mAsk Codex to do anything\x1b[0m\n\n  ? for shortcuts\n"},
		programs.IDOpenCode:    {openCodeScreen(t, "idle-120"), openCodeStyled(t, "session-idle-120")},
		programs.IDGrok:        {grokRealScreen(t, "idle-empty")},
		programs.IDAntigravity: {agyIdleBox(t)},
		programs.IDMuse:        {museScreen(t, "home-empty-120")},
	}[k.ID]...)
	return r
}

func (r *listRig) polls(t *testing.T, n int, claude, panes bool) {
	t.Helper()
	for range n {
		*r.now = r.now.Add(time.Minute)
		msg := r.msg
		msg.At = *r.now
		if !claude {
			msg.Err, msg.Sessions = errClaudeList, r.s.agents.Sessions
		}
		if !panes {
			msg.Codex, msg.OpenCode, msg.Basic = CodexResult{}, CodexResult{}, CodexResult{}
		}
		r.s.handlePoll(msg)
		r.s.agents.Answer.Held.reading = false
		r.tick(t)
	}
}

func (r *listRig) put(t *testing.T, way string) {
	t.Helper()
	project := r.h.project.ID
	for _, g := range r.msg.Groups {
		project = g.ProjectID
	}
	for _, p := range append(append(r.msg.Codex.Panes, r.msg.OpenCode.Panes...), r.msg.Basic.Panes...) {
		project = p.ProjectID
	}
	if way == "mail" {
		if err := r.h.ws.PostMail(workspace.MailMessage{ID: workspace.NewHeldID(), Project: project, To: "ag", From: "lead", Text: r.text, At: r.now.UTC(), Pane: "%7", PanePID: r.pid}); err != nil {
			t.Fatal(err)
		}
		return
	}
	e := workspace.HeldMessage{ID: workspace.NewHeldID(), State: workspace.HeldWaiting, Project: project, Agent: "ag", Shown: "ag", Program: r.k.Program, Pane: "%7", Text: r.text, At: r.now.UTC()}
	switch {
	case r.k.IsClaudeCode():
		e.PID, e.Conversation = r.pid, r.msg.Sessions[0].SessionID
	case way == "another run":
		e.Process = "100/1"
	default:
		e.Process = "100/777"
	}
	if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) { all[workspace.HeldKey(project, "ag")] = e }); err != nil {
		t.Fatal(err)
	}
}

func (r *listRig) arrived() int {
	n := 0
	for _, call := range r.calls() {
		if strings.HasPrefix(call, "set-buffer") || strings.HasPrefix(call, "load-buffer") || strings.HasPrefix(call, "send-keys") && strings.Contains(call, " -l ") {
			n++
		}
	}
	return n
}

func (r *listRig) saysWhy(t *testing.T, way, want string) {
	t.Helper()
	said := r.h.notice
	if way == "mail" && r.k.IsClaudeCode() {
		r.s.claude, r.s.agents.Found = &claudecode.Client{}, true
		said, want = r.s.StatusNote(), "Couldn't refresh the Claude list (claude agents took too long)"
	}
	for _, row := range r.s.agentRowsWith(false) {
		if row.TmuxName == "ag" {
			said += "\n" + r.s.HeldLine(row)
		}
	}
	if !strings.Contains(said, want) {
		t.Errorf("nothing says why it waits (%q): %q", want, said)
	}
}

func eachListRig(t *testing.T, run func(t *testing.T, r *listRig)) {
	t.Helper()
	for _, k := range programs.All() {
		t.Run(k.ID, func(t *testing.T) { run(t, newListRig(t, k)) })
	}
}

func TestAFailingClaudeListHoldsOnlyMessagesToClaudeCodeAgents(t *testing.T) {
	for _, way := range []string{"held", "mail"} {
		for _, seen := range []bool{false, true} {
			t.Run(map[bool]string{false: way + ", failing since Arbor opened", true: way + ", failing later"}[seen], func(t *testing.T) {
				eachListRig(t, func(t *testing.T, r *listRig) {
					if seen {
						r.polls(t, 1, true, true)
					}
					r.put(t, way)
					r.polls(t, 3, false, true)
					want := 1
					if r.k.IsClaudeCode() {
						want = 0
						r.saysWhy(t, way, "Claude Code's agent list can't be read (claude agents took too long)")
					}
					if got := r.arrived(); got != want {
						t.Fatalf("while claude fails it was typed %d times, want %d; notice %q, held %+v", got, want, r.h.notice, r.heldFile(t))
					}
					r.polls(t, 3, true, true)
					if got := r.arrived(); got != 1 {
						t.Errorf("once claude answers it was typed %d times in all; notice %q, held %+v", got, r.h.notice, r.heldFile(t))
					}
				})
			})
		}
	}
}

func TestWhileTheOtherProgramsListFailsOnlyTheirMessagesWait(t *testing.T) {
	for _, way := range []string{"held", "mail"} {
		for _, seen := range []bool{false, true} {
			t.Run(map[bool]string{false: way + ", failing since Arbor opened", true: way + ", failing later"}[seen], func(t *testing.T) {
				eachListRig(t, func(t *testing.T, r *listRig) {
					if seen {
						r.polls(t, 1, true, true)
					}
					r.put(t, way)
					r.polls(t, 3, true, false)
					want := 0
					if r.k.IsClaudeCode() {
						want = 1
					} else {
						why := "tmux can't list its panes, so " + r.k.Name + "'s agents can't be seen now"
						if way == "mail" {
							why = "A message from lead to ag waits: " + why
							if !seen {
								why = "A message from lead to ag waits: tmux can't list its panes, so Arbor can't tell whether ag is running"
							}
						}
						r.saysWhy(t, way, why)
					}
					if got := r.arrived(); got != want {
						t.Fatalf("while tmux's list fails it was typed %d times, want %d; notice %q, held %+v", got, want, r.h.notice, r.heldFile(t))
					}
					r.polls(t, 3, true, true)
					if got := r.arrived(); got != 1 {
						t.Errorf("once tmux answers it was typed %d times in all; notice %q, held %+v", got, r.h.notice, r.heldFile(t))
					}
				})
			})
		}
	}
}

func TestAMessageCutOffMidSendSaysSoWhileItsAgentsListFails(t *testing.T) {
	eachListRig(t, func(t *testing.T, r *listRig) {
		r.polls(t, 1, true, true)
		r.put(t, "held")
		if _, err := r.h.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) {
			for key, e := range all {
				e.State, e.Sender, e.SendingAt = workspace.HeldSending, workspace.NewHeldID(), r.now.UTC()
				all[key] = e
			}
		}); err != nil {
			t.Fatal(err)
		}
		r.polls(t, 4, !r.k.IsClaudeCode(), r.k.IsClaudeCode())
		if e := onlyHeld(t, r.heldFile(t)); e.State != workspace.HeldInBox || e.Why != heldInterrupted || r.arrived() != 0 {
			t.Errorf("held %+v, typed %d times", e, r.arrived())
		}
		r.saysWhy(t, "held", heldInterrupted)
		r.polls(t, 3, true, true)
		if got := r.arrived(); got != 0 {
			t.Errorf("sent again: typed %d times", got)
		}
	})
}

func TestWhileClaudeFailsAnotherRunOfAProgramStillGetsNothing(t *testing.T) {
	eachListRig(t, func(t *testing.T, r *listRig) {
		if r.k.IsClaudeCode() {
			t.Skip("a Claude Code agent gets nothing while its list fails")
		}
		r.put(t, "another run")
		r.polls(t, 3, false, true)
		if got := r.arrived(); got != 0 {
			t.Errorf("typed %d times into another run", got)
		}
		if e := onlyHeld(t, r.heldFile(t)); !strings.Contains(e.Stopped, "restarted") {
			t.Errorf("held %+v", e)
		}
	})
}

func TestAnOwedFirstMessageAskedForGoesInWhileClaudeFails(t *testing.T) {
	eachListRig(t, func(t *testing.T, r *listRig) {
		r.polls(t, 1, r.k.IsClaudeCode(), true)
		for i, row := range r.s.AgentRows() {
			if row.TmuxName == "ag" {
				r.s.agents.Cursor, r.s.agents.CursorKey = i, row.Key
			}
		}
		row := r.cursor(t)
		note := workspace.StartNote{Token: strings.Repeat("ab", 16), Project: row.ProjectID, Session: "ag", At: *r.now, First: &workspace.StartFirst{Text: r.text}}
		if err := r.h.ws.PutStartNote(note); err != nil {
			t.Fatal(err)
		}
		if _, took := r.s.takeNote(note, "ag"); !took {
			t.Fatal("not taken")
		}
		r.polls(t, 2, false, true)
		if got := r.arrived(); got != 0 {
			t.Fatalf("typed %d times before it was asked for", got)
		}
		r.key("r")
		if !r.s.ReplyOpen() || r.value() != r.text {
			t.Fatalf("r: open %v with %q, notice %q", r.s.ReplyOpen(), r.value(), r.h.notice)
		}
		cmd, _ := r.key("enter")
		r.runHeld(t, cmd)
		r.polls(t, 3, false, true)
		want := 1
		if r.k.IsClaudeCode() {
			want = 0
		}
		if got := r.arrived(); got != want {
			t.Fatalf("typed %d times, want %d; notice %q, held %+v", got, want, r.h.notice, r.heldFile(t))
		}
		r.polls(t, 3, true, true)
		if got := r.arrived(); got != 1 {
			t.Errorf("typed %d times in all; notice %q, held %+v", got, r.h.notice, r.heldFile(t))
		}
	})
}
