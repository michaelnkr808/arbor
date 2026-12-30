package agentsview

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestAHeldFirstMessageWaitsWhenTheProcessesCannotBeRead(t *testing.T) {
	r, project := slowCodex(t, tmuxdesk.ErrProcessUnread)
	err := r.typesFirst(project, "You are Px.")
	if !FirstHeld(err) || strings.Contains(err.Error(), "try again") || strings.Contains(err.Error(), "nothing was typed") {
		t.Fatalf("err %v", err)
	}
	table, reads := r.s.desk.ReadProcessTable, 0
	r.s.desk.ReadProcessTable = func(context.Context) (map[int]int, error) {
		reads++
		return nil, errors.New("ps timed out")
	}
	t.Setenv("FAKE_TMUX_PANEINFO", "ag\tsh\t100\tcodex")
	r.setScreens(t, "_7", codexIdleBox)
	r.tick(t)
	if e := onlyHeld(t, r.heldFile(t)); reads == 0 || e.State != workspace.HeldWaiting || e.Stopped != "" || len(r.typed()) != 0 {
		t.Fatalf("%d reads, held %+v, typed %q", reads, e, r.typed())
	}
	r.s.desk.ReadProcessTable = table
	t.Setenv("FAKE_TMUX_PANEINFO", "ag\tcodex\t100\tcodex")
	r.setScreens(t, "_7", codexIdleBox)
	r.s.agents.Answer.Held.tried = map[string]time.Time{}
	r.tick(t)
	if got := strings.Join(r.typed(), "\n"); strings.Count(got, "You are Px. ") != 1 {
		t.Errorf("typed %q, held %+v", got, r.heldFile(t))
	}
}

func TestAFirstMessageForAPaneArborCannotReadIsKeptForTheOwnerToSend(t *testing.T) {
	r, project := slowCodex(t, tmuxdesk.ErrProcessUnread)
	job := r.s.desk.ReadJob
	r.s.desk.ReadJob = func(context.Context, int) (tmuxdesk.Job, error) { return tmuxdesk.Job{}, errors.New("ps timed out") }
	err := r.typesFirst(project, "You are Px.")
	if !FirstHeld(err) || !strings.Contains(err.Error(), "does not type it by itself: r opens it") {
		t.Fatalf("err %v", err)
	}
	r.s.desk.ReadJob = job
	r.setScreens(t, "_7", codexIdleBox)
	r.tick(t)
	if e := onlyHeld(t, r.heldFile(t)); e.Stopped == "" || !strings.HasPrefix(e.Text, "You are Px. ") || len(r.typed()) != 0 {
		t.Errorf("held %+v, typed %q", e, r.typed())
	}
}

func TestAFirstMessageForAPaneThatIsGoneIsNotKept(t *testing.T) {
	r, project := slowCodex(t, tmuxdesk.ErrNotAgent)
	t.Setenv("FAKE_TMUX_GONE", "1")
	if err := r.typesFirst(project, "You are Px."); err == nil || FirstHeld(err) || len(r.heldFile(t)) != 0 {
		t.Errorf("err %v, held %+v", err, r.heldFile(t))
	}
}

func TestAnAgentBroughtBackNeverSaysATextThatMayBeInWasNotTyped(t *testing.T) {
	r := newSlowRig(t)
	r.s.SetCodexPromptTyper(func(context.Context, string, string) error { return leftWith{errors.New("tmux failed")} })
	if err := r.startsAgain()["R, after a reboot or its update"](t); err != nil {
		t.Fatal(err)
	}
	if note := r.s.roles.note; !strings.Contains(note, "can't tell whether its Px identity's prompt went in") || strings.Contains(note, "not typed") {
		t.Errorf("note %q", note)
	}
}

func TestAStartNeverSaysATextThatMayBeInWasNotSent(t *testing.T) {
	r := newSlowRig(t)
	r.s.HandlePromptSent(PromptSentMsg{Name: "cx", Err: leftWith{errors.New("tmux failed")}})
	if want := "cx started, but Arbor can't tell whether the identity prompt went in (tmux failed): look at its pane"; r.h.notice != want {
		t.Errorf("notice %q, want %q", r.h.notice, want)
	}
}

func TestAnAgentBroughtBackDoesNotPromiseATextOnlyTheOwnerSends(t *testing.T) {
	r := newSlowRig(t)
	r.s.SetCodexPromptTyper(func(context.Context, string, string) error {
		r.s.desk.ReadJob = func(context.Context, int) (tmuxdesk.Job, error) { return tmuxdesk.Job{}, errors.New("ps timed out") }
		return tmuxdesk.ErrProcessUnread
	})
	if err := r.startsAgain()["R, after a reboot or its update"](t); err != nil {
		t.Fatal(err)
	}
	if note := r.s.roles.note; !strings.Contains(note, "its first message waits for you: ") || !strings.Contains(note, "r opens it") || strings.Contains(note, "later") {
		t.Errorf("note %q", note)
	}
}
