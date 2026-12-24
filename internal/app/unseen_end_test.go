package app

import (
	"reflect"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const unseenEnd = "Arbor did not see its end"

func (r *cutRig) asksToRestore(when string) string {
	r.t.Helper()
	press(r.m, "R")
	if !r.m.tv.RestorePending() {
		r.t.Fatalf("%s: R offers nothing: %q", when, r.m.notice)
	}
	return r.m.tv.RestorePrompt()
}

func (r *cutRig) answers(cmd tea.Cmd) {
	r.t.Helper()
	if cmd == nil {
		return
	}
	msg := cmd()
	if v := reflect.ValueOf(msg); v.Kind() == reflect.Slice {
		for i := range v.Len() {
			if c, ok := v.Index(i).Interface().(tea.Cmd); ok {
				r.answers(c)
			}
		}
		return
	}
	r.m.Update(msg)
}

func TestAnUnseenEndIsForgottenOnceTheAgentRunsAgain(t *testing.T) {
	was := agentops.ProcessGone
	agentops.ProcessGone = claudecode.PIDGone
	t.Cleanup(func() { agentops.ProcessGone = was })
	eachCutProgram(t, func(t *testing.T, r *cutRig) {
		agentNamed(r.m.tree, "keen").BaseBranch = "main"
		r.m.persist()
		if err := r.restore(); err != nil {
			t.Fatal(err)
		}
		r.reopen()
		r.polls(3)
		r.oneOf("before its end")
		r.tmux("kill-session", "-t", "=keen")
		time.Sleep(300 * time.Millisecond)
		r.reopen()
		r.polls(4)
		if q := r.asksToRestore("after its end"); !strings.Contains(q, unseenEnd) {
			t.Fatalf("R asks %q", q)
		}
		r.m.View()
		r.answers(pressCmd(r.m, "y"))
		r.polls(3)
		n := r.oneOf("after R")
		if n.EndUnseen {
			t.Error("its record still says that Arbor did not see its end, and it runs")
		}
		p := tracking.ProcessOf(n)
		if err := r.ws.PutStopNote(workspace.StopNote{Token: strings.Repeat("ab", 16), Project: r.a.ID, Node: n.ID, PID: p.PID, Start: p.Start, For: workspace.StopForRestart, At: time.Now()}); err != nil {
			t.Fatal(err)
		}
		r.tmux("kill-session", "-t", "=keen")
		time.Sleep(300 * time.Millisecond)
		r.reopen()
		r.polls(4)
		if q := r.asksToRestore("after Arbor's stop"); strings.Contains(q, unseenEnd) {
			t.Errorf("Arbor stopped it itself, and R asks %q", q)
		}
	})
}
