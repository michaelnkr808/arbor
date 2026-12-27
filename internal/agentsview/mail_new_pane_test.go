package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tracking"
)

func (r *mailRig) movesTo(t *testing.T, pane string, pid int) {
	t.Helper()
	a := &r.s.agents
	if r.k.IsClaudeCode() {
		a.TmuxPanes["s-ag"] = pane
		for i := range a.Sessions {
			if a.Sessions[i].Name == "ag" {
				a.Sessions[i].PID = pid + 1
			}
		}
		r.s.desk.ReadProcessTable = func(context.Context) (map[int]int, error) {
			return map[int]int{pid + 1: pid, pid: 1}, nil
		}
	}
	for _, list := range [][]CodexPane{a.CodexPanes, a.OpenCodePanes, a.BasicPanes} {
		for i := range list {
			if list[i].Name == "ag" {
				list[i].PaneID = pane
			}
		}
	}
	t.Setenv("FAKE_TMUX_PANEINFO", "ag\t"+r.k.Program+"\t"+strconv.Itoa(pid)+"\t"+r.k.Program)
	t.Setenv("FAKE_TMUX_OWN", strconv.Itoa(pid))
}

func TestMailWaitsWhileTheListMovesToTheNewPaneOfARestart(t *testing.T) {
	eachMailRig(t, func(t *testing.T, r *mailRig) {
		r.mail(t, "lead", "run the tests", "%7", 100, *r.now)
		r.movesTo(t, "%9", 200)
		screens, _ := filepath.Glob(filepath.Join(r.dir, "_7*"))
		for _, f := range screens {
			text, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(r.dir, strings.Replace(filepath.Base(f), "_7", "_9", 1)), text, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		r.polls(t, 2, 10*time.Second)
		if mail := r.mailFile(t); len(mail) != 1 || r.pasted() != 0 {
			t.Fatalf("before the record knows the new pane: mail %+v, typed %q, notice %q", mail, r.calls(), r.h.notice)
		}
		tracking.WriteProcess(r.node, tracking.Written{Pane: tracking.Pane{Session: "ag", ID: "%9", First: tracking.Proc{PID: 200}}, At: *r.now})
		r.polls(t, 6, time.Minute)
		if r.pasted() != 1 || !strings.Contains(r.text(), "run the tests") {
			t.Errorf("pasted %d times, mail %+v, held %+v, notice %q", r.pasted(), r.mailFile(t), r.heldFile(t), r.h.notice)
		}
		for _, call := range r.calls() {
			if (strings.HasPrefix(call, "paste-buffer") || strings.HasPrefix(call, "send-keys")) && !strings.Contains(call, "%9") {
				t.Errorf("typed elsewhere: %q", call)
			}
		}
	})
}
