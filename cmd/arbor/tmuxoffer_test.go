package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/setupscan"
)

const tmuxOfferRole = "ARBOR_TEST_TMUX_OFFER"

type offerRun struct {
	out   bytes.Buffer
	ran   [][]string
	fails error
	works bool
	how   setupscan.TmuxInstall
}

func (r *offerRun) offer(input string) tmuxOffer {
	return tmuxOffer{
		In: strings.NewReader(input), Out: &r.out,
		Flush:   func() error { return nil },
		Install: func() setupscan.TmuxInstall { return r.how },
		Run:     func(words []string) error { r.ran = append(r.ran, words); return r.fails },
		Found:   func() bool { return r.works && len(r.ran) > 0 },
	}
}

func aptOffer() *offerRun {
	words := []string{"sudo", "apt", "install", "tmux"}
	return &offerRun{works: true, how: setupscan.TmuxInstall{Command: words, Hint: strings.Join(words, " ")}}
}

func startWithoutTmux(r *offerRun) selfStart {
	s := newStart(nil, nil)
	s.LookPath = func(name string) (string, error) {
		if r.works && len(r.ran) > 0 {
			return found(name)
		}
		return missing(name)
	}
	return s
}

func TestTheTmuxOfferRunsTheShownCommandOnlyOnAY(t *testing.T) {
	for input, runs := range map[string]bool{
		"y\n": true, "Y\n": true, " y \n": true, "yes\n": true, "Yes\n": true, "YES\n": true,
		"n\n": false, "\n": false, "": false, "y": false, "yes": false, "yes please\n": false, "yy\n": false, "no\ny\n": false, "q\n": false,
	} {
		r := aptOffer()
		run, notice, refuse := startWithoutTmux(r).planOffering(true, r.offer(input))
		text := r.out.String()
		if lines := strings.Split(strings.TrimRight(text, "\n"), "\n"); len(lines) != 3 || !strings.Contains(lines[0], "Arbor needs tmux") ||
			!strings.HasSuffix(lines[1], ": sudo apt install tmux") || lines[2] != tmuxOfferQuestion {
			t.Errorf("%q: the offer reads\n%s", input, text)
		}
		if refuse != "" {
			t.Errorf("%q: refuse %q", input, refuse)
		}
		if !runs {
			if len(r.ran) != 0 || run != nil || notice != noTmuxNotice {
				t.Errorf("%q: ran %q, plan %+v, notice %q; want the start as without the offer", input, r.ran, run, notice)
			}
			continue
		}
		if len(r.ran) != 1 || !slices.Equal(r.ran[0], r.how.Command) || run == nil || notice != "" {
			t.Errorf("%q: ran %q, plan %+v, notice %q; want one run, then the start inside tmux", input, r.ran, run, notice)
		}
	}
}

func TestNoTmuxOfferWhereNobodyAskedForOne(t *testing.T) {
	for _, c := range []struct {
		name string
		ask  bool
		edit func(*selfStart)
	}{
		{"not a plain start in a terminal", false, func(*selfStart) {}},
		{"--no-tmux", true, func(s *selfStart) { s.NoTmux = true }},
		{"inside tmux", true, func(s *selfStart) { s.Environ = []string{"TMUX=/x,1,0"} }},
		{"tmux is there", true, func(s *selfStart) { s.LookPath = found }},
	} {
		r := aptOffer()
		s := startWithoutTmux(r)
		c.edit(&s)
		wantRun, wantNotice, wantRefuse := s.plan()
		run, notice, refuse := s.planOffering(c.ask, r.offer("y\n"))
		if len(r.ran) != 0 || r.out.Len() != 0 {
			t.Errorf("%s: ran %q, said %q", c.name, r.ran, r.out.String())
		}
		if (run == nil) != (wantRun == nil) || notice != wantNotice || refuse != wantRefuse {
			t.Errorf("%s: plan %+v notice %q refuse %q, want %+v %q %q", c.name, run, notice, refuse, wantRun, wantNotice, wantRefuse)
		}
	}
}

func TestASystemWithoutACommandGetsTheSentenceAndNoQuestion(t *testing.T) {
	r := &offerRun{how: setupscan.TmuxInstall{Hint: "do this by hand"}}
	run, notice, _ := startWithoutTmux(r).planOffering(true, r.offer("y\n"))
	text := r.out.String()
	if run != nil || len(r.ran) != 0 || strings.Contains(text, tmuxOfferQuestion) || !strings.Contains(text, "Arbor needs tmux") || !strings.Contains(text, "do this by hand") {
		t.Errorf("ran %q, said %q", r.ran, text)
	}
	if !strings.Contains(notice, "tmux isn't installed") || !strings.Contains(notice, "do this by hand") {
		t.Errorf("notice %q", notice)
	}
}

func TestAFailedInstallIsSaidInOneLineAndArborOpens(t *testing.T) {
	exit := exec.Command("/bin/sh", "-c", "exit 100").Run()
	for _, c := range []struct {
		err  error
		want string
	}{
		{exit, "failed (exit status 100)"},
		{errInstallStopped, "was stopped"},
		{errors.New("no such file"), "did not start (no such file)"},
		{nil, "ended without an error, but tmux is still not there"},
	} {
		r := aptOffer()
		r.works, r.fails = false, c.err
		run, notice, refuse := startWithoutTmux(r).planOffering(true, r.offer("y\n\n"))
		_, after, _ := strings.Cut(r.out.String(), tmuxOfferQuestion)
		if run != nil || refuse != "" || !strings.Contains(notice, c.want) || !strings.Contains(notice, "tmux is still not there") || after != "arbor: "+strings.TrimSuffix(notice, ", so "+tmuxOfferOpened)+"\n"+tmuxOfferWait {
			t.Errorf("%v: plan %+v notice %q refuse %q, printed %q", c.err, run, notice, refuse, after)
		}
	}
	r := aptOffer()
	r.fails = exit
	if run, notice, _ := startWithoutTmux(r).planOffering(true, r.offer("y\n")); run == nil || notice != "" {
		t.Errorf("tmux is there after a command that failed: plan %+v notice %q", run, notice)
	}
}

func TestAFailedInstallNamesWhatToTryFirst(t *testing.T) {
	exit := exec.Command("/bin/sh", "-c", "exit 100").Run()
	for _, c := range []struct {
		manager string
		root    bool
		err     error
		try     string
	}{
		{"apt", false, exit, "if the package list is missing or old, try sudo apt update, then arbor again"},
		{"apt", true, exit, "try apt update, then arbor again"},
		{"apt", false, errInstallStopped, ""},
		{"apt", false, errors.New("no such file"), ""},
		{"dnf", false, exit, ""},
		{"pacman", false, exit, "if the package list is missing or old, run sudo pacman -Syu tmux (it upgrades the whole system too), then arbor again"},
		{"pacman", true, exit, "run pacman -Syu tmux (it upgrades the whole system too), then arbor again"},
		{"pacman", false, errInstallStopped, ""},
	} {
		r := &offerRun{fails: c.err, how: setupscan.HowToInstallTmux("linux", c.root, func(name string) (string, error) {
			if name == c.manager || name == "sudo" {
				return found(name)
			}
			return missing(name)
		})}
		_, notice := r.offer("y\n").make()
		if (c.try != "") != strings.Contains(notice, "then arbor again") || !strings.Contains(notice, c.try) || !strings.Contains(notice, "tmux is still not there") || strings.Contains(notice, "\n") {
			t.Errorf("%s, root %v, %v: %q", c.manager, c.root, c.err, notice)
		}
	}
}

func TestAnOldTmuxIsSaid(t *testing.T) {
	for said, old := range map[string]bool{"tmux 3.1c\n": true, "tmux 3.2a\n": false, "tmux 3.6b\n": false} {
		s := selfStart{Tmux: func(args ...string) (string, error) {
			if !slices.Equal(args, []string{"-V"}) {
				t.Errorf("asked tmux %q", args)
			}
			return said, nil
		}}
		got := s.oldTmux()
		if (got != "") != old || old && (!strings.Contains(got, "tmux 3.1c") || !strings.Contains(got, "3.2 or later") || strings.Contains(got, "\n")) {
			t.Errorf("%q: %q", said, got)
		}
	}
}

func TestTmuxOfferRole(t *testing.T) {
	switch os.Getenv(tmuxOfferRole) {
	case "main":
		loginShellOff = os.Getenv("SHELL") == ""
		os.Args = []string{"arbor", "--config-dir", os.Getenv("ARBOR_TEST_TMUX_HOME")}
		main()
	case "stop":
		loginShellOff = true
		o := realTmuxOffer()
		o.Install = func() setupscan.TmuxInstall { return setupscan.HowToInstallTmux("linux", true, exec.LookPath) }
		installed, _ := o.make()
		if !installed {
			os.Stdout.WriteString("arbor went on\n")
		}
	default:
		t.Skip("run by the tests of the tmux offer on a terminal")
	}
}

type syncOutput struct {
	syncBuffer
}

func (s *syncOutput) waitFor(t *testing.T, want string) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if strings.Contains(s.String(), want) {
			return
		}
	}
	t.Fatalf("no %q on the terminal:\n%s", want, s.String())
}

func offerOnATerminal(t *testing.T, role, dir string, more ...string) (terminal *os.File, screen *syncOutput, cmd *exec.Cmd) {
	t.Helper()
	master, slave := openPTY(t)
	screen = &syncOutput{}
	go func() { _, _ = io.Copy(screen, master) }()
	cmd = exec.Command(os.Args[0], "-test.run=^TestTmuxOfferRole$")
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); name != "TMUX" && name != "TMUX_PANE" && name != "PATH" && name != "SHELL" && name != "SSH_CONNECTION" && name != "SSH_CLIENT" && name != "SSH_TTY" {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	home := t.TempDir()
	cmd.Env = append(cmd.Env, tmuxOfferRole+"="+role, "PATH="+dir, "HOME="+home, "TMUX_TMPDIR="+home, "ARBOR_TEST_TMUX_HOME="+filepath.Join(home, "arbor"))
	cmd.Env = append(cmd.Env, more...)
	cmd.Dir = home
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	stop := time.AfterFunc(60*time.Second, func() { _ = cmd.Process.Kill() })
	t.Cleanup(func() { stop.Stop() })
	return master, screen, cmd
}

func TestPlainArborInstallsTmuxAndGoesOnInsideItInTheSameStart(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	tmux := "#!/bin/sh\necho \"tmux $*\" >> '" + log + "'\ncase \"$*\" in *has-session*) exit 1;; -V) echo tmux 3.1c;; esac\n"
	ready := filepath.Join(dir, "tmux-to-come")
	writeScript(t, ready, tmux)
	manager := "#!/bin/sh\necho \"${0##*/} $*\" >> '" + log + "'\necho installing\n/bin/mv '" + ready + "' '" + filepath.Join(dir, "tmux") + "'\n"
	for _, name := range []string{"brew", "apt"} {
		writeScript(t, filepath.Join(dir, name), manager)
	}
	writeScript(t, filepath.Join(dir, "sudo"), "#!/bin/sh\necho \"sudo $*\" >> '"+log+"'\nexec \"$@\"\n")
	terminal, screen, cmd := offerOnATerminal(t, "main", dir)
	screen.waitFor(t, tmuxOfferQuestion)
	if data, err := os.ReadFile(log); err == nil {
		t.Fatalf("something ran before the answer:\n%s", data)
	}
	if _, err := terminal.WriteString("y\n"); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("%v\n%s", err, screen.String())
	}
	screen.waitFor(t, "installing")
	screen.waitFor(t, "arbor: this is tmux 3.1c, older than Arbor needs (3.2 or later)")
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	calls := string(data)
	install, start, attach := strings.Index(calls, " install tmux\n"), strings.Index(calls, "new-session -d -s arbor"), strings.Index(calls, "attach-session -t =arbor")
	if install < 0 || start < install || attach < start {
		t.Errorf("want the install, then the session, then the attach:\n%s", calls)
	}
}

func TestCtrlCEndsTheInstallAndArborSaysWhereThingsStand(t *testing.T) {
	dir := t.TempDir()
	writeScript(t, filepath.Join(dir, "apt"), "#!/bin/sh\necho working\nexec /bin/sleep 120\n")
	terminal, screen, cmd := offerOnATerminal(t, "stop", dir)
	screen.waitFor(t, tmuxOfferQuestion)
	if _, err := terminal.WriteString("y\n"); err != nil {
		t.Fatal(err)
	}
	screen.waitFor(t, "working")
	if _, err := terminal.WriteString("\x03"); err != nil {
		t.Fatal(err)
	}
	screen.waitFor(t, "arbor: the command was stopped and tmux is still not there")
	screen.waitFor(t, tmuxOfferWait)
	if strings.Contains(screen.String(), "arbor went on") {
		t.Fatalf("Arbor opened before Enter:\n%s", screen.String())
	}
	if _, err := terminal.WriteString("\n"); err != nil {
		t.Fatal(err)
	}
	screen.waitFor(t, "arbor went on")
	if err := cmd.Wait(); err != nil {
		t.Errorf("%v\n%s", err, screen.String())
	}
}

func TestAFailedInstallStaysReadableUntilEnterAndCtrlCLeaves(t *testing.T) {
	dir := t.TempDir()
	writeScript(t, filepath.Join(dir, "apt"), "#!/bin/sh\necho 'Unable to locate package tmux'\nread typed\nexit 100\n")
	terminal, screen, cmd := offerOnATerminal(t, "stop", dir)
	screen.waitFor(t, tmuxOfferQuestion)
	if _, err := terminal.WriteString("y\n"); err != nil {
		t.Fatal(err)
	}
	screen.waitFor(t, "Unable to locate package tmux")
	if _, err := terminal.WriteString("\n\n\n"); err != nil {
		t.Fatal(err)
	}
	screen.waitFor(t, "try apt update, then arbor again")
	screen.waitFor(t, tmuxOfferWait)
	time.Sleep(500 * time.Millisecond)
	if strings.Contains(screen.String(), "arbor went on") {
		t.Fatalf("an Enter typed during the install opened Arbor:\n%s", screen.String())
	}
	if _, err := terminal.WriteString("\x03"); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil || strings.Contains(screen.String(), "arbor went on") {
		t.Errorf("Ctrl+C at the wait did not leave: %v\n%s", err, screen.String())
	}
}

func TestAYTypedBeforeTheQuestionRunsNothing(t *testing.T) {
	dir := t.TempDir()
	log, asked := filepath.Join(dir, "calls"), filepath.Join(dir, "asked")
	for _, name := range []string{"brew", "apt", "sudo"} {
		writeScript(t, filepath.Join(dir, name), "#!/bin/sh\necho \"${0##*/} $*\" >> '"+log+"'\n")
	}
	shell := filepath.Join(dir, "login-shell")
	writeScript(t, shell, "#!/bin/sh\n: > '"+asked+"'\n/bin/sleep 1\n")
	terminal, screen, cmd := offerOnATerminal(t, "main", dir, "SHELL="+shell)
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(asked); err == nil {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("the login shell was not asked:\n%s", screen.String())
		}
	}
	if strings.Contains(screen.String(), tmuxOfferQuestion) {
		t.Fatal("the question came before the login shell was asked")
	}
	if _, err := terminal.WriteString("y\ny"); err != nil {
		t.Fatal(err)
	}
	screen.waitFor(t, tmuxOfferQuestion)
	time.Sleep(500 * time.Millisecond)
	if _, err := terminal.WriteString("\x03"); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	if data, err := os.ReadFile(log); err == nil {
		t.Errorf("a y typed before the question ran:\n%s\n%s", data, screen.String())
	}
}

func TestAMissingTmuxNoticeWithAHintReachesTheStatusLine(t *testing.T) {
	r := &offerRun{how: setupscan.HowToInstallTmux("darwin", false, missing)}
	_, notice := r.offer("").make()
	m := startOnHome(t, startOptions{root: folder(t), startNote: notice})
	if view := strings.Join(strings.Fields(m.View()), " "); !strings.Contains(view, "tmux isn't installed") {
		t.Errorf("the notice is not shown:\n%s", m.View())
	}
	m.Update(tea.WindowSizeMsg{Width: 40, Height: 30})
	if view := strings.Join(strings.Fields(m.View()), " "); !strings.Contains(view, "install Homebrew from https://brew.sh, then run: brew install tmux") {
		t.Errorf("at 40 columns the notice does not say what to do:\n%s", m.View())
	}
}
