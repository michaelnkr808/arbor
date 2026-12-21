package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--reader" {
		buf := make([]byte, 4096)
		for {
			n, err := os.Stdin.Read(buf)
			if n > 0 {
				os.Stdout.Write(buf[:n])
			}
			if err != nil {
				os.Exit(0)
			}
		}
	}
	home := os.Getenv("HOME")
	stty := exec.Command("stty", "raw", "-echo")
	stty.Stdin = os.Stdin
	_ = stty.Run()
	fmt.Print("\x1b[?2004h")
	input := ""
	draw := func() {
		fmt.Print("\x1b[2J\x1b[H" + "codex stand-in\r\n\r\n› " + input + "\r\n\r\n  ⏎ send   ⌃J newline\r\n")
	}
	draw()
	reader := exec.Command(os.Args[0], "--reader")
	reader.Stdin = os.Stdin
	out, err := reader.StdoutPipe()
	if err != nil {
		os.Exit(1)
	}
	if err := reader.Start(); err != nil {
		os.Exit(1)
	}
	_ = os.WriteFile(filepath.Join(home, "codex.pid"), []byte(strconv.Itoa(os.Getpid())), 0o644)
	hold := make(chan os.Signal, 1)
	signal.Notify(hold, syscall.SIGUSR1)
	go func() {
		<-hold
		_ = reader.Process.Kill()
		_ = os.WriteFile(filepath.Join(home, "codex.held"), nil, 0o644)
	}()
	buf := make([]byte, 4096)
	for {
		n, err := out.Read(buf)
		if n > 0 {
			b := buf[:n]
			b = bytes.ReplaceAll(b, []byte("\x1b[200~"), nil)
			b = bytes.ReplaceAll(b, []byte("\x1b[201~"), nil)
			for _, c := range b {
				switch c {
				case '\r':
					f, ferr := os.OpenFile(filepath.Join(home, "codex-got"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
					if ferr == nil {
						fmt.Fprintln(f, input)
						f.Close()
					}
					input = ""
				default:
					input += string(c)
				}
			}
			draw()
		}
		if err != nil {
			for {
				time.Sleep(time.Hour)
			}
		}
	}
}
