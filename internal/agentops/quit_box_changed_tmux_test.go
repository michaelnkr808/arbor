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

func (h *deskHost) beforeCommands(moving bool, do ...[2]string) {
	h.t.Helper()
	dir := h.t.TempDir()
	var script strings.Builder
	script.WriteString("#!/bin/sh\n")
	for i, d := range do {
		done := filepath.Join(dir, fmt.Sprintf("done%d", i))
		fmt.Fprintf(&script, "case \"$*\" in\n%s)\n\tif [ ! -e '%s' ]; then\n\t\ttouch '%s'\n%s\n\t\tsleep 0.3\n\tfi ;;\nesac\n", d[0], done, done, d[1])
		h.t.Cleanup(func() {
			if _, err := os.Stat(done); err != nil {
				h.t.Errorf("no command matched %s", d[0])
			}
		})
	}
	if moving {
		fmt.Fprintf(&script, "case \"$*\" in\n*send-keys*) '%s' -L '%s' set-option -p -t '%s' @arbor-paste-check moved ;;\nesac\n", h.tmuxBin, h.d.Socket, h.pane)
	}
	fmt.Fprintf(&script, "exec '%s' \"$@\"\n", h.tmuxBin)
	wrapper := filepath.Join(dir, "tmux")
	testkit.WriteScript(h.t, wrapper, script.String())
	h.d.TmuxBin = wrapper
}

const (
	atExit  = "*send-keys*'-l -- /exit'*"
	atEnter = "*send-keys*Enter*"
	atBack  = "*send-keys*BSpace*"
	atLast  = "*arbor-paste-check*) ;;\n*send-keys*Enter*"
)

func TestAStopLeavesTheAgentWhoseBoxChangedBeforeAKey(t *testing.T) {
	const other, now, clear = "Arbor typed /exit, but its box holds other text too", "Arbor typed /exit, but its box holds something else now", "; clear the /exit in its box"
	for _, runtime := range []string{"opencode", "grok", "muse"} {
		for _, c := range []struct {
			name, box, want string
			do              func(h *deskHost) [][2]string
		}{
			{"text before the backspaces", "my draft/exit and more", other + clear, func(h *deskHost) [][2]string {
				return [][2]string{{atExit, h.types("-l 'my draft'")}, {atBack, h.types("-l ' and more'")}}
			}},
			{"exit replaced before Enter", "my draft", now, func(h *deskHost) [][2]string {
				return [][2]string{{atEnter, h.types("BSpace BSpace BSpace BSpace BSpace", "-l 'my draft'")}}
			}},
			{"exit half removed before Enter", "/ex my words", now, func(h *deskHost) [][2]string {
				return [][2]string{{atEnter, h.types("BSpace BSpace", "-l ' my words'")}}
			}},
			{"text before Enter", "/exit and more", other + clear, func(h *deskHost) [][2]string {
				return [][2]string{{atEnter, h.types("-l ' and more'")}}
			}},
		} {
			for _, moving := range []bool{false, true} {
				for _, only := range []bool{true, false} {
					if !only && (runtime != "opencode" || moving) {
						continue
					}
					t.Run(fmt.Sprintf("%s %s moving %v only at rest %v", runtime, c.name, moving, only), func(t *testing.T) {
						t.Parallel()
						agent := drawnStandIn(t, runtime)
						h := newDeskHost(t, &fakeHost{}, runtime, agent...)
						h.beforeCommands(moving, c.do(h)...)
						stop, err := stopOwnAgent(context.Background(), h, runtime, deskName, h.pane, h.pid, only)
						if !h.runs() || err == nil {
							t.Fatalf("its pane was ended: stop %q err %v", stop, err)
						}
						if err.Error() != c.want {
							t.Errorf("err %q, want %q", err, c.want)
						}
						if s := h.screen(); !strings.Contains(s, c.box) {
							t.Errorf("the box does not hold %q:\n%s", c.box, s)
						}
						if got := h.gotAsMessage(t, agent); got != "" {
							t.Errorf("the agent got %q", got)
						}
					})
				}
			}
		}
	}
}

func TestTheLastTryOnAMovingScreenStillComparesTheBox(t *testing.T) {
	for _, runtime := range []string{"opencode", "grok", "muse"} {
		t.Run(runtime, func(t *testing.T) {
			t.Parallel()
			agent := drawnStandIn(t, runtime)
			h := newDeskHost(t, &fakeHost{}, runtime, agent...)
			h.beforeCommands(true, [2]string{atLast, h.types("-l ' and more'")})
			stop, err := stopOwnAgent(context.Background(), h, runtime, deskName, h.pane, h.pid, true)
			if !h.runs() || err == nil || !strings.Contains(err.Error(), "its box holds other text too") {
				t.Fatalf("stop %q err %v runs %v", stop, err, h.runs())
			}
			if got := h.gotAsMessage(t, agent); got != "" {
				t.Errorf("the agent got %q", got)
			}
		})
	}
}

func TestDeleteSaysWhatIsInTheBoxNow(t *testing.T) {
	for _, runtime := range []string{"opencode", "grok", "muse"} {
		t.Run(runtime, func(t *testing.T) {
			t.Parallel()
			agent := drawnStandIn(t, runtime)
			h := newDeskHost(t, &fakeHost{}, runtime, agent...)
			h.beforeCommands(false, [2]string{atEnter, h.types("BSpace BSpace BSpace BSpace BSpace", "-l 'my draft'")})
			out, try, err := h.d.QuitStarted(context.Background(), deskName, h.pane, h.pid, programs.ByRuntime(runtime).Quit())
			if err != nil || out != tmuxdesk.Stopped || h.runs() || try.Why != "Arbor typed /exit, but its box holds something else now" {
				t.Fatalf("out %v try %+v err %v runs %v", out, try, err, h.runs())
			}
			if got := h.gotAsMessage(t, agent); got != "" {
				t.Errorf("the agent got %q", got)
			}
		})
	}
}
