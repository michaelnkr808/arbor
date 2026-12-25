package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"syscall"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/setupscan"
)

const (
	tmuxOfferWhy      = "Arbor needs tmux, which keeps your agents running when Arbor is closed."
	tmuxOfferQuestion = "Run it now? y/n "
	tmuxOfferWait     = "Press Enter to open Arbor without the live view, or Ctrl+C to leave. "
	tmuxOfferOpened   = "Arbor started without the live view"
)

var errInstallStopped = errors.New("the command was stopped")

type tmuxOffer struct {
	In      io.Reader
	Flush   func() error
	Out     io.Writer
	Install func() setupscan.TmuxInstall
	Run     func(words []string) error
	Found   func() bool
}

func realTmuxOffer() tmuxOffer {
	return tmuxOffer{
		In: os.Stdin, Out: os.Stdout,
		Flush: func() error { return flushInput(os.Stdin) },
		Install: func() setupscan.TmuxInstall {
			return setupscan.HowToInstallTmux(runtime.GOOS, os.Geteuid() == 0, exec.LookPath)
		},
		Run:   runInstall,
		Found: func() bool { return repairPath([]string{"tmux"}) == nil },
	}
}

func (s selfStart) planOffering(ask bool, offer tmuxOffer) (run *tmuxRun, notice, refuse string) {
	run, notice, refuse = s.plan()
	if notice != noTmuxNotice || !ask {
		return run, notice, refuse
	}
	installed, notice := offer.make()
	if !installed {
		return nil, notice, ""
	}
	return s.plan()
}

func (o tmuxOffer) make() (installed bool, notice string) {
	how := o.Install()
	fmt.Fprintln(o.Out, tmuxOfferWhy)
	if len(how.Command) == 0 {
		fmt.Fprintln(o.Out, "To get it: "+how.Hint)
		return false, how.Hint + " (tmux isn't installed, so " + tmuxOfferOpened + ")"
	}
	fmt.Fprintln(o.Out, "To install it, Arbor would run: "+strings.Join(how.Command, " "))
	if err := o.Flush(); err != nil {
		return false, noTmuxNotice
	}
	fmt.Fprint(o.Out, tmuxOfferQuestion)
	answer, ended := readLine(o.In)
	if ended {
		fmt.Fprintln(o.Out)
	}
	if !strings.EqualFold(answer, "y") && !strings.EqualFold(answer, "yes") {
		return false, noTmuxNotice
	}
	err := o.Run(how.Command)
	if o.Found() {
		return true, ""
	}
	what := "the command ended without an error"
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		what = "the command failed (" + exit.Error() + ")"
	case errors.Is(err, errInstallStopped):
		what = err.Error()
	case err != nil:
		what = "the command did not start (" + err.Error() + ")"
	}
	said := what + ", but tmux is still not there"
	switch {
	case exit != nil && how.IfFailed != "":
		said = what + ": " + how.IfFailed + ". tmux is still not there"
	case err != nil:
		said = what + " and tmux is still not there"
	}
	fmt.Fprintln(o.Out, "arbor: "+said)
	_ = o.Flush()
	fmt.Fprint(o.Out, tmuxOfferWait)
	if _, ended := readLine(o.In); ended {
		fmt.Fprintln(o.Out)
	}
	return false, said + ", so " + tmuxOfferOpened
}

func readLine(in io.Reader) (line string, ended bool) {
	var got []byte
	one := make([]byte, 1)
	for {
		n, err := in.Read(one)
		if n == 1 {
			if one[0] == '\n' {
				return strings.TrimSpace(string(got)), false
			}
			got = append(got, one[0])
		}
		if err != nil {
			return "", true
		}
	}
}

func runInstall(words []string) error {
	cmd := exec.Command(words[0], words[1:]...)
	cmd.Env = keys.Environ(nil)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	stops := make(chan os.Signal, 1)
	signal.Notify(stops, os.Interrupt, syscall.SIGQUIT)
	err := cmd.Run()
	signal.Stop(stops)
	select {
	case <-stops:
		return errInstallStopped
	default:
		return err
	}
}

func (s selfStart) oldTmux() string {
	said, err := s.Tmux("-V")
	if err != nil || !setupscan.TmuxTooOld(said) {
		return ""
	}
	return "this is " + strings.TrimSpace(said) + ", older than Arbor needs (" + setupscan.TmuxNeeds + " or later), so parts of it will not work; update tmux"
}
