package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

type leadScreens struct {
	text                          string
	empty, typed                  string
	working, asking, draft, other string
}

func testScreen(t *testing.T, parts ...string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(append([]string{".."}, parts...)...))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func openCodeShot(t *testing.T, name string) string {
	t.Helper()
	v := map[string]string{}
	for _, f := range strings.Fields(testScreen(t, "tmuxdesk", "testdata", "opencode", name+".info")) {
		k, val, _ := strings.Cut(f, "=")
		v[k] = val
	}
	mark := strings.Join([]string{"arbor-cursor", v["cursor_flag"], v["cursor_x"], v["cursor_y"], v["width"], v["height"]}, " ")
	return testScreen(t, "tmuxdesk", "testdata", "opencode", name+".ansi") + mark + "\n"
}

func leadScreensOf(t *testing.T, id string) leadScreens {
	t.Helper()
	const text = "update your brief please"
	muse := func(name string) string { return testScreen(t, "tmuxdesk", "testdata", "muse", name) }
	switch id {
	case programs.IDClaudeCode:
		return leadScreens{text: text, empty: claudeEmpty, typed: claudeTyped(text), working: claudeEmpty + "✻ Working (3s · esc to interrupt)\n",
			asking: testScreen(t, "tmuxdesk", "testdata", "claude-2.1.323-permission.txt"), draft: claudeTyped("let me think")}
	case programs.IDCodex:
		return leadScreens{text: text, empty: codexBox("", false), typed: codexBox(text, true), working: workingScreen, asking: approvalScreen, draft: codexBox("let me think", true)}
	case programs.IDOpenCode:
		return leadScreens{text: strings.TrimSpace(testScreen(t, "tmuxdesk", "testdata", "opencode", "pasted-short-120.paste")),
			empty: openCodeShot(t, "home-empty-120"), typed: openCodeShot(t, "pasted-short-120"), working: ocCloseScreen(ocWorkRow, "     Reading a note"),
			asking: openCodeShot(t, "status-dialog-120"), draft: openCodeShot(t, "home-draft-120")}
	case programs.IDGrok:
		empty := gkScreen(t, "turn-finished")
		return leadScreens{text: text, empty: empty, typed: strings.Replace(gkScreen(t, "idle-draft"), "fix the failing test    ", text, 1),
			working: gkScreen(t, "turn-thinking"), asking: gkScreen(t, "trust-question"), draft: gkScreen(t, "idle-draft")}
	case programs.IDAntigravity:
		hint := "Accept-edits mode: file edits auto-approved (shift+tab to cycle)"
		return leadScreens{text: text, empty: agyAnswered("Done."), typed: strings.Replace(agyAnswered("Done."), hint, text, 1), working: agyWorking,
			asking: testScreen(t, "agentsview", "testdata", "antigravity", "04-perm-later.txt"), draft: strings.Replace(agyIdle, hint, "let me think", 1)}
	case programs.IDMuse:
		return leadScreens{text: strings.TrimSpace(muse("pasted-short-120.paste")), empty: muse("answered-idle-120.txt"), typed: muse("pasted-short-120.txt"),
			working: muse("working-120.txt"), asking: muse("trust-120.txt"), draft: muse("home-draft-120.txt")}
	}
	t.Fatalf("no screens of %s", id)
	return leadScreens{}
}

func leadDesk(t *testing.T, k programs.Kind, pid string, screens ...string) (*tmuxdesk.Desk, string) {
	t.Helper()
	d, log := autopilotDesk(t, screens...)
	t.Setenv("FAKE_TMUX_PANEINFO", "lead\t"+k.Process()+"\t100\t/usr/bin/env "+k.Program)
	t.Setenv("FAKE_TMUX_OWN", pid)
	d.ReadJob = func(context.Context, int) (tmuxdesk.Job, error) { return tmuxdesk.Job{PGID: 100, TPGID: 100}, nil }
	return d, log
}

func leadTyped(t *testing.T, log string) []string {
	t.Helper()
	data, _ := os.ReadFile(log)
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		line = strings.ReplaceAll(line, "\x1f", " ")
		if strings.Contains(line, "paste-buffer") || strings.Contains(line, "send-keys") && !strings.HasPrefix(line, "if-shell") {
			out = append(out, line)
		}
	}
	return out
}

func leadTargetOf(k programs.Kind) autopilot.Target {
	t := autopilot.Target{Name: "the lead", Session: "lead", Pane: "%7", Runtime: k.Runtime}
	if k.Tracking == programs.TrackByProcess {
		t.ClaudePID = 4242
	} else {
		t.PanePID = 100
	}
	return t
}

func TestTheLeadSenderTypesIntoEveryProgramOnlyAtItsOwnEmptyBox(t *testing.T) {
	for _, k := range programs.All() {
		t.Run(k.ID, func(t *testing.T) {
			sc := leadScreensOf(t, k.ID)
			looks := []string{sc.empty, sc.empty, sc.typed}
			if agentsview.ReadsAnswerOnScreen(k.ID) {
				looks = append([]string{sc.empty}, looks...)
			}
			d, log := leadDesk(t, k, "100", looks...)
			if err := newAutopilotSender(d).Send(context.Background(), leadTargetOf(k), sc.text); err != nil {
				t.Fatalf("idle at an empty box: %v (typed %q)", err, leadTyped(t, log))
			}
			got := leadTyped(t, log)
			if len(got) != 2 || !strings.Contains(got[0], "paste-buffer -p") || got[1] != "send-keys -t %7 Enter" {
				t.Errorf("typed %q, want one bracketed paste and then Enter", got)
			}
			for name, screen := range map[string]string{"working": sc.working, "asking": sc.asking, "a draft in the box": sc.draft} {
				d, log := leadDesk(t, k, "100", screen)
				if err := newAutopilotSender(d).Send(context.Background(), leadTargetOf(k), sc.text); err == nil {
					t.Errorf("%s: no error", name)
				}
				if got := leadTyped(t, log); len(got) != 0 {
					t.Errorf("%s: typed %q", name, got)
				}
			}
			d, log = leadDesk(t, k, "100", sc.empty, sc.empty, sc.empty)
			if err := newAutopilotSender(d).Send(context.Background(), leadTargetOf(k), sc.text); err == nil {
				t.Error("no error when the paste did not show")
			}
			for _, c := range leadTyped(t, log) {
				if strings.HasPrefix(c, "send-keys") {
					t.Errorf("a key was sent: %q", c)
				}
			}
			if k.Tracking == programs.TrackByProcess {
				return
			}
			d, log = leadDesk(t, k, "555", looks...)
			if err := newAutopilotSender(d).Send(context.Background(), leadTargetOf(k), sc.text); err == nil {
				t.Error("another process in the pane: no error")
			}
			if got := leadTyped(t, log); len(got) != 0 {
				t.Errorf("another process in the pane: typed %q", got)
			}
		})
	}
}

func TestANudgeNeverAnswersACardDrawnOverAnEmptyBox(t *testing.T) {
	grok := gkScreen(t, "turn-finished")
	at := strings.LastIndex(grok, "  ╭")
	muse := testScreen(t, "tmuxdesk", "testdata", "muse", "answered-idle-120.txt")
	box := strings.Index(muse, "── Voice input")
	if at < 0 || box < 0 {
		t.Fatal("a capture has no input box")
	}
	for name, c := range map[string]struct{ id, screen string }{
		"Grok Build, a permission":  {programs.IDGrok, strings.Replace(grok[:at]+"  Run rm -rf build?\n  1 Yes, allow once\n"+grok[at:], "Shift+Tab:mode  │  Ctrl+x:shortcuts", "Ctrl+x:shortcuts", 1)},
		"Grok Build, a plan":        {programs.IDGrok, grok[:at] + "  Waiting for plan approval\n" + grok[at:]},
		"Muse Code, a question":     {programs.IDMuse, muse[:box] + "  Which branch do you want?\n  send a message to skip\n\n" + muse[box:]},
		"Antigravity, a permission": {programs.IDAntigravity, testScreen(t, "agentsview", "testdata", "antigravity", "04-perm-later.txt")},
	} {
		d, log := leadDesk(t, programs.ByID(c.id), "100", c.screen)
		if err := newAutopilotSender(d).Send(context.Background(), leadTargetOf(programs.ByID(c.id)), "update your brief please"); err == nil {
			t.Errorf("%s: no error", name)
		}
		if got := leadTyped(t, log); len(got) != 0 {
			t.Errorf("%s: typed %q", name, got)
		}
	}
}

func TestANudgeNeverAnswersAQuestionAskedInPlainWords(t *testing.T) {
	grok := func(answer string) string {
		return strings.Replace(gkScreen(t, "turn-finished"), "     OK. ", "     "+answer+" ", 1)
	}
	muse := func(answer string) string {
		return strings.Replace(testScreen(t, "tmuxdesk", "testdata", "muse", "answered-idle-120.txt"), "echo: please work on this", answer, 1)
	}
	for id, screens := range map[string]struct {
		answered   func(string) string
		unanswered string
	}{
		programs.IDGrok:        {grok, gkScreen(t, "idle-empty")},
		programs.IDAntigravity: {func(answer string) string { return agyAnswered("I read the plan.", answer) }, agyIdle},
		programs.IDMuse:        {muse, testScreen(t, "tmuxdesk", "testdata", "muse", "home-empty-120.txt")},
	} {
		k := programs.ByID(id)
		for name, screen := range map[string]string{
			"a question":             screens.answered("Shall I merge it?"),
			"a question in emphasis": screens.answered("**Shall I merge it?**"),
			"no answer to read":      screens.unanswered,
		} {
			d, log := leadDesk(t, k, "100", screen)
			if err := newAutopilotSender(d).Send(context.Background(), leadTargetOf(k), "update your brief please"); err == nil {
				t.Errorf("%s, %s: no error", k.Name, name)
			}
			if got := leadTyped(t, log); len(got) != 0 {
				t.Errorf("%s, %s: typed %q", k.Name, name, got)
			}
		}
	}
}

func TestALeadThatAskedOnItsScreenWaitsForItsAnswerBeforeTheNudge(t *testing.T) {
	for _, id := range []string{programs.IDGrok, programs.IDAntigravity, programs.IDMuse} {
		t.Run(id, func(t *testing.T) {
			r := leadRigOf(t, programs.ByID(id))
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
			for _, asked := range []bool{true, false} {
				r.show(t, "idle")
				r.pane(r.name).Asked = asked
				selectAgent(t, m, r.name)
				row, _ := m.agents.CursorRow()
				if row.Asked != asked || (row.State == "asked?") != asked {
					t.Fatalf("asked %v: the row says %q", asked, row.State)
				}
				m.agents.Inner().Tokens[row.Key] = tokens.Figure{Tokens: 1000, LastActive: clock.now()}
				clock.jump(leadKeepEvery + time.Second)
				m.leadKeep.busy = false
				cmd := m.leadKeepTick()
				if cmd == nil {
					t.Fatal("no read of the leads")
				}
				m.Update(cmd())
				if got := send.all(); (len(got) == 0) != asked {
					t.Fatalf("asked %v: typed %v", asked, got)
				}
			}
		})
	}
}

func TestTheLeadSenderNeverTakesAnotherProgramForClaudeCode(t *testing.T) {
	const text = "update your brief please"
	for _, k := range append(programs.All(), programs.Kind{Runtime: "zzz", Name: "a program Arbor does not know"}) {
		if k.IsClaudeCode() {
			continue
		}
		target := autopilotTestTarget
		target.Runtime = k.Runtime
		d, log := autopilotDesk(t, claudeEmpty, claudeEmpty, claudeTyped(text))
		if err := newAutopilotSender(d).Send(context.Background(), target, text); err == nil {
			t.Errorf("%s: the message went in as into Claude Code", k.Name)
		}
		if got := leadTyped(t, log); len(got) != 0 {
			t.Errorf("%s: typed %q", k.Name, got)
		}
		d, log = autopilotDesk(t, claudeEmpty, claudeEmpty, claudeTyped(CloseText))
		if err := newAutopilotSender(d).SendCommand(context.Background(), target, CloseText); err == nil {
			t.Errorf("%s: /close went in as into Claude Code", k.Name)
		}
		if got := leadTyped(t, log); len(got) != 0 {
			t.Errorf("%s: typed %q", k.Name, got)
		}
	}
	if box, _ := boxOf("zzz"); box != nil {
		t.Error("the box of a program Arbor does not know is read as Claude Code's")
	}
}

func TestAnyProgramLeadsAndGetsTheStaleBriefNudgeOnce(t *testing.T) {
	for _, k := range programs.All() {
		t.Run(k.ID, func(t *testing.T) {
			r := leadRigOf(t, k)
			m, send := r.m, &fakeSend{}
			clock := withClock(m)
			m.leadSendFn, m.leadKeep.live = send.send, true
			selectAgent(t, m, r.name)
			row, _ := m.agents.CursorRow()
			if m.agents.LeadOf(row.ProjectID) != r.name {
				command(m, "lead")
			}
			if got := m.agents.LeadOf(row.ProjectID); got != r.name {
				t.Fatalf("lead %q, notice %q", got, m.notice)
			}
			old := clock.now().Add(-5 * 24 * time.Hour)
			if err := os.Chtimes(m.ws.BriefPath(row.ProjectID), old, old); err != nil {
				t.Fatal(err)
			}
			tick := func(state string) int {
				t.Helper()
				row := r.show(t, state)
				in := m.agents.Inner()
				in.Tokens[row.Key] = tokens.Figure{}
				m.inboxStampActivity()
				clock.jump(leadKeepEvery + time.Second)
				m.leadKeep.busy = false
				cmd := m.leadKeepTick()
				if cmd == nil {
					t.Fatal("no read of the leads")
				}
				m.Update(cmd())
				return len(send.all())
			}
			for _, state := range []string{"working", "needs you"} {
				if n := tick(state); n != 0 {
					t.Fatalf("%s: typed %v", state, send.all())
				}
			}
			r.poll()
			r.poll()
			if n := tick("idle"); n != 1 {
				t.Fatalf("idle: typed %v, facts %+v", send.all(), m.leadKeep.facts)
			}
			if got := send.all()[0].text; !strings.HasPrefix(got, "Arbor: your brief (") {
				t.Errorf("typed %q", got)
			}
			if n := tick("idle"); n != 1 {
				t.Errorf("nudged %d times in a day", n)
			}
		})
	}
}

func leadRigOf(t *testing.T, k programs.Kind) stateRig {
	t.Helper()
	if !k.IsClaudeCode() {
		r := stateRigOf(t, k.ID)
		if agentsview.ReadsAnswerOnScreen(k.ID) {
			setCapture(t, leadScreensOf(t, k.ID).empty)
		}
		return r
	}
	c := newCloseEnv(t)
	return stateRig{m: c.m, name: "boss", poll: func() { c.poll(t) }, list: func(state string) {
		c.list(map[string]string{"boss": strings.ReplaceAll(state, " ", "-")})
	}}
}

func TestAutopilotOnALeadItCantTakeSaysWhatIsNotBuilt(t *testing.T) {
	for _, k := range programs.All() {
		t.Run(k.ID, func(t *testing.T) {
			r := stateRigOf(t, k.ID)
			selectAgent(t, r.m, r.name)
			row, _ := r.m.agents.CursorRow()
			if err := r.m.ws.SetProjectLead(row.ProjectID, r.name); err != nil {
				t.Fatal(err)
			}
			r.poll()
			for _, at := range []string{row.Key, "head:" + row.ProjectID} {
				r.m.agents.PointAgentsAt(at)
				command(r.m, "autopilot 8am")
				started := r.m.autopilot.pending != nil
				if started != k.Allows(programs.Drive) {
					t.Fatalf("%s: started %v, notice %q", at, started, r.m.notice)
				}
				if started {
					press(r.m, "esc")
				} else if !strings.HasSuffix(r.m.notice, ": "+k.Rule(programs.Drive).Reason) {
					t.Errorf("%s: %q", at, r.m.notice)
				}
			}
		})
	}
}

func TestALeadInTheSharedProjectFolderIsToldItCantBeClosedThereYet(t *testing.T) {
	const words = " agent in the shared project folder yet. "
	for _, p := range []startedProgram{antigravityStarted, museStarted, {"grok", "Grok Build", "grok"}, {"opencode", "OpenCode", "opencode"}} {
		shared := p.runtime == "agy"
		for _, before := range []string{"", "boss"} {
			e := startedProgramEnv(t, p)
			if before != "" {
				if err := e.m.ws.SetProjectLead(e.a.ID, before); err != nil {
					t.Fatal(err)
				}
				e.poll(t)
				e.m.agents.PointAgentsAt(p.runtime + ":pg")
			}
			command(e.m, "lead")
			if before != "" {
				press(e.m, "y")
			}
			if got := leadOf(e); got != "pg" {
				t.Fatalf("%s: lead %q, notice %q", p.name, got, e.m.notice)
			}
			if strings.Count(e.m.notice, words) != map[bool]int{true: 1}[shared] || shared && !strings.Contains(e.m.notice, "Arbor can't close or restart a") {
				t.Errorf("%s (lead before: %q): %q", p.name, before, e.m.notice)
			}
		}
	}
	for _, k := range programs.All() {
		r := stateRigOf(t, k.ID)
		selectAgent(t, r.m, r.name)
		if row, _ := r.m.agents.CursorRow(); r.m.agents.LeadOf(row.ProjectID) != "" {
			continue
		}
		command(r.m, "lead")
		if !strings.Contains(r.m.notice, " is now the lead of ") || strings.Contains(r.m.notice, words) {
			t.Errorf("%s in a worktree of its own: %q", k.Name, r.m.notice)
		}
	}
}
