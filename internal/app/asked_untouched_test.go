package app

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

func TestALeadThatAskedSomethingIsNotNudgedUntilItIsAnswered(t *testing.T) {
	for _, k := range programs.All() {
		if !k.Allows(programs.Drive) {
			continue
		}
		t.Run(k.ID, func(t *testing.T) {
			r := stateRigOf(t, k.ID)
			m, send := r.m, &fakeSend{}
			clock := withClock(m)
			m.leadSendFn, m.leadKeep.live = send.send, true
			selectAgent(t, m, r.name)
			if row, _ := m.agents.CursorRow(); m.agents.LeadOf(row.ProjectID) == "" {
				command(m, "lead")
			} else {
				r.name = m.agents.LeadOf(row.ProjectID)
			}
			row := r.show(t, "asked?")
			if row.State != "asked?" || m.agents.LeadOf(row.ProjectID) != r.name {
				t.Fatalf("state %q, lead %q, notice %q", row.State, m.agents.LeadOf(row.ProjectID), m.notice)
			}
			old := clock.now().Add(-5 * 24 * time.Hour)
			if err := os.Chtimes(m.ws.BriefPath(row.ProjectID), old, old); err != nil {
				t.Fatal(err)
			}
			tick := func(asked bool) {
				t.Helper()
				clock.jump(leadKeepEvery + time.Second)
				m.leadKeep.busy = false
				fig := m.agents.Inner().Tokens[row.Key]
				fig.Asked, fig.LastActive = asked, clock.now()
				m.agents.Inner().Tokens[row.Key] = fig
				cmd := m.leadKeepTick()
				if cmd == nil {
					t.Fatal("no read of the leads")
				}
				m.Update(cmd())
			}
			tick(true)
			if got := send.all(); len(got) != 0 {
				t.Fatalf("typed over its question: %v", got)
			}
			tick(false)
			if got := send.all(); len(got) != 1 || !strings.HasPrefix(got[0].text, "Arbor: your brief (") {
				t.Errorf("not nudged once it was answered: %v", got)
			}
		})
	}
}

func TestTheCloseQuestionsNameAnAgentWithAnUnansweredQuestion(t *testing.T) {
	const words = "it asked you something"
	for _, k := range programs.All() {
		for _, state := range []string{"asked?", "idle"} {
			t.Run(k.ID+"/"+state, func(t *testing.T) {
				r := stateRigOf(t, k.ID)
				row := r.show(t, state)
				colon(r.m, "close")
				if p := r.m.closePrompt(); !strings.Contains(p, "Close ") || strings.Contains(p, words) != (state == "asked?") {
					t.Errorf(":close asks %q (notice %q)", p, r.m.notice)
				}
				press(r.m, "n")
				row.Name = "proj"
				r.m.closeProjectCommand(row)
				if r.m.closeAll == nil {
					t.Fatalf("no pane: %q", r.m.notice)
				}
				if p := ansi.Strip(r.m.closeAllText(120, 40)); !strings.Contains(p, r.name) || strings.Contains(p, words) != (state == "asked?") {
					t.Errorf("the project's close shows:\n%s", p)
				}
			})
		}
	}
}

func TestTheFirstMessageAfterACloseWaitsWhileTheNewConversationAsks(t *testing.T) {
	r := newCloseEnv(t)
	r.closes(t, "boss")
	m := r.m
	r.list(nil, "boss")
	r.poll(t)
	key := ""
	for _, x := range m.agents.RestartRows() {
		if x.Pane == closeNewPane {
			key = x.Key
		}
	}
	if key == "" || m.closing.phase != closeGreeting {
		t.Fatalf("key %q phase %v notice %q", key, m.closing.phase, m.notice)
	}
	in := m.agents.Inner()
	if in.Tokens == nil {
		in.Tokens = map[string]tokens.Figure{}
	}
	in.Tokens[key] = tokens.Figure{Tokens: 1000, Asked: true}
	r.afterPoll()
	if got := r.send.all(); len(got) != 1 || m.closing.phase != closeGreeting {
		t.Fatalf("typed %v, phase %v", got, m.closing.phase)
	}
	in.Tokens[key] = tokens.Figure{Tokens: 1000}
	r.afterPoll()
	if got := r.send.all(); len(got) != 2 {
		t.Errorf("typed %v, phase %v, notice %q", got, m.closing.phase, m.notice)
	}
}
