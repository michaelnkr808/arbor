package review

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type stuckProvider struct {
	stopped atomic.Bool
}

func (p *stuckProvider) Name() string  { return "opencode" }
func (p *stuckProvider) Model() string { return "" }

func (p *stuckProvider) Stream(ctx context.Context, req llm.Request) <-chan llm.Event {
	ch := make(chan llm.Event)
	go func() {
		defer close(ch)
		req.Progress("OpenCode is retrying (attempt 2): ECONNREFUSED")
		req.Progress("OpenCode is retrying (attempt 3): ECONNREFUSED")
		<-ctx.Done()
		time.Sleep(50 * time.Millisecond)
		p.stopped.Store(true)
		llm.Emit(ctx, ch, llm.Event{Kind: llm.EventError, Err: ctx.Err()})
	}()
	return ch
}

func untilDone(t *testing.T, rv *State, cmd tea.Cmd) (DoneMsg, []string) {
	t.Helper()
	var notes []string
	for i := 0; i < 20 && cmd != nil; i++ {
		switch msg := run(t, cmd).(type) {
		case ProgressMsg:
			cmd = rv.HandleProgress(msg)
			notes = append(notes, rv.Progress)
		case DoneMsg:
			return msg, notes
		default:
			t.Fatalf("message %T", msg)
		}
	}
	t.Fatal("the review never finished")
	return DoneMsg{}, nil
}

func TestAReviewShowsTheReviewersRetriesAndGivesUpAtItsTimeLimit(t *testing.T) {
	limit := TimeLimit
	TimeLimit = 300 * time.Millisecond
	t.Cleanup(func() { TimeLimit = limit })
	p := &stuckProvider{}
	h := newHost()
	h.provider = p
	rv := &State{Phase: Picking, Target: Target{Dir: newReviewRepo(t), Branch: "feature", Base: "main"}, Roles: []workspace.Role{openCodeRole("")}}
	cmd, _ := rv.HandleKey(h, key("enter"))
	if rv.Phase != Running {
		t.Fatalf("not running: %q", h.notice)
	}
	first, ok := run(t, cmd).(ProgressMsg)
	if !ok {
		t.Fatal("the first word from the reviewer is not shown while it runs")
	}
	next := rv.HandleProgress(first)
	if !strings.HasPrefix(rv.Progress, "OpenCode is retrying (attempt") || next == nil {
		t.Fatalf("progress %q", rv.Progress)
	}
	if pane := rv.Pane(h, 120, 20); !strings.Contains(pane, "OpenCode is retrying (attempt") {
		t.Errorf("the pane does not show the retry:\n%s", pane)
	}
	done, _ := untilDone(t, rv, next)
	if !p.stopped.Load() {
		t.Error("the review finished before the reviewer was stopped")
	}
	if done.Err == nil || !strings.Contains(done.Err.Error(), "gave up after 300ms") || !strings.Contains(done.Err.Error(), "OpenCode is retrying (attempt 3): ECONNREFUSED") {
		t.Fatalf("done %+v", done)
	}
	rv.HandleDone(h, done)
	if rv.Progress != "" || !strings.Contains(rv.Problem, "gave up after") {
		t.Errorf("progress %q problem %q", rv.Progress, rv.Problem)
	}
}

func TestCancellingAReviewIsNotCalledGivingUp(t *testing.T) {
	p := &stuckProvider{}
	h := newHost()
	h.provider = p
	rv := &State{Phase: Picking, Target: Target{Dir: newReviewRepo(t), Branch: "feature", Base: "main"}, Roles: []workspace.Role{openCodeRole("")}}
	cmd, _ := rv.HandleKey(h, key("enter"))
	first, ok := run(t, cmd).(ProgressMsg)
	if !ok {
		t.Fatal("no progress")
	}
	next := rv.HandleProgress(first)
	rv.Cancel()
	done, _ := untilDone(t, rv, next)
	if done.Err == nil || strings.Contains(done.Err.Error(), "gave up") {
		t.Errorf("done %+v", done)
	}
}

func TestProgressOfAnOldReviewIsDropped(t *testing.T) {
	rv := &State{Phase: Running, ID: 2}
	if cmd := rv.HandleProgress(ProgressMsg{ID: 1, Text: "old", next: func() tea.Msg { return nil }}); cmd != nil || rv.Progress != "" {
		t.Errorf("cmd %v progress %q", cmd != nil, rv.Progress)
	}
	var none *State
	if none.HandleProgress(ProgressMsg{ID: 1}) != nil {
		t.Error("a closed review took progress")
	}
}

func TestTheTimeLimitIsSaidInWords(t *testing.T) {
	for d, want := range map[time.Duration]string{20 * time.Minute: "20 minutes", time.Minute: "1 minute", 45 * time.Second: "45 seconds", 1500 * time.Millisecond: "1.5s"} {
		if got := plainDuration(d); got != want {
			t.Errorf("%v: %q", d, got)
		}
	}
}
