package agentsview

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func endedRig(t *testing.T, wrappers []int) *pollRig {
	t.Helper()
	r := newPollRig(t)
	r.procs.starts[os.Getpid()] = "Fri Nov 13 03:00:00 2026"
	r.s.desk.ReadJob = func(context.Context, int) (tmuxdesk.Job, error) {
		return tmuxdesk.Job{PGID: 700, TPGID: 701, TTY: "ttys009"}, nil
	}
	t.Setenv("FAKE_TMUX_PANEINFO", "4100\t0\tclaude")
	r.add(t, pollAgent{id: "s-z4", sid: "conv-z4", session: "z4", pane: "%2", pid: 4100, cwd: r.web.Path, wrappers: wrappers})
	r.add(t, pollAgent{id: "s-other", sid: "conv-other", session: "other", pane: "%5", pid: 4500, cwd: r.api.Path})
	panePID := 4100
	if len(wrappers) > 0 {
		panePID = wrappers[0]
		r.procs.starts[panePID] = "Fri Nov 13 04:00:00 2026"
	}
	r.s.agents.Started = map[string]StartedAgent{"z4": {At: time.Now().Add(-time.Hour), ProjectID: r.web.ID, Pane: "%2", PID: panePID}}
	r.poll(t)
	if got := r.s.agents.TmuxNames["s-z4"]; got != "z4" {
		t.Fatalf("z4 was not listed in its session: %q", got)
	}
	r.agents = r.agents[1:]
	return r
}

func (r *pollRig) pollKeepingZ4(t *testing.T) {
	t.Helper()
	r.write(t)
	listed, err := os.ReadFile(r.sessions)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.sessions, append(listed, "z4\t0\t1\t1764000000\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := r.s.pollNow()
	if cmd == nil {
		t.Fatal("no poll started")
	}
	msg, ok := cmd().(ClaudePollMsg)
	if !ok || msg.Err != nil {
		t.Fatalf("poll: %+v", msg.Err)
	}
	r.s.handlePoll(msg)
}

func (r *pollRig) z4Row(t *testing.T) Row {
	t.Helper()
	for _, rows := range r.s.unlistedRows() {
		for _, row := range rows {
			if row.TmuxName == "z4" {
				return row
			}
		}
	}
	t.Fatal("no row for z4")
	return Row{}
}

func (r *pollRig) keyWords(t *testing.T) map[string]string {
	t.Helper()
	row := r.z4Row(t)
	r.s.PointAgentsAt(row.Key)
	out := map[string]string{}
	r.h.notice = ""
	if aim, _ := r.s.DeleteTarget(); aim != DeleteNothing {
		t.Fatalf("d would act on z4's row (aim %v)", aim)
	}
	out["d"] = r.h.notice
	r.h.notice = ""
	r.s.handleAgentsKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	out["r"] = r.h.notice
	if r.s.ReplyOpen() {
		t.Fatal("r opened the reply box on an ended agent")
	}
	out[":close"] = r.s.StartingWhy(row, ":close")
	out["w"] = r.s.EndedWhy(row, "w")
	return out
}

func (r *pollRig) noZ4Row(t *testing.T) {
	t.Helper()
	for _, rows := range r.s.unlistedRows() {
		for _, row := range rows {
			if row.TmuxName == "z4" {
				t.Fatalf("a row for z4: %+v", row)
			}
		}
	}
}

const endedWords = "z4 has ended and its pane is still open (close it with :sweep or in tmux)"

func TestAnAgentWhosePaneIsKeptDeadShowsEnded(t *testing.T) {
	r := endedRig(t, nil)
	delete(r.procs.starts, 4100)
	t.Setenv("FAKE_TMUX_PANEINFO", "\t1\tclaude")
	r.pollKeepingZ4(t)
	row := r.z4Row(t)
	if row.State != "ended" || row.Warn || row.Dim || row.Rank == RankNeedsYou {
		t.Fatalf("z4's row: state %q, warn %v, dim %v, rank %v; want ended, not dim, not under needs you", row.State, row.Warn, row.Dim, row.Rank)
	}
	for key, why := range r.keyWords(t) {
		if !strings.Contains(why, endedWords) || strings.Contains(why, "starting") {
			t.Errorf("%s on z4's row says %q", key, why)
		}
	}
	if st := r.s.agents.Started["z4"]; !st.Ended || !st.PaneDead {
		t.Errorf("start record %+v", st)
	}
}

func TestAnAgentWhosePaneRunsAnotherProgramLeavesNoRow(t *testing.T) {
	r := endedRig(t, []int{700})
	delete(r.procs.starts, 4100)
	t.Setenv("FAKE_TMUX_PANEINFO", "700\t0\tvim")
	t.Setenv("FAKE_TMUX_OWN", "/dev/ttys009")
	r.pollKeepingZ4(t)
	r.noZ4Row(t)
	if st := r.s.agents.Started["z4"]; !st.Ended || st.PaneDead {
		t.Errorf("start record %+v", st)
	}
}

func TestAnAgentIsNotMarkedEndedOnADoubt(t *testing.T) {
	t.Run("ps can't be asked", func(t *testing.T) {
		r := endedRig(t, []int{700})
		delete(r.procs.starts, os.Getpid())
		t.Setenv("FAKE_TMUX_PANEINFO", "700\t0\tvim")
		r.pollKeepingZ4(t)
		if row := r.z4Row(t); row.State == "ended" {
			t.Fatalf("marked ended with no answer from ps: %+v", row)
		}
	})
	t.Run("the pane can't be read", func(t *testing.T) {
		r := endedRig(t, nil)
		delete(r.procs.starts, 4100)
		t.Setenv("FAKE_TMUX_PANEINFO", "\t1\tclaude")
		t.Setenv("FAKE_TMUX_GONE", "1")
		r.pollKeepingZ4(t)
		if row := r.z4Row(t); row.State == "ended" {
			t.Fatalf("marked ended with no answer from tmux: %+v", row)
		}
	})
	t.Run("never listed", func(t *testing.T) {
		r := newPollRig(t)
		r.procs.starts[os.Getpid()] = "Fri Nov 13 03:00:00 2026"
		r.s.desk.ReadJob = func(context.Context, int) (tmuxdesk.Job, error) {
			return tmuxdesk.Job{PGID: 700, TPGID: 701, TTY: "ttys009"}, nil
		}
		t.Setenv("FAKE_TMUX_PANEINFO", "700\t0\tclaude")
		r.s.agents.Started = map[string]StartedAgent{"z4": {At: time.Now().Add(-time.Hour), ProjectID: r.web.ID, Pane: "%2", PID: 700}}
		r.pollKeepingZ4(t)
		if row := r.z4Row(t); row.State == "ended" {
			t.Fatalf("a start no poll has listed was marked ended: %+v", row)
		}
	})
	t.Run("listed again", func(t *testing.T) {
		r := endedRig(t, nil)
		delete(r.procs.starts, 4100)
		t.Setenv("FAKE_TMUX_PANEINFO", "\t1\tclaude")
		r.pollKeepingZ4(t)
		if r.z4Row(t).State != "ended" {
			t.Fatal("not marked ended")
		}
		t.Setenv("FAKE_TMUX_PANEINFO", "4200\t0\tclaude")
		r.add(t, pollAgent{id: "s-z4b", sid: "conv-z4", session: "z4", pane: "%2", pid: 4200, cwd: r.web.Path})
		r.pollKeepingZ4(t)
		if st := r.s.agents.Started["z4"]; st.Ended || st.RanPID != 4200 {
			t.Fatalf("a claude listed in the pane again left the record %+v", st)
		}
	})
}

func TestAFailedJobReadDoesNotMarkAQuitAgentEnded(t *testing.T) {
	r := endedRig(t, []int{700})
	delete(r.procs.starts, 4100)
	t.Setenv("FAKE_TMUX_PANEINFO", "700\t0\tzsh")
	t.Setenv("FAKE_TMUX_OWN", "/dev/ttys009")
	r.s.desk.ReadJob = func(context.Context, int) (tmuxdesk.Job, error) { return tmuxdesk.Job{}, errors.New("ps timed out") }
	r.pollKeepingZ4(t)
	if st := r.s.agents.Started["z4"]; st.Ended {
		t.Fatalf("a failed read of the shell's job marked z4 ended: %+v", st)
	}
	if row := r.z4Row(t); row.State == "ended" {
		t.Fatalf("a failed read of the shell's job marked z4 ended: %+v", row)
	}
}

func TestAPaneThatComesBackToLifeIsNoLongerDead(t *testing.T) {
	r := newPollRig(t)
	r.procs.starts[os.Getpid()] = "Fri Nov 13 03:00:00 2026"
	r.s.agents.Started = map[string]StartedAgent{"z4": {At: time.Now().Add(-time.Hour), ProjectID: r.web.ID, Pane: "%2", PID: 700}}
	t.Setenv("FAKE_TMUX_PANEINFO", "\t1\tclaude")
	r.pollKeepingZ4(t)
	if st := r.s.agents.Started["z4"]; !st.Ended || !st.PaneDead {
		t.Fatalf("a dead pane was not marked: %+v", st)
	}
	t.Setenv("FAKE_TMUX_PANEINFO", "900\t0\thtop")
	r.pollKeepingZ4(t)
	row := r.z4Row(t)
	if st := r.s.agents.Started["z4"]; st.Ended || st.PaneDead || row.State == "ended" {
		t.Fatalf("a pane respawned with htop still reads as the dead agent's: %+v, row %q", st, row.State)
	}
	if why := r.s.StartingWhy(row, "d"); strings.Contains(why, "has ended") {
		t.Fatalf("d says %q on a pane where a program runs", why)
	}
}

func TestAClaudeRelaunchedByHandInThePaneIsNotEnded(t *testing.T) {
	r := endedRig(t, []int{700})
	delete(r.procs.starts, 4100)
	t.Setenv("FAKE_TMUX_PANEINFO", "700\t0\tvim")
	r.pollKeepingZ4(t)
	if !r.s.agents.Started["z4"].Ended {
		t.Fatal("not marked ended while vim runs in the pane")
	}
	t.Setenv("FAKE_TMUX_PANEINFO", "700\t0\tclaude")
	r.pollKeepingZ4(t)
	if row := r.z4Row(t); row.State == "ended" || r.s.agents.Started["z4"].Ended {
		t.Fatalf("a claude started again by hand in the pane reads ended: %+v", row)
	}
}

func TestEnterAndAOnAnEndedRowSayItEndedAndTypeNothing(t *testing.T) {
	r := endedRig(t, nil)
	delete(r.procs.starts, 4100)
	st := r.s.agents.Started["z4"]
	st.Trust = true
	r.s.agents.Started["z4"] = st
	t.Setenv("FAKE_TMUX_PANEINFO", "\t1\tclaude")
	r.pollKeepingZ4(t)
	row := r.z4Row(t)
	if row.State != "ended" {
		t.Fatalf("row %q", row.State)
	}
	r.s.PointAgentsAt(row.Key)
	for _, key := range []tea.KeyMsg{{Type: tea.KeyEnter}, {Type: tea.KeyRunes, Runes: []rune("A")}} {
		r.h.notice = ""
		r.s.handleAgentsKey(key)
		if !strings.Contains(r.h.notice, endedWords) {
			t.Errorf("%s says %q", key, r.h.notice)
		}
	}
	if r.s.agents.Answer.Mode.On {
		t.Error("A opened answer mode on an ended agent")
	}
	if len(r.sidebar.toggles) != 0 {
		t.Error("Enter showed the pane beside Arbor")
	}
}
