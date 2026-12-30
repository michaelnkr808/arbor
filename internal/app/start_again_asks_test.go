package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/inboxview"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func (r *cutRig) asksIn(pane string) {
	r.t.Helper()
	if r.k.IsClaudeCode() {
		f := strings.Fields(r.agents()[0])
		pid, _ := strconv.Atoi(f[2])
		s := blockedInteractive("c0000001", r.dir, pid)
		s.Name, s.SessionID = "keen", r.conv
		r.listing(s)
		r.m.agents.Inner().Polling = false
		r.poll(r.t)
		return
	}
	for _, p := range waitingPrograms(r.t) {
		if p.id != r.k.ID {
			continue
		}
		r.tmux("resize-window", "-t", pane, "-x", "160", "-y", "50")
		tty, err := os.OpenFile(r.tmux("display-message", "-p", "-t", pane, "#{pane_tty}"), os.O_WRONLY|syscall.O_NOCTTY, 0)
		if err != nil {
			r.t.Fatal(err)
		}
		defer tty.Close()
		if _, err := tty.WriteString("\x1b[2J\x1b[H" + strings.ReplaceAll(strings.TrimRight(p.asking, "\n"), "\n", "\r\n")); err != nil {
			r.t.Fatal(err)
		}
		if r.k.IsOpenCode() {
			r.tmux("select-pane", "-t", pane, "-T", "OpenCode")
		}
		time.Sleep(200 * time.Millisecond)
	}
	r.polls(3)
}

func (r *cutRig) needs() int {
	count := 0
	for _, it := range r.m.inboxItems() {
		if it.Kind == inboxview.KindNeeds {
			count++
		}
	}
	return count
}

func TestAQuestionAskedBeforeTheStartAnswersNeedsYou(t *testing.T) {
	realProcesses(t)
	eachCutProgram(t, func(t *testing.T, r *cutRig) {
		r.pausedRecord()
		r.beforeTheAnswer(r.presses("w"), func() {
			r.asksIn(r.pane())
			r.standsAlone("asking")
			row := r.rowsOfKeen()[0]
			if word, _ := oneStateOf(row); !row.NeedsYou() || word != "asks" {
				t.Errorf("the row says %q (%q), needs you %v", row.State, word, row.NeedsYou())
			}
			if got := r.needs(); got != 1 {
				t.Errorf("%d agents in the inbox, want the one that asks", got)
			}
			if pinned := r.m.agents.PinnedRows(); len(pinned) != 1 || pinned[0].Key != row.Key {
				t.Errorf("%d rows at the top of the list, want the one that asks", len(pinned))
			}
		})
		r.polls(1)
	})
}

func TestKeysOnAnAgentThatStartsAgainSayItIsStillStarting(t *testing.T) {
	realProcesses(t)
	eachCutProgram(t, func(t *testing.T, r *cutRig) {
		r.pausedRecord()
		r.beforeTheAnswer(r.presses("w"), func() {
			r.polls(1)
			says := func(when string) {
				for key, what := range map[string]string{"enter": "Enter", "r": "r"} {
					r.pointed()
					r.m.notice = ""
					press(r.m, key)
					if want := agentsview.StartingWords("keen", what, false); r.m.notice != want {
						t.Errorf("%s: %s says %q, want %q", when, what, r.m.notice, want)
					}
				}
			}
			says("starting")
			if title := oneScreenText(r.m); !strings.Contains(title, "1 agent ·") {
				t.Errorf("the title does not count the agent that starts:\n%s", strings.SplitN(title, "\n", 2)[0])
			}
			r.asksIn(r.pane())
			says("asking")
		})
	})
}

func (r *cutRig) theirsInTheShellLeftBehind() string {
	r.t.Helper()
	k := r.k
	if k.IsClaudeCode() {
		k = programs.ByID(programs.IDCodex)
	}
	program, err := exec.LookPath(r.k.Process())
	if err != nil {
		r.t.Fatal(err)
	}
	if k.ID != r.k.ID {
		data, err := os.ReadFile(program)
		if err == nil {
			program = filepath.Join(r.t.TempDir(), k.Process())
			err = os.WriteFile(program, data, 0o755)
		}
		if err != nil {
			r.t.Fatal(err)
		}
	}
	out := strings.Fields(r.tmux("new-session", "-d", "-s", "keen", "-c", r.a.Path, "-P", "-F", "#{pane_id} #{pane_pid}", "/bin/sh", "-i"))
	n := agentNamed(r.m.tree, "keen")
	n.Process.TmuxPane = out[0]
	n.Process.TmuxPID, _ = strconv.Atoi(out[1])
	r.m.persist()
	time.Sleep(300 * time.Millisecond)
	r.tmux("send-keys", "-t", out[0], "-l", program)
	r.tmux("send-keys", "-t", out[0], "Enter")
	for end := time.Now().Add(20 * time.Second); filepath.Base(r.tmux("display-message", "-p", "-t", out[0], "#{pane_current_command}")) != k.Process(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			r.t.Fatal("their agent does not run in the shell")
		}
	}
	return k.RowKey("keen")
}

func (r *cutRig) pollsPast(session string) {
	r.t.Helper()
	if !r.k.IsClaudeCode() {
		r.polls(2)
		return
	}
	var all []fakeSession
	for i, l := range r.agents() {
		f := strings.Fields(l)
		if pid, _ := strconv.Atoi(f[2]); f[0] != session {
			all = append(all, fakeSession{ID: "c000000" + strconv.Itoa(i+1), Name: f[0], Cwd: r.dir, Status: "idle", PID: pid, SessionID: r.conv})
		}
	}
	for range 2 {
		r.listing(all...)
		r.m.agents.Inner().Polling = false
		r.poll(r.t)
	}
}

func TestAnotherAgentInTheShellLeftBehindKeepsItsRowWhileOneStartsAgain(t *testing.T) {
	realProcesses(t)
	eachCutProgram(t, func(t *testing.T, r *cutRig) {
		r.pausedRecord()
		theirs := r.theirsInTheShellLeftBehind()
		shown := func() (keys []string, there bool) {
			for _, row := range r.rowsOfKeen() {
				keys = append(keys, row.Key+" "+row.State)
				there = there || row.Key == theirs
			}
			return keys, there
		}
		r.pollsPast("keen")
		if keys, there := shown(); !there {
			t.Fatalf("before the start: %q, want a row of %s", keys, theirs)
		}
		var keys []string
		there, run := false, 0
		r.beforeTheAnswer(r.presses("w"), func() {
			r.pollsPast("keen")
			run = len(r.agents())
			keys, there = shown()
		})
		if run != 2 || len(keys) != 2 || !there {
			t.Errorf("%d agents run, rows %q; want the record's row and %s; notice %q", run, keys, theirs, r.m.notice)
		}
	})
}

func TestARestartHasOneRowWhileTheOldProcessStops(t *testing.T) {
	realProcesses(t)
	eachCutProgram(t, func(t *testing.T, r *cutRig) {
		r.running()
		colon(r.m, "restart keen")
		if !r.m.tv.ConfirmOpen() {
			t.Fatalf(":restart asked nothing: %q", r.m.notice)
		}
		cmd := pressCmd(r.m, "y")
		r.standsAlone("before the first poll")
		r.polls(2)
		r.standsAlone("while the old process still runs")
		r.beforeTheAnswer(cmd, func() { r.standsAlone("before the answer") })
		r.polls(3)
		r.oneOf("after the answer")
	})
}
