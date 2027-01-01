package agentsview

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestAFirstMessageThatMayBeInTheBoxStaysOnTheRowUntilTheAgentWorks(t *testing.T) {
	r := newCutStart(t, programs.ByID(programs.IDCodex))
	n := r.stopped(t, "keen")
	r.s.SetCodexPromptTyper(func(context.Context, string, string) error {
		notes, err := r.h.ws.StartNotes()
		for token := range notes {
			err = errors.Join(err, r.h.ws.MarkStartFirst(token))
		}
		if err != nil {
			t.Error(err)
		}
		return leftWith{tmuxdesk.ErrScreenChanged}
	})
	out, err := r.s.StartCodexFresh(context.Background(), r.alpha.Path, "keen", false, "", "Read your brief.")
	if err != nil || !FirstMayBeIn(out.PromptErr) {
		t.Fatalf("err %v, first message %v", err, out.PromptErr)
	}
	panes, err := r.s.desk.MarkedPanes(context.Background())
	if err != nil || len(panes.Panes) != 1 {
		t.Fatalf("%v, panes %+v", err, panes.Panes)
	}
	a := &r.s.agents
	for _, p := range panes.Panes {
		n.Paused, n.Process.TmuxPane, n.Process.TmuxPID = false, p.Pane, p.PID
		a.CodexPanes = []CodexPane{{Name: "keen", Runtime: r.k.Runtime, State: CodexIdle, PaneID: p.Pane, Path: r.alpha.Path, ProjectID: r.alpha.ID, Found: true}}
	}
	codex := a.CodexPanes
	const says = "Arbor can't tell whether its first message went in"
	shows := func(when string, want bool) {
		t.Helper()
		r.heal(t)
		r.heal(t)
		if line := r.s.HeldLine(r.row()); strings.Contains(line, says) != want {
			t.Errorf("%s: row %q", when, line)
		}
		if owed, held := r.kept(t); (owed == 1) != want || len(held) != 0 {
			t.Errorf("%s: %d owed, held %+v", when, owed, held)
		}
	}
	shows("after the start", true)
	if got := strings.Count(strings.Join(r.h.logs, "\n"), "Agent \"keen\": "+says); got != 1 {
		t.Errorf("the log says it %d times: %q", got, r.h.logs)
	}
	if b := r.box(t, r.s); !strings.Contains(b.Input.Value(), "Read your brief.") || !strings.Contains(b.HoldNote, says) {
		t.Errorf("r opens %q under %q", b.Input.Value(), b.HoldNote)
	}
	r.reopen(t)
	r.s.agents.CodexPanes = codex
	shows("after Arbor was opened again", true)
	r.s.agents.LastAt = map[string]time.Time{r.row().Key: time.Now().Add(-time.Hour)}
	shows("with a turn from before the start", true)
	note := r.s.starts.owed[0]
	r.s.agents.LastAt[r.row().Key] = time.Now().Add(time.Second)
	shows("once it has worked", false)
	note.Token = workspace.AsideToken(workspace.NewHeldID())
	if err := r.h.ws.PutStartNote(note); err != nil {
		t.Fatal(err)
	}
	shows("a held one that stepped aside because it has worked", true)
}
