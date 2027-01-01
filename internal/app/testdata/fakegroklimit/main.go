package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

var dir string

func read(name string) string {
	data, _ := os.ReadFile(filepath.Join(dir, name))
	return strings.TrimRight(string(data), "\n")
}

func note(format string, args ...any) {
	log, err := os.OpenFile(filepath.Join(dir, "keys.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		panic(err)
	}
	defer log.Close()
	fmt.Fprintf(log, format+"\n", args...)
}

func draw(mode, typed string) {
	lines := strings.Split(read("box.txt"), "\n")
	row, col := 19, 7+len(typed)
	switch {
	case mode != "":
		lines = strings.Split(read("card.txt"), "\n")
		row, col = 16, 8
	case typed == "/exit":
		lines[16] = "    ❯ /exit Quit the application"
	}
	if mode == "" && typed != "" {
		at := strings.Index(lines[18], "❯ ") + len("❯ ")
		lines[18] = lines[18][:at] + typed + lines[18][at+len(typed):]
	}
	fmt.Printf("\x1b[2J\x1b[H%s\x1b[%d;%dH", strings.Join(lines, "\r\n"), row, col)
}

func main() {
	exe, err := os.Executable()
	if err != nil {
		panic(err)
	}
	dir = filepath.Dir(exe)
	note("start %s", strings.Join(os.Args[1:], " "))
	stty := exec.Command("stty", "raw", "-echo")
	stty.Stdin = os.Stdin
	_ = stty.Run()
	keys := make(chan byte)
	go func() {
		key := make([]byte, 1)
		for {
			if n, err := os.Stdin.Read(key); err != nil || n == 0 {
				os.Exit(1)
			}
			keys <- key[0]
		}
	}()
	mode, typed := read("mode"), ""
	draw(mode, typed)
	for {
		select {
		case <-time.After(50 * time.Millisecond):
			if now := read("mode"); now != mode {
				mode = now
				draw(mode, typed)
			}
			continue
		case key := <-keys:
			note("key %q", key)
			switch {
			case mode == "card" && key == 'X':
				if err := os.WriteFile(filepath.Join(dir, "mode"), nil, 0o600); err != nil {
					panic(err)
				}
				mode = ""
			case mode != "":
			case key == '\r' && typed == "/exit":
				os.Exit(0)
			case key == 127:
				typed = typed[:max(0, len(typed)-1)]
			case key >= ' ':
				typed += string(rune(key))
			}
		}
		draw(mode, typed)
	}
}
