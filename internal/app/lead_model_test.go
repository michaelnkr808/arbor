package app

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestCloseLeadKeepsModel(t *testing.T) {
	closes := map[string]func(*testing.T) cutClose{}
	closes[programs.IDAntigravity] = func(t *testing.T) cutClose {
		real := closeStartAgy
		c := newAgyCloseEnv(t)
		closeStartAgy = real
		return cutClose{c.deskEnv, c.name, func() {
			closeConfirmed(t, c.m, c.name)
			c.show(t, agyWorking)
			c.show(t, agyAnswered("Memory: NOTES.md", "Git: abc1234 Wrap up", "Open loops: none"))
			c.show(t, agyIdle)
		}}
	}
	closes[programs.IDMuse] = func(t *testing.T) cutClose {
		real := closeStartMuse
		c := newMuseCloseEnv(t)
		closeStartMuse = real
		return cutClose{c.deskEnv, c.name, func() {
			closeConfirmed(t, c.m, c.name)
			c.show(t, museWorking)
			c.show(t, museAnswered("Memory: NOTES.md", "Git: abc1234 Wrap up", "Open loops: none"))
			c.show(t, museIdle)
		}}
	}
	closes[programs.IDGrok] = func(t *testing.T) cutClose {
		real := closeStartGrok
		c := newGKCloseEnv(t)
		closeStartGrok = real
		return cutClose{c.deskEnv, c.name, func() {
			closeConfirmed(t, c.m, c.name)
			c.show(t, gkScreen(t, "turn-thinking"))
			c.show(t, gkScreen(t, "turn-wrapup-answer"))
			c.show(t, gkScreen(t, "turn-wrapup-answer"))
		}}
	}
	closes[programs.IDClaudeCode] = func(t *testing.T) cutClose {
		real := closeStart
		r := newCloseEnv(t)
		closeStart = real
		return cutClose{r.deskEnv, "boss", func() {
			r.ask(t, "boss")
			r.set(t, "boss", "working")
			r.finish(t, "boss")
		}}
	}
	closes[programs.IDCodex] = func(t *testing.T) cutClose {
		real := closeStartCodex
		c := newCodexCloseEnv(t)
		closeStartCodex = real
		c.m.agents.SetCodexPromptTyper(func(context.Context, string, string) error { return nil })
		return cutClose{c.deskEnv, c.name, func() {
			closeConfirmed(t, c.m, c.name)
			c.says(t, "user", c.send.all()[0].text)
			c.show(t, workingScreen)
			c.says(t, "assistant", "Memory: NOTES.md\nGit: abc1234 Wrap up\nOpen loops: none")
			c.show(t, finishedScreen)
			c.show(t, finishedScreen)
		}}
	}
	closes[programs.IDOpenCode] = func(t *testing.T) cutClose {
		real := closeStartOpenCode
		c := newOCCloseEnv(t)
		closeStartOpenCode = real
		c.desk.OpenCodeConfigDir = filepath.Join(t.TempDir(), "opencode")
		return cutClose{c.deskEnv, c.name, func() {
			closeConfirmed(t, c.m, c.name)
			done := ocCloseScreen(ocIdleRow, "     Memory: a dated entry in NOTES.md", "     Git: nothing to commit", "     Open loops: none")
			c.show(t, ocCloseScreen(ocWorkRow, "     Looking back over the session"))
			c.show(t, done)
			c.show(t, done)
		}}
	}
	for _, k := range programs.All() {
		on := func(model string) string {
			if k.IsOpenCode() && model != "" {
				return "opencode/" + model
			}
			return model
		}
		for name, c := range map[string]struct{ had, from, seen, shown, ran, want, says string }{
			"picked":   {"model-had", tree.ModelPicked, "", "", "", "model-had", ""},
			"identity": {"model-had", tree.ModelOfIdentity, "", "", "", "model-now", ""},
			"unlisted": {"model-had", tree.ModelPicked, "First Model", "Other Model", "", "model-had", ", was on Other Model, started on "},
			"ran":      {"model-had", tree.ModelPicked, "", "", "model-ran", "model-ran", ", it was switched while it ran"},
		} {
			t.Run(k.ID+"/"+name, func(t *testing.T) {
				standInOnPath(t, k.Program)
				e := closes[k.ID](t)
				e.writeRole(t, "lit.md", "---\nname: Lit\nkind: agent\nbackend: "+k.ID+"\nmodel."+k.ID+": "+on("model-now")+"\n---\nYou help.\n")
				n := agentNamed(e.m.tree, e.name)
				if n == nil {
					t.Fatalf("no record of %s", e.name)
				}
				n.AgentRole, n.AgentModel, n.ModelFrom, n.ModelSeen, n.ModelShown, n.ModelRan = "Lit", on(c.had), c.from, c.seen, c.shown, on(c.ran)
				if s, ok := e.m.agents.Inner().Started[e.name]; ok {
					s.Role, s.Model, s.ModelFrom = "Lit", on(c.had), c.from
					e.m.agents.Inner().Started[e.name] = s
				}
				if err := e.m.ws.SetProjectLead(e.a.ID, e.name); err != nil {
					t.Fatal(err)
				}
				var started []tmuxdesk.StartOptions
				e.m.agents.SetRestoreStart(func(_ context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
					started = append(started, o)
					return tmuxdesk.Started{Name: o.Name, Pane: "%9", PID: 79009, SessionID: o.SessionID}, true, nil
				})
				e.poll(t)
				e.run()
				if len(started) != 1 || started[0].Model != on(c.want) {
					t.Fatalf("started %+v, want one on %q; notice %q", started, on(c.want), e.m.notice)
				}
				if e.m.agents.LeadOf(e.a.ID) != e.name {
					t.Errorf("the lead is now %q", e.m.agents.LeadOf(e.a.ID))
				}
				if !strings.Contains(e.m.notice, c.says) ||
					c.says == "" && (strings.Contains(e.m.notice, "was on") || strings.Contains(e.m.notice, "kept on")) {
					t.Errorf("notice %q, want %q in it", e.m.notice, c.says)
				}
			})
		}
	}
}
