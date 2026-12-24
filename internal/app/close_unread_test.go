package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

type captures struct {
	desk        *tmuxdesk.Desk
	good, stuck string
}

func newCaptures(t *testing.T, d *tmuxdesk.Desk) *captures {
	t.Helper()
	c := &captures{desk: d, good: d.TmuxBin, stuck: filepath.Join(t.TempDir(), "tmux")}
	body := "#!/bin/sh\ncase \"$*\" in *capture-pane*) echo 'no answer' >&2; exit 1 ;; esac\nexec '" + c.good + "' \"$@\"\n"
	if err := os.WriteFile(c.stuck, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return c
}

func (c *captures) fail(on bool) {
	c.desk.TmuxBin = c.good
	if on {
		c.desk.TmuxBin = c.stuck
	}
}

type unreadClose struct {
	m      *Model
	screen *captures
	ask    func(t *testing.T)
	show   func(t *testing.T, screen string)
	poll   func(t *testing.T)
	says   func(t *testing.T, screen string)
	stops  func() int
	starts func() int
	asked  string
	done   string
	work   string
}

func unreadCloses(t *testing.T, id string) unreadClose {
	t.Helper()
	question := "You are on main. Should I commit there, or make a branch first?"
	summary := []string{"Memory: NOTES.md", "Git: abc1234 Wrap up", "Open loops: none"}
	switch id {
	case programs.IDCodex:
		c := newCodexCloseEnv(t)
		return unreadClose{m: c.m, screen: newCaptures(t, c.desk), work: workingScreen, asked: finishedScreen, done: finishedScreen,
			ask: func(t *testing.T) {
				c.ask(t)
				c.says(t, "user", closeWrapUpCodex(false, ""))
				c.show(t, workingScreen)
				c.says(t, "assistant", question)
			},
			show: c.show, poll: func(t *testing.T) { c.poll(t) }, stops: func() int { return c.stops }, starts: func() int { return len(c.starts) },
			says: func(t *testing.T, _ string) {
				c.says(t, "user", "Commit there.")
				c.says(t, "assistant", summary[0]+"\n"+summary[1]+"\n"+summary[2])
			}}
	case programs.IDAntigravity:
		c := newAgyCloseEnv(t)
		return unreadClose{m: c.m, screen: newCaptures(t, c.desk), work: agyWorking, asked: agyAnswered("● " + question), done: agyAnswered("● "+summary[0], summary[1], summary[2]),
			ask:  func(t *testing.T) { c.ask(t); c.show(t, agyWorking) },
			show: c.show, poll: func(t *testing.T) { c.poll(t) }, stops: func() int { return c.stops }, starts: func() int { return len(c.starts) },
			says: func(_ *testing.T, screen string) { c.screen = screen }}
	case programs.IDMuse:
		c := newMuseCloseEnv(t)
		return unreadClose{m: c.m, screen: newCaptures(t, c.desk), work: museWorking, asked: museAnswered(question), done: museAnswered(summary...),
			ask:  func(t *testing.T) { c.ask(t); c.show(t, museWorking) },
			show: c.show, poll: func(t *testing.T) { c.poll(t) }, stops: func() int { return c.stops }, starts: func() int { return len(c.starts) },
			says: func(_ *testing.T, screen string) { c.screen = screen }}
	}
	t.Fatalf("no close of %s here", id)
	return unreadClose{}
}

func (c unreadClose) step() {
	for _, r := range c.m.closeRuns() {
		r.busy = false
	}
	closeStep(c.m, c.m.closeAfterPoll())
}

func TestACloseWaitsWhileTheScreenIsNotReadAndGoesOnOnceItIs(t *testing.T) {
	for _, id := range []string{programs.IDCodex, programs.IDAntigravity, programs.IDMuse} {
		t.Run(id, func(t *testing.T) {
			c := unreadCloses(t, id)
			c.ask(t)
			c.show(t, c.asked)
			c.show(t, c.asked)
			if c.stops() != 0 || c.m.closing.phase != closeWaiting || c.m.closing.ownerSince.IsZero() {
				t.Fatalf("on its question: stops %d, phase %v, notice %q", c.stops(), c.m.closing.phase, c.m.notice)
			}
			c.says(t, c.done)
			for range 3 {
				c.screen.fail(true)
				c.poll(t)
				c.step()
				if c.stops() != 0 || c.m.closing.phase != closeWaiting {
					t.Fatalf("one screen was not read and the close is over: stops %d, phase %v, notice %q", c.stops(), c.m.closing.phase, c.m.notice)
				}
			}
			c.screen.fail(false)
			c.show(t, c.done)
			if c.stops() != 1 || c.starts() != 1 {
				t.Fatalf("read again: stops %d, starts %d, phase %v, notice %q", c.stops(), c.starts(), c.m.closing.phase, c.m.notice)
			}
		})
	}
}

func TestACloseWhoseSummaryIsFoundAfterAnUnreadPollStillWaits(t *testing.T) {
	for _, id := range []string{programs.IDCodex, programs.IDAntigravity, programs.IDMuse} {
		t.Run(id, func(t *testing.T) {
			c := unreadCloses(t, id)
			c.ask(t)
			c.show(t, c.asked)
			c.says(t, c.done)
			setCapture(t, c.done)
			c.poll(t)
			for _, r := range c.m.closeRuns() {
				r.busy = false
			}
			look := c.m.closeAfterPoll()
			c.screen.fail(true)
			c.poll(t)
			c.screen.fail(false)
			closeStep(c.m, look)
			if c.stops() != 0 || c.m.closing.phase != closeWaiting {
				t.Fatalf("stops %d, phase %v, notice %q", c.stops(), c.m.closing.phase, c.m.notice)
			}
			c.show(t, c.done)
			if c.stops() != 1 || c.starts() != 1 {
				t.Fatalf("read again: stops %d, starts %d, phase %v, notice %q", c.stops(), c.starts(), c.m.closing.phase, c.m.notice)
			}
		})
	}
}

func TestAProjectsCloseWaitsAMinuteForAScreenNotRead(t *testing.T) {
	c := newCodexCloseEnv(t)
	it := &closeItem{key: programs.CodexKey(c.name), name: c.name}
	if c.m.closeItemWaitsForScreen(it) {
		t.Fatal("it waits for a screen that was just read")
	}
	screen := newCaptures(t, c.desk)
	screen.fail(true)
	c.poll(t)
	if !c.m.closeItemWaitsForScreen(it) || !c.m.closeItemWaitsForScreen(it) {
		t.Fatal("it does not wait for a screen that was not read")
	}
	it.unreadSince = it.unreadSince.Add(-closeScreenWait - time.Second)
	if c.m.closeItemWaitsForScreen(it) {
		t.Error("it waits for ever")
	}
	screen.fail(false)
	c.poll(t)
	if c.m.closeItemWaitsForScreen(it) || !it.unreadSince.IsZero() {
		t.Error("read again, and it still waits")
	}
}
