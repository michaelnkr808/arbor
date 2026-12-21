package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/review"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type teaLoop struct {
	m    *Model
	msgs chan tea.Msg
	stop chan struct{}
}

func newTeaLoop(t *testing.T, m *Model) *teaLoop {
	l := &teaLoop{m: m, msgs: make(chan tea.Msg, 4096), stop: make(chan struct{})}
	t.Cleanup(func() { close(l.stop) })
	return l
}

func (l *teaLoop) start(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	go func() {
		msg := cmd()
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, c := range batch {
				l.start(c)
			}
			return
		}
		if msg == nil {
			return
		}
		select {
		case l.msgs <- msg:
		case <-l.stop:
		}
	}()
}

func (l *teaLoop) deliver(msg tea.Msg) {
	_, cmd := l.m.Update(msg)
	l.m.View()
	l.start(cmd)
}

func (l *teaLoop) run(d time.Duration, each func(tea.Msg) bool) []tea.Msg {
	var got []tea.Msg
	end := time.After(d)
	for {
		select {
		case msg := <-l.msgs:
			got = append(got, msg)
			l.deliver(msg)
			if each != nil && each(msg) {
				return got
			}
		case <-end:
			return got
		}
	}
}

func countOf[T any](msgs []tea.Msg) int {
	n := 0
	for _, msg := range msgs {
		if _, ok := msg.(T); ok {
			n++
		}
	}
	return n
}

func TestIdleWindowDrawsOnlyWhatChanged(t *testing.T) {
	e := newProjectEnv(t)
	l := newTeaLoop(t, e.m)
	l.start(e.m.Init())
	e.m.View()
	before := e.m.frameDraws
	got := l.run(3*time.Second, nil)
	if n := countOf[spinner.TickMsg](got); n != 0 {
		t.Errorf("the spinner ticked %d times with nothing spinning", n)
	}
	if n := countOf[waitTickMsg](got); n < 5 {
		t.Errorf("only %d looks for a jump request in 3 s, want one about every %v", n, waitTickEvery)
	}
	t.Logf("in 3 s: %d messages, %d looks for a jump request, %d frames drawn", len(got), countOf[waitTickMsg](got), e.m.frameDraws-before)
	if draws := e.m.frameDraws - before; draws > 4 {
		t.Errorf("an idle window drew %d frames in 3 s, want at most 4 (the status note's first write and the startup reads; no timer may redraw)", draws)
	}
}

func TestJumpRequestIsStillTakenWithinALook(t *testing.T) {
	e := newProjectEnv(t)
	l := newTeaLoop(t, e.m)
	l.start(e.m.Init())
	e.m.View()
	l.run(time.Second, nil)
	asked := time.Now()
	if err := workspace.RequestNext(e.m.ws.Home(), asked); err != nil {
		t.Fatal(err)
	}
	l.run(2*time.Second, func(msg tea.Msg) bool {
		w, ok := msg.(waitTickMsg)
		return ok && !w.idle
	})
	took := time.Since(asked)
	if _, err := os.Stat(filepath.Join(e.m.ws.Home(), workspace.NextRequestFile)); !os.IsNotExist(err) {
		t.Fatalf("the jump request was not taken in 2 s (stat: %v)", err)
	}
	if took > waitTickEvery+300*time.Millisecond {
		t.Errorf("the jump request was taken after %v, want within about %v", took, waitTickEvery)
	}
}

func TestSpinnerTicksOnlyWhileAReviewRuns(t *testing.T) {
	e := newProjectEnv(t)
	l := newTeaLoop(t, e.m)
	e.m.review = &review.State{Phase: review.Running}
	l.start(e.m.Init())
	e.m.View()
	ticks := func(d time.Duration) int { return countOf[spinner.TickMsg](l.run(d, nil)) }
	perSecond := int(time.Second / spinner.MiniDot.FPS)
	if n := ticks(time.Second); n < perSecond/2 || n > perSecond+2 {
		t.Fatalf("%d spinner ticks in 1 s while a review runs, want about %d", n, perSecond)
	}
	e.m.review.Phase = review.Shown
	if n := ticks(time.Second); n > 1 {
		t.Errorf("%d spinner ticks in 1 s after the review ended, want the chain to end at its next tick", n)
	}
	before := e.m.frameDraws
	ticks(time.Second)
	if d := e.m.frameDraws - before; d > 1 {
		t.Errorf("%d frames drawn in 1 s with the review shown and nothing changing", d)
	}
	e.m.review.Phase = review.Running
	l.deliver(tea.WindowSizeMsg{Width: 140, Height: 30})
	if n := ticks(time.Second); n < perSecond/2 || n > perSecond+2 {
		t.Errorf("%d spinner ticks in 1 s after a review started again, want about %d (one chain, not none, not two)", n, perSecond)
	}
}
