package app

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/programs"
)

const handReply = "hello from arbor, a short reply"

func eachDrawnProgram(t *testing.T, run func(t *testing.T, r *foundRig, took func() string)) {
	t.Helper()
	data, err := filepath.Abs(filepath.Join("..", "tmuxdesk", "testdata"))
	if err != nil {
		t.Fatal(err)
	}
	eachRealProgram(t, func(t *testing.T, r *foundRig) {
		source := map[string]string{programs.IDCodex: "fakecodex", programs.IDOpenCode: "fakeopencode", programs.IDGrok: "fakegrok", programs.IDAntigravity: "fakeagy", programs.IDMuse: "fakemuse"}[r.k.ID]
		state, bin, wrapper := t.TempDir(), filepath.Join(t.TempDir(), r.k.Process()), filepath.Join(t.TempDir(), r.k.Process())
		if out, err := exec.Command("go", "build", "-o", bin, "../tmuxdesk/testdata/"+source).CombinedOutput(); err != nil {
			t.Fatalf("building the stand-in: %v %s", err, out)
		}
		args := ""
		if r.k.ID == programs.IDGrok {
			args = fmt.Sprintf("'%s/grok/idle-empty.txt' '%s/keys.log' 1h", data, state)
		}
		tmux, err := exec.LookPath("tmux")
		if err != nil {
			t.Fatal(err)
		}
		script := fmt.Sprintf("#!/bin/sh\n'%s' -L '%s' resize-window -t \"$TMUX_PANE\" -x 120 -y 40\nexport HOME='%s' STANDIN_DIR='%s' STANDIN_AGY='%s/agy' STANDIN_LOG='%s/keys.log' STANDIN_SCREENS='%s/opencode' STANDIN_START=home-empty-120\nexec '%s' %s \"$@\"\n",
			tmux, r.socket, state, state, state, state, data, bin, args)
		if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		r.bin = wrapper
		run(t, r, func() string {
			all := ""
			_ = filepath.WalkDir(state, func(path string, e os.DirEntry, err error) error {
				if err == nil && !e.IsDir() {
					data, _ := os.ReadFile(path)
					all += string(data)
				}
				return nil
			})
			return strings.NewReplacer("\"", "", "\n", "").Replace(all)
		})
	})
}

func (r *foundRig) shellReadsLines() {
	r.t.Helper()
	tty, err := os.OpenFile(r.tmux("display-message", "-p", "-t", r.pane, "#{pane_tty}"), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		r.t.Fatal(err)
	}
	defer tty.Close()
	sane := exec.Command("stty", "sane")
	sane.Stdin = tty
	if out, err := sane.CombinedOutput(); err != nil {
		r.t.Fatalf("stty sane: %v %s", err, out)
	}
}

func (r *foundRig) replies() {
	r.t.Helper()
	r.until("its reply box", func() bool {
		r.point()
		r.press("r")
		return r.m.agents.Inner().Answer.Reply.Open
	})
	r.m.notice = ""
	_ = oneScreenText(r.m)
	_, cmd := r.m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(handReply)})
	r.settle(cmd)
	_ = oneScreenText(r.m)
	r.press("enter")
}

func TestRReachesAProgramStartedAgainByHandOnceTheOneOnRecordIsGone(t *testing.T) {
	for name, closed := range map[string]bool{"with Arbor closed": true, "between two looks": false} {
		t.Run(name, func(t *testing.T) {
			eachDrawnProgram(t, func(t *testing.T, r *foundRig, took func() string) {
				if closed {
					r.endedRecord()
					r.start("/bin/sh", "-i")
					time.Sleep(300 * time.Millisecond)
					r.freshInShell(0)
					r.open()
				} else {
					_, agent := r.heldBelow()
					if err := syscall.Kill(agent, syscall.SIGKILL); err != nil {
						t.Fatal(err)
					}
					r.until("the shell's prompt", func() bool { return !r.runs(agent) && r.front() != r.k.Process() })
					r.tmux("send-keys", "-R", "-t", r.pane)
					r.shellReadsLines()
					r.freshInShell(agent)
				}
				r.replies()
				for deadline := time.Now().Add(5 * time.Second); !strings.Contains(took(), handReply); time.Sleep(50 * time.Millisecond) {
					if time.Now().After(deadline) {
						t.Fatalf("it took %q; notice %q", took(), r.m.notice)
					}
				}
				r.shellStays()
			})
		})
	}
}

func TestRNeverTypesIntoTheProgramInFrontOfAStoppedOne(t *testing.T) {
	eachDrawnProgram(t, func(t *testing.T, r *foundRig, took func() string) {
		_, agent := r.heldBelow()
		if err := syscall.Kill(-agent, syscall.SIGSTOP); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = syscall.Kill(-agent, syscall.SIGKILL) })
		r.until("the shell's prompt", func() bool { return r.front() != r.k.Process() })
		r.shellReadsLines()
		r.freshInShell(agent)
		r.replies()
		if !strings.Contains(r.m.notice, "not the agent Arbor has on record") {
			t.Errorf("r says %q", r.m.notice)
		}
		time.Sleep(300 * time.Millisecond)
		if strings.Contains(took(), handReply) {
			t.Errorf("the other one took %q", took())
		}
	})
}
