//go:build darwin || linux

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

const ttyRole = "ARBOR_TEST_TTY_ROLE"

func TestTerminalRole(t *testing.T) {
	dir := os.Getenv("ARBOR_TEST_TTY_DIR")
	switch os.Getenv(ttyRole) {
	case "asker":
		tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		out, _ := askLoginShell(ctx, os.Getenv("ARBOR_TEST_TTY_SHELL"), "-ilc", "echo answered")
		front, err := unix.IoctlGetInt(int(tty.Fd()), unix.TIOCGPGRP)
		said := fmt.Sprintf("kept=%v answered=%v err=%v", front == syscall.Getpgrp(), strings.Contains(string(out), "answered"), err)
		if err := os.WriteFile(filepath.Join(dir, "result"), []byte(said), 0o600); err != nil {
			t.Fatal(err)
		}
	case "shell":
		signal.Ignore(syscall.SIGTTOU, syscall.SIGTTIN)
		if tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0); err == nil {
			_ = syscall.Setpgid(0, 0)
			_ = unix.IoctlSetPointerInt(int(tty.Fd()), unix.TIOCSPGRP, syscall.Getpgrp())
		}
		if os.Getenv("ARBOR_TEST_TTY_HANG") == "" {
			fmt.Println("answered")
			return
		}
		left := exec.Command("sleep", "120")
		if err := left.Start(); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "left"), []byte(strconv.Itoa(left.Process.Pid)), 0o600); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Minute)
	default:
		t.Skip("run by TestTheLoginShellNeverTakesTheTerminal")
	}
}

func TestTheLoginShellNeverTakesTheTerminal(t *testing.T) {
	standIn := filepath.Join(t.TempDir(), "shell")
	writeScript(t, standIn, "#!/bin/sh\n"+ttyRole+"=shell exec \""+os.Args[0]+"\" -test.run='^TestTerminalRole$'\n")
	zshHome := t.TempDir()
	if err := os.WriteFile(filepath.Join(zshHome, ".zshrc"), []byte("[ -z \"$ARBOR_TEST_TTY_HANG\" ] || sleep 120\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, shell := range []string{standIn, "/bin/zsh"} {
		if _, err := os.Stat(shell); err != nil {
			continue
		}
		for _, hang := range []string{"", "1"} {
			t.Run(filepath.Base(shell)+" hang="+hang, func(t *testing.T) {
				dir := t.TempDir()
				master, slave := openPTY(t)
				go func() { _, _ = io.Copy(io.Discard, master) }()
				cmd := exec.Command(os.Args[0], "-test.run=^TestTerminalRole$")
				cmd.Env = append(os.Environ(), ttyRole+"=asker", "ARBOR_TEST_TTY_DIR="+dir, "ARBOR_TEST_TTY_SHELL="+shell, "ARBOR_TEST_TTY_HANG="+hang, "ZDOTDIR="+zshHome, "HOME="+zshHome)
				cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
				cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
				if err := cmd.Start(); err != nil {
					t.Fatal(err)
				}
				stop := time.AfterFunc(30*time.Second, func() { _ = cmd.Process.Kill() })
				_ = cmd.Wait()
				stop.Stop()
				got, _ := os.ReadFile(filepath.Join(dir, "result"))
				if want := fmt.Sprintf("kept=true answered=%v err=<nil>", hang == ""); string(got) != want {
					t.Errorf("%q, want %q", got, want)
				}
				data, err := os.ReadFile(filepath.Join(dir, "left"))
				if err != nil {
					if hang != "" && shell == standIn {
						t.Error(err)
					}
					return
				}
				pid, err := strconv.Atoi(string(data))
				if err != nil || pid <= 1 {
					t.Fatalf("%q %v", data, err)
				}
				for range 100 {
					if errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
						return
					}
					time.Sleep(20 * time.Millisecond)
				}
				_ = syscall.Kill(pid, syscall.SIGKILL)
				t.Error("a program the shell started outlived the time limit")
			})
		}
	}
}
