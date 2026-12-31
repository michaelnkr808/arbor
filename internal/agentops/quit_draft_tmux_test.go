package agentops

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func drawnStandIn(t *testing.T, runtime string) []string {
	t.Helper()
	if runtime != "opencode" {
		return deskStandIn(t, runtime)
	}
	screens, err := filepath.Abs(filepath.Join("..", "tmuxdesk", "testdata", "opencode"))
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), programs.ByRuntime(runtime).Process())
	if out, err := exec.Command("go", "build", "-o", bin, "../tmuxdesk/testdata/fakeopencodebox").CombinedOutput(); err != nil {
		t.Fatalf("building the stand-in: %v %s", err, out)
	}
	return []string{"/usr/bin/env", "STANDIN_SCREENS=" + screens, bin}
}

func (h *deskHost) types(keys ...string) string {
	parts := []string{}
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("'%s' -L '%s' send-keys -t '%s' %s", h.tmuxBin, h.d.Socket, h.pane, k))
	}
	return strings.Join(parts, "\n")
}

func (h *deskHost) screen() string {
	out, _ := h.tmux("capture-pane", "-p", "-t", h.pane)
	return out
}

func (h *deskHost) sent(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(filepath.Dir(h.d.TmuxBin), "keys"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestAStopAtRestSeesADraftThatRepeatsThePlaceholder(t *testing.T) {
	for _, runtime := range []string{"opencode", "grok", "muse"} {
		for _, draft := range []string{"A", "As", "Ask", "Ask anything", "my draft"} {
			t.Run(runtime+" "+draft, func(t *testing.T) {
				t.Parallel()
				h := newDeskHost(t, &fakeHost{}, runtime, drawnStandIn(t, runtime)...)
				h.beforeKey(1, h.types("-l '"+draft+"'"))
				stop, err := stopOwnAgent(context.Background(), h, runtime, deskName, h.pane, h.pid, true)
				if !h.runs() || err == nil {
					t.Fatalf("its pane was ended: stop %q err %v", stop, err)
				}
				if !strings.Contains(err.Error(), "Arbor took back the /exit it typed: "+hasDraft) {
					t.Errorf("err %q", err)
				}
				if s := h.screen(); !strings.Contains(s, draft) || strings.Contains(s, "/exit") {
					t.Errorf("the draft was not left as it was:\n%s", s)
				}
			})
		}
	}
}

func TestAStopAtRestLeavesTextTypedAfterItsExit(t *testing.T) {
	for _, runtime := range []string{"opencode", "grok", "muse"} {
		t.Run(runtime, func(t *testing.T) {
			t.Parallel()
			h := newDeskHost(t, &fakeHost{}, runtime, drawnStandIn(t, runtime)...)
			h.beforeKey(1, "( sleep 0.7\n"+h.types("-l ' and my words'")+"\n) >/dev/null 2>&1 &")
			h.d.PollEvery = 1500 * time.Millisecond
			stop, err := stopOwnAgent(context.Background(), h, runtime, deskName, h.pane, h.pid, true)
			if !h.runs() || err == nil {
				t.Fatalf("its pane was ended: stop %q err %v", stop, err)
			}
			if want := "Arbor typed /exit, but its box holds other text too; clear the /exit in its box"; !strings.Contains(err.Error(), want) {
				t.Errorf("err %q lacks %q", err, want)
			}
			if s := h.screen(); !strings.Contains(s, "/exit and my words") {
				t.Errorf("the text was not left as it was:\n%s", s)
			}
			if got := h.sent(t); strings.Count(got, "key") != 1 {
				t.Errorf("keys were sent after /exit: %q", got)
			}
		})
	}
}

func TestAStopAtRestSaysThatItsExitIsStillInTheBox(t *testing.T) {
	for _, runtime := range []string{"opencode", "grok", "muse"} {
		t.Run(runtime, func(t *testing.T) {
			t.Parallel()
			h := newDeskHost(t, &fakeHost{}, runtime, drawnStandIn(t, runtime)...)
			h.beforeKey(2, h.copyMode())
			_, err := stopOwnAgent(context.Background(), h, runtime, deskName, h.pane, h.pid, true)
			if err == nil || !h.runs() || !strings.Contains(err.Error(), "Arbor typed /exit but pressed no Enter: "+inCopyMode+"; clear the /exit in its box") {
				t.Fatalf("err %v runs %v", err, h.runs())
			}
		})
	}
}

func TestAStopAtRestNamesACopyModeThatWasLeftAgain(t *testing.T) {
	for _, runtime := range []string{"opencode", "grok", "muse"} {
		t.Run(runtime, func(t *testing.T) {
			t.Parallel()
			h := newDeskHost(t, &fakeHost{}, runtime, drawnStandIn(t, runtime)...)
			h.beforeKey(1, "true")
			wrapper, err := os.ReadFile(h.d.TmuxBin)
			if err != nil {
				t.Fatal(err)
			}
			leaves := fmt.Sprintf("%s\n'%s' \"$@\"\nsaid=$?\n'%s' -L '%s' send-keys -t '%s' -X cancel\nexit $said\n", h.copyMode(), h.tmuxBin, h.tmuxBin, h.d.Socket, h.pane)
			script := strings.Replace(string(wrapper), "true\n", leaves, 1)
			if script == string(wrapper) {
				t.Fatal("the wrapper has another form")
			}
			if err := os.WriteFile(h.d.TmuxBin, []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			stop, err := stopOwnAgent(context.Background(), h, runtime, deskName, h.pane, h.pid, true)
			if err == nil || !h.runs() || !strings.Contains(err.Error(), "Arbor did not type /exit: "+inCopyMode) {
				t.Fatalf("stop %q err %v runs %v", stop, err, h.runs())
			}
		})
	}
}

func TestAStopAtRestLooksAtThePaneAgainWhenItsScreenCannotBeRead(t *testing.T) {
	for _, runtime := range []string{"opencode", "grok", "muse"} {
		t.Run(runtime, func(t *testing.T) {
			t.Parallel()
			h := newDeskHost(t, &fakeHost{}, runtime, drawnStandIn(t, runtime)...)
			wrapper := filepath.Join(t.TempDir(), "tmux")
			script := fmt.Sprintf("#!/bin/sh\ncase \"$*\" in\n*capture-pane*)\n%s\nexit 1 ;;\nesac\nexec '%s' \"$@\"\n", h.copyMode(), h.tmuxBin)
			if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			h.d.TmuxBin = wrapper
			_, try, err := h.d.QuitStarted(tmuxdesk.WithQuitOnlyAtRest(context.Background()), deskName, h.pane, h.pid, programs.ByRuntime(runtime).Quit())
			if err == nil || !h.runs() || try.Why != "Arbor did not type /exit: "+inCopyMode {
				t.Fatalf("try %+v err %v runs %v", try, err, h.runs())
			}
		})
	}
}

func TestAMuseTryThatTypesNothingKeepsWhatTheFirstOneDid(t *testing.T) {
	h := newDeskHost(t, &fakeHost{}, "muse", deskStandIn(t, "muse")...)
	h.beforeKey(1, h.types("-l 'my draft'"))
	_, err := stopOwnAgent(context.Background(), h, "muse", deskName, h.pane, h.pid, true)
	if err == nil || !h.runs() || strings.Contains(err.Error(), "did not type") || !strings.Contains(err.Error(), "Arbor took back the /exit it typed: "+hasDraft) {
		t.Fatalf("err %v runs %v", err, h.runs())
	}
}
