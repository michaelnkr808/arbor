package agentops

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/testkit"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

type deskHost struct {
	*fakeHost
	t       *testing.T
	d       *tmuxdesk.Desk
	tmuxBin string
	pane    string
	pid     int
	state   string
	asked   int
}

const deskName = "add-b"

func (h *deskHost) QuitBlocked(ctx context.Context, _, _ string, _ int, q programs.Quit) string {
	return h.d.QuitBlocked(ctx, deskName, h.pane, h.pid, q)
}

func (h *deskHost) QuitStartedAgent(ctx context.Context, _, _ string, _ int, q programs.Quit) (string, QuitTry, error) {
	h.asked++
	out, t, err := h.d.QuitStarted(ctx, deskName, h.pane, h.pid, q)
	try := QuitTry{Entered: t.Entered, Quit: t.Quit, Why: t.Why}
	switch {
	case err != nil:
		return "", try, err
	case try.Quit:
		return "quit with its own " + q.Typed, try, nil
	case out == tmuxdesk.Stopped:
		return WasStopped, try, nil
	}
	return "had already ended", try, nil
}

func (h *deskHost) tmux(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, h.tmuxBin, append([]string{"-L", h.d.Socket, "-f", "/dev/null"}, args...)...)
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "TMUX=") && !strings.HasPrefix(e, "TMUX_PANE=") {
			c.Env = append(c.Env, e)
		}
	}
	out, err := c.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func (h *deskHost) runs() bool {
	out, _ := h.tmux("list-panes", "-a", "-F", "#{pane_id}")
	return strings.Contains("\n"+out+"\n", "\n"+h.pane+"\n")
}

func deskStandIn(t *testing.T, runtime string) []string {
	t.Helper()
	abs := func(path string) string {
		full, err := filepath.Abs(filepath.Join("..", "tmuxdesk", "testdata", path))
		if err != nil {
			t.Fatal(err)
		}
		return full
	}
	if runtime == "grok" {
		return []string{"/bin/sh", abs("grok-quit-standin.sh"), filepath.Join(t.TempDir(), "keys.log")}
	}
	bin := filepath.Join(t.TempDir(), programs.ByRuntime(runtime).Process())
	if out, err := exec.Command("go", "build", "-o", bin, "../tmuxdesk/testdata/fake"+runtime).CombinedOutput(); err != nil {
		t.Fatalf("building the stand-in: %v %s", err, out)
	}
	return []string{"/usr/bin/env", "STANDIN_SCREENS=" + abs("opencode"), "STANDIN_START=home-empty-120", bin}
}

func newDeskHost(t *testing.T, h *fakeHost, runtime string, command ...string) *deskHost {
	t.Helper()
	bin, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux is not installed")
	}
	d := tmuxdesk.New()
	d.TmuxBin, d.Socket = bin, fmt.Sprintf("arbor-rest-%d", rand.Intn(1_000_000))
	d.Getenv = func(string) string { return "" }
	d.Timeout, d.PollEvery = 20*time.Second, 50*time.Millisecond
	r := &deskHost{fakeHost: h, t: t, d: d, tmuxBin: bin, state: t.TempDir()}
	t.Cleanup(func() {
		out, _ := r.tmux("list-sessions", "-F", "#{session_name}")
		for _, name := range strings.Fields(out) {
			_, _ = r.tmux("kill-session", "-t", "="+name)
		}
	})
	if out, err := r.tmux("new-session", "-d", "-s", "base", "sleep", "300"); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	args := []string{"new-session", "-d", "-s", deskName, "-x", "120", "-y", "40", "-P", "-F", "#{pane_id}\t#{pane_pid}",
		"-e", "HOME=" + r.state, "-e", "STANDIN_DIR=" + r.state, "-e", "STANDIN_LOG=" + filepath.Join(r.state, "keys.log")}
	out, err := r.tmux(append(args, command...)...)
	if err != nil {
		t.Fatalf("%v %s", err, out)
	}
	pane, pid, _ := strings.Cut(out, "\t")
	r.pane = pane
	if r.pid, err = strconv.Atoi(pid); err != nil {
		t.Fatal(err)
	}
	why := "not read"
	for deadline := time.Now().Add(20 * time.Second); why != ""; time.Sleep(100 * time.Millisecond) {
		if why = r.d.QuitBlocked(context.Background(), deskName, r.pane, r.pid, programs.ByRuntime(runtime).Quit()); why != "" && time.Now().After(deadline) {
			screen, _ := r.tmux("capture-pane", "-p", "-t", r.pane)
			t.Fatalf("the stand-in is not at rest: %s\n%s", why, screen)
		}
	}
	return r
}

func (h *deskHost) beforeKey(nth int, do string) {
	h.t.Helper()
	dir := h.t.TempDir()
	script := fmt.Sprintf(`#!/bin/sh
case "$*" in
*send-keys*)
	echo key >> '%[1]s/keys'
	if [ "$(wc -l < '%[1]s/keys')" -eq %[2]d ]; then
		%[3]s
		sleep 0.3
	fi ;;
esac
exec '%[4]s' "$@"
`, dir, nth, do, h.tmuxBin)
	wrapper := filepath.Join(dir, "tmux")
	testkit.WriteScript(h.t, wrapper, script)
	h.d.TmuxBin = wrapper
	h.t.Cleanup(func() {
		if data, _ := os.ReadFile(filepath.Join(dir, "keys")); strings.Count(string(data), "key") < nth {
			h.t.Errorf("only %q were typed", data)
		}
	})
}

func (h *deskHost) copyMode() string {
	return fmt.Sprintf("'%s' -L '%s' copy-mode -t '%s'", h.tmuxBin, h.d.Socket, h.pane)
}

func (h *deskHost) draft() string {
	return fmt.Sprintf("'%s' -L '%s' send-keys -t '%s' -l 'my draft'", h.tmuxBin, h.d.Socket, h.pane)
}

const (
	inCopyMode = "its pane is in copy mode"
	hasDraft   = "something is already typed in its input box"
)

func TestAStopOnlyAtRestLeavesTheAgentToThePersonWhoTookItsPane(t *testing.T) {
	for _, c := range []struct {
		runtime, name string
		nth           int
		do            func(*deskHost) string
		want          []string
	}{
		{"opencode", "copy mode before /exit", 1, (*deskHost).copyMode, []string{"Arbor did not type /exit: ", inCopyMode}},
		{"opencode", "copy mode before Enter", 2, (*deskHost).copyMode, []string{"Arbor typed /exit but pressed no Enter: ", inCopyMode}},
		{"grok", "copy mode before /exit", 1, (*deskHost).copyMode, []string{"Arbor did not type /exit: ", inCopyMode}},
		{"grok", "copy mode before Enter", 2, (*deskHost).copyMode, []string{"Arbor typed /exit but pressed no Enter: ", inCopyMode}},
		{"grok", "a draft before /exit", 1, (*deskHost).draft, []string{hasDraft}},
		{"muse", "copy mode before /exit", 1, (*deskHost).copyMode, []string{"Arbor did not type /exit: ", inCopyMode}},
		{"muse", "copy mode before Enter", 2, (*deskHost).copyMode, []string{"Arbor typed /exit but pressed no Enter: ", inCopyMode}},
		{"muse", "a draft before /exit", 1, (*deskHost).draft, []string{hasDraft}},
	} {
		t.Run(c.runtime+" "+c.name, func(t *testing.T) {
			t.Parallel()
			h := newDeskHost(t, &fakeHost{}, c.runtime, deskStandIn(t, c.runtime)...)
			h.beforeKey(c.nth, c.do(h))
			stop, err := stopOwnAgent(context.Background(), h, c.runtime, deskName, h.pane, h.pid, true)
			if !h.runs() {
				t.Fatalf("its pane was ended: stop %q err %v", stop, err)
			}
			if err == nil {
				t.Fatalf("no reason: stop %q", stop)
			}
			for _, want := range c.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("err %q lacks %q", err, want)
				}
			}
			if c.want[0] == hasDraft {
				if screen, _ := h.tmux("capture-pane", "-p", "-t", h.pane); !strings.Contains(screen, "my draft") || strings.Contains(screen, "/exit") {
					t.Errorf("the draft was not left as it was:\n%s", screen)
				}
			}
		})
	}
}

func TestAStopAtRestStillStopsAnAgentWhoseExitIsRefusedEveryTime(t *testing.T) {
	for _, runtime := range []string{"opencode", "grok", "muse"} {
		t.Run(runtime, func(t *testing.T) {
			t.Parallel()
			agent := deskStandIn(t, runtime)
			last := len(agent) - 1
			if runtime != "grok" {
				renamed := filepath.Join(t.TempDir(), "launched")
				if err := os.Rename(agent[last], renamed); err != nil {
					t.Fatal(err)
				}
				agent[last] = renamed
			}
			launcher := filepath.Join(t.TempDir(), "launcher.sh")
			if err := os.WriteFile(launcher, []byte("#!/bin/sh\nset -m\n'"+strings.Join(agent, "' '")+"'\ntrue\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			h := newDeskHost(t, &fakeHost{}, runtime, "/bin/sh", launcher)
			_, try, err := h.d.QuitStarted(context.Background(), "another", h.pane, h.pid, programs.ByRuntime(runtime).Quit())
			if err == nil || try.Entered || !h.runs() {
				t.Fatalf("another session's agent: %+v %v", try, err)
			}
			h.beforeKey(1, "true")
			stop, err := stopOwnAgent(context.Background(), h, runtime, deskName, h.pane, h.pid, true)
			if err != nil || stop != WasStopped || h.runs() {
				t.Errorf("stop %q err %v runs %v", stop, err, h.runs())
			}
		})
	}
}

func TestAStopAtRestOfAnAgentThatEndedMeanwhileSaysSo(t *testing.T) {
	for _, runtime := range []string{"opencode", "grok", "muse"} {
		t.Run(runtime, func(t *testing.T) {
			t.Parallel()
			h := newDeskHost(t, &fakeHost{}, runtime, deskStandIn(t, runtime)...)
			h.beforeKey(1, fmt.Sprintf("kill -9 %d", h.pid))
			stop, err := stopOwnAgent(context.Background(), h, runtime, deskName, h.pane, h.pid, true)
			if err != nil || stop != "had already ended" {
				t.Errorf("stop %q err %v", stop, err)
			}
		})
	}
}

func TestAStopAtRestStillEndsAnAgentThatNeverTakesItsExit(t *testing.T) {
	h := newDeskHost(t, &fakeHost{}, "muse", deskStandIn(t, "muse")...)
	until := strconv.FormatInt(time.Now().Add(time.Hour).UnixMilli(), 10)
	if err := os.WriteFile(filepath.Join(h.state, "deaf-until"), []byte(until), 0o644); err != nil {
		t.Fatal(err)
	}
	stop, err := stopOwnAgent(context.Background(), h, "muse", deskName, h.pane, h.pid, true)
	if err != nil || stop != WasStopped || h.runs() {
		t.Errorf("stop %q err %v runs %v", stop, err, h.runs())
	}
}

func TestWOnABusyOpenCodeAgentInCopyModeStillEndsItsPane(t *testing.T) {
	h := newDeskHost(t, &fakeHost{}, "opencode", deskStandIn(t, "opencode")...)
	h.beforeKey(1, h.copyMode())
	stop, err := stopOwnAgent(context.Background(), h, "opencode", deskName, h.pane, h.pid, false)
	if err != nil || stop != WasStopped || h.runs() {
		t.Errorf("stop %q err %v runs %v", stop, err, h.runs())
	}
}

func TestWSaysWhyItLeftAGrokBuildAgentWhosePaneWentIntoCopyMode(t *testing.T) {
	r, _ := grokPauseRig(t, "")
	h := newDeskHost(t, r.h, "grok", deskStandIn(t, "grok")...)
	r.st.host = h
	r.pause(t)
	if !r.st.AgentFoldOpen() {
		t.Fatalf("no question: %q", r.h.notice)
	}
	h.beforeKey(1, h.copyMode())
	r.press(t, "y")
	if h.asked != 1 || !h.runs() || r.h.tree.Get(r.child.ID).Paused {
		t.Fatalf("asked %d runs %v notice %q", h.asked, h.runs(), r.h.notice)
	}
	if !strings.HasPrefix(r.h.notice, "Not paused: ") || !strings.Contains(r.h.notice, "Arbor did not type /exit: "+inCopyMode+"; nothing was stopped") {
		t.Errorf("notice %q", r.h.notice)
	}
}

func TestRestartSaysWhyItLeftAnOpenCodeAgentWhosePaneWentIntoCopyMode(t *testing.T) {
	r := newFoldRig(t, true)
	ocChild(r)
	h := newDeskHost(t, r.h, "opencode", deskStandIn(t, "opencode")...)
	r.st.host = h
	r.h.restartRows = []RestartRow{ocRestartRow(r)}
	r.beginRestart(t)
	h.beforeKey(1, h.copyMode())
	r.press(t, "y")
	if n := r.h.tree.Get(r.child.ID); h.asked != 1 || !h.runs() || len(r.h.resumes) != 0 || n.Paused || n.StoppedByRestart {
		t.Fatalf("asked %d runs %v resumes %v notice %q", h.asked, h.runs(), r.h.resumes, r.h.notice)
	}
	if !strings.Contains(r.h.notice, "Arbor did not type /exit: "+inCopyMode) {
		t.Errorf("notice %q", r.h.notice)
	}
}
