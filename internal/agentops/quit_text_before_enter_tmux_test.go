package agentops

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/testkit"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func (h *deskHost) gotAsMessage(t *testing.T, agent []string) string {
	t.Helper()
	var all strings.Builder
	for _, path := range []string{filepath.Join(h.state, "got"), filepath.Join(h.state, "keys.log"), agent[len(agent)-1]} {
		data, err := os.ReadFile(path)
		if err != nil || !strings.HasSuffix(path, "keys.log") && !strings.HasSuffix(path, "got") {
			continue
		}
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasSuffix(path, "got") && line != "" || strings.HasPrefix(line, "enter ") {
				all.WriteString(line + "\n")
			}
		}
	}
	return all.String()
}

func TestTextTypedBetweenExitAndItsEnterIsNotSent(t *testing.T) {
	for _, runtime := range []string{"opencode", "grok", "muse"} {
		for _, only := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s only at rest %v", runtime, only), func(t *testing.T) {
				t.Parallel()
				agent := drawnStandIn(t, runtime)
				h := newDeskHost(t, &fakeHost{}, runtime, agent...)
				h.beforeKey(2, h.types("-l 'my draft'"))
				stop, err := stopOwnAgent(context.Background(), h, runtime, deskName, h.pane, h.pid, only)
				if !h.runs() || err == nil {
					t.Fatalf("its pane was ended: stop %q err %v, it got %q", stop, err, h.gotAsMessage(t, agent))
				}
				if want := "Arbor typed /exit, but its box holds other text too; clear the /exit in its box"; err.Error() != want {
					t.Errorf("err %q, want %q", err, want)
				}
				if s := h.screen(); !strings.Contains(s, "/exitmy draft") {
					t.Errorf("the draft was not left as it was:\n%s", s)
				}
				if got := h.gotAsMessage(t, agent); got != "" {
					t.Errorf("the agent got %q", got)
				}
			})
		}
	}
}

func TestDeleteSendsNoTextTypedBetweenExitAndItsEnter(t *testing.T) {
	for _, runtime := range []string{"opencode", "grok", "muse"} {
		t.Run(runtime, func(t *testing.T) {
			t.Parallel()
			agent := drawnStandIn(t, runtime)
			h := newDeskHost(t, &fakeHost{}, runtime, agent...)
			h.beforeKey(2, h.types("-l 'my draft'"))
			out, try, err := h.d.QuitStarted(context.Background(), deskName, h.pane, h.pid, programs.ByRuntime(runtime).Quit())
			if err != nil || out != tmuxdesk.Stopped || try.Entered || h.runs() {
				t.Fatalf("out %v try %+v err %v runs %v", out, try, err, h.runs())
			}
			if try.Why != "Arbor typed /exit, but its box holds other text too" {
				t.Errorf("why %q", try.Why)
			}
			if got := h.gotAsMessage(t, agent); got != "" {
				t.Errorf("the agent got %q", got)
			}
		})
	}
}

func TestAScreenThatNeverStandsStillStillTakesItsExit(t *testing.T) {
	for _, runtime := range []string{"opencode", "grok", "muse"} {
		t.Run(runtime, func(t *testing.T) {
			t.Parallel()
			agent := drawnStandIn(t, runtime)
			h := newDeskHost(t, &fakeHost{}, runtime, agent...)
			wrapper := filepath.Join(t.TempDir(), "tmux")
			script := fmt.Sprintf("#!/bin/sh\ncase \"$*\" in\n*send-keys*Enter*)\n\techo moved >> '%s'\n\t'%s' -L '%s' set-option -p -t '%s' @arbor-paste-check moved ;;\nesac\nexec '%s' \"$@\"\n",
				filepath.Join(h.state, "moved"), h.tmuxBin, h.d.Socket, h.pane, h.tmuxBin)
			testkit.WriteScript(t, wrapper, script)
			h.d.TmuxBin = wrapper
			stop, err := stopOwnAgent(context.Background(), h, runtime, deskName, h.pane, h.pid, true)
			if err != nil || stop != WasStopped+" with its own /exit" {
				t.Fatalf("stop %q err %v", stop, err)
			}
			if moved, _ := os.ReadFile(filepath.Join(h.state, "moved")); strings.Count(string(moved), "moved") < 2 {
				t.Errorf("Enter was tried %q", moved)
			}
			if got := h.gotAsMessage(t, agent); got != "" && got != "enter /exit\n" {
				t.Errorf("the agent got %q", got)
			}
		})
	}
}
