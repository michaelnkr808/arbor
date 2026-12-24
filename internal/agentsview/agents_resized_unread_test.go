package agentsview

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type resizeRig struct {
	*unreadRig
	s    *State
	list string
	rows []string
}

func newResizeRig(t *testing.T, n int, program func(i int) (runs, name string), path func(s *State) string) *resizeRig {
	t.Helper()
	s, _, _, _ := newState(t)
	r := &resizeRig{unreadRig: newUnreadRig(t, otherPrograms()[0], 0), s: s, list: filepath.Join(t.TempDir(), "panes")}
	r.desk.ScreenTime = time.Minute
	t.Setenv("FAKE_TMUX_PANES", r.list)
	for i := range n {
		runs, name := program(i)
		r.rows = append(r.rows, strings.Join([]string{name, fmt.Sprintf("%%%d", i+1), runs, path(s), "1700000000", "/usr/bin/env /opt/bin/" + runs}, "\t"))
	}
	return r
}

func (r *resizeRig) pollAt(t *testing.T, size string) []CodexPane {
	t.Helper()
	lines := strings.Join(r.rows, "\n") + "\n"
	for i := range r.rows {
		lines += fmt.Sprintf("%%%d %s\n", i+1, size)
	}
	if err := os.WriteFile(r.list, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	codex, openCode, basic := askAllPanes(context.Background(), r.desk, r.s.host.Workspace())
	if !codex.Ok || !openCode.Ok || !basic.Ok {
		t.Fatal("tmux gave no answer")
	}
	pollPanes(t, r.s, codex.Panes, openCode.Panes, basic.Panes)
	a := &r.s.agents
	return append(append(append([]CodexPane{}, a.CodexPanes...), a.OpenCodePanes...), a.BasicPanes...)
}

func TestEveryAgentKeepsItsStateThroughAResizeWhateverTheirNumber(t *testing.T) {
	kinds := otherPrograms()
	for _, k := range kinds {
		t.Run(k.ID, func(t *testing.T) {
			_, working := idleAndWorkingScreens(t, k)
			r := newResizeRig(t, 20, func(i int) (string, string) { return k.Program, fmt.Sprintf("a%02d", i+1) }, func(s *State) string { return s.host.Project().Path })
			for i := range 20 {
				r.show(t, i+1, working)
			}
			r.pollAt(t, "120x40")
			for i := range 20 {
				r.show(t, i+1, "cut")
			}
			got := r.pollAt(t, "60x24")
			if len(got) != 20 {
				t.Fatalf("%d agents of 20", len(got))
			}
			for _, p := range got {
				if p.Size != "60x24" || p.State != CodexWorking {
					t.Errorf("%s at size %q is %q, want it still working at 60x24", p.Name, p.Size, p.State)
				}
			}
		})
	}
}

func TestAnIdleKeptThroughAResizeIsNotTakenForOneThatWasRead(t *testing.T) {
	for _, k := range otherPrograms() {
		t.Run(k.ID, func(t *testing.T) {
			idle, _ := idleAndWorkingScreens(t, k)
			r := newResizeRig(t, 1, func(int) (string, string) { return k.Program, "a" }, func(s *State) string { return s.host.Project().Path })
			look := func(when, screen, size string, unread bool) {
				t.Helper()
				r.show(t, 1, screen)
				p := r.pollAt(t, size)[0]
				if p.State != CodexIdle || p.Unread != unread || (p.NotIdle != "") != unread {
					t.Errorf("%s: %q, unread %v (%q); want idle, unread %v", when, p.State, p.Unread, p.NotIdle, unread)
				}
				listed := false
				for _, row := range r.s.RestartRows() {
					listed = listed || row.TmuxName == "a"
					if row.TmuxName == "a" && (row.State != "idle" || row.Unread != unread || (row.NotIdle != "") != unread) {
						t.Errorf("%s: the restart row is %q, unread %v (%q)", when, row.State, row.Unread, row.NotIdle)
					}
				}
				if !listed {
					t.Errorf("%s: no restart row", when)
				}
				if (paneTurnRead(p) == turnUnread) != unread {
					t.Errorf("%s: a turn reads it as %v", when, paneTurnRead(p))
				}
			}
			look("before", idle, "120x40", false)
			look("still before", idle, "120x40", false)
			look("cut", "cut", "60x24", true)
			look("cut again", "cut", "60x24", true)
			look("drawn again", idle, "60x24", false)
		})
	}
}

func TestAStateKeptThroughAResizeStaysUntilTheScreenIsRead(t *testing.T) {
	pane := func(state CodexState, size string, unread bool) []CodexPane {
		return []CodexPane{{Name: "a", PaneID: "%5", Runtime: "grok", State: state, Size: size, Unread: unread}}
	}
	last := pane(CodexWorking, "120x40", false)
	for i, now := range [][]CodexPane{pane(CodexStarting, "60x24", false), pane(CodexStarting, "60x24", true), pane(CodexStarting, "60x24", true), pane(CodexStarting, "60x24", true), pane(CodexStarting, "60x24", true)} {
		steadyThroughResize(last, now)
		if now[0].State != CodexWorking || !now[0].Unread {
			t.Fatalf("poll %d: %+v", i, now[0])
		}
		last = now
	}
	now := pane(CodexStarting, "60x24", false)
	steadyThroughResize(last, now)
	if now[0].State != CodexStarting || now[0].Unread {
		t.Errorf("read again long after the resize: %+v", now[0])
	}
}
