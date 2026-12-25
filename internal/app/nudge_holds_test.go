package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/inboxview"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type nudgeRig struct {
	ws      *workspace.Workspace
	kind    programs.Kind
	clients string
	now     time.Time
}

func newNudgeRig(t *testing.T, id string) *nudgeRig {
	t.Helper()
	r := &nudgeRig{ws: workspace.Open(t.TempDir()), kind: programs.ByID(id), clients: filepath.Join(t.TempDir(), "clients"), now: time.Now()}
	r.personIn(t, "")
	brief := r.ws.BriefPath("p1")
	if err := os.MkdirAll(filepath.Dir(brief), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(brief, []byte("# Brief\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := r.now.Add(-3 * 24 * time.Hour)
	if err := os.Chtimes(brief, old, old); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *nudgeRig) personIn(t *testing.T, pane string) {
	t.Helper()
	if err := os.WriteFile(r.clients, []byte(pane+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (r *nudgeRig) read(t *testing.T, later time.Duration, screens ...string) (line string, typed []string) {
	t.Helper()
	d, log := leadDesk(t, r.kind, "100", screens...)
	bin := filepath.Join(t.TempDir(), "tmux")
	script := "#!/bin/sh\ncase \"$*\" in *list-clients*) exec cat '" + r.clients + "' ;; esac\nexec '" + d.TmuxBin + "' \"$@\"\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	d.TmuxBin = bin
	sender, now := newAutopilotSender(d), r.now.Add(later)
	seen := []inboxview.LeadSeen{{Key: "k", Name: "lead", TmuxName: "lead", ProjectID: "p1", Runtime: r.kind.Runtime}}
	targets := map[string]leadTarget{"k": {target: leadTargetOf(r.kind), usable: true, idle: true, held: sender.nudgeHeld}}
	mem := map[string]time.Time{workspace.ActivityKey("p1", "lead"): r.now.Add(-time.Hour)}
	out := leadKeepRun(r.ws, seen, targets, mem, "", now, 2, sender.Send)
	flags := inboxview.LeadFlags(out.facts, 2, now)
	if len(flags) != 1 {
		t.Fatalf("flags %+v", flags)
	}
	return flags[0].Line, leadTyped(t, log)
}

func (r *nudgeRig) screens(t *testing.T) []string {
	sc := leadScreensOf(t, r.kind.ID)
	typed := sc.typed
	if r.kind.IsClaudeCode() {
		typed = claudeTyped(inboxview.NudgeText(r.ws.BriefPath("p1"), 3))
	}
	return []string{sc.empty, typed}
}

func TestTheNudgeWaitsWhileYouAreInTheLeadsPane(t *testing.T) {
	for _, k := range programs.All() {
		t.Run(k.ID, func(t *testing.T) {
			r := newNudgeRig(t, k.ID)
			r.personIn(t, "%7")
			for _, at := range []time.Duration{0, 5 * time.Minute, 10 * time.Minute} {
				line, typed := r.read(t, at, r.screens(t)...)
				if len(typed) != 0 || line != "not nudged yet: you are in its pane, the nudge comes once you leave it" {
					t.Fatalf("typed %q, the flag says %q", typed, line)
				}
			}
			if n, _ := r.ws.LeadNudges(); len(n) != 0 {
				t.Fatalf("the day's nudge was used up: %+v", n)
			}
			r.personIn(t, "%8")
			screens := r.screens(t)
			if _, typed := r.read(t, 15*time.Minute, slices.Insert(screens, 1, screens[0], screens[0], screens[0])...); len(typed) == 0 || !strings.Contains(typed[0], "paste-buffer") {
				t.Errorf("you left the pane: typed %q", typed)
			}
		})
	}
}

func longMuse(t *testing.T, end string) string {
	t.Helper()
	idle := testScreen(t, "tmuxdesk", "testdata", "muse", "answered-idle-120.txt")
	at := strings.Index(idle, "◆ Worked for")
	if at < 0 {
		t.Fatal("the capture has no finished turn")
	}
	return strings.Repeat("  a line of a long answer\n", 300) + "\n  " + end + "\n\n" + idle[at:]
}

func longAgy(t *testing.T, end string) string {
	t.Helper()
	_, box, _ := strings.Cut(agyAnswered("END"), "END")
	return strings.Repeat("a line of a long answer\n", 300) + "\n" + end + box
}

func TestALeadWithNoFileIsNudgedAfterALongTurnAndNotUnderItsQuestion(t *testing.T) {
	for id, long := range map[string]func(*testing.T, string) string{programs.IDMuse: longMuse, programs.IDAntigravity: longAgy} {
		t.Run(id, func(t *testing.T) {
			r := newNudgeRig(t, id)
			for _, at := range []time.Duration{0, 5 * time.Minute, 10 * time.Minute} {
				line, typed := r.read(t, at, long(t, "Shall I go ahead?"))
				if len(typed) != 0 || line != "not nudged yet: it waits for your answer, the nudge comes after it" {
					t.Fatalf("typed %q, the flag says %q", typed, line)
				}
			}
			if _, typed := r.read(t, 15*time.Minute, long(t, "All of it is done.")); len(typed) == 0 || !strings.Contains(typed[0], "paste-buffer") {
				t.Errorf("answered minutes later: typed %q", typed)
			}
		})
	}
}

func TestADraftInTheBoxNeverUsesUpTheDaysNudge(t *testing.T) {
	for _, k := range programs.All() {
		t.Run(k.ID, func(t *testing.T) {
			r := newNudgeRig(t, k.ID)
			draft := leadScreensOf(t, k.ID).draft
			if k.IsAntigravity() {
				draft = strings.Replace(agyAnswered("Done."), "Accept-edits mode: file edits auto-approved (shift+tab to cycle)", "let me think", 1)
			}
			for _, at := range []time.Duration{0, 5 * time.Minute, 10 * time.Minute, 20 * time.Hour} {
				line, typed := r.read(t, at, draft)
				if len(typed) != 0 || line != "not nudged yet: something is already typed in its input box" {
					t.Fatalf("typed %q, the flag says %q", typed, line)
				}
			}
			screens := r.screens(t)
			screens = slices.Insert(screens, 1, screens[0], screens[0], screens[0])
			if _, typed := r.read(t, 20*time.Hour+5*time.Minute, screens...); len(typed) == 0 || !strings.Contains(typed[0], "paste-buffer") {
				t.Errorf("the box is empty again: typed %q", typed)
			}
			if _, typed := r.read(t, 25*time.Hour, screens...); len(typed) != 0 {
				t.Errorf("a second nudge five hours later: %q", typed)
			}
		})
	}
}

func TestTheInboxKeepsSayingADraftHoldsTheNudgeBetweenTries(t *testing.T) {
	for _, k := range programs.All() {
		t.Run(k.ID, func(t *testing.T) {
			r := newNudgeRig(t, k.ID)
			draft := leadScreensOf(t, k.ID).draft
			if k.IsAntigravity() {
				draft = strings.Replace(agyAnswered("Done."), "Accept-edits mode: file edits auto-approved (shift+tab to cycle)", "let me think", 1)
			}
			for _, at := range []time.Duration{0, time.Minute, 2 * time.Minute, 3 * time.Minute} {
				if line, typed := r.read(t, at, draft); len(typed) != 0 || line != "not nudged yet: something is already typed in its input box" {
					t.Fatalf("after %v: typed %q, the flag says %q", at, typed, line)
				}
			}
		})
	}
}

func TestTheDayCountsFromTheTypedNudgeNotFromTheTryBeforeIt(t *testing.T) {
	for _, k := range programs.All() {
		for name, refused := range map[string]error{"a draft in the box": errInputNotEmpty, "a try that failed": errors.New("it is working")} {
			t.Run(k.ID+"/"+name, func(t *testing.T) {
				r := newNudgeRig(t, k.ID)
				seen := []inboxview.LeadSeen{{Key: "k", Name: "lead", TmuxName: "lead", ProjectID: "p1", Runtime: k.Runtime}}
				targets := map[string]leadTarget{"k": {target: leadTargetOf(k), usable: true, idle: true}}
				mem := map[string]time.Time{workspace.ActivityKey("p1", "lead"): r.now.Add(-time.Hour)}
				for _, c := range []struct {
					at    time.Duration
					fail  error
					typed int
				}{{0, refused, 0}, {9 * time.Hour, nil, 1}, {24*time.Hour + time.Minute, nil, 0}, {33*time.Hour - time.Minute, nil, 0}, {33*time.Hour + time.Minute, nil, 1}} {
					send := &fakeSend{fail: c.fail}
					leadKeepRun(r.ws, seen, targets, mem, "", r.now.Add(c.at), 2, send.send)
					if got := send.all(); len(got) != c.typed {
						t.Fatalf("after %v: typed %v, want %d", c.at, got, c.typed)
					}
				}
			})
		}
	}
}

func TestALeadsOwnFileTellsTheNudgeWhetherItAskedAfterALongTurn(t *testing.T) {
	for id, c := range map[string]struct {
		fixture, words, asks, screen string
		at                           func(dir string) (named, file string)
	}{
		programs.IDAntigravity: {"antigravity_said.db", "The tests pass.", "Shall I commit?", agyIdle,
			func(dir string) (string, string) { return filepath.Join(dir, "c.db"), filepath.Join(dir, "c.db") }},
		programs.IDGrok: {"grok-session.sqlite", "Next I test the discount.", "Shall I test the refunds?", gkScreen(t, "idle-empty"),
			func(dir string) (string, string) {
				return filepath.Join(dir, "usage.json"), tokens.GrokSessionFile(filepath.Join(dir, "usage.json"))
			}},
	} {
		t.Run(id, func(t *testing.T) {
			r := leadRigOf(t, programs.ByID(id))
			setCapture(t, c.screen)
			m, send := r.m, &fakeSend{}
			clock := withClock(m)
			m.leadSendFn, m.leadKeep.live = send.send, true
			selectAgent(t, m, r.name)
			row, _ := m.agents.CursorRow()
			if m.agents.LeadOf(row.ProjectID) == "" {
				command(m, "lead")
			}
			old := clock.now().Add(-5 * 24 * time.Hour)
			if err := os.Chtimes(m.ws.BriefPath(row.ProjectID), old, old); err != nil {
				t.Fatal(err)
			}
			named, path := c.at(t.TempDir())
			for _, asks := range []bool{true, false} {
				said := testScreen(t, "tokens", "testdata", c.fixture)
				if asks {
					said = strings.ReplaceAll(said, c.words, c.asks)
				}
				if err := os.WriteFile(path, []byte(said), 0o600); err != nil {
					t.Fatal(err)
				}
				row := r.show(t, "idle")
				in := m.agents.Inner()
				in.Tokens[row.Key] = tokens.Figure{Tokens: 1000, LastActive: clock.now()}
				in.AnswerIn = map[string]string{row.Key: named}
				clock.jump(leadKeepEvery + time.Second)
				m.leadKeep.busy = false
				m.Update(m.leadKeepTick()())
				if got := send.all(); (len(got) == 0) != asks {
					t.Fatalf("asks %v: typed %v, facts %+v", asks, got, m.leadKeep.facts)
				}
				if asks && !m.leadKeep.facts[0].Asking {
					t.Errorf("the flag does not say it waits for your answer: %+v", m.leadKeep.facts[0])
				}
			}
		})
	}
}

func TestTheNudgeThatCantBeTypedYetKeepsTheDayAndTheFlagSaysWhy(t *testing.T) {
	grok := gkScreen(t, "turn-finished")
	for name, c := range map[string]struct{ id, screen, line string }{
		"Grok Build, minimal hints":   {programs.IDGrok, strings.Replace(grok, "Shift+Tab:mode  │  Ctrl+x:shortcuts", "Ctrl+x:shortcuts", 1), "Arbor can't type the nudge: it can't read Grok Build's screen as idle"},
		"Grok Build, no answer":       {programs.IDGrok, gkScreen(t, "idle-empty"), "not nudged yet: Arbor can't read its last answer"},
		"Antigravity, no answer":      {programs.IDAntigravity, agyIdle, "not nudged yet: Arbor can't read its last answer"},
		"Muse Code, no answer":        {programs.IDMuse, testScreen(t, "tmuxdesk", "testdata", "muse", "home-empty-120.txt"), "not nudged yet: Arbor can't read its last answer"},
		"Muse Code, begun at a shell": {programs.IDMuse, "❯ muse\n" + testScreen(t, "tmuxdesk", "testdata", "muse", "home-empty-120.txt"), "not nudged yet: Arbor can't read its last answer"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newNudgeRig(t, c.id)
			if line, typed := r.read(t, 0, c.screen); len(typed) != 0 || line != c.line {
				t.Errorf("typed %q, the flag says %q, want %q", typed, line, c.line)
			}
			if n, _ := r.ws.LeadNudges(); len(n) != 0 {
				t.Errorf("the day's nudge was used up: %+v", n)
			}
		})
	}
}

func TestALeadArborNeverTypesIntoIsPromisedNoNudge(t *testing.T) {
	l := newLeadEnv(t)
	l.setTimes(t, 3*24*time.Hour, time.Hour)
	row, _ := l.m.agents.CursorRow()
	l.m.agents.Inner().OwnSession = row.TmuxName
	l.tick(t)
	if it, ok := l.flag("brief:"); !ok || it.Line != "Arbor can't type the nudge: it runs in the tmux session Arbor is in" {
		t.Errorf("flag %+v %v", it, ok)
	}
	if got := l.send.all(); len(got) != 0 {
		t.Errorf("typed %v", got)
	}
	for want, r := range map[string]agentsview.RestartRow{
		"Arbor can't type the nudge: it is not in a tmux pane Arbor can type into": {Name: "boss"},
		"Arbor can't type the nudge: it runs in the tmux session Arbor is in":      {TmuxName: "boss", Pane: "%1"},
		"": {TmuxName: "boss", Pane: "%7"},
	} {
		if got := leadNeverTyped(r, "%1"); got != want {
			t.Errorf("%+v: %q, want %q", r, got, want)
		}
	}
}

func TestTheNudgeLooksAtTheLeadBeforeItTakesTheDay(t *testing.T) {
	d, _ := leadDesk(t, programs.ByID(programs.IDMuse), "100", "nothing to read")
	d.TmuxBin = filepath.Join(t.TempDir(), "gone")
	if line, asks := newAutopilotSender(d).nudgeHeld(context.Background(), leadTargetOf(programs.ByID(programs.IDMuse))); line == "" || asks {
		t.Errorf("tmux gives no answer: held %q, asks %v", line, asks)
	}
}
