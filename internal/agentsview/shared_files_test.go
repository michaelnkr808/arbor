package agentsview

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/mcpview"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func wantOneSetAside(t *testing.T, path, damaged string) {
	t.Helper()
	kept, err := filepath.Glob(path + ".damaged-*")
	if err != nil || len(kept) != 1 {
		t.Fatalf("set aside %v, %v; want one", kept, err)
	}
	if data, _ := os.ReadFile(kept[0]); string(data) != damaged {
		t.Errorf("the one set aside holds %q", data)
	}
}

func TestADamagedSignInFileIsSaidOnceAndStartedFresh(t *testing.T) {
	r := newStatusRig(t)
	r.codexAndOpenCode(t)
	path := filepath.Join(r.ws.Home(), "mcp-signin.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	said := 0
	for range 6 {
		r.h.notice = ""
		r.s.tellMCPOld()
		r.s.mcpOld.signIn.saves.Wait()
		if strings.Contains(r.h.notice, "mcp-signin.json was damaged") {
			said++
		}
	}
	if said != 1 {
		t.Errorf("said %d times, want once", said)
	}
	s := mcpview.LoadSignIn(r.ws.Home())
	if !s.WasTold(workspace.MCPCodex, "gh") || !s.WasTold(workspace.MCPOpenCode, "gh") {
		t.Errorf("saved %+v", s)
	}
	wantOneSetAside(t, path, "{")
}

func TestASignInNoticeThatCanNotBeSavedIsSaid(t *testing.T) {
	r := newStatusRig(t)
	r.codexAndOpenCode(t)
	if err := os.Mkdir(filepath.Join(r.ws.Home(), "mcp-signin.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	r.s.tellMCPOld()
	r.s.endSignInOffer(true)
	r.s.mcpOld.signIn.saves.Wait()
	r.h.notice = ""
	r.s.tellMCPOld()
	if !strings.Contains(r.h.notice, "could not be saved") || !strings.Contains(r.h.notice, "mcp-signin.json can't be read") {
		t.Errorf("notice %q", r.h.notice)
	}
}

func answered(t *testing.T, r *startRig, cmd tea.Cmd) string {
	t.Helper()
	if cmd == nil {
		t.Fatalf("no start: %q", r.h.notice)
	}
	_, _ = r.s.Update(cmd())
	return r.h.notice
}

func startPicked(t *testing.T, r *startRig, name string, worktree bool) string {
	t.Helper()
	r.s.agents.Picker.Cursor = 0
	press(r.s, "enter")
	if !worktree {
		return answered(t, r, r.s.AcceptAgentNameInFolder(name))
	}
	c := r.s.agents.Prompt.agent
	r.s.agents.Prompt.agent = nil
	if c == nil {
		t.Fatalf("no name question: %q", r.h.notice)
	}
	return answered(t, r, r.s.startAgentInWorktree(&wherePlan{Choice: *c, Name: name, Base: "main"}))
}

func eachPickedStart(t *testing.T, run func(t *testing.T, worktree bool)) {
	for name, worktree := range map[string]bool{"plain": false, "worktree": true} {
		t.Run(name, func(t *testing.T) { run(t, worktree) })
	}
}

func TestADamagedPickerMemoryIsSaidOnceAndThePickIsKept(t *testing.T) {
	eachPickedStart(t, func(t *testing.T, worktree bool) {
		r := pinPickerRig(t)
		path := filepath.Join(r.h.ws.Home(), "picker.json")
		damaged := `{"program":"claudecode","models":{"claudecode":5}}`
		if err := os.WriteFile(path, []byte(damaged), 0o600); err != nil {
			t.Fatal(err)
		}
		pickModel(t, r.s, "opus")
		if said := startPicked(t, r, "c1", worktree); !strings.HasPrefix(said, "Started c1; stuck? Enter shows it. picker.json was damaged") {
			t.Errorf("first start: %q", said)
		}
		r.s.agents.Picker = nil
		r.s.openPickerFor(startTarget{})
		if said := startPicked(t, r, "c2", worktree); said != "Started c2; stuck? Enter shows it" {
			t.Errorf("second start: %q", said)
		}
		if got := r.h.ws.PickerMemory(); got.Program != "claudecode" || got.Models["claudecode"] != "opus" {
			t.Errorf("remembered %+v", got)
		}
		wantOneSetAside(t, path, damaged)
	})
}

func TestAPickThatCanNotBeSavedIsSaidWhenTheStartAnswers(t *testing.T) {
	eachPickedStart(t, func(t *testing.T, worktree bool) {
		for _, fails := range []bool{false, true} {
			r := pinPickerRig(t)
			if err := os.Mkdir(filepath.Join(r.h.ws.Home(), "picker.json"), 0o700); err != nil {
				t.Fatal(err)
			}
			want := "Started c1"
			if fails {
				want = "tmux said no"
				r.s.SetBranchOps(r.g, func(context.Context, tmuxdesk.StartOptions) (tmuxdesk.Started, error) {
					return tmuxdesk.Started{}, errors.New("tmux said no")
				})
			}
			if said := startPicked(t, r, "c1", worktree); !strings.Contains(said, want) || !strings.Contains(said, "The picker could not save this pick: picker.json can't be read") {
				t.Errorf("fails %v: notice %q", fails, said)
			}
		}
	})
}

func TestTheLineAboutADamagedPickerMemoryOutlastsTheFirstMessage(t *testing.T) {
	eachPickedStart(t, func(t *testing.T, worktree bool) {
		r := newSlowRig(t)
		if err := os.WriteFile(filepath.Join(r.h.ws.Home(), "picker.json"), []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
		c := AgentChoice{Target: startTarget{Id: r.alpha.ID, Name: r.alpha.Name, Dir: r.alpha.Path}, startProgram: tmuxdesk.ProgramCodex}
		start := r.s.startAgent
		if worktree {
			start = func(c AgentChoice, name string) tea.Cmd {
				return r.s.startAgentInWorktree(&wherePlan{Choice: c, Name: name, Base: "main"})
			}
		}
		cmd := start(c, "cy")
		if cmd == nil {
			t.Fatalf("no start: %q", r.h.notice)
		}
		msg, ok := cmd().(AgentStartedMsg)
		if !ok || msg.Err != nil || msg.FirstMessage == "" {
			t.Fatalf("message %+v", msg)
		}
		r.s.agents.Polling = true
		send := r.s.HandleAgentStarted(msg)
		sent, ok := send().(PromptSentMsg)
		if !ok {
			t.Fatal("no first message was typed")
		}
		before := r.h.notice
		r.s.HandlePromptSent(sent)
		if r.h.notice == before || strings.Count(r.h.notice, "picker.json was damaged") != 1 {
			t.Errorf("notice %q", r.h.notice)
		}
	})
}
