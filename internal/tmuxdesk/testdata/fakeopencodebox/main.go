package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const (
	draft  = "draft text not sent"
	column = 26
	line   = 21
)

func screen(name string) string {
	b, err := os.ReadFile(filepath.Join(os.Getenv("STANDIN_SCREENS"), name+".ansi"))
	if err != nil {
		panic(err)
	}
	return strings.ReplaceAll(strings.TrimRight(string(b), "\n"), "\n", "\r\n")
}

func draw(typed []rune, at int) {
	body := ""
	switch text := string(typed); text {
	case "":
		body = screen("home-empty-120")
	case "/exit":
		body = screen("exit-typed-picked-120")
	default:
		wide := max(len(draft), utf8.RuneCountInString(text))
		old := draft + strings.Repeat(" ", wide-len(draft))
		body = strings.Replace(screen("home-draft-120"), old, text+strings.Repeat(" ", wide-len(typed)), 1)
	}
	fmt.Printf("\x1b[0m\x1b[H\x1b[2J%s\x1b[0m\x1b[%d;%dH\x1b[?25h", body, line+1, column+at+1)
}

func main() {
	raw := exec.Command("stty", "raw", "-echo")
	raw.Stdin = os.Stdin
	if err := raw.Run(); err != nil {
		panic(err)
	}
	fmt.Print("\x1b[?1049h\x1b[?2004h")
	var typed []rune
	at := 0
	draw(typed, at)
	buf := make([]byte, 256)
	entered := func() {
		f, err := os.OpenFile(os.Getenv("STANDIN_LOG"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			panic(err)
		}
		_, _ = f.WriteString("enter " + string(typed) + "\n")
		_ = f.Close()
	}
	for {
		n, err := os.Stdin.Read(buf)
		if err != nil {
			return
		}
		for _, c := range string(buf[:n]) {
			switch {
			case c == 0x01:
				at = 0
			case c == '\r':
				entered()
				if string(typed) == "/exit" {
					fmt.Print("\x1b[?2004l\x1b[?1049l")
					return
				}
				typed, at = nil, 0
			case c == 0x7f && at > 0:
				typed = append(typed[:at-1:at-1], typed[at:]...)
				at--
			case c >= ' ' && c != 0x7f:
				typed = append(typed[:at:at], append([]rune{c}, typed[at:]...)...)
				at++
			}
		}
		draw(typed, at)
	}
}
