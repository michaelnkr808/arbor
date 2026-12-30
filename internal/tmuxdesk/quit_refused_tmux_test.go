package tmuxdesk

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func eachQuitRig(t *testing.T, run func(t *testing.T, r *frontRig)) {
	eachFrontRig(t, func(t *testing.T, r *frontRig) {
		if !r.k.Quit().Set() {
			t.Skip("Arbor types no quit into it")
		}
		r.d.Timeout = 20 * time.Second
		run(t, r)
	})
}

func (r *frontRig) readyToQuit() {
	r.t.Helper()
	r.waits("ready to quit", func() bool {
		why, ok := r.d.quitCheck(context.Background(), r.pane, r.k.Quit())
		return ok && why == ""
	})
}

func TestNoQuitGoesToTheShellAWrapperOpensWhenTheAgentEndsAfterTheLook(t *testing.T) {
	eachQuitRig(t, func(t *testing.T, r *frontRig) {
		ctx, dir := context.Background(), t.TempDir()
		shell := r.run("display-message", "-p", "-t", r.pane, "#{pane_current_command}")
		script := filepath.Join(dir, "wrap.sh")
		body := fmt.Sprintf("#!/bin/sh\nexport HOME='%[1]s' STANDIN_DIR='%[1]s' STANDIN_AGY='%[1]s/agy' STANDIN_LOG='%[1]s/keys.log'\n'%[2]s' %[3]s\nstty sane\nPS1='%[4]s' exec %[5]s -i\n", dir, r.bin, r.args, keysPrompt, shell)
		if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		r.run("respawn-pane", "-k", "-t", r.pane, script)
		own, err := r.d.PanePID(ctx, r.pane)
		if err != nil {
			t.Fatal(err)
		}
		r.readyToQuit()
		agent := r.d.readerIn(ctx, r.pane, r.k).pid
		if agent <= 1 || agent == own {
			t.Fatalf("the agent is %d in pane process %d", agent, own)
		}
		t.Cleanup(func() { _ = syscall.Kill(agent, syscall.SIGKILL) })
		wrapper := filepath.Join(dir, "tmux")
		hook := fmt.Sprintf(`#!/bin/sh
case "$*" in
*capture-pane*)
	if [ ! -e '%[1]s/looked' ]; then
		'%[2]s' "$@" > '%[1]s/looked'
		kill -s KILL %[3]d
		n=0
		while [ $n -lt 200 ]; do
			case "$(ps -o args= -p %[4]d)" in *wrap.sh*) ;; *) break ;; esac
			n=$((n + 1))
			sleep 0.05
		done
		sleep 0.5
		cat '%[1]s/looked'
		exit 0
	fi ;;
esac
exec '%[2]s' "$@"
`, dir, r.d.TmuxBin, agent, own)
		if err := os.WriteFile(wrapper, []byte(hook), 0o755); err != nil {
			t.Fatal(err)
		}
		r.d.TmuxBin = wrapper
		try := r.d.tryQuit(ctx, "keen", r.pane, own, r.k.Quit())
		if try.Entered || try.Why != "Arbor did not type /exit: its program has already ended" {
			t.Errorf("try %+v", try)
		}
		if front := r.run("display-message", "-p", "-t", r.pane, "#{pane_pid} #{pane_current_command}"); front != strconv.Itoa(own)+" "+shell {
			t.Errorf("no shell took over: %q", front)
		}
	})
}

func TestARefusedQuitNamesTheLauncherInFront(t *testing.T) {
	eachQuitRig(t, func(t *testing.T, r *frontRig) {
		launcher := filepath.Join(t.TempDir(), r.k.Process())
		if err := os.WriteFile(launcher, []byte("#!/bin/sh\n'"+r.bin+"' \"$@\"\ntrue\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		r.bin = launcher
		agent, _ := r.begin(0)
		t.Cleanup(func() { _ = syscall.Kill(agent.PID, syscall.SIGKILL) })
		r.readyToQuit()
		front := r.run("display-message", "-p", "-t", r.pane, "#{pane_current_command}")
		if front == r.k.Process() {
			t.Fatalf("tmux names %q itself", front)
		}
		try := r.d.tryQuitAt(context.Background(), quitAim{name: "keen", pane: r.pane, pid: agent.PanePID, found: agent, kind: r.k}, r.k.Quit())
		if want := "Arbor did not type /exit: tmux names " + front + ", not " + r.k.Name + ", as the program in front in its pane"; try.Entered || try.Why != want {
			t.Errorf("try %+v, want %q", try, want)
		}
	})
}

func TestARefusedQuitKeySaysThatThePaneIsInCopyMode(t *testing.T) {
	for nth, want := range map[int]string{
		1: "Arbor did not type /exit: its pane is in copy mode",
		2: "Arbor typed /exit but pressed no Enter: its pane is in copy mode",
	} {
		r := newQuitRig(t, "")
		f := &foundShell{t: t, d: r.d}
		f.beforeTyping(nth, fmt.Sprintf("'%s' -L '%s' copy-mode -t %s", r.d.TmuxBin, r.d.Socket, r.pane))
		if try := r.d.tryQuit(context.Background(), "kid", r.pane, r.pid, agyQuit); try.Entered || try.Why != want {
			t.Errorf("before key %d: %+v, want %q", nth, try, want)
		}
		if strings.Contains(r.entered(), "enter") {
			t.Errorf("before key %d: it took %q", nth, r.entered())
		}
	}
}
