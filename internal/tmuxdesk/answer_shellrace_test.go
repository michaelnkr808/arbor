package tmuxdesk

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

type shellRace struct {
	t      *testing.T
	tmux   string
	socket string
	bin    string
	d      *Desk
	n      int
}

func newShellRace(t *testing.T) *shellRace {
	t.Helper()
	tmuxBin, err := exec.LookPath("tmux")
	if err != nil {
		t.Fatal("tmux is needed for this test: ", err)
	}
	if _, err := os.Stat("/bin/bash"); err != nil {
		t.Fatal("/bin/bash is needed for this test: ", err)
	}
	bin := t.TempDir()
	for name, pkg := range map[string]string{"claude": "../testkit/fakeagent", "codex": "./testdata/fakecodex"} {
		if out, err := exec.Command("go", "build", "-o", filepath.Join(bin, name), pkg).CombinedOutput(); err != nil {
			t.Fatalf("building the stand-in %s: %v %s", name, err, out)
		}
	}
	r := &shellRace{t: t, tmux: tmuxBin, socket: fmt.Sprintf("arbor-shellrace-%d-%d", os.Getpid(), rand.Intn(1_000_000)), bin: bin}
	r.d = New()
	r.d.TmuxBin, r.d.Socket = tmuxBin, r.socket
	r.d.Getenv = func(string) string { return "" }
	r.d.EnterDelay, r.d.Timeout = 200*time.Millisecond, 10*time.Second
	return r
}

func noTmuxEnv() []string {
	var env []string
	for _, kv := range cleanEnv() {
		if name, _, _ := strings.Cut(kv, "="); name != "TMUX" && name != "TMUX_PANE" {
			env = append(env, kv)
		}
	}
	return env
}

func (r *shellRace) run(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, r.tmux, append([]string{"-L", r.socket, "-f", "/dev/null"}, args...)...)
	cmd.Env = noTmuxEnv()
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (r *shellRace) screen(pane string) string {
	s, _ := r.d.CapturePaneByID(context.Background(), pane, answerLines)
	return s
}

func (r *shellRace) waitFor(pane, what string, ok func(string) bool) string {
	r.t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		s := r.screen(pane)
		if ok(s) {
			return s
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("%s never showed %s:\n%s", pane, what, s)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (r *shellRace) waitFile(name, what string, ok func(string) bool) string {
	r.t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		data, _ := os.ReadFile(name)
		if ok(string(data)) {
			return string(data)
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("%s never held %s: %q", name, what, data)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (r *shellRace) session(home string, command ...string) (string, string) {
	r.t.Helper()
	r.n++
	name := "race" + strconv.Itoa(r.n)
	args := []string{"new-session", "-d", "-P", "-F", "#{pane_id}", "-s", name, "-x", "100", "-y", "30", "-c", home,
		"-e", "HOME=" + home, "-e", "BASH_SILENCE_DEPRECATION_WARNING=1"}
	out, err := r.run(append(args, command...)...)
	if err != nil {
		r.t.Fatalf("new-session: %v %s", err, out)
	}
	r.t.Cleanup(func() { _, _ = r.run("kill-session", "-t", "="+name) })
	return strings.TrimSpace(out), name
}

func rcFile(t *testing.T, home, prompt string) string {
	rc := filepath.Join(home, "rc")
	if err := os.WriteFile(rc, []byte("PS1='"+prompt+"'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return rc
}

func (r *shellRace) agent(prompt string) (Target, string) {
	r.t.Helper()
	home := r.t.TempDir()
	wrapper := r.bin + "/claude; exec /bin/bash --noprofile --rcfile " + rcFile(r.t, home, prompt) + " -i"
	pane, name := r.session(home, "/bin/bash", "-c", wrapper)
	var pid int
	r.waitFor(pane, "the stand-in's input box", func(s string) bool {
		if cards, _ := filepath.Glob(filepath.Join(home, ".claude", "sessions", "*.json")); len(cards) == 1 {
			pid, _ = strconv.Atoi(strings.TrimSuffix(filepath.Base(cards[0]), ".json"))
		}
		ok, _ := ReplyReady(s, ProgramClaude)
		return ok && pid > 1
	})
	return Target{PaneID: pane, Session: name, PID: pid}, home
}

func (r *shellRace) codex(prompt string) (Target, int, string) {
	r.t.Helper()
	home := r.t.TempDir()
	pane, name := r.session(home, "/bin/bash", "--noprofile", "--rcfile", rcFile(r.t, home, prompt), "-i")
	r.waitFor(pane, "its shell", func(s string) bool { return strings.Contains(s, strings.TrimSpace(prompt)) })
	if _, err := r.run("send-keys", "-t", pane, "-l", filepath.Join(r.bin, "codex")); err != nil {
		r.t.Fatal(err)
	}
	if _, err := r.run("send-keys", "-t", pane, "Enter"); err != nil {
		r.t.Fatal(err)
	}
	pidText := r.waitFile(filepath.Join(home, "codex.pid"), "the stand-in's pid", func(s string) bool { return s != "" })
	r.waitFor(pane, "the stand-in's input line", ComposerVisible)
	pid, _ := strconv.Atoi(pidText)
	return Target{PaneID: pane, Session: name}, pid, home
}

func (r *shellRace) cooked(pane string) {
	r.t.Helper()
	tty, err := r.run("display-message", "-p", "-t", pane, "#{pane_tty}")
	if err != nil {
		r.t.Fatal(err)
	}
	f, err := os.Open(strings.TrimSpace(tty))
	if err != nil {
		r.t.Fatal(err)
	}
	defer f.Close()
	cmd := exec.Command("stty", "icanon", "echo", "opost", "onlcr")
	cmd.Stdin = f
	if out, err := cmd.CombinedOutput(); err != nil {
		r.t.Fatalf("stty: %v %s", err, out)
	}
}

func shellLineWith(screen, prompt, word string) bool {
	var rows []string
	for _, row := range strings.Split(screen, "\n") {
		if strings.TrimSpace(row) != "" {
			rows = append(rows, row)
		}
	}
	tail := strings.Join(rows[max(0, len(rows)-3):], "")
	at := strings.LastIndex(tail, strings.TrimSpace(prompt))
	return at >= 0 && strings.Contains(tail[at:], word)
}

func (r *shellRace) ranOnShell(pane, prompt string, files ...string) bool {
	r.t.Helper()
	prompt = noSpace(prompt)
	before := r.waitFor(pane, "its shell", func(s string) bool { return strings.Contains(noSpace(s), prompt) })
	n := strings.Count(noSpace(before), prompt)
	if _, err := r.run("send-keys", "-t", pane, "Enter"); err != nil {
		r.t.Fatal(err)
	}
	r.waitFor(pane, "the shell's next prompt", func(s string) bool { return strings.Count(noSpace(s), prompt) > n })
	for _, f := range files {
		if _, err := os.Stat(f); err == nil {
			return true
		}
	}
	return false
}

func (r *shellRace) stillUnsent(pane, prompt, file string) bool {
	r.t.Helper()
	if _, err := r.run("send-keys", "-t", pane, "-l", "QQ"); err != nil {
		r.t.Fatal(err)
	}
	screen := r.waitFor(pane, "the sign typed after the reply", func(s string) bool { return strings.Contains(s, "QQ") })
	_, err := os.Stat(file)
	return err != nil && shellLineWith(screen, prompt, filepath.Base(file)) && shellLineWith(screen, prompt, "QQ")
}

func TestAReplyNeverLandsOnTheWrappersShellWhenClaudeEndsRightBeforeThePaste(t *testing.T) {
	r := newShellRace(t)
	for i, lines := range []int{1, 3} {
		target, home := r.agent("wrapped$ ")
		var files, cmds []string
		for j := range lines {
			files = append(files, filepath.Join(home, "ran-"+strconv.Itoa(j)))
			cmds = append(cmds, "true ; touch ran-"+strconv.Itoa(j)+" ; true")
		}
		ctx := WithBeforePaste(context.Background(), func() error { return syscall.Kill(target.PID, syscall.SIGKILL) })
		_, err := r.d.ReplyMessage(ctx, target, ProgramClaude, strings.Join(cmds, "\n"))
		if r.ranOnShell(target.PaneID, "wrapped$ ", files...) {
			t.Errorf("round %d (%d lines): the text reached the shell and ran (err %v)", i, lines, err)
		}
		if !errors.Is(err, ErrNotAgent) || errors.Is(err, ErrPasteTried) {
			t.Errorf("round %d (%d lines): err %v, want the agent gone with nothing typed", i, lines, err)
		}
	}
}

func TestAReplyOnTheShellUnderAFrozenBoxGetsNoEnter(t *testing.T) {
	r := newShellRace(t)
	type send func(context.Context, Target, string, string) (bool, error)
	for _, c := range []struct {
		name, prompt, program string
		send                  send
	}{
		{"Reply, wrapper's prompt", "wrapped$ ", ProgramClaude, r.d.Reply},
		{"ReplyMessage, wrapper's prompt", "wrapped$ ", ProgramClaude, r.d.ReplyMessage},
		{"Reply, a prompt that is the box's mark", "❯ ", ProgramClaude, r.d.Reply},
		{"Reply to Codex", "codex-shell$ ", ProgramCodex, r.d.Reply},
	} {
		var target Target
		var home string
		var hold, end func()
		if c.program == ProgramCodex {
			var pid int
			target, pid, home = r.codex(c.prompt)
			hold = func() {
				_ = syscall.Kill(pid, syscall.SIGUSR1)
				r.waitFile(filepath.Join(home, "codex.held"), "the stand-in's stop", func(string) bool {
					_, err := os.Stat(filepath.Join(home, "codex.held"))
					return err == nil
				})
				r.cooked(target.PaneID)
			}
			end = func() { _ = syscall.Kill(pid, syscall.SIGTERM) }
		} else {
			target, home = r.agent(c.prompt)
			hold = func() {
				_ = syscall.Kill(target.PID, syscall.SIGSTOP)
				r.cooked(target.PaneID)
			}
			end = func() { _ = syscall.Kill(target.PID, syscall.SIGKILL) }
		}
		file := filepath.Join(home, "ran-it")
		ctx := WithBeforePaste(context.Background(), func() error { hold(); return nil })
		ctx = WithAfterPaste(ctx, func() {
			r.waitFor(target.PaneID, "the pasted text's echo", func(s string) bool { return strings.Contains(noSpace(s), "touchran-it") })
			end()
			r.waitFor(target.PaneID, "the text on the shell's line", func(s string) bool { return shellLineWith(s, c.prompt, filepath.Base(file)) })
		})
		_, err := c.send(ctx, target, c.program, "true ; touch ran-it ; true")
		if !errors.Is(err, ErrTypedAtShell) || !errors.Is(err, ErrPasteTried) || errors.Is(err, ErrLeftInBox) {
			t.Errorf("%s: err %v, want the text on the shell's line:\n%s", c.name, err, r.screen(target.PaneID))
		}
		if !r.stillUnsent(target.PaneID, c.prompt, file) {
			t.Errorf("%s: the shell's line was sent:\n%s", c.name, r.screen(target.PaneID))
		}
	}
}

func TestAnEnterNeverReachesTheShellWhenClaudeEndsAfterThePaste(t *testing.T) {
	r := newShellRace(t)
	for _, send := range []func(context.Context, Target, string, string) (bool, error){r.d.ReplyMessage, r.d.Reply} {
		target, home := r.agent("wrapped$ ")
		ctx := WithAfterPaste(context.Background(), func() {
			r.waitFor(target.PaneID, "the text in the stand-in's box", func(s string) bool {
				box, _ := claudeBox(s)
				return strings.Contains(box, "touchran-it")
			})
			r.cooked(target.PaneID)
			_ = syscall.Kill(target.PID, syscall.SIGKILL)
			r.waitFor(target.PaneID, "its shell", func(s string) bool { return strings.Contains(s, "wrapped$") })
		})
		_, err := send(ctx, target, ProgramClaude, "true ; touch ran-it ; true")
		if err == nil || !errors.Is(err, ErrPasteTried) || errors.Is(err, ErrLeftInBox) {
			t.Errorf("err %v, want the agent ended as the text was pasted", err)
		}
		if _, err := r.run("send-keys", "-t", target.PaneID, "-l", "QQ"); err != nil {
			t.Fatal(err)
		}
		screen := r.waitFor(target.PaneID, "the sign typed after", func(s string) bool { return strings.Contains(s, "QQ") })
		if n := strings.Count(screen, "wrapped$"); n != 1 {
			t.Errorf("the shell drew %d prompts, so an Enter reached it:\n%s", n, screen)
		}
		if _, err := os.Stat(filepath.Join(home, "ran-it")); err == nil {
			t.Error("the text ran on the shell")
		}
	}
}

func (r *shellRace) reader(out string, bracket, echo bool) string {
	r.t.Helper()
	script := "stty raw -echo; "
	if echo {
		script = ""
	}
	if bracket {
		script = "printf '\\033[?2004h'; " + script
	}
	script += "printf READY; exec cat > " + out
	pane, _ := r.session(r.t.TempDir(), "/bin/sh", "-c", script)
	r.waitFor(pane, "the reader", func(s string) bool { return strings.Contains(s, "READY") })
	return pane
}

func (r *shellRace) noneOf(pane, out, text string) bool {
	r.t.Helper()
	if _, err := r.run("send-keys", "-t", pane, "-l", "Z"); err != nil {
		r.t.Fatal(err)
	}
	got := r.waitFile(out, "the sign typed after", func(s string) bool { return strings.HasSuffix(s, "Z") })
	return !strings.Contains(got, text)
}

func TestTheGuardedPasteChecksTheMomentOfThePaste(t *testing.T) {
	r := newShellRace(t)
	ctx := context.Background()
	dir := t.TempDir()
	me := os.Getpid()
	read := func(pane string) agentGuard {
		t.Helper()
		g := agentGuard{pane: pane, token: replyToken(), pid: me}
		if _, err := r.d.captureForPaste(ctx, pane, false, g.token); err != nil {
			t.Fatal(err)
		}
		return g
	}

	plain := filepath.Join(dir, "plain")
	pane := r.reader(plain, false, false)
	flagValue, _ := r.run("display-message", "-p", "-t", pane, "#{bracket_paste_flag}")
	tells := strings.TrimSpace(flagValue) != ""
	t.Logf("tmux tells bracketed paste: %v", tells)
	err := r.d.paste(ctx, read(pane), "one\ntwo")
	if tells && (!errors.Is(err, errPasteRefused) || !r.noneOf(pane, plain, "one")) {
		t.Errorf("lines into a pane without bracketed paste: err %v", err)
	}
	if !tells && (err != nil || r.waitFile(plain, "the lines", func(s string) bool { return strings.HasPrefix(s, "one") }) != "one\rtwo") {
		t.Errorf("lines into a pane without bracketed paste on tmux 3.6: err %v", err)
	}
	if err := r.d.paste(ctx, read(pane), "three"); err != nil {
		t.Errorf("one line into a pane without bracketed paste: %v", err)
	}
	r.waitFile(plain, "the line", func(s string) bool { return strings.HasSuffix(s, "three") })

	bracketed := filepath.Join(dir, "bracketed")
	pane = r.reader(bracketed, true, false)
	if err := r.d.paste(ctx, read(pane), "one\ntwo"); err != nil {
		t.Errorf("lines into a pane with bracketed paste: %v", err)
	}
	r.waitFile(bracketed, "the bracketed lines", func(s string) bool { return s == "\x1b[200~one\rtwo\x1b[201~" })

	gone := exec.Command("/bin/sh", "-c", "exit 0")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	g := read(pane)
	g.pid = gone.Process.Pid
	if err := r.d.paste(ctx, g, "four"); !errors.Is(err, errPasteRefused) || !r.noneOf(pane, bracketed, "four") {
		t.Errorf("the agent's process gone: err %v", err)
	}

	g = read(pane)
	g.name = "another"
	if err := r.d.paste(ctx, g, "five"); !errors.Is(err, errPasteRefused) || !r.noneOf(pane, bracketed, "five") {
		t.Errorf("another program in front: err %v", err)
	}

	g = read(pane)
	read(pane)
	if err := r.d.paste(ctx, g, "six"); !errors.Is(err, errPasteRefused) || !r.noneOf(pane, bracketed, "six") {
		t.Errorf("another reply read the pane since: err %v", err)
	}

	g = read(pane)
	if _, err := r.run("copy-mode", "-t", pane); err != nil {
		t.Fatal(err)
	}
	err = r.d.paste(ctx, g, "seven")
	if _, qerr := r.run("send-keys", "-t", pane, "-X", "cancel"); qerr != nil {
		t.Fatal(qerr)
	}
	if !errors.Is(err, errPasteRefused) || !r.noneOf(pane, bracketed, "seven") {
		t.Errorf("copy mode since the read: err %v", err)
	}

	echoed := filepath.Join(dir, "echoed")
	pane = r.reader(echoed, false, true)
	g = read(pane)
	if _, err := r.run("send-keys", "-t", pane, "-l", "x"); err != nil {
		t.Fatal(err)
	}
	r.waitFor(pane, "the echo", func(s string) bool { return strings.Contains(s, "READYx") })
	err = r.d.paste(ctx, g, "eight")
	if _, zerr := r.run("send-keys", "-t", pane, "-l", "Z"); zerr != nil {
		t.Fatal(zerr)
	}
	screen := r.waitFor(pane, "the sign typed after", func(s string) bool { return strings.Contains(s, "Z") })
	if !errors.Is(err, errPasteRefused) || strings.Contains(screen, "eight") {
		t.Errorf("the screen changed since the read: err %v, the pane shows %q", err, screen)
	}

	if bufs, _ := r.run("list-buffers", "-F", "#{buffer_name}"); strings.Contains(bufs, "arbor-reply") {
		t.Errorf("a buffer stayed behind: %q", bufs)
	}
}

func TestTheGuardedEnterChecksTheMomentOfTheEnter(t *testing.T) {
	r := newShellRace(t)
	ctx := context.Background()
	out := filepath.Join(t.TempDir(), "keys")
	pane := r.reader(out, false, false)
	read := func() agentGuard {
		t.Helper()
		g := agentGuard{pane: pane, token: replyToken(), pid: os.Getpid()}
		if _, err := r.d.captureForPaste(ctx, pane, false, g.token); err != nil {
			t.Fatal(err)
		}
		return g
	}
	if err := r.d.enter(ctx, read()); err != nil {
		t.Fatalf("enter: %v", err)
	}
	r.waitFile(out, "the Enter", func(s string) bool { return s == "\r" })

	gone := exec.Command("/bin/sh", "-c", "exit 0")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	g := read()
	g.pid = gone.Process.Pid
	if err := r.d.enter(ctx, g); !errors.Is(err, errEnterRefused) {
		t.Errorf("the agent's process gone: %v", err)
	}
	g = read()
	g.name = "another"
	if err := r.d.enter(ctx, g); !errors.Is(err, errEnterRefused) {
		t.Errorf("another program in front: %v", err)
	}
	g = read()
	read()
	if err := r.d.enter(ctx, g); !errors.Is(err, errEnterRefused) {
		t.Errorf("another reply read the pane since: %v", err)
	}
	if got := r.waitFile(out, "the sign typed after", func(s string) bool {
		_, _ = r.run("send-keys", "-t", pane, "-l", "Z")
		return strings.HasSuffix(s, "Z")
	}); strings.Count(got, "\r") != 1 {
		t.Errorf("the pane got %q, want one Enter", got)
	}
}

var shellRaceRounds = flag.Int("shellrace.rounds", 0, "rounds of TestARepliesThatRaceClaudeEndingOnATimer")

func TestARepliesThatRaceClaudeEndingOnATimer(t *testing.T) {
	if *shellRaceRounds == 0 {
		return
	}
	r := newShellRace(t)
	var span time.Duration
	probe, _ := r.agent("wrapped$ ")
	start := time.Now()
	stop := errors.New("stop here")
	ctx := WithBeforePaste(context.Background(), func() error { span = time.Since(start); return stop })
	if _, err := r.d.ReplyMessage(ctx, probe, ProgramClaude, "probe"); !errors.Is(err, stop) {
		t.Fatalf("the probe reply: %v", err)
	}
	counts := map[string]int{}
	for i := range *shellRaceRounds {
		target, home := r.agent("wrapped$ ")
		file := filepath.Join(home, "ran-it")
		sig := syscall.SIGTERM
		if i%2 == 1 {
			sig = syscall.SIGKILL
		}
		delay := span/2 + time.Duration(rand.Int63n(int64(span/2+20*time.Millisecond)))
		fired := make(chan struct{})
		timer := time.AfterFunc(delay, func() { _ = syscall.Kill(target.PID, sig); close(fired) })
		_, err := r.d.ReplyMessage(context.Background(), target, ProgramClaude, "true ; touch ran-it ; true")
		ran := false
		if timer.Stop() {
			_ = syscall.Kill(target.PID, sig)
		} else {
			<-fired
		}
		if _, serr := os.Stat(file); serr == nil {
			ran = true
		} else {
			ran = r.ranOnShell(target.PaneID, "wrapped$ ", file)
		}
		var outcome string
		switch {
		case ran && err == nil:
			outcome = "sent, and ran on the shell"
			t.Errorf("round %d (%v after %v): the text ran on the shell after Arbor's Enter", i, sig, delay)
		case ran && (errors.Is(err, ErrTypedAtShell) || errors.Is(err, ErrEndedWhilePasting) || errors.Is(err, ErrPasteUnknown)):
			outcome = "reached the shell, no Enter, and the error said so"
		case ran:
			outcome = "reached the shell, and the error said otherwise"
			t.Errorf("round %d (%v after %v): the text reached the shell, err %v", i, sig, delay, err)
		case err == nil:
			outcome = "sent to claude"
		case errors.Is(err, ErrPasteTried) || errors.Is(err, ErrLeftInBox):
			outcome = "pasted, not on the shell"
		default:
			outcome = "refused, nothing typed"
		}
		counts[sig.String()+": "+outcome]++
	}
	t.Logf("the reply reaches its paste %v after it starts; %d rounds: %v", span, *shellRaceRounds, counts)
}
