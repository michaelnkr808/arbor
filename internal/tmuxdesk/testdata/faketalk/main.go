package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

var typedHere = regexp.MustCompile(`\{typed *\}`)

func draw(typed string) {
	name := "text"
	switch typed {
	case "":
		name = "empty"
	case "/exit":
		name = "exit"
	}
	data, err := os.ReadFile(filepath.Join(os.Getenv("STANDIN_FRAMES"), name))
	if err != nil {
		panic(err)
	}
	frame := typedHere.ReplaceAllStringFunc(string(data), func(room string) string {
		return typed + strings.Repeat(" ", max(0, len(room)-utf8.RuneCountInString(typed)))
	})
	fmt.Print("\x1b[0m\x1b[H\x1b[2J" + strings.ReplaceAll(frame, "\n", "\r\n"))
	if n := utf8.RuneCountInString(typed); n > 0 {
		fmt.Printf("\x1b[%dC", n)
	}
}

func main() {
	raw := exec.Command("stty", "raw", "-echo")
	raw.Stdin = os.Stdin
	if err := raw.Run(); err != nil {
		panic(err)
	}
	fmt.Print("\x1b[?1049h")
	var typed []rune
	draw("")
	buf := make([]byte, 256)
	for {
		n, err := os.Stdin.Read(buf)
		if err != nil {
			return
		}
		for _, c := range string(buf[:n]) {
			switch {
			case c == '\r':
				f, err := os.OpenFile(os.Getenv("STANDIN_LOG"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
				if err != nil {
					panic(err)
				}
				_, _ = f.WriteString("enter " + string(typed) + "\n")
				_ = f.Close()
				if string(typed) == "/exit" {
					return
				}
				typed = nil
			case c == 0x7f && len(typed) > 0:
				typed = typed[:len(typed)-1]
			case c >= ' ' && c != 0x7f:
				typed = append(typed, c)
			}
		}
		draw(string(typed))
	}
}
