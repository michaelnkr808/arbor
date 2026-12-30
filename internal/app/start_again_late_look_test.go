package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func (r *cutRig) looked() tea.Msg {
	r.t.Helper()
	r.m.agents.Inner().Polling = false
	r.listClaude()
	cmd := r.m.agents.PollNow()
	if cmd == nil {
		r.t.Fatal("no poll started")
	}
	return runCmdBounded(cmd)
}

func (r *cutRig) restartAsked() tea.Cmd {
	r.t.Helper()
	colon(r.m, "restart keen")
	if !r.m.tv.ConfirmOpen() {
		r.t.Fatalf(":restart asked nothing: %q", r.m.notice)
	}
	return pressCmd(r.m, "y")
}

func (r *cutRig) closesKeenDuringTheNextLook() (armed func()) {
	r.t.Helper()
	real, err := exec.LookPath("tmux")
	if err != nil {
		r.t.Fatal(err)
	}
	dir := r.t.TempDir()
	flag, bin := filepath.Join(dir, "armed"), filepath.Join(dir, "tmux")
	script := "#!/bin/sh\ncase \"$*\" in\n*'#{pane_width}x#{pane_height} #{pane_pid}'*)\n\tif [ -e '" + flag + "' ]; then\n\t\trm '" + flag + "'\n\t\t'" + real + "' -L " + r.socket + " kill-session -t =keen\n\tfi;;\nesac\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		r.t.Fatal(err)
	}
	r.desk.TmuxBin = bin
	return func() {
		if err := os.WriteFile(flag, nil, 0o600); err != nil {
			r.t.Fatal(err)
		}
	}
}

func TestALookFromBeforeThePauseDoesNotBringTheOldProcessBack(t *testing.T) {
	realProcesses(t)
	eachCutProgram(t, func(t *testing.T, r *cutRig) {
		r.running()
		late := r.looked()
		r.pauses()
		r.m.Update(late)
		r.standsAlone("after the late look")
		r.beforeTheAnswer(r.presses("w"), func() {
			r.standsAlone("started again")
			r.polls(1)
			r.standsAlone("started again, after a look")
		})
		r.polls(3)
		r.oneOf("after the answer")
	})
}

func TestALookFromBeforeARestartDoesNotBringTheOldProcessBack(t *testing.T) {
	realProcesses(t)
	for _, lands := range []string{"before the answer", "after the answer"} {
		t.Run(lands, func(t *testing.T) {
			eachCutProgram(t, func(t *testing.T, r *cutRig) {
				r.running()
				late := r.looked()
				before := lands == "before the answer"
				r.beforeTheAnswer(r.restartAsked(), func() {
					if before {
						r.m.Update(late)
						r.standsAlone(lands)
					}
				})
				if !before {
					r.m.Update(late)
				}
				if rows := r.rowsOfKeen(); !before && len(rows) != 1 {
					t.Errorf("%s: %d rows, want one", lands, len(rows))
				}
				r.polls(3)
				r.oneOf("after the next looks")
			})
		})
	}
}

func TestAnAgentThatEndsDuringALookIsNotShownBesideItsRecord(t *testing.T) {
	realProcesses(t)
	t.Run("the old process of a restart", func(t *testing.T) {
		eachCutProgram(t, func(t *testing.T, r *cutRig) {
			armed := r.closesKeenDuringTheNextLook()
			r.running()
			r.restartAsked()
			armed()
			r.polls(1)
			r.standsAlone("its process ended during the look")
		})
	})
	t.Run("the new process of a resume", func(t *testing.T) {
		eachCutProgram(t, func(t *testing.T, r *cutRig) {
			armed := r.closesKeenDuringTheNextLook()
			r.pausedRecord()
			r.beforeTheAnswer(r.presses("w"), func() {
				armed()
				r.polls(1)
				r.standsAlone("its process ended during the look")
			})
		})
	})
}
