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
	"github.com/michaelnkr808/arbor/internal/testkit"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

var likeTheBox = map[string][]string{
	"opencode": {strings.Repeat(" ", 23) + "┃  /exit"},
	"grok":     {"  │ ❯ /exit" + strings.Repeat(" ", 66) + "│"},
	"muse":     {"- /exit", "◆ /exit", "❯ /exit", "  /exit"},
	"agy":      {"- /exit", "> /exit", "  /exit"},
}

const typedRoom = 71

func talkFrames(t *testing.T, runtime string, talk []string) map[string]string {
	t.Helper()
	rule, room := strings.Repeat("─", 120), "{typed"+strings.Repeat(" ", typedRoom-7)+"}"
	above := "  Muse Code 1.4.28\n\n" + strings.Join(talk, "\n") + "\n\n"
	switch runtime {
	case "opencode":
		out := map[string]string{}
		for name, from := range map[string]string{"empty": "home-empty-120", "exit": "exit-typed-picked-120", "text": "home-draft-120"} {
			data, err := os.ReadFile(filepath.Join("..", "tmuxdesk", "testdata", "opencode", from+".ansi"))
			if err != nil {
				t.Fatal(err)
			}
			out[name] = strings.Replace(strings.TrimRight(string(data), "\n"), "draft text not sent"+strings.Repeat(" ", 21), "{typed"+strings.Repeat(" ", 33)+"}", 1) + "\x1b[0m"
			for i, line := range talk {
				out[name] += fmt.Sprintf("\x1b[%d;1H%s", i+2, line)
			}
			out[name] += "\x1b[22;27H\x1b[?25h"
		}
		return out
	case "grok":
		bar := "  " + strings.Repeat("─", 76)
		box := "  ╭" + strings.Repeat("─", 74) + "╮\n  │ ❯ " + room + "│\n  ╰" + strings.Repeat("─", 49) + " Grok 4.7 · auto-review ─╯\n\n"
		hints := "  Enter:send  │  Opt+Enter:newline  │  Shift+Tab:mode"
		return map[string]string{"empty": above + box + "  Shift+Tab:mode  │  Ctrl+x:shortcuts", "text": above + box + hints,
			"exit": above + bar + "1─\n    ❯ /exit Quit the application\n" + bar + "\n" + box + hints}
	case "muse":
		box := "── Voice input (⌥ + v to start) " + strings.Repeat("─", 80) + "\n❯ " + room + "\n"
		end := rule + "\n  echo · ~/work · Auto-review"
		return map[string]string{"empty": above + box + end, "text": above + box + end, "exit": above + box + "  /exit  Quit when idle\n" + end}
	}
	box := rule + "\n> " + room + "\n" + rule + "\n"
	return map[string]string{"empty": above + rule + "\n> Auto mode: edits auto-approved (shift+tab to cycle)\n" + rule + "\n? for shortcuts          auto · model",
		"text": above + box + "                         auto · model", "exit": above + box + "> /exit  Exit the CLI\n\n  ↑/↓ Navigate · enter Select\nesc to cancel          auto · model"}
}

func newTalkHost(t *testing.T, runtime string, talk ...string) *deskHost {
	t.Helper()
	frames := t.TempDir()
	for name, frame := range talkFrames(t, runtime, talk) {
		if err := os.WriteFile(filepath.Join(frames, name), []byte(frame), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bin := filepath.Join(t.TempDir(), programs.ByRuntime(runtime).Process())
	if out, err := exec.Command("go", "build", "-o", bin, "../tmuxdesk/testdata/faketalk").CombinedOutput(); err != nil {
		t.Fatalf("building the stand-in: %v %s", err, out)
	}
	h := newDeskHost(t, &fakeHost{}, runtime, "/usr/bin/env", "STANDIN_FRAMES="+frames, bin)
	for deadline := time.Now().Add(10 * time.Second); !strings.Contains(h.screen(), strings.TrimSpace(talk[len(talk)-1])) || runtime == "agy" && !strings.Contains(h.screen(), "? for shortcuts"); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the stand-in shows no conversation:\n%s", h.screen())
		}
	}
	return h
}

func (h *deskHost) stopTalk(runtime string, only bool) (string, error) {
	if runtime != "agy" {
		return stopOwnAgent(context.Background(), h, runtime, deskName, h.pane, h.pid, only)
	}
	ctx := tmuxdesk.WithQuitKeepingText(context.Background())
	if only {
		ctx = tmuxdesk.WithQuitOnlyAtRest(ctx)
	}
	_, try, err := h.d.QuitStarted(ctx, deskName, h.pane, h.pid, programs.ByRuntime(runtime).Quit())
	if err != nil {
		return "", err
	}
	if try.Quit {
		return WasStopped + " with its own /exit", nil
	}
	return WasStopped + ": " + try.Why, nil
}

func eachTalk(t *testing.T, do func(t *testing.T, runtime, line string, only bool)) {
	for runtime, lines := range likeTheBox {
		for _, line := range lines {
			for _, only := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s %q only at rest %v", runtime, strings.TrimSpace(line), only), func(t *testing.T) {
					t.Parallel()
					do(t, runtime, line, only)
				})
			}
		}
	}
}

func TestAnOrdinaryStopWorksWithALineLikeTheBoxAboveIt(t *testing.T) {
	eachTalk(t, func(t *testing.T, runtime, line string, only bool) {
		h := newTalkHost(t, runtime, line)
		stop, err := h.stopTalk(runtime, only)
		if err != nil || stop != WasStopped+" with its own /exit" {
			t.Fatalf("stop %q err %v\n%s", stop, err, h.screen())
		}
	})
}

func TestAStopOnAMovingScreenWithALineLikeTheBoxLeavesTheAgent(t *testing.T) {
	eachTalk(t, func(t *testing.T, runtime, line string, only bool) {
		h := newTalkHost(t, runtime, line)
		h.beforeCommands(true)
		stop, err := h.stopTalk(runtime, only)
		if err == nil || !h.runs() {
			t.Fatalf("stop %q err %v runs %v", stop, err, h.runs())
		}
		if want := "Arbor typed /exit but pressed no Enter: its screen keeps changing, and another line on it looks like its box; clear the /exit in its box"; err.Error() != want {
			t.Errorf("err %q, want %q", err, want)
		}
		if got := h.gotAsMessage(t, []string{""}); got != "" {
			t.Errorf("the agent got %q", got)
		}
	})
}

func TestDeleteEndsAnAgentOnAMovingScreenWithALineLikeTheBox(t *testing.T) {
	for runtime, lines := range likeTheBox {
		t.Run(runtime, func(t *testing.T) {
			t.Parallel()
			h := newTalkHost(t, runtime, lines[0])
			h.beforeCommands(true)
			out, try, err := h.d.QuitStarted(context.Background(), deskName, h.pane, h.pid, programs.ByRuntime(runtime).Quit())
			if err != nil || out != tmuxdesk.Stopped || try.Entered || h.runs() || !strings.Contains(try.Why, "another line on it looks like its box") {
				t.Fatalf("out %v try %+v err %v runs %v", out, try, err, h.runs())
			}
		})
	}
}

func TestTheBackspacesLeaveTextTypedOnWithExitInTheConversation(t *testing.T) {
	for runtime := range likeTheBox {
		t.Run(runtime, func(t *testing.T) {
			t.Parallel()
			h := newTalkHost(t, runtime, "  Type /exit")
			dir := t.TempDir()
			script := fmt.Sprintf(`#!/bin/sh
case "$*" in
*"-l -- /exit"*)
	touch '%[1]s/typed'
	%[2]s
	sleep 0.3 ;;
*arbor-paste-check*)
	if [ -e '%[1]s/looked' ] && [ ! -e '%[1]s/more' ]; then
		touch '%[1]s/more'
		%[3]s
		sleep 0.3
	fi ;;
*capture-pane*)
	[ ! -e '%[1]s/typed' ] || touch '%[1]s/looked' ;;
esac
exec '%[4]s' "$@"
`, dir, h.types("-l 'my draft'"), h.types("-l ' and more'"), h.tmuxBin)
			h.d.TmuxBin = filepath.Join(dir, "tmux")
			testkit.WriteScript(t, h.d.TmuxBin, script)
			stop, err := h.stopTalk(runtime, true)
			if err == nil || !h.runs() {
				t.Fatalf("stop %q err %v runs %v", stop, err, h.runs())
			}
			if _, err := os.Stat(filepath.Join(dir, "more")); err != nil {
				t.Fatal("nothing was typed before the backspaces")
			}
			if want := "Arbor typed /exit, but its box holds other text too; clear the /exit in its box"; err.Error() != want {
				t.Errorf("err %q, want %q", err, want)
			}
			if s := h.screen(); !strings.Contains(s, "my draft/exit and more") {
				t.Errorf("the text was cut:\n%s", s)
			}
		})
	}
}
