package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func handStartedAs(t *testing.T, argv ...string) *deskEnv {
	t.Helper()
	e := ownScene(t)
	e.m.agents.SetLaunchReader(func(pid int) ([]string, error) {
		if pid != 7300 {
			return nil, os.ErrNotExist
		}
		return append([]string{"/usr/local/bin/claude"}, argv...), nil
	})
	outsideInB(t, e)
	return e
}

func (e *deskEnv) stopsIt(t *testing.T) tea.Cmd {
	t.Helper()
	cursorOnAgent(t, e, "out-agent", e.b)
	press(e.m, "w")
	if !e.m.tv.StopPending() {
		t.Fatalf("w did not ask about the hand-started agent; notice %q", e.m.notice)
	}
	e.m.View()
	return pressCmd(e.m, "y")
}

func (e *deskEnv) isGone(t *testing.T) {
	t.Helper()
	s := interactive("bbbb0001", "beta-tmux", e.b.Path, 500, "idle", "idle")
	s.SessionID = "sess-beta"
	e.listing(working("a0000001", "alpha", e.a.Path), s)
}

func (e *deskEnv) handRow(t *testing.T) string {
	t.Helper()
	for _, r := range e.m.agents.AgentRows() {
		if n := outsideNode(t, e); n != nil && r.NodeID == n.ID && r.ProjectID == e.b.ID {
			return r.Name
		}
	}
	t.Fatalf("no row for it; notice %q", e.m.notice)
	return ""
}

func (e *deskEnv) wBringsItBack(t *testing.T, transcript string) tmuxdesk.StartOptions {
	t.Helper()
	asked := restoreWorld(t, e.m, map[string]string{"sess-out": e.b.Path})
	if transcript != "" {
		path := filepath.Join(e.m.userHome, ".claude", "projects", crew.Slug(realPathOf(t, e.b.Path)), "sess-out.jsonl")
		if err := os.WriteFile(path, []byte(transcript), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cursorOnAgent(t, e, e.handRow(t), e.b)
	runFlow(e.m, pressCmd(e.m, "w"))
	if len(*asked) != 1 || (*asked)[0].Resume != "sess-out" {
		t.Fatalf("w started %+v, notice %q", *asked, e.m.notice)
	}
	return (*asked)[0]
}

func realPathOf(t *testing.T, path string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return real
}

func TestWBringsAHandStartedAgentBackWithItsOwnSettings(t *testing.T) {
	role := filepath.Join(t.TempDir(), "role.md")
	if err := os.WriteFile(role, []byte("You are Kit."), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, stop := range map[string]func(t *testing.T, e *deskEnv){
		"paused with w": func(t *testing.T, e *deskEnv) {
			runFlow(e.m, e.stopsIt(t))
			e.isGone(t)
			e.poll(t)
		},
		"Arbor cut off in its stop": func(t *testing.T, e *deskEnv) {
			was := agentops.ProcessGone
			agentops.ProcessGone = func(pid int) bool { return pid == 7300 }
			t.Cleanup(func() { agentops.ProcessGone = was })
			runCmdBounded(e.stopsIt(t))
			notes, err := e.ws.StopNotes()
			if err != nil || len(notes) != 1 {
				t.Fatalf("%d stop notes, %v", len(notes), err)
			}
			gone := exec.Command("true")
			if err := gone.Run(); err != nil {
				t.Fatal(err)
			}
			for _, n := range notes {
				n.Writer, n.WriterStart = gone.Process.Pid, "then"
				if err := e.ws.PutStopNote(n); err != nil {
					t.Fatal(err)
				}
			}
			e.isGone(t)
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := handStartedAs(t, "--model", "opus", "--effort", "high", "--permission-mode", "acceptEdits", "--append-system-prompt-file", role,
				"--name", "kit", "--add-dir", "/data", "/more", "--chrome", "fix the tests")
			stop(t, e)
			reopen(t, e)
			o := e.wBringsItBack(t, "")
			if o.Model != "opus" || o.Permission != "acceptEdits" || o.SkipPermissions || !slices.Equal(o.ExtraFlags, []string{"--add-dir", "/data", "--add-dir", "/more", "--chrome"}) {
				t.Errorf("started with %+v", o)
			}
			if got := strings.Join(o.Args, " "); !strings.Contains(got, "--effort high") || !strings.Contains(got, "--name kit") {
				t.Errorf("arguments %q", got)
			}
			text, err := os.ReadFile(o.PromptFile)
			if err != nil || !strings.Contains(string(text), "You are Kit.") {
				t.Errorf("its prompt %q is %q, %v", o.PromptFile, text, err)
			}
		})
	}
}

func TestAHandStartedAgentSkipsPermissionsAgainOnlyWhenItRanThatWay(t *testing.T) {
	for name, c := range map[string]struct {
		argv       []string
		transcript string
		skip       bool
		mode       string
	}{
		"it ran with it":           {[]string{"--dangerously-skip-permissions"}, "{\"type\":\"user\",\"permissionMode\":\"bypassPermissions\"}\n", true, ""},
		"it was turned off inside": {[]string{"--dangerously-skip-permissions"}, "{\"type\":\"user\",\"permissionMode\":\"plan\"}\n", false, "plan"},
		"it never had it":          {[]string{"--permission-mode", "plan"}, "", false, "plan"},
	} {
		t.Run(name, func(t *testing.T) {
			e := handStartedAs(t, c.argv...)
			runFlow(e.m, e.stopsIt(t))
			e.isGone(t)
			e.poll(t)
			reopen(t, e)
			if o := e.wBringsItBack(t, c.transcript); o.SkipPermissions != c.skip || o.Permission != c.mode {
				t.Errorf("skip %v, mode %q", o.SkipPermissions, o.Permission)
			}
		})
	}
}

func TestTheRowSaysWhatAHandStartedAgentComesBackWithout(t *testing.T) {
	e := handStartedAs(t, "--model", "opus", "--settings", "/home/o/mine.json", "--chrome")
	runFlow(e.m, e.stopsIt(t))
	if !strings.Contains(e.m.notice, "w resumes it, without its --settings, which Arbor can't bring back") {
		t.Errorf("after the stop: %q", e.m.notice)
	}
	e.isGone(t)
	e.poll(t)
	reopen(t, e)
	oneOnAt(e.m, 160, 40)
	if screen := e.m.View(); !strings.Contains(screen, "without --settings") {
		t.Errorf("its row does not say so:\n%s", screen)
	}
	cursorOnAgent(t, e, e.handRow(t), e.b)
	press(e.m, "enter")
	if !strings.Contains(e.m.notice, "It comes back without its --settings, which Arbor can't bring back") {
		t.Errorf("Enter says %q", e.m.notice)
	}
	if o := e.wBringsItBack(t, ""); o.Model != "opus" || !slices.Equal(o.ExtraFlags, []string{"--chrome"}) {
		t.Errorf("started with %+v", o)
	}
}
