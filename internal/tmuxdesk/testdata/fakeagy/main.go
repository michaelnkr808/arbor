package main

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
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
	held     *os.File
	id       string
	fresh    bool
	shown    string
	stateDir = os.Getenv("STANDIN_DIR")
	agyHome  = os.Getenv("STANDIN_AGY")
)

func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func appendTo(name, line string) {
	f, err := os.OpenFile(filepath.Join(stateDir, name), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err == nil {
		_, _ = f.WriteString(line + "\n")
		_ = f.Close()
	}
}

func remember() {
	list := filepath.Join(agyHome, "cache", "last_conversations.json")
	byFolder := map[string]string{}
	if data, err := os.ReadFile(list); err == nil {
		_ = json.Unmarshal(data, &byFolder)
	}
	cwd, _ := os.Getwd()
	byFolder[cwd] = id
	data, _ := json.MarshalIndent(byFolder, "", "  ")
	_ = os.MkdirAll(filepath.Dir(list), 0o755)
	_ = os.WriteFile(list, data, 0o600)
	_ = os.MkdirAll(filepath.Join(agyHome, "conversations"), 0o755)
	db := filepath.Join(agyHome, "conversations", id+".db")
	f, err := os.OpenFile(db, os.O_RDWR|os.O_CREATE, 0o600)
	if err == nil {
		_, _ = f.WriteString("x")
		held = f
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

func draw() {
	rows, cols := size()
	rule := "\x1b[90m" + strings.Repeat("─", cols) + "\x1b[39m"
	frame := []string{"", "  \x1b[1m\x1b[94mAntigravity CLI stand-in\x1b[0m", ""}
	frame = append(frame, history...)
	mode := "\x1b[33mauto\x1b[2m\x1b[39m · Gemini 4 Hydrogen · high\x1b[22m"
	modeWidth := len([]rune("auto · Gemini 4 Hydrogen · high"))
	status := "? for shortcuts" + strings.Repeat(" ", max(1, cols-len("? for shortcuts")-modeWidth)) + mode
	switch {
	case working():
		frame = append(frame, "", "Generating...")
		status = "esc to cancel" + strings.Repeat(" ", max(1, cols-len("esc to cancel")-modeWidth)) + mode
	case input != "":
		status = strings.Repeat(" ", max(0, cols-modeWidth)) + mode
	}
	frame = append(frame, "", "", " \x1b[33m┃\x1b[39m \x1b[1mAuto is now the default agent mode\x1b[0m",
		" \x1b[33m┃\x1b[39m Press Shift+Tab to switch agent modes, or change Agent Mode in /config.",
		" \x1b[33m┃\x1b[39m \x1b[90mesc to dismiss\x1b[39m", rule)
	prompt := "\x1b[94m>\x1b[39m "
	if input == "" {
		frame = append(frame, prompt+"\x1b[2mAccept-edits mode: file edits auto-approved (shift+tab to cycle)\x1b[22m")
	} else {
		for i, l := range wrap(input, cols-2) {
			if i == 0 {
				frame = append(frame, prompt+l)
			} else {
				frame = append(frame, "  "+l)
			}
		}
	}
	frame = append(frame, rule, status, "", "", "")
	if len(frame) > rows {
		frame = frame[len(frame)-rows:]
	}
	out := "\x1b[H" + strings.Join(frame, "\x1b[K\r\n") + "\x1b[K\x1b[J"
	if out != shown {
		shown = out
		fmt.Print(out)
	}
}

func answer(text string) []string {
	if strings.Contains(text, "Arbor's :close") {
		return []string{"● Memory: NOTES.md, a dated entry", "Git: abc1234 Wrap up", "Open loops: none"}
	}
	return []string{"● Done."}
}

func main() {
	args := os.Args[1:]
	appendTo("args", strings.Join(args, " "))
	for i, a := range args {
		if a == "--conversation" && i+1 < len(args) {
			id = args[i+1]
		}
	}
	if id == "" {
		id, fresh = newID(), true
	} else {
		remember()
	}
	appendTo("started", strconv.Itoa(os.Getpid())+" "+id)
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
				case c == '\r' && working():
					appendTo("enters-while-working", input)
				case c == '\r':
					appendTo("got", input)
					if fresh && held == nil {
						remember()
					}
					history = append(history, "> "+input)
					history = append(history, answer(input)...)
					input = ""
					busy = time.Now().Add(700 * time.Millisecond)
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
