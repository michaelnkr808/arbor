package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func openCodeStyled(t *testing.T, name string) string {
	t.Helper()
	at := filepath.Join("..", "tmuxdesk", "testdata", "opencode", name)
	screen, err := os.ReadFile(at + ".ansi")
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.ReadFile(at + ".info")
	if err != nil {
		t.Fatal(err)
	}
	v := map[string]string{}
	for _, f := range strings.Fields(string(info)) {
		k, val, _ := strings.Cut(f, "=")
		v[k] = val
	}
	return string(screen) + strings.Join([]string{"arbor-cursor", v["cursor_flag"], v["cursor_x"], v["cursor_y"], v["width"], v["height"]}, " ") + "\n"
}

func TestMailNamesItsSenderFirstAndGoesInOverAQuestionOnEveryProgram(t *testing.T) {
	idle := map[string][]string{
		programs.IDClaudeCode:  {idleClaudeScreen},
		programs.IDCodex:       {"  gpt\n\n› Ask Codex to do anything\n\n  ? for shortcuts\n"},
		programs.IDOpenCode:    {openCodeScreen(t, "idle-120"), openCodeStyled(t, "session-idle-120")},
		programs.IDGrok:        {grokRealScreen(t, "idle-empty")},
		programs.IDAntigravity: {agyIdleBox(t)},
		programs.IDMuse:        {museScreen(t, "home-empty-120")},
	}
	for _, k := range programs.All() {
		if !workspace.MailProgram(k.Program) {
			t.Errorf("%s takes no mail", k.Name)
			continue
		}
		t.Run(k.ID, func(t *testing.T) {
			r, now := heldRig(t)
			a, p := &r.s.agents, r.h.project
			pid := 4242
			if k.IsClaudeCode() {
				a.Sessions[0].State = claudecode.StateIdle
				p.ID = r.cursor(t).ProjectID
				t.Setenv("FAKE_TMUX_OWN", "4242")
			} else {
				pid = 100
				codexRun(t, r, 777)
				t.Setenv("FAKE_TMUX_PANEINFO", "ag\t"+k.Program+"\t100\t"+k.Program)
				a.Sessions, a.TmuxNames, a.TmuxPanes = nil, map[string]string{}, map[string]string{}
				pane := CodexPane{Name: "ag", Runtime: k.Runtime, State: CodexIdle, PaneID: "%7", Path: p.Path, ProjectID: p.ID, ProjectName: p.Name, Found: true}
				switch {
				case k.IsCodex():
					a.CodexPanes = []CodexPane{pane}
				case k.IsOpenCode():
					a.OpenCodePanes = []CodexPane{pane}
				default:
					a.BasicPanes = []CodexPane{pane}
				}
			}
			row := func() Row {
				for _, x := range r.s.agentRowsWith(false) {
					if x.TmuxName == "ag" {
						return x
					}
				}
				t.Fatal("no row")
				return Row{}
			}
			a.Tokens = map[string]tokens.Figure{row().Key: {Tokens: 1000, Asked: true}}
			if got := row(); got.State != "asked?" {
				t.Fatalf("the row says %q", got.State)
			}
			loaded := filepath.Join(t.TempDir(), "loaded")
			t.Setenv("FAKE_TMUX_STDIN", loaded)
			mail := workspace.MailMessage{ID: workspace.NewHeldID(), Project: p.ID, To: "ag", From: "lead", Text: "Yes.\nTake the second one.", At: now.UTC(), Pane: "%7", PanePID: pid}
			if err := r.h.ws.PostMail(mail); err != nil {
				t.Fatal(err)
			}
			r.setScreens(t, "_7", idle[k.ID]...)
			r.tick(t)
			if left := r.mailFile(t); len(left) != 0 {
				t.Fatalf("still in the mailbox: %+v, notice %q", left, r.h.notice)
			}
			text, _ := os.ReadFile(loaded)
			for _, call := range r.calls() {
				if strings.HasPrefix(call, "set-buffer") {
					_, after, _ := strings.Cut(call, " -- ")
					text = []byte(after)
				}
			}
			first, _, _ := strings.Cut(string(text), "\n")
			if !strings.HasPrefix(first, "Message from lead, another agent in this project") {
				t.Errorf("typed %q, calls %q, notice %q", text, r.calls(), r.h.notice)
			}
		})
	}
}
