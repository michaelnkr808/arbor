package app

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/tracking"
)

func wAndRestart(t *testing.T, check func(t *testing.T, r *cutRig, sawNothing tea.Msg, start func() tea.Cmd)) {
	t.Helper()
	for _, way := range []string{"w", "restart"} {
		t.Run(way, func(t *testing.T) {
			eachCutProgram(t, func(t *testing.T, r *cutRig) {
				r.pausedRecord()
				r.polls(1)
				sawNothing := r.looked()
				if way == "w" {
					check(t, r, sawNothing, func() tea.Cmd { return r.presses("w") })
					return
				}
				r.pressesW()
				r.polls(3)
				r.oneOf("running")
				r.showsIdle()
				r.showsOpenCodesEmptyBox()
				check(t, r, sawNothing, r.restartAsked)
			})
		})
	}
}

func (r *cutRig) showsOpenCodesEmptyBox() {
	r.t.Helper()
	if !r.k.IsOpenCode() {
		return
	}
	screen := screenFile(r.t, "tmuxdesk", "testdata", "opencode", "home-empty-120.ansi")
	var width, height, x, y, cursor int
	if _, err := fmt.Sscanf(screenFile(r.t, "tmuxdesk", "testdata", "opencode", "home-empty-120.info"), "width=%d height=%d cursor_flag=%d cursor_x=%d cursor_y=%d", &width, &height, &cursor, &x, &y); err != nil {
		r.t.Fatal(err)
	}
	r.tmux("resize-window", "-t", "=keen:", "-x", strconv.Itoa(width), "-y", strconv.Itoa(height))
	tty, err := os.OpenFile(r.tmux("display-message", "-p", "-t", r.pane(), "#{pane_tty}"), os.O_WRONLY|syscall.O_NOCTTY, 0)
	if err != nil {
		r.t.Fatal(err)
	}
	defer tty.Close()
	if _, err := fmt.Fprintf(tty, "\x1b[2J\x1b[H%s\x1b[%d;%dH", strings.ReplaceAll(strings.TrimRight(screen, "\n"), "\n", "\r\n"), y+1, x+1); err != nil {
		r.t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	r.polls(3)
}

func (r *cutRig) startsAfter(cmd tea.Cmd, look func()) {
	r.t.Helper()
	was := agentNamed(r.m.tree, "keen").Process.TmuxPID
	r.beforeTheAnswer(cmd, look)
	if n := agentNamed(r.m.tree, "keen"); n.Process.TmuxPID == was || n.Paused {
		r.t.Fatalf("it was not started again: %q", r.m.notice)
	}
}

func (r *cutRig) oneRowStands(when string) {
	r.t.Helper()
	rows := r.rowsOfKeen()
	var said []string
	for _, row := range rows {
		said = append(said, row.Key+" "+row.State)
	}
	if len(rows) != 1 {
		r.t.Errorf("%s: the list shows %q, want one row", when, said)
	}
	if title := oneScreenText(r.m); !strings.Contains(title, "1 agent ·") {
		r.t.Errorf("%s: the title does not count the agent:\n%s", when, strings.SplitN(title, "\n", 2)[0])
	}
}

func TestAnAgentStartedAgainKeepsItsRowUntilALookSeesIt(t *testing.T) {
	realProcesses(t)
	wAndRestart(t, func(t *testing.T, r *cutRig, sawNothing tea.Msg, start func() tea.Cmd) {
		r.startsAfter(start(), func() { r.m.Update(sawNothing) })
		r.oneRowStands("right after the answer")
		r.m.Update(sawNothing)
		r.oneRowStands("after another look from before the start")
		r.polls(1)
		r.oneRowStands("after a look that sees it")
		r.polls(2)
		r.oneOf("after the next looks")
		if rows := r.rowsOfKeen(); len(rows) == 1 && (rows[0].NodeID != "" || rows[0].StartsAgain) {
			t.Errorf("the row still says it is starting: %s %q", rows[0].Key, rows[0].State)
		}
	})
}

func TestALookFromBeforeTheStartShowsNoSecondRowAfterTheAnswer(t *testing.T) {
	realProcesses(t)
	wAndRestart(t, func(t *testing.T, r *cutRig, _ tea.Msg, start func() tea.Cmd) {
		late := r.looked()
		r.startsAfter(start(), func() {})
		r.oneRowStands("right after the answer")
		r.m.Update(late)
		r.oneRowStands("after the late look")
	})
}

func TestAnAgentThatEndsRightAfterItsStartAnswersLeavesTheList(t *testing.T) {
	realProcesses(t)
	wAndRestart(t, func(t *testing.T, r *cutRig, sawNothing tea.Msg, start func() tea.Cmd) {
		r.startsAfter(start(), func() { r.m.Update(sawNothing) })
		for _, a := range r.agents() {
			r.tmux("kill-session", "-t", "="+strings.Fields(a)[0])
		}
		for range 6 {
			r.m.agents.Inner().Polling = false
			r.listing()
			r.poll(t)
			for _, row := range r.rowsOfKeen() {
				if row.StartsAgain {
					t.Errorf("a look saw that it is gone, and its row still says %q", row.State)
				}
			}
		}
		for _, row := range r.rowsOfKeen() {
			if row.State != agentsview.StoppedByRestartWords {
				t.Errorf("it has ended and its row says %q", row.State)
			}
		}
		if n := agentNamed(r.m.tree, "keen"); tracking.LiveClaim(n) {
			t.Error("it has ended and its record still runs")
		}
		said := dailyLog(t, r.m)
		if !strings.Contains(said, "was stopped by a restart") && !strings.Contains(said, "its record in Arbor ended") && !strings.Contains(said, "removed") {
			t.Errorf("nothing says that it ended:\n%s", said)
		}
	})
}

func TestDOnAnAgentNoLookHasSeenYetDeletesNothing(t *testing.T) {
	realProcesses(t)
	wAndRestart(t, func(t *testing.T, r *cutRig, sawNothing tea.Msg, start func() tea.Cmd) {
		r.startsAfter(start(), func() { r.m.Update(sawNothing) })
		r.pointed()
		row := r.rowsOfKeen()[0]
		r.m.notice = ""
		press(r.m, "d")
		if want := agentsview.StartingWords("keen", "d", false); row.StartsAgain && r.m.notice != want {
			t.Errorf("d says %q, want %q", r.m.notice, want)
		}
		if r.m.tv.ConfirmOpen() || r.m.notice == "" {
			t.Errorf("d would act on a row no look has seen: %q", r.m.notice)
		}
		r.polls(3)
		r.oneOf("after d")
	})
}

func TestAOnAnAgentThatStartsAgainSaysItIsStillStarting(t *testing.T) {
	realProcesses(t)
	eachCutProgram(t, func(t *testing.T, r *cutRig) {
		r.pausedRecord()
		want := agentsview.NoDigits(r.k)
		if want == "" {
			want = agentsview.StartingWords("keen", "A", false)
		}
		says := func(when string) {
			t.Helper()
			r.pointed()
			r.m.notice = ""
			press(r.m, "A")
			if r.m.notice != want {
				t.Errorf("%s: A says %q, want %q", when, r.m.notice, want)
			}
		}
		r.beforeTheAnswer(r.presses("w"), func() {
			r.polls(1)
			says("starting")
			r.asksIn(r.pane())
			says("asking")
		})
	})
}
