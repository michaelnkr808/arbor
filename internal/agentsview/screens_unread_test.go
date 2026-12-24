package agentsview

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type unreadRig struct {
	desk  *tmuxdesk.Desk
	ws    *workspace.Workspace
	dir   string
	panes []tmuxdesk.CodexPane
}

func otherPrograms() []programs.Kind {
	var out []programs.Kind
	for _, k := range programs.All() {
		if !k.IsClaudeCode() {
			out = append(out, k)
		}
	}
	return out
}

func newUnreadRig(t *testing.T, k programs.Kind, n int) *unreadRig {
	t.Helper()
	bin, err := filepath.Abs("../tmuxdesk/testdata/fake-tmux.sh")
	if err != nil {
		t.Fatal(err)
	}
	r := &unreadRig{desk: tmuxdesk.New(), ws: workspace.Open(t.TempDir()), dir: t.TempDir()}
	r.desk.TmuxBin = bin
	t.Setenv("FAKE_TMUX_CAPDIR", r.dir)
	for i := 1; i <= n; i++ {
		r.panes = append(r.panes, tmuxdesk.CodexPane{Session: fmt.Sprintf("u%d", i), PaneID: fmt.Sprintf("%%%d", i), Path: "/work", Program: k.Program, Created: time.Unix(1700000000, 0)})
	}
	return r
}

func (r *unreadRig) show(t *testing.T, pane int, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(r.dir, fmt.Sprintf("_%d", pane)), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (r *unreadRig) poll(t *testing.T, limit time.Duration) []CodexPane {
	t.Helper()
	r.desk.ScreenTime = limit
	res := paneResult(context.Background(), r.desk, r.ws, r.panes, true)
	if !res.Ok || len(res.Panes) != len(r.panes) {
		t.Fatalf("%d agents of %d", len(res.Panes), len(r.panes))
	}
	return res.Panes
}

func idleAndWorkingScreens(t *testing.T, k programs.Kind) (idle, working string) {
	t.Helper()
	read := func(path string) string {
		b, err := os.ReadFile(filepath.FromSlash(path))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	switch k.ID {
	case programs.IDCodex:
		return "› Ask Codex to do anything\n  GPT-6-Luna low · /work\n", "• Working (4s • esc to interrupt)\n› Ask Codex to do anything\n  GPT-6-Luna low · /work\n"
	case programs.IDOpenCode:
		return read("testdata/opencode/idle-120.txt"), read("testdata/opencode/working-answering-120.txt")
	case programs.IDGrok:
		return grokRealScreen(t, "idle-empty"), grokRealScreen(t, "working-shell-command")
	case programs.IDAntigravity:
		return realAgyScreen(t, "01b-after-trust.txt"), agyGeneratingWithQuote
	case programs.IDMuse:
		return museScreen(t, "answered-idle-120"), museScreen(t, "working-120")
	}
	t.Fatalf("no screens of %s", k.Name)
	return "", ""
}

func TestAnAgentWhoseScreenWasNotReadKeepsItsStateAndIsNeverTakenForIdle(t *testing.T) {
	for _, k := range otherPrograms() {
		t.Run(k.Runtime, func(t *testing.T) {
			idle, working := idleAndWorkingScreens(t, k)
			r := newUnreadRig(t, k, 3)
			r.show(t, 1, working)
			r.show(t, 2, working)
			r.show(t, 3, idle)
			got := r.poll(t, time.Minute)
			if got[0].State != CodexWorking || got[1].State != CodexWorking || got[2].State != CodexIdle {
				t.Fatalf("the fixtures read %q %q %q", got[0].State, got[1].State, got[2].State)
			}
			if got[2].NotIdle == screenNotRead {
				t.Error("a screen just read is said not to be read")
			}
			got = r.poll(t, time.Nanosecond)
			if got[1].State != CodexWorking || got[2].State != CodexIdle || got[2].NotIdle != screenNotRead {
				t.Errorf("not read this poll: working one %q, idle one %q (%q)", got[1].State, got[2].State, got[2].NotIdle)
			}
		})
	}
}

func TestAnAgentWhoseScreenWasNeverReadIsStartingNotIdle(t *testing.T) {
	for _, k := range otherPrograms() {
		t.Run(k.Runtime, func(t *testing.T) {
			idle, _ := idleAndWorkingScreens(t, k)
			r := newUnreadRig(t, k, 2)
			r.show(t, 1, idle)
			r.show(t, 2, idle)
			got := r.poll(t, time.Nanosecond)
			if got[0].State != CodexIdle || got[1].State != CodexStarting || got[1].NotIdle != unreadNotIdle(k.Program) {
				t.Errorf("read %q, never read %q (%q)", got[0].State, got[1].State, got[1].NotIdle)
			}
		})
	}
}

func TestAnIdleSeenOnlyOnceIsNotCountedTwiceWhileItsScreenWaitsForItsTurn(t *testing.T) {
	for _, k := range otherPrograms() {
		t.Run(k.Runtime, func(t *testing.T) {
			idle, working := idleAndWorkingScreens(t, k)
			r := newUnreadRig(t, k, 1)
			r.show(t, 1, working)
			r.poll(t, time.Minute)
			r.show(t, 1, idle)
			r.poll(t, time.Minute)
			tmux := r.desk.TmuxBin
			r.desk.TmuxBin = filepath.Join(t.TempDir(), "no-tmux")
			got := r.poll(t, time.Minute)[0]
			if k.IsCodex() {
				if got.State != CodexIdle || got.NotIdle != screenNotRead {
					t.Errorf("Codex, whose one idle reading counts: %q (%q)", got.State, got.NotIdle)
				}
			} else if got.State == CodexIdle {
				t.Error("an idle read once and then not read is idle again")
			}
			r.desk.TmuxBin = tmux
			if got = r.poll(t, time.Minute)[0]; got.State != CodexIdle || strings.Contains(got.NotIdle, "not read") {
				t.Errorf("read again: %q (%q)", got.State, got.NotIdle)
			}
		})
	}
}
