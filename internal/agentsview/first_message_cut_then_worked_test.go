package agentsview

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestATaskWhoseTypingWasCutOffStaysWhenTheAgentWorksOnSomethingElse(t *testing.T) {
	eachCutStart(t, func(t *testing.T, r *cutStart) {
		task := workspace.WorkerTaskText("lead", "fix the login page")
		f, n := NewFirstMessage(task), r.stopped(t, "keen")
		if err := r.fresh(WithFirstMessage(context.Background(), f), "keen"); err != nil {
			t.Fatal(err)
		}
		if err := f.Going(); err != nil {
			t.Fatal(err)
		}
		r.reopen(t)
		r.heal(t)
		a, row := &r.s.agents, r.row()
		switch {
		case r.k.IsClaudeCode():
			place(r.s, map[string]workspace.Project{"s1": r.alpha}, claudecode.Session{ID: "s1", SessionID: n.ResumeID, Name: "keen", Kind: claudecode.KindInteractive, State: claudecode.StateIdle, Cwd: r.alpha.Path, PID: n.Process.TmuxPID})
			a.TmuxNames, a.TmuxPanes = map[string]string{"s1": "keen"}, map[string]string{"s1": n.Process.TmuxPane}
		default:
			panes := []CodexPane{{Name: "keen", Runtime: r.k.Runtime, State: CodexIdle, PaneID: n.Process.TmuxPane, Path: r.alpha.Path, ProjectID: r.alpha.ID, Found: true}}
			switch {
			case r.k.IsCodex():
				a.CodexPanes = panes
			case r.k.IsOpenCode():
				a.OpenCodePanes = panes
			default:
				a.BasicPanes = panes
			}
		}
		a.LastAt = map[string]time.Time{}
		for _, seen := range r.s.agentRowsWith(false) {
			if seen.TmuxName == "keen" {
				a.LastAt[seen.Key] = time.Now().Add(time.Minute)
			}
		}
		if at := r.s.lastTurn(r.alpha.ID, "keen"); !at.After(time.Now()) {
			t.Fatalf("its last turn is %v", at)
		}
		r.heal(t)
		r.heal(t)
		if owed, held := r.kept(t); owed != 1 || len(held) != 0 {
			t.Fatalf("%d owed, held %+v", owed, held)
		}
		if line := r.s.HeldLine(row); !strings.Contains(line, "Arbor can't tell whether its first message went in") {
			t.Errorf("row %q", line)
		}
		if b := r.box(t, r.s); !strings.Contains(b.Input.Value(), "fix the login page") {
			t.Errorf("r opens %q", b.Input.Value())
		}
	})
}
