package main

import (
	"bufio"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

type openRow struct {
	Session string `json:"session_id"`
	PID     int    `json:"pid"`
	Cwd     string `json:"cwd"`
}

func home() string {
	if h := os.Getenv("GROK_HOME"); h != "" {
		return h
	}
	return filepath.Join(os.Getenv("HOME"), ".grok")
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}

func git(dir string, args ...string) string {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		fail("git %v: %s", args, out)
	}
	return strings.TrimSpace(string(out))
}

func alive(pid int) bool { return pid > 1 && syscall.Kill(pid, 0) == nil }

func changeOpen(change func([]openRow) []openRow) {
	lock, err := os.OpenFile(filepath.Join(home(), "open.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		fail("%v", err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		fail("%v", err)
	}
	path := filepath.Join(home(), "active_sessions.json")
	data, _ := json.Marshal(change(readOpen()))
	if err := os.WriteFile(path+".new", data, 0o600); err != nil {
		fail("%v", err)
	}
	if err := os.Rename(path+".new", path); err != nil {
		fail("%v", err)
	}
}

func readOpen() []openRow {
	rows := []openRow{}
	raw, _ := os.ReadFile(filepath.Join(home(), "active_sessions.json"))
	_ = json.Unmarshal(raw, &rows)
	return slices.DeleteFunc(rows, func(r openRow) bool { return !alive(r.PID) })
}

func remove(args []string) {
	if len(args) != 1 || strings.HasPrefix(args[0], "-") {
		fail("the stand-in removes one worktree by its name: %q", args)
	}
	found, _ := filepath.Glob(filepath.Join(home(), "worktrees", "*", args[0]))
	if len(found) != 1 {
		fail("not a grok worktree: %s", args[0])
	}
	real, _ := filepath.EvalSymlinks(found[0])
	for _, r := range readOpen() {
		if at, _ := filepath.EvalSymlinks(r.Cwd); at == real {
			fail("kept: %s  (in use: a session open in the grok TUI works inside it); pass -f to remove it anyway", found[0])
		}
	}
	if git(found[0], "status", "--porcelain", "--ignored") != "" {
		fail("kept: %s  (unsaved work: dirty); pass -f to remove it anyway", found[0])
	}
	common := git(found[0], "rev-parse", "--path-format=absolute", "--git-common-dir")
	git(filepath.Dir(common), "worktree", "remove", found[0])
	fmt.Println("removed: " + found[0])
}

func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func main() {
	if err := os.MkdirAll(home(), 0o700); err != nil {
		fail("%v", err)
	}
	if log, err := os.OpenFile(filepath.Join(home(), "calls.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		fmt.Fprintln(log, strings.Join(os.Args[1:], " "))
		_ = log.Close()
	}
	if len(os.Args) > 2 && os.Args[1] == "worktree" && os.Args[2] == "rm" {
		remove(os.Args[3:])
		return
	}
	var name, ref, id string
	for i := 1; i < len(os.Args); i++ {
		key, value, joined := strings.Cut(os.Args[i], "=")
		if !joined && i+1 < len(os.Args) {
			i++
			value = os.Args[i]
		}
		switch key {
		case "--worktree":
			name = value
		case "--worktree-ref":
			ref = value
		case "--resume", "--session-id":
			id = value
		}
	}
	mode, _ := os.ReadFile(filepath.Join(home(), "mode"))
	how := strings.TrimSpace(string(mode))
	cwd, _ := os.Getwd()
	if name != "" {
		if how == "too-old" {
			fail("error: unexpected argument '--worktree'")
		}
		top := git(cwd, "rev-parse", "--show-toplevel")
		at := filepath.Join(home(), "worktrees", "of-"+filepath.Base(top), name)
		if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
			fail("%v", err)
		}
		if how == "wrong-commit" {
			ref += "~1"
		}
		git(top, "worktree", "add", "-q", "--detach", at, ref)
		if how != "parents-folder" {
			cwd = at
		}
		id = newID()
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGHUP, syscall.SIGTERM, syscall.SIGINT)
	leave := func() {
		changeOpen(func(rows []openRow) []openRow {
			return slices.DeleteFunc(rows, func(r openRow) bool { return r.PID == os.Getpid() })
		})
		os.Exit(0)
	}
	go func() { <-stop; leave() }()
	if name == "" || how != "never-listed" {
		changeOpen(func(rows []openRow) []openRow { return append(rows, openRow{Session: id, PID: os.Getpid(), Cwd: cwd}) })
	}
	tty := exec.Command("stty", "raw", "-echo")
	tty.Stdin = os.Stdin
	if tty.Run() != nil {
		for {
			time.Sleep(time.Hour)
		}
	}
	screen(cwd, leave)
}

func size() (cols, rows int) {
	ask := exec.Command("stty", "size")
	ask.Stdin = os.Stdin
	out, _ := ask.Output()
	if n, _ := fmt.Sscan(string(out), &rows, &cols); n != 2 {
		return 120, 48
	}
	return cols, rows
}

func fitted(line string, cols int) string {
	r := []rune(line)
	for len(r) > cols {
		at, longest := len(r)-1, 0
		for a := 0; a < len(r); {
			b := a
			for b < len(r) && r[b] == r[a] {
				b++
			}
			if b-a > longest {
				at, longest = a, b-a
			}
			a = b
		}
		r = slices.Delete(r, at, at+1)
	}
	return string(r)
}

func screen(cwd string, leave func()) {
	page, _ := os.ReadFile(filepath.Join(home(), "screen"))
	lines := strings.Split(strings.TrimRight(string(page), "\n"), "\n")
	cols, rows := size()
	lines = lines[max(0, len(lines)-rows):]
	for i, l := range lines {
		lines[i] = fitted(l, cols)
	}
	at := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "  │ ❯ ") })
	typed := ""
	draw := func() {
		out := slices.Clone(lines)
		if at >= 0 {
			width := len([]rune(lines[at]))
			box := "  │ ❯ " + typed
			out[at] = box + strings.Repeat(" ", max(0, width-len([]rune(box))-1)) + "│"
		}
		fmt.Print("\x1b[?2004h\x1b[2J\x1b[H" + strings.Join(out, "\r\n"))
	}
	draw()
	in := bufio.NewReader(os.Stdin)
	for {
		r, _, err := in.ReadRune()
		if err != nil {
			leave()
		}
		switch {
		case r == '\x1b':
			for r != '~' && err == nil {
				r, _, err = in.ReadRune()
			}
		case r == '\r' && typed == "/exit":
			leave()
		case r == '\r':
			said, err := os.OpenFile(filepath.Join(cwd, "said.txt"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
			if err == nil {
				fmt.Fprintln(said, typed)
				_ = said.Close()
			}
			typed = ""
		case r >= ' ':
			typed += string(r)
		}
		if in.Buffered() == 0 {
			draw()
		}
	}
}
