package tmuxdesk

import (
	"context"
	"errors"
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
)

type openCodeRig struct {
	t                *testing.T
	d                *Desk
	tmuxPath, socket string
	bin, screens     string
}

func newOpenCodeRig(t *testing.T) *openCodeRig {
	t.Helper()
	tmuxPath, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("tmux is not installed")
	}
	r := &openCodeRig{t: t, tmuxPath: tmuxPath, socket: fmt.Sprintf("arbor-ocreply-%d", rand.Intn(1_000_000))}
	t.Cleanup(func() { _, _ = r.tmux("kill-server") })
	r.bin = t.TempDir()
	build := exec.Command("go", "build", "-o", filepath.Join(r.bin, "opencode"), "./testdata/fakeopencode")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building the stand-in opencode: %v %s", err, out)
	}
	if r.screens, err = filepath.Abs(filepath.Join("testdata", "opencode")); err != nil {
		t.Fatal(err)
	}
	if out, err := r.tmux("-f", "/dev/null", "new-session", "-d", "-s", "base", "sleep", "300"); err != nil {
		t.Fatalf("starting the server: %v %s", err, out)
	}
	r.d = New()
	r.d.Socket, r.d.TmuxBin = r.socket, tmuxPath
	r.d.Getenv = func(string) string { return "" }
	r.d.Timeout, r.d.StartTimeout = 10*time.Second, 10*time.Second
	r.d.PollEvery, r.d.quitShow, r.d.quitEnd = 50*time.Millisecond, 2*time.Second, 2*time.Second
	return r
}

func (r *openCodeRig) tmux(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, r.tmuxPath, append([]string{"-L", r.socket}, args...)...)
	c.Env = append(cleanEnv(), "TMUX=", "TMUX_PANE=")
	out, err := c.CombinedOutput()
	return string(out), err
}

type openCodeAgent struct {
	r    *openCodeRig
	name string
	pane string
	pid  int
	log  string
}

func (r *openCodeRig) start(name, screen string, env ...string) *openCodeAgent {
	r.t.Helper()
	a := &openCodeAgent{r: r, name: name, log: filepath.Join(r.t.TempDir(), "keys.log")}
	args := []string{"new-session", "-d", "-s", name, "-x", "120", "-y", "40", "-P", "-F", "#{pane_id}\t#{pane_pid}",
		"-e", "STANDIN_SCREENS=" + r.screens, "-e", "STANDIN_START=" + screen, "-e", "STANDIN_LOG=" + a.log}
	for _, e := range env {
		args = append(args, "-e", e)
	}
	out, err := r.tmux(append(args, filepath.Join(r.bin, "opencode"), "--standalone")...)
	if err != nil {
		r.t.Fatalf("starting the stand-in: %v %s", err, out)
	}
	pane, pid, _ := strings.Cut(strings.TrimSpace(out), "\t")
	a.pane = pane
	if a.pid, err = strconv.Atoi(pid); err != nil {
		r.t.Fatal(err)
	}
	want := realOpenCode(r.t, screen)
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		got, _ := r.tmux("capture-pane", "-p", "-t", pane)
		cur, _ := r.tmux("display-message", "-p", "-t", pane, "#{pane_current_command} #{cursor_flag} #{cursor_x} #{cursor_y}")
		f := strings.Fields(cur)
		drawn := len(f) == 4 && f[0] == "opencode" && (want.cursor && f[1] == "1" && f[2] == strconv.Itoa(want.x) && f[3] == strconv.Itoa(want.y) || !want.cursor && f[1] == "0")
		if drawn && strings.TrimRight(got, "\n") == strings.TrimRight(want.plain(), "\n") {
			return a
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("the stand-in never showed %s (%q); last screen:\n%s", screen, cur, got)
		}
	}
}

func (a *openCodeAgent) keys() string {
	b, _ := os.ReadFile(a.log)
	return string(b)
}

func (a *openCodeAgent) waitKeys(want string) string {
	for deadline := time.Now().Add(5 * time.Second); a.keys() != want && time.Now().Before(deadline); {
		time.Sleep(50 * time.Millisecond)
	}
	return a.keys()
}

func (a *openCodeAgent) reply(text string) error {
	_, err := a.r.d.Reply(context.Background(), Target{PaneID: a.pane, Session: a.name}, ProgramOpenCode, text)
	return err
}

var openCodeQuit = programs.ByID(programs.IDOpenCode).Quit()

func TestReplyPastesIntoAnIdleOpenCodeAndPressesEnterOnlyOnceItShows(t *testing.T) {
	r := newOpenCodeRig(t)
	for i, screen := range []string{"pasted-short-120", "pasted-long-120", "pasted-wrap-120"} {
		a := r.start("oc"+strconv.Itoa(i), "home-empty-120")
		text := realOpenCodePaste(t, screen)
		if err := a.reply(text); err != nil {
			t.Fatalf("%s: %v", screen, err)
		}
		if got := a.waitKeys("paste " + text + "\nenter \n"); got != "paste "+text+"\nenter \n" {
			t.Errorf("%s: keys %q", screen, got)
		}
	}
}

func TestReplyTypesNothingIntoOpenCodeUnlessItIsIdleAtAnEmptyBox(t *testing.T) {
	r := newOpenCodeRig(t)
	for i, c := range []struct {
		screen string
		want   error
	}{
		{"home-draft-120", ErrBoxNotEmpty},
		{"palette-120", ErrScreenChanged},
		{"status-dialog-120", ErrScreenChanged},
		{"command-list-120", ErrScreenChanged},
		{"shell-mode-120", ErrScreenChanged},
		{"leader-key-120", ErrScreenChanged},
		{"home-empty-30", ErrScreenChanged},
	} {
		a := r.start("oc"+strconv.Itoa(i), c.screen)
		if c.screen == "home-empty-30" {
			if _, err := r.tmux("resize-window", "-t", a.name, "-x", "30", "-y", "40"); err != nil {
				t.Fatal(err)
			}
		}
		if err := a.reply("hello from arbor, a short reply"); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.screen, err, c.want)
		}
		time.Sleep(300 * time.Millisecond)
		if got := a.keys(); got != "" {
			t.Errorf("%s: keys reached the program: %q", c.screen, got)
		}
	}
}

func TestReplyThatWouldOpenOpenCodesFileListTypesNothing(t *testing.T) {
	r := newOpenCodeRig(t)
	a := r.start("oc", "home-empty-120")
	text := realOpenCodePaste(t, "pasted-at-file-list-120")
	if err := a.reply(text); err == nil || !strings.Contains(err.Error(), "starts with @") {
		t.Errorf("err %v", err)
	}
	if _, err := r.d.ReplyMessage(context.Background(), Target{PaneID: a.pane, Session: a.name}, ProgramOpenCode, "first line\n"+text); err == nil || !strings.Contains(err.Error(), "starts with @") {
		t.Errorf("message err %v", err)
	}
	time.Sleep(300 * time.Millisecond)
	if got := a.keys(); got != "" {
		t.Errorf("keys reached the program: %q", got)
	}
}

func TestAMessageOfSeveralLinesGoesIntoOpenCodeAfterATurnAndEnterOnlyOnceItShows(t *testing.T) {
	r := newOpenCodeRig(t)
	for i, screen := range []string{"pasted-three-lines-120", "pasted-two-lines-120", "pasted-two-long-lines-120"} {
		a := r.start("oc"+strconv.Itoa(i), "session-idle-120")
		text := realOpenCodePaste(t, screen)
		if _, err := r.d.ReplyMessage(context.Background(), Target{PaneID: a.pane, Session: a.name}, ProgramOpenCode, text); err != nil {
			t.Fatalf("%s: %v", screen, err)
		}
		if got := a.waitKeys("paste " + text + "\nenter \n"); got != "paste "+text+"\nenter \n" {
			t.Errorf("%s: keys %q", screen, got)
		}
	}
}

func TestAMessageOfSeveralLinesIsLeftUnsentWhenOpenCodeShowsAnotherStandIn(t *testing.T) {
	r := newOpenCodeRig(t)
	a := r.start("oc", "session-idle-120")
	text := realOpenCodePaste(t, "pasted-three-lines-120") + "\nand a fourth"
	_, err := r.d.ReplyMessage(context.Background(), Target{PaneID: a.pane, Session: a.name}, ProgramOpenCode, text)
	if !errors.Is(err, ErrLeftInBox) {
		t.Errorf("err %v", err)
	}
	if got := a.waitKeys("paste " + text + "\n"); got != "paste "+text+"\n" {
		t.Errorf("keys %q", got)
	}
}

func TestReplyNeverSendsOpenCodeItsOwnQuitWord(t *testing.T) {
	r := newOpenCodeRig(t)
	a := r.start("oc", "home-empty-120")
	for _, w := range []string{"exit", " quit ", ":q"} {
		if err := a.reply(w); err == nil || !strings.Contains(err.Error(), "would quit OpenCode") {
			t.Errorf("%q: %v", w, err)
		}
	}
	if got := a.keys(); got != "" {
		t.Errorf("keys reached the program: %q", got)
	}
}

func TestReplyTypesNothingIntoAnOpenCodePaneInCopyMode(t *testing.T) {
	r := newOpenCodeRig(t)
	a := r.start("oc", "home-empty-120")
	if _, err := r.tmux("copy-mode", "-t", a.pane); err != nil {
		t.Fatal(err)
	}
	if err := a.reply("hello from arbor, a short reply"); !errors.Is(err, ErrPaneInMode) {
		t.Errorf("err %v", err)
	}
	if got := a.keys(); got != "" {
		t.Errorf("keys reached the program: %q", got)
	}
}

func TestDeleteTypesOpenCodesExitAndPressesEnterOnlyWhenItIsPicked(t *testing.T) {
	r := newOpenCodeRig(t)
	a := r.start("oc", "home-empty-120")
	out, try, err := r.d.QuitStarted(context.Background(), a.name, a.pane, a.pid, openCodeQuit)
	if err != nil || !try.Entered || !try.Quit || try.Why != "" || out != AlreadyGone {
		t.Fatalf("quit = %v %+v %v", out, try, err)
	}
	if got := a.keys(); got != typedExit+"enter /exit\n" {
		t.Errorf("keys %q", got)
	}
}

func TestDeleteTakesBackOpenCodesExitWhenAnotherCommandIsPicked(t *testing.T) {
	r := newOpenCodeRig(t)
	a := r.start("oc", "home-empty-120", "STANDIN_EXIT_SCREEN=command-list-second-picked-120")
	try := r.d.tryQuit(context.Background(), a.name, a.pane, a.pid, openCodeQuit)
	if try.Entered || try.Why != "Arbor took back the /exit it typed, as its list of commands did not have it picked" {
		t.Fatalf("%+v", try)
	}
	want := typedExit + strings.Repeat("key DEL\n", 5)
	if got := a.waitKeys(want); got != want {
		t.Errorf("keys %q", got)
	}
	if out, err := r.d.StopStarted(context.Background(), a.name, a.pane, a.pid); err != nil || out != Stopped {
		t.Errorf("stop %v %v", out, err)
	}
}

func TestDeleteEndsOpenCodesPaneWhenItStaysAfterItsExit(t *testing.T) {
	r := newOpenCodeRig(t)
	a := r.start("oc", "home-empty-120", "STANDIN_STAY=1")
	out, try, err := r.d.QuitStarted(context.Background(), a.name, a.pane, a.pid, openCodeQuit)
	if err != nil || !try.Entered || try.Quit || out != Stopped {
		t.Fatalf("quit = %v %+v %v", out, try, err)
	}
	if got := a.keys(); got != typedExit+"enter /exit\n" {
		t.Errorf("keys %q", got)
	}
}

func TestDeleteTypesNothingIntoOpenCodeUnlessItIsIdleAtAnEmptyBox(t *testing.T) {
	r := newOpenCodeRig(t)
	for i, c := range []struct{ screen, why string }{
		{"home-draft-120", "something is already typed in its input box"},
		{"palette-120", "its input box is not on screen"},
		{"status-dialog-120", "a list or dialog is open over its input box"},
		{"leader-key-120", "it is waiting for the rest of a key"},
		{"shell-mode-120", "its input box is not on screen"},
	} {
		a := r.start("oc"+strconv.Itoa(i), c.screen)
		out, try, err := r.d.QuitStarted(context.Background(), a.name, a.pane, a.pid, openCodeQuit)
		if err != nil || out != Stopped || try.Entered || try.Why != "Arbor did not type /exit: "+c.why {
			t.Errorf("%s: %v %+v %v", c.screen, out, try, err)
		}
		if got := a.keys(); got != "" {
			t.Errorf("%s: keys reached the program: %q", c.screen, got)
		}
	}
}
