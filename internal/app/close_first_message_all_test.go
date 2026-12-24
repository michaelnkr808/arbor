package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/musecli"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const closedByArbor = "You were closed by Arbor."

type closedAgent struct {
	*deskEnv
	brief, notice, old string
	first              []string
}

func standInOnPath(t *testing.T, program string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, program), []byte("#!/bin/sh\nexit 3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func makePosition(t *testing.T, e *deskEnv, name, position string) {
	t.Helper()
	switch position {
	case "lead":
		if err := e.m.ws.SetProjectLead(e.a.ID, name); err != nil {
			t.Fatal(err)
		}
		e.poll(t)
	case "specialist":
		if err := e.m.ws.SetProjectLead(e.a.ID, "boss"); err != nil {
			t.Fatal(err)
		}
		e.poll(t)
		selectAgent(t, e.m, name)
		colon(e.m, "specialist")
		if row, _ := e.m.agents.CursorRow(); !e.m.agents.IsSpecialist(row) {
			t.Fatalf("%s is no specialist: %q", name, e.m.notice)
		}
	}
}

func closeConfirmed(t *testing.T, m *Model, name string) {
	t.Helper()
	selectAgent(t, m, name)
	colon(m, "close")
	if m.closing.phase != closeConfirm {
		t.Fatalf("no question: %q", m.notice)
	}
	closeStep(m, pressCmd(m, "y"))
	if m.closing.phase != closeWaiting {
		t.Fatalf("after y: phase %v, notice %q", m.closing.phase, m.notice)
	}
}

func startWords(t *testing.T, e *deskEnv) []string {
	t.Helper()
	starts := e.tmuxCallsNamed(t, "new-session")
	if len(starts) != 1 {
		t.Fatalf("starts %q, phase %v, notice %q", starts, e.m.closing.phase, e.m.notice)
	}
	return starts[0]
}

func firstTurnOf(words []string) []string {
	var out []string
	for i, w := range words {
		if strings.Contains(w, closedByArbor) {
			out = append(out, w)
			if i != len(words)-1 {
				out = append(out, "words after it: "+strings.Join(words[i+1:], " "))
			}
		}
	}
	return out
}

func closeOnProgram(t *testing.T, id, position string) closedAgent {
	t.Helper()
	var out closedAgent
	take := func(e *deskEnv) {
		out.deskEnv, out.notice = e, e.m.notice
		out.brief = e.m.ws.BriefPath(e.a.ID)
		if e.m.closing.phase != closeNone {
			t.Errorf("the close still runs: phase %v, notice %q", e.m.closing.phase, e.m.notice)
		}
	}
	greeting := func(start string) []string {
		if i := strings.Index(start, closedByArbor); i >= 0 {
			return []string{start[i:]}
		}
		return nil
	}
	switch id {
	case programs.IDClaudeCode:
		c := newCloseEnv(t)
		name := map[string]string{"lead": "boss", "specialist": "spec", "plain": "solo"}[position]
		c.closes(t, name)
		c.list(nil, name)
		c.poll(t)
		c.afterPoll()
		take(c.deskEnv)
		out.old = "sess-" + name
		for _, s := range c.send.all()[1:] {
			out.first = append(out.first, s.text)
		}
	case programs.IDCodex:
		c := newCodexCloseEnv(t)
		makePosition(t, c.deskEnv, c.name, position)
		closeConfirmed(t, c.m, c.name)
		c.says(t, "user", c.send.all()[0].text)
		c.show(t, workingScreen)
		c.says(t, "assistant", "Memory: NOTES.md\nGit: abc1234 Wrap up\nOpen loops: none")
		c.show(t, finishedScreen)
		c.show(t, finishedScreen)
		take(c.deskEnv)
		out.old = c.id
		for _, g := range c.greetings {
			out.first = append(out.first, greeting(g)...)
		}
	case programs.IDOpenCode:
		standInOnPath(t, "opencode")
		real := closeStartOpenCode
		c := newOCCloseEnv(t)
		closeStartOpenCode = real
		c.desk.OpenCodeConfigDir = filepath.Join(t.TempDir(), "opencode")
		makePosition(t, c.deskEnv, c.name, position)
		closeConfirmed(t, c.m, c.name)
		done := ocCloseScreen(ocIdleRow, "     Memory: a dated entry in NOTES.md", "     Git: nothing to commit", "     Open loops: none")
		c.show(t, ocCloseScreen(ocWorkRow, "     Looking back over the session"))
		c.show(t, done)
		c.show(t, done)
		out.first = firstTurnOf(startWords(t, c.deskEnv))
		take(c.deskEnv)
		out.old = ocOldID
	case programs.IDGrok:
		standInOnPath(t, "grok")
		real := closeStartGrok
		c := newGKCloseEnv(t)
		closeStartGrok = real
		makePosition(t, c.deskEnv, c.name, position)
		closeConfirmed(t, c.m, c.name)
		c.show(t, gkScreen(t, "turn-thinking"))
		c.show(t, gkScreen(t, "turn-wrapup-answer"))
		c.show(t, gkScreen(t, "turn-wrapup-answer"))
		out.first = firstTurnOf(startWords(t, c.deskEnv))
		take(c.deskEnv)
		out.old = gkOldID
	case programs.IDAntigravity:
		c := newAgyCloseEnv(t)
		makePosition(t, c.deskEnv, c.name, position)
		closeConfirmed(t, c.m, c.name)
		c.show(t, agyWorking)
		c.show(t, agyAnswered("Memory: NOTES.md", "Git: abc1234 Wrap up", "Open loops: none"))
		c.show(t, agyIdle)
		take(c.deskEnv)
		out.old, out.first = agyOldID, greeting(strings.Join(c.starts, " "))
	case programs.IDMuse:
		c := newMuseCloseEnv(t)
		kept := filepath.Join(musecli.DataDir(c.m.userHome), "sessions", "2026", "12", "17", museOldID)
		if err := os.MkdirAll(kept, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(kept, "session.jsonl"), []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		makePosition(t, c.deskEnv, c.name, position)
		closeConfirmed(t, c.m, c.name)
		c.show(t, museWorking)
		c.show(t, museAnswered("Memory: NOTES.md", "Git: abc1234 Wrap up", "Open loops: none"))
		c.show(t, museIdle)
		take(c.deskEnv)
		out.old, out.first = museOldID, greeting(strings.Join(c.starts, " "))
	default:
		t.Fatalf("no close of a %s agent in this test", id)
	}
	return out
}

func eachClosingProgram(t *testing.T, check func(t *testing.T, k programs.Kind)) {
	t.Helper()
	n := 0
	for _, k := range programs.All() {
		if k.Allows(programs.Close) {
			n++
			t.Run(k.Name, func(t *testing.T) { check(t, k) })
		}
	}
	if n != 6 {
		t.Errorf("%d programs close, want 6", n)
	}
}

func TestCloseTellsEveryLead(t *testing.T) {
	eachClosingProgram(t, func(t *testing.T, k programs.Kind) {
		c := closeOnProgram(t, k.ID, "lead")
		if len(c.first) != 1 {
			t.Fatalf("first messages %q", c.first)
		}
		for _, want := range []string{closedByArbor + " Read your brief (" + c.brief + ") and the team file, then the decisions log if there is one (",
			"and carry on. Your previous conversation is at ", c.old, " if you need a detail."} {
			if !strings.Contains(c.first[0], want) {
				t.Errorf("the first message lacks %q: %q", want, c.first[0])
			}
		}
		if !strings.HasSuffix(c.notice, ": it starts again from its brief") {
			t.Errorf("notice %q", c.notice)
		}
	})
}

func TestCloseTellsNoOther(t *testing.T) {
	for _, position := range []string{"specialist", "plain"} {
		t.Run(position, func(t *testing.T) {
			eachClosingProgram(t, func(t *testing.T, k programs.Kind) {
				c := closeOnProgram(t, k.ID, position)
				if len(c.first) != 0 || strings.Contains(c.notice, "brief") {
					t.Errorf("first messages %q, notice %q", c.first, c.notice)
				}
				if data, _ := os.ReadFile(filepath.Join(c.m.ws.Home(), "log", time.Now().Format("2006-01-02")+".md")); strings.Contains(string(data), "first message") {
					t.Errorf("log:\n%s", data)
				}
			})
		})
	}
}

func TestCloseLeadCutAtStart(t *testing.T) {
	look := func(t *testing.T, ws *workspace.Workspace, id string) {
		t.Helper()
		all, err := ws.CloseJournal()
		if err != nil || len(all) != 1 {
			t.Fatalf("journal %v %v", all, err)
		}
		for _, e := range all {
			if e.Stage != workspace.CloseStarting || e.NewID != id || e.Lead {
				t.Errorf("at the start the journal holds %+v", e)
			}
		}
	}
	t.Run("OpenCode", func(t *testing.T) {
		c := newOCCloseEnv(t)
		seen := 0
		closeStartOpenCode = func(*Model) func(context.Context, string, string, string) (tmuxdesk.Started, error) {
			return func(_ context.Context, _, name, id string) (tmuxdesk.Started, error) {
				seen++
				look(t, c.m.ws, id)
				return tmuxdesk.Started{Name: name, Pane: ocNewPane, PID: ocNewPID, SessionID: id}, nil
			}
		}
		makePosition(t, c.deskEnv, c.name, "lead")
		closeConfirmed(t, c.m, c.name)
		done := ocCloseScreen(ocIdleRow, "     Memory: a dated entry in NOTES.md", "     Git: nothing to commit", "     Open loops: none")
		c.show(t, ocCloseScreen(ocWorkRow, "     Looking back over the session"))
		c.show(t, done)
		c.show(t, done)
		if seen != 1 {
			t.Errorf("%d starts", seen)
		}
	})
	t.Run("Grok Build", func(t *testing.T) {
		c := newGKCloseEnv(t)
		seen := 0
		closeStartGrok = func(*Model) func(context.Context, string, string, string) (tmuxdesk.Started, error) {
			return func(_ context.Context, _, name, id string) (tmuxdesk.Started, error) {
				seen++
				look(t, c.m.ws, id)
				return tmuxdesk.Started{Name: name, Pane: gkNewPane, PID: gkNewPID, SessionID: id}, nil
			}
		}
		makePosition(t, c.deskEnv, c.name, "lead")
		closeConfirmed(t, c.m, c.name)
		c.show(t, gkScreen(t, "turn-thinking"))
		c.show(t, gkScreen(t, "turn-wrapup-answer"))
		c.show(t, gkScreen(t, "turn-wrapup-answer"))
		if seen != 1 {
			t.Errorf("%d starts", seen)
		}
	})
}
