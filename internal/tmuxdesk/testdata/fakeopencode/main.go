package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

var (
	dir     = os.Getenv("STANDIN_SCREENS")
	start   = os.Getenv("STANDIN_START")
	exitAt  = os.Getenv("STANDIN_EXIT_SCREEN")
	logPath = os.Getenv("STANDIN_LOG")
	stay    = os.Getenv("STANDIN_STAY") != ""
	shown   string
)

func logLine(line string) {
	f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err == nil {
		_, _ = f.WriteString(line + "\n")
		_ = f.Close()
	}
}

func draw(name string) {
	screen, err := os.ReadFile(filepath.Join(dir, name+".ansi"))
	if err != nil {
		return
	}
	info, _ := os.ReadFile(filepath.Join(dir, name+".info"))
	v := map[string]int{}
	for _, f := range strings.Fields(string(info)) {
		k, val, _ := strings.Cut(f, "=")
		n, _ := strconv.Atoi(val)
		v[k] = n
	}
	body := strings.ReplaceAll(strings.TrimRight(string(screen), "\n"), "\n", "\r\n")
	cursor := "\x1b[?25l"
	if v["cursor_flag"] == 1 {
		cursor = "\x1b[?25h"
	}
	fmt.Printf("\x1b[0m\x1b[H\x1b[2J%s\x1b[0m\x1b[%d;%dH%s", body, v["cursor_y"]+1, v["cursor_x"]+1, cursor)
	shown = name
}

func main() {
	if exitAt == "" {
		exitAt = "exit-typed-picked-120"
	}
	pastes := map[string]string{}
	files, _ := filepath.Glob(filepath.Join(dir, "*.paste"))
	for _, f := range files {
		b, _ := os.ReadFile(f)
		pastes[string(b)] = strings.TrimSuffix(filepath.Base(f), ".paste")
	}
	raw := exec.Command("stty", "raw", "-echo")
	raw.Stdin = os.Stdin
	_ = raw.Run()
	fmt.Print("\x1b[?1049h\x1b[?2004h")
	draw(start)
	in := bufio.NewReader(os.Stdin)
	typed := ""
	for {
		c, err := in.ReadByte()
		if err != nil {
			return
		}
		switch {
		case c == 0x1b:
			seq := []byte{}
			for len(seq) < 5 {
				b, err := in.ReadByte()
				if err != nil {
					return
				}
				seq = append(seq, b)
				if b >= 0x40 && b <= 0x7e && len(seq) > 1 {
					break
				}
			}
			if string(seq) != "[200~" {
				logLine("esc " + strconv.Quote(string(seq)))
				continue
			}
			var text strings.Builder
			for !strings.HasSuffix(text.String(), "\x1b[201~") {
				b, err := in.ReadByte()
				if err != nil {
					return
				}
				text.WriteByte(b)
			}
			pasted := strings.ReplaceAll(strings.TrimSuffix(text.String(), "\x1b[201~"), "\r", "\n")
			logLine("paste " + pasted)
			if next, ok := pastes[pasted]; ok {
				draw(next)
			}
		case c == '\r':
			logLine("enter " + typed)
			if typed == "/exit" && shown == exitAt && !stay {
				fmt.Print("\x1b[?2004l\x1b[?1049l")
				return
			}
		case c == 0x7f:
			logLine("key DEL")
			if typed != "" {
				typed = typed[:len(typed)-1]
			}
			if typed == "" {
				draw(start)
			}
		default:
			logLine("key " + string(c))
			typed += string(c)
			if typed == "/exit" {
				draw(exitAt)
			}
		}
	}
}
