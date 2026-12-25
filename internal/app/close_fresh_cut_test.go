package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

type cutClose struct {
	*deskEnv
	name string
	run  func()
}

func freshCloses(t *testing.T) map[string]func(t *testing.T) cutClose {
	t.Helper()
	return map[string]func(t *testing.T) cutClose{
		programs.IDAntigravity: func(t *testing.T) cutClose {
			real := closeStartAgy
			c := newAgyCloseEnv(t)
			closeStartAgy = real
			return cutClose{c.deskEnv, c.name, func() {
				c.ask(t)
				c.show(t, agyWorking)
				c.show(t, agyAnswered("● Memory: NOTES.md", "Git: abc1234 Wrap up", "Open loops: none"))
				c.show(t, agyIdle)
			}}
		},
		programs.IDMuse: func(t *testing.T) cutClose {
			real := closeStartMuse
			c := newMuseCloseEnv(t)
			closeStartMuse = real
			return cutClose{c.deskEnv, c.name, func() {
				c.ask(t)
				c.show(t, museWorking)
				c.show(t, museAnswered("Memory: NOTES.md", "Git: abc1234 Wrap up", "Open loops: none"))
				c.show(t, museIdle)
			}}
		},
	}
}

func TestCloseSaysWhatOfAPromptWasCut(t *testing.T) {
	nearlyFull := strings.Repeat("be kind ", (tmuxdesk.MaxSendBytes-40)/8)
	for id, open := range freshCloses(t) {
		k := programs.ByID(id)
		for what, c := range map[string]struct {
			prompt string
			lead   string
			ends   string
		}{
			"whole":  {"be kind", "", ", its identity prompt given with its start"},
			"prompt": {strings.Repeat("be kind ", tmuxdesk.MaxSendBytes/4), "", "; only the start of its identity's prompt went in"},
			"lines":  {nearlyFull, "boss", ", its identity prompt given with its start; the end of its project lines did not fit"},
		} {
			t.Run(id+"/"+what, func(t *testing.T) {
				standInOnPath(t, k.Program)
				e := open(t)
				if c.lead != "" {
					if err := e.m.ws.SetProjectLead(e.a.ID, c.lead); err != nil {
						t.Fatal(err)
					}
				}
				e.writeRole(t, "kind.md", "---\nname: kind\nkind: agent\nbackend: "+k.ID+"\n---\n"+c.prompt+"\n")
				started := e.m.agents.Inner().Started[e.name]
				started.Role = "kind"
				e.m.agents.Inner().Started[e.name] = started
				e.poll(t)
				e.run()
				if words := strings.Join(startWords(t, e.deskEnv), " "); !strings.Contains(words, "be kind") {
					t.Fatalf("started without its identity: %q", words)
				}
				if !strings.HasPrefix(e.m.notice, "Closed "+e.name+": it starts again as a new ") || !strings.HasSuffix(e.m.notice, c.ends) || what == "prompt" && strings.Contains(e.m.notice, "given with its start") {
					t.Errorf("notice %q, want it to end in %q", e.m.notice, c.ends)
				}
			})
		}
	}
}
