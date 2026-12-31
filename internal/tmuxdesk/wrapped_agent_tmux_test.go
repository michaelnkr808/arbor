package tmuxdesk

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

const childScript = "#!/bin/sh\n'%s' \"$@\"\nexit $?\n"

func (r *frontRig) wrapped(script string) string {
	r.t.Helper()
	path := filepath.Join(r.t.TempDir(), r.k.Program)
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		r.t.Fatal(err)
	}
	return path
}

func (r *frontRig) startsAs(program string, env ...string) string {
	r.t.Helper()
	dir := r.t.TempDir()
	args := []string{"respawn-pane", "-k", "-t", r.pane, "-e", "HOME=" + dir}
	for _, e := range env {
		args = append(args, "-e", e)
	}
	r.run(append(args, program)...)
	return dir
}

func TestAFirstMessageReachesACodexBehindAWrapperOrALauncher(t *testing.T) {
	const text = "read the brief, then start"
	launcher := buildLauncher(t, "node")
	eachFrontRig(t, func(t *testing.T, r *frontRig) {
		if r.k.FirstPrompt != programs.PromptTyped {
			t.Skip("its first message goes in as a reply does")
		}
		bin := r.bin
		for name, script := range map[string]string{
			"a wrapper with a child": fmt.Sprintf(childScript, bin),
			"a node launcher":        "#!/bin/sh\nexec '" + launcher + "' '" + bin + "' \"$@\"\n",
		} {
			for way, send := range map[string]func(d *Desk, pane string) error{
				"right after the start": func(d *Desk, _ string) error {
					return d.SendFirstMessage(context.Background(), "keen", text, 20*time.Second)
				},
				"held": func(d *Desk, pane string) error {
					return d.TypeFirstMessage(context.Background(), Target{PaneID: pane, Session: "keen"}, text)
				},
			} {
				t.Run(name+", "+way, func(t *testing.T) {
					r := &frontRig{foundShell: newFoundShell(t), k: r.k, bin: bin}
					r.d.Timeout = 20 * time.Second
					dir := r.startsAs(r.wrapped(script), "HOLDFRONT_SAME_GROUP=1")
					r.waits("an empty box", func() bool {
						typed, found := CodexInputText(r.run("capture-pane", "-p", "-e", "-t", r.pane))
						return found && typed == ""
					})
					if err := send(r.d, r.pane); err != nil {
						t.Fatal(err)
					}
					r.waits("took the message", func() bool { return strings.Contains(took(t, dir), text) })
				})
			}
		}
	})
}

func TestAnAgentBehindAWrapperBelowAShellGetsWhatArborTypes(t *testing.T) {
	const text = "hello from arbor, a short reply"
	eachFrontRig(t, func(t *testing.T, r *frontRig) {
		r.d.Timeout = 20 * time.Second
		r.bin = r.wrapped(fmt.Sprintf(childScript, r.bin))
		agent, dir := r.begin(0)
		target := Target{PaneID: r.pane, Session: "keen", RecordPID: agent.PID, RecordStart: agent.Start}
		if r.k.FirstPrompt == programs.PromptTyped {
			if err := r.d.TypeFirstMessage(context.Background(), target, "read the brief, then start"); err != nil {
				t.Errorf("a first message: %v", err)
			}
			r.waits("took the first message", func() bool { return strings.Contains(took(t, dir), "read the brief, then start") })
		}
		if _, err := r.d.Reply(context.Background(), target, r.k.Program, text); errors.Is(err, ErrNotAgent) {
			t.Fatalf("a reply: %v", err)
		}
		r.waits("took the reply", func() bool { return strings.Contains(took(t, dir), text) })
		r.shellStays()
	})
}

func TestNothingIsTypedIntoAWrapperWhoseAgentHasEnded(t *testing.T) {
	eachFrontRig(t, func(t *testing.T, r *frontRig) {
		if r.k.FirstPrompt != programs.PromptTyped {
			t.Skip("its first message goes in as a reply does")
		}
		dir := r.startsAs(r.wrapped("#!/bin/sh\n'" + r.bin + "' \"$@\"\ntouch \"$HOME/ended\"\nstty sane\nread -r line\necho \"$line\" > \"$HOME/wrapper-got\"\nsleep 60\n"))
		has := func(name string) func() bool {
			return func() bool {
				_, err := os.Stat(filepath.Join(dir, name))
				return err == nil
			}
		}
		r.waits("started", has("codex.pid"))
		data, err := os.ReadFile(filepath.Join(dir, "codex.pid"))
		if err != nil {
			t.Fatal(err)
		}
		pid, err := strconv.Atoi(string(data))
		if err != nil || pid <= 1 {
			t.Fatalf("pid %q: %v", data, err)
		}
		if err := syscall.Kill(pid, syscall.SIGUSR1); err != nil {
			t.Fatal(err)
		}
		r.waits("reads nothing", has("codex.held"))
		if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
			t.Fatal(err)
		}
		r.waits("ended", has("ended"))
		if screen := r.run("capture-pane", "-p", "-t", r.pane); !ComposerVisible(screen) {
			t.Fatalf("its box is not on the screen:\n%s", screen)
		}
		if err := r.d.TypeFirstMessage(context.Background(), Target{PaneID: r.pane, Session: "keen"}, "held"); !errors.Is(err, ErrNotAgent) || errors.Is(err, ErrPasteTried) {
			t.Errorf("a held one: %v", err)
		}
		if err := r.d.SendFirstMessage(context.Background(), "keen", "at the start", time.Second); !errors.Is(err, ErrNotAgent) || errors.Is(err, ErrPasteTried) {
			t.Errorf("one at the start: %v", err)
		}
		time.Sleep(500 * time.Millisecond)
		if has("wrapper-got")() {
			t.Error("the wrapper was typed into")
		}
	})
}

func TestAFirstMessageWhoseEnterFailedCountsAsTyped(t *testing.T) {
	eachFrontRig(t, func(t *testing.T, r *frontRig) {
		if r.k.FirstPrompt != programs.PromptTyped {
			t.Skip("its first message goes in as a reply does")
		}
		r.d.Timeout = 20 * time.Second
		dir := r.startsAs(r.bin)
		r.beforeTyping(2, "exit 1")
		if err := r.d.SendFirstMessage(context.Background(), "keen", "at the start", 20*time.Second); !errors.Is(err, ErrPasteTried) {
			t.Errorf("err = %v", err)
		}
		if got := took(t, dir); strings.Contains(got, "at the start") {
			t.Errorf("it took %q", got)
		}
	})
}
