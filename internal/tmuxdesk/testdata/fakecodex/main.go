package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

const (
	largePaste   = 1000
	perCharacter = time.Second / 3000
	burstEnds    = 120 * time.Millisecond
)

type box struct {
	text  string
	shown string
}

func (b *box) paste(text string) {
	b.text += text
	if n := utf8.RuneCountInString(text); n > largePaste {
		text = "[Pasted Content " + strconv.Itoa(n) + " chars]"
	}
	b.shown += text
}

func (b *box) send(home string) {
	f, err := os.OpenFile(filepath.Join(home, "codex-got"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err == nil {
		fmt.Fprintln(f, b.text)
		f.Close()
	}
	*b = box{}
}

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
	width := 80
	size := exec.Command("stty", "size")
	size.Stdin = os.Stdin
	if out, err := size.Output(); err == nil {
		_, _ = fmt.Sscan(string(out), new(int), &width)
	}
	rule := strings.Repeat("─", width) + "\r\n"
	input := box{}
	draw := func() {
		shown := input.shown
		if os.Getenv("FAKECODEX_BLIND") != "" {
			shown = ""
		}
		fmt.Print("\x1b[2J\x1b[H" + "codex stand-in\r\n\r\n" + rule + "› " + strings.ReplaceAll(shown, "\r", "\r\n  ") + "\r\n" + rule + "  GPT-6 Luna low · ~/proj\r\n")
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
	came := make(chan []byte)
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := out.Read(buf)
			if n > 0 {
				came <- append([]byte{}, buf[:n]...)
			}
			if err != nil {
				return
			}
		}
	}()
	opens, closes := []byte("\x1b[200~"), []byte("\x1b[201~")
	var in, burst []byte
	var ends <-chan time.Time
	for {
		select {
		case b := <-came:
			in = append(in, b...)
		case <-ends:
			input.paste(string(burst))
			burst, ends = nil, nil
			draw()
			continue
		}
		for len(in) > 0 {
			if bytes.HasPrefix(in, opens) {
				end := bytes.Index(in, closes)
				if end < 0 {
					break
				}
				input.paste(string(in[len(opens):end]))
				in = in[end+len(closes):]
				draw()
				continue
			}
			if len(in) < len(opens) && bytes.HasPrefix(opens, in) {
				break
			}
			if in[0] == '\r' && burst == nil {
				input.send(home)
				draw()
			} else {
				burst = append(burst, in[0])
				time.Sleep(perCharacter)
				ends = time.After(burstEnds)
			}
			in = in[1:]
		}
	}
}
