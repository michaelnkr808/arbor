package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

var (
	mu       sync.Mutex
	input    string
	history  []string
	busy     time.Time
	shown    string
	stateDir = os.Getenv("STANDIN_DIR")
)

func appendTo(name, line string) {
	f, err := os.OpenFile(filepath.Join(stateDir, name), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err == nil {
		_, _ = f.WriteString(line + "\n")
		_ = f.Close()
	}
}

func size() (rows, cols int) {
	c := exec.Command("stty", "size")
	c.Stdin = os.Stdin
	out, err := c.Output()
	rows, cols = 24, 80
	if err == nil {
		if f := strings.Fields(string(out)); len(f) == 2 {
			rows, _ = strconv.Atoi(f[0])
			cols, _ = strconv.Atoi(f[1])
		}
	}
	return rows, cols
}

func deaf() bool {
	data, err := os.ReadFile(filepath.Join(stateDir, "deaf-until"))
	if err != nil {
		return false
	}
	ms, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
	return err == nil && time.Now().UnixMilli() < ms
}

func working() bool {
	if _, err := os.Stat(filepath.Join(stateDir, "busy")); err == nil {
		return true
	}
	return time.Now().Before(busy)
}

func wrap(text string, width int) []string {
	r := []rune(text)
	var out []string
	for len(r) > width {
		out = append(out, string(r[:width]))
		r = r[width:]
	}
	return append(out, string(r))
}

var commands = [][2]string{{"/effort", "Set the model's effort level"}, {"/exit", "Quit when idle"}, {"/export", "Save the conversation, or the full session log"}}

func draw() {
	rows, cols := size()
	label := "── Voice input (⌥ + v to start) "
	top := "\x1b[2m" + label + strings.Repeat("─", max(1, cols-utf8.RuneCountInString(label))) + "\x1b[0m"
	rule := "\x1b[2m" + strings.Repeat("─", cols) + "\x1b[0m"
	frame := []string{"  \x1b[1mMuse Code\x1b[0m 1.4.28", ""}
	frame = append(frame, history...)
	switch {
	case working():
		frame = append(frame, "", "◆ Thinking (1s · esc to interrupt)")
	case len(history) > 0:
		frame = append(frame, "", "◆ Worked for 1s · 5:12 PM · 17/Dec")
	}
	frame = append(frame, "", top)
	box := wrap(input, cols-2)
	for i, l := range box {
		if i == 0 {
			frame = append(frame, strings.TrimRight("❯ "+l, " "))
		} else {
			frame = append(frame, "  "+l)
		}
	}
	if strings.HasPrefix(input, "/") && !strings.Contains(input, " ") {
		for _, c := range commands {
			if strings.HasPrefix(c[0], input) {
				frame = append(frame, "  \x1b[1m"+c[0]+"\x1b[0m  "+c[1])
			}
		}
	}
	frame = append(frame, rule, "  echo · ~/work · Auto-review")
	if len(frame) > rows {
		frame = frame[len(frame)-rows:]
	}
	out := "\x1b[H" + strings.Join(frame, "\x1b[K\r\n") + "\x1b[K\x1b[J"
	if out != shown {
		shown = out
		fmt.Print(out)
	}
}

func main() {
	appendTo("args", strings.Join(os.Args[1:], " "))
	appendTo("started", strconv.Itoa(os.Getpid()))
	stty := exec.Command("stty", "raw", "-echo")
	stty.Stdin = os.Stdin
	_ = stty.Run()
	fmt.Print("\x1b[?1049h\x1b[?2004h")
	mu.Lock()
	draw()
	mu.Unlock()
	keys := make(chan []byte)
	go func() {
		buf := make([]byte, 8192)
		for {
			n, err := os.Stdin.Read(buf)
			if n > 0 {
				keys <- append([]byte(nil), buf[:n]...)
			}
			if err != nil {
				close(keys)
				return
			}
		}
	}()
	tick := time.NewTicker(100 * time.Millisecond)
	var pending []byte
	for {
		select {
		case b, ok := <-keys:
			if !ok {
				for {
					time.Sleep(time.Hour)
				}
			}
			if deaf() {
				appendTo("missed", string(b))
				continue
			}
			pending = append(pending, b...)
			mu.Lock()
			for len(pending) > 0 {
				if bytes.HasPrefix(pending, []byte("\x1b[200~")) || bytes.HasPrefix(pending, []byte("\x1b[201~")) {
					pending = pending[6:]
					continue
				}
				if pending[0] == 0x1b && len(pending) < 6 && (bytes.HasPrefix([]byte("\x1b[200~"), pending) || bytes.HasPrefix([]byte("\x1b[201~"), pending)) {
					break
				}
				if !utf8.FullRune(pending) {
					break
				}
				c, size := utf8.DecodeRune(pending)
				pending = pending[size:]
				switch {
				case c == '\r' && input == "/exit" && !working():
					appendTo("quit", input)
					fmt.Print("\x1b[?1049l")
					os.Exit(0)
				case c == '\r':
					appendTo("got", input)
					if working() {
						appendTo("enters-while-working", input)
					}
					history = append(history, "", "❯ "+input, "", "◆ echo: "+input)
					input = ""
					busy = time.Now().Add(700 * time.Millisecond)
				case c == 0x7f:
					if r := []rune(input); len(r) > 0 {
						input = string(r[:len(r)-1])
					}
				case c < 0x20:
				default:
					input += string(c)
				}
			}
			draw()
			mu.Unlock()
		case <-tick.C:
			mu.Lock()
			draw()
			mu.Unlock()
		}
	}
}
