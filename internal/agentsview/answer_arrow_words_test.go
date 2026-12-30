package agentsview

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestAnAnswerRefusedAfterItsArrowSaysTheArrowWentIn(t *testing.T) {
	agent := filepath.Join(t.TempDir(), "claude")
	if out, err := exec.Command("go", "build", "-o", agent, "../tmuxdesk/testdata/fakeframes").CombinedOutput(); err != nil {
		t.Fatalf("building the stand-in: %v %s", err, out)
	}
	for name, c := range map[string]struct{ does, why string }{
		"copy mode after the arrow": {"'TMUX' \"$1\" \"$2\" \"$3\" copy-mode -t PANE", "copy mode (press q there)"},
		"ended after the arrow":     {"kill -KILL PID; sleep 0.5", "not running the agent any more"},
		"stopped after the arrow":   {"kill -STOP PID; sleep 0.5", "stopped and reads nothing until it is continued"},
	} {
		t.Run(name, func(t *testing.T) {
			bin, socket, run := wTmux(t)
			dir := t.TempDir()
			line := fmt.Sprintf("'%s' '%s/keys' 1h reads", agent, dir)
			for i, arg := range []string{trustOnNo, "\x1b[A", trustOnYes, "\r", trustOnYes} {
				if i%2 == 0 {
					path := filepath.Join(dir, strconv.Itoa(i))
					if err := os.WriteFile(path, []byte(arg), 0o600); err != nil {
						t.Fatal(err)
					}
					arg = path
				}
				line += " '" + arg + "'"
			}
			script := filepath.Join(dir, "run.sh")
			if err := os.WriteFile(script, []byte(line+"\nexec sleep 600\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			pane := run("new-session", "-d", "-s", "ag", "-x", "100", "-y", "40", "-P", "-F", "#{pane_id}", "/bin/sh "+script)
			pid := 0
			for deadline := time.Now().Add(20 * time.Second); pid <= 1; time.Sleep(20 * time.Millisecond) {
				data, _ := os.ReadFile(filepath.Join(dir, "keys.pid"))
				pid, _ = strconv.Atoi(string(data))
				if time.Now().After(deadline) {
					t.Fatal("the stand-in did not start")
				}
			}
			time.Sleep(200 * time.Millisecond)
			wrapper := filepath.Join(dir, "tmux")
			before := strings.NewReplacer("TMUX", bin, "PANE", pane, "PID", strconv.Itoa(pid)).Replace(c.does)
			if err := os.WriteFile(wrapper, []byte(fmt.Sprintf("#!/bin/sh\ncase \"$*\" in *\"send-keys -t \"*\" Enter\"*) %s ;; esac\nexec '%s' \"$@\"\n", before, bin)), 0o700); err != nil {
				t.Fatal(err)
			}
			d := tmuxdesk.New()
			d.TmuxBin, d.Socket, d.EnterDelay, d.Timeout = wrapper, socket, 200*time.Millisecond, 20*time.Second
			d.Getenv = func(string) string { return "" }
			screen, err := d.CapturePaneByID(context.Background(), pane, 60)
			if err != nil {
				t.Fatal(err)
			}
			p := tmuxdesk.ParsePrompt(screen)
			p.PaneID = pane
			if !p.Answerable() {
				t.Fatalf("no question is read:\n%s", screen)
			}
			_, err = d.AnswerChoice(context.Background(), tmuxdesk.Target{PaneID: pane, Session: "ag", PID: pid}, p, 1)
			if took, _ := os.ReadFile(filepath.Join(dir, "keys")); string(took) != "\x1b[A" {
				t.Errorf("the agent took %q", took)
			}
			r := newAnswerRig(t, permScreen)
			r.s.Update(AnswerDoneMsg{Name: "ag", Err: err, pane: pane})
			for where, text := range map[string]string{"the notice": r.h.notice, "the list of an answer to several": allFailure(err)} {
				if !strings.Contains(text, "an arrow key went in, but Enter was not pressed") || !strings.Contains(text, c.why) || strings.Contains(text, "nothing was typed") {
					t.Errorf("%s: %q", where, text)
				}
			}
		})
	}
}
